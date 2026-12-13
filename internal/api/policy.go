package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

// Authorizations of the coordinator (decision 41, phase 2; docs/COORDENADOR.md 9.3 and 9.4;
// engine/policy.go). Who has coordinator.manage saves one for any product (or for all of them); the
// owner of a product (core.Product.Owner) saves one only for the products they own. The server saves
// from the click of a person: the coordinator and the chat only suggest, and their suggestion is a
// form to review (policyForm), never a rule. The panel calls a rule an "autorização".

var errPolicyForbidden = errors.New("só quem administra o coordenador ou o responsável pelo produto grava uma autorização, e o responsável só no produto dele")

// policyRights are what the person of the request may do with the authorizations: manage (every
// product, coordinator.manage) or the products they own.
type policyRights struct {
	manage bool
	owned  []string
}

func (s *Server) rightsOf(r *http.Request) policyRights {
	rights := policyRights{manage: who(r).Can(core.PermCoordinator)}
	if user := ownerOf(r); user != "" {
		products, _ := store.List[core.Product](s.Store, "product")
		for _, p := range products {
			if p.Owner == user {
				rights.owned = append(rights.owned, p.ID)
			}
		}
	}
	return rights
}

// any reports whether the person may save some authorization.
func (p policyRights) any() bool { return p.manage || len(p.owned) > 0 }

// covers reports whether the person may save or revoke a rule of this scope: who manages, any; the
// owner, only a scope of products they own (never every product).
func (p policyRights) covers(scope core.PolicyScope) bool {
	if p.manage {
		return true
	}
	if len(scope.ProductIDs) == 0 {
		return false
	}
	for _, id := range scope.ProductIDs {
		if !core.Contains(p.owned, id) {
			return false
		}
	}
	return true
}

// onProduct reports whether the person may save a rule for the product id.
func (p policyRights) onProduct(id string) bool { return p.manage || core.Contains(p.owned, id) }

// sees reports whether the person sees a rule in the list: who manages, every one; the owner, the
// ones that hold in a product they own.
func (p policyRights) sees(pol core.Policy) bool {
	if p.manage {
		return true
	}
	if len(pol.Scope.ProductIDs) == 0 {
		return len(p.owned) > 0
	}
	for _, id := range pol.Scope.ProductIDs {
		if core.Contains(p.owned, id) {
			return true
		}
	}
	return false
}

type productOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type policyUseView struct {
	DemandID string `json:"demand_id"`
	Ref      string `json:"ref,omitempty"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	When     string `json:"when"`
}

// policyView is an authorization as the tab Autorizações shows it, every phrase ready.
type policyView struct {
	ID         string            `json:"id"`
	Rule       []core.RulePart   `json:"rule"`
	Summary    string            `json:"summary"`
	Tag        string            `json:"tag"`
	Strong     bool              `json:"strong"` // the tag of a rule that acts by itself
	Facts      []core.PolicyFact `json:"facts"`
	Note       string            `json:"note,omitempty"`
	Authorized string            `json:"authorized"`
	Changed    string            `json:"changed,omitempty"`
	Revoked    string            `json:"revoked,omitempty"`
	Uses       int               `json:"uses"`
	Used       string            `json:"used"`
	Recent     []policyUseView   `json:"recent"`
	CanEdit    bool              `json:"can_edit"`
	Policy     core.Policy       `json:"policy"`
}

const policyRecentMax = 5

func (s *Server) policyView(p core.Policy, names map[string]string, rights policyRights) policyView {
	v := policyView{ID: p.ID, Rule: core.PolicyRule(p), Summary: core.PolicySummary(p, names), Tag: core.PolicyTag(p), Strong: p.Acts() && p.Active(), Facts: core.PolicyFactsOf(p, names),
		Note: p.Note, Policy: p, Recent: []policyUseView{}}
	v.Authorized = "Autorizada por " + p.AuthorizedBy + " em " + core.ShortMoment(stampTime(p.AuthorizedAt))
	if p.ChangedBy != "" {
		v.Changed = "Alterada por " + p.ChangedBy + " em " + core.ShortMoment(stampTime(p.ChangedAt))
	}
	if p.RevokedAt != "" {
		v.Revoked = "Revogada por " + p.RevokedBy + " em " + core.ShortMoment(stampTime(p.RevokedAt))
	}
	uses := s.Engine.PolicyUsesOf(p.ID, "")
	v.Uses = len(uses)
	switch {
	case !p.Acts():
		v.Used = "Não age sozinho: só muda o que o coordenador recomenda."
	case len(uses) == 0:
		v.Used = "Ainda não usada."
	case len(uses) == 1:
		v.Used = "Usada 1 vez, em " + core.ShortMoment(stampTime(uses[0].At)) + "."
	default:
		v.Used = fmt.Sprintf("Usada %d vezes, a última em %s.", len(uses), core.ShortMoment(stampTime(uses[0].At)))
	}
	for i, u := range uses {
		if i == policyRecentMax {
			break
		}
		var d core.Demand
		s.Store.Get("demand", u.DemandID, &d)
		title := d.Title
		if title == "" {
			title = "Demanda removida"
		}
		v.Recent = append(v.Recent, policyUseView{DemandID: u.DemandID, Ref: d.Ref, Title: title, Text: u.Text, When: core.ShortMoment(stampTime(u.At))})
	}
	v.CanEdit = p.RevokedAt == "" && rights.covers(p.Scope)
	return v
}

func stampTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// policies: GET /policies (?product=), the authorizations the person sees, active and revoked, with
// the mode of the coordinator in words.
func (s *Server) policies(w http.ResponseWriter, r *http.Request) {
	rights := s.rightsOf(r)
	if !rights.any() {
		problem(w, 403, errPolicyForbidden)
		return
	}
	product := r.URL.Query().Get("product")
	list, err := s.Engine.Policies()
	if err != nil {
		problem(w, 500, err)
		return
	}
	names := s.productNames()
	active, ended := []policyView{}, []policyView{}
	count := 0
	for i := len(list) - 1; i >= 0; i-- {
		p := list[i]
		if !rights.sees(p) || (product != "" && len(p.Scope.ProductIDs) > 0 && !core.Contains(p.Scope.ProductIDs, product)) {
			continue
		}
		v := s.policyView(p, names, rights)
		if p.Active() {
			active = append(active, v)
			if p.Acts() {
				count++
			}
		} else {
			ended = append(ended, v)
		}
	}
	set := engine.LoadSettings(s.Store, s.Defaults)
	respond(w, 200, map[string]any{"items": active, "ended": ended, "acting": count, "mode": set.Mode(), "mode_words": modeWords()[set.Mode()],
		"manage": rights.manage, "products": s.productOptions(rights), "choices": core.PolicyChoices()})
}

// modeWords are the modes of the coordinator for the switch: the label and what it does.
func modeWords() map[string]map[string]string {
	out := map[string]map[string]string{}
	for m, text := range core.CoordinatorModeWords {
		label, then, _ := strings.Cut(text, ": ")
		out[m] = map[string]string{"label": label, "then": core.Capitalize(then)}
	}
	return out
}

func (s *Server) productNames() map[string]string {
	out := map[string]string{}
	products, _ := store.List[core.Product](s.Store, "product")
	for _, p := range products {
		out[p.ID] = p.Name
	}
	return out
}

// productOptions are the products the person may put in the scope of a rule.
func (s *Server) productOptions(rights policyRights) []productOption {
	products, _ := store.List[core.Product](s.Store, "product")
	out := []productOption{}
	for _, p := range products {
		if rights.onProduct(p.ID) {
			out = append(out, productOption{ID: p.ID, Name: p.Name})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// policyForm is the dialog Autorizacao: the rule to review, prefilled, and what may change in it.
type policyForm struct {
	Policy    core.Policy     `json:"policy"`
	Situation string          `json:"situation"`
	Action    string          `json:"action"`
	Rule      []core.RulePart `json:"rule"`
	// Rules is the sentence of the rule in each mode, for the dialog to follow the choice.
	Rules    map[string][]core.RulePart `json:"rules"`
	Keys     []string                   `json:"keys"` // the conditions of the action, besides the ones of every rule
	Products []productOption            `json:"products"`
	AllowAll bool                       `json:"allow_all"` // the scope may be every product (coordinator.manage)
	Accepts  bool                       `json:"accepts"`
	Why      string                     `json:"why,omitempty"`
	Origin   string                     `json:"origin"`
	Effect   string                     `json:"effect"`
	// Covered says, for a form made from a coordination, that an authorization in force already
	// covers this action on the product of its demand (CoveredID): the panel does not offer another.
	Covered   string `json:"covered,omitempty"`
	CoveredID string `json:"covered_id,omitempty"`
	ApplyNow  string `json:"apply_now,omitempty"` // the coordination whose recommendation "Salvar e aplicar agora" applies
	ApplyText string `json:"apply_text,omitempty"`
	ChatID    string `json:"chat_id,omitempty"`
	MessageID string `json:"message_id,omitempty"`
	// Fixed are the conditions that are not editable, in words.
	Fixed []string `json:"fixed"`
}

// form makes the dialog of a rule: the products offered are the ones the person may use, and a
// suggested product they may not use is dropped (nothing a suggestion says widens a rule).
func (s *Server) form(r *http.Request, p core.Policy, origin string) policyForm {
	rights := s.rightsOf(r)
	ids := []string{}
	for _, id := range p.Scope.ProductIDs {
		if rights.onProduct(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 && !rights.manage && len(rights.owned) == 1 {
		ids = rights.owned
	}
	p.Scope.ProductIDs = ids
	if p.Mode == "" {
		p.Mode = core.PolicyAlways
	}
	f := policyForm{Policy: p, Situation: core.SituationNames[p.Situation], Action: core.ActionDo[p.Action], Keys: core.PolicyConditionKeys[p.Action],
		Products: s.productOptions(rights), AllowAll: rights.manage, Origin: origin}
	if f.Keys == nil {
		f.Keys = []string{}
	}
	f.Fixed = []string{}
	switch p.Action {
	case core.ActResume:
		f.Fixed = append(f.Fixed, "Não retoma se o último erro for igual ao anterior.")
	case core.ActDecidePreexisting:
		f.Fixed = append(f.Fixed, "Só ignora um problema com prova no commit de destino (2 de 2 execuções).")
	case core.ActDecideUnverifiable:
		f.Fixed = append(f.Fixed, "Só decide com confiança alta e com o código da demanda já feito.")
	}
	f.Fixed = append(f.Fixed, "O coordenador nunca age com confiança baixa, nem quando a mesma causa para a demanda tantas vezes quanto as tentativas por causa do produto (3 por padrão), a não ser para perguntar a uma pessoa ou encerrar sem conclusão.")
	if p.Action == core.ActGuide || p.Action == core.ActMoreCycles || p.Action == core.ActNextRoute {
		f.Fixed = append(f.Fixed, "Um caminho já tentado para a mesma causa não é recomendado de novo: a orientação conta pela estratégia, e a troca de rota pelo harness e pelo modelo.")
	}
	f.Accepts, f.Why = core.PolicyAccepts(p.Situation, p.Action)
	// The defaults of the conditions, as the save would fill them.
	if f.Accepts {
		probe := p
		probe.Conditions.Templates = append([]string{}, p.Conditions.Templates...)
		if len(probe.Conditions.Templates) == 0 && p.Action == core.ActGuide {
			probe.Conditions.Templates = []string{"x"}
		}
		if core.NormalizePolicy(&probe) == nil {
			probe.Conditions.Templates = p.Conditions.Templates
			f.Policy.Conditions = probe.Conditions
		}
	}
	f.Rule = core.PolicyRule(f.Policy)
	f.Rules = map[string][]core.RulePart{}
	for _, m := range []string{core.PolicyAlways, core.PolicyOnce, core.PolicyAsk, core.PolicyNever} {
		q := f.Policy
		q.Mode = m
		f.Rules[m] = core.PolicyRule(q)
	}
	f.Effect = "Salvar não aplica a recomendação desta parada: vale a partir da próxima, e só com o coordenador em “Age com autorização”."
	return f
}

// policyFormFor: GET /policies/form (?coordination= | ?policy=), the dialog prefilled from the
// recommendation of a coordination (smallest scope: the product and the kind of the demand) or the
// rule to edit.
func (s *Server) policyFormFor(w http.ResponseWriter, r *http.Request) {
	rights := s.rightsOf(r)
	if !rights.any() {
		problem(w, 403, errPolicyForbidden)
		return
	}
	q := r.URL.Query()
	if id := q.Get("policy"); id != "" {
		var p core.Policy
		if s.Store.Get(core.PolicyKind, id, &p) != nil {
			problem(w, 404, engine.ErrNoPolicy)
			return
		}
		if !rights.covers(p.Scope) || p.RevokedAt != "" {
			problem(w, 403, errPolicyForbidden)
			return
		}
		respond(w, 200, s.form(r, p, p.Origin))
		return
	}
	if sit := core.Situation(q.Get("situation")); sit != "" {
		// A rule written ahead of any stop: the situation and the action come from the closed list
		// (PolicyChoices), the product from what the person may use.
		action, product := q.Get("action"), q.Get("product")
		if ok, why := core.PolicyAccepts(sit, action); !ok {
			problem(w, 400, errors.New(why))
			return
		}
		if product != "" && !rights.onProduct(product) || product == "" && !rights.manage {
			problem(w, 403, errPolicyForbidden)
			return
		}
		p := core.DraftPolicy(sit, core.CoordAction{Action: action}, core.Demand{ProductID: product})
		if product == "" {
			p.Scope.ProductIDs = nil
		}
		f := s.form(r, p, "screen")
		f.Effect = "Vale a partir da próxima parada que casar, e só com o coordenador em “Age com autorização”."
		respond(w, 200, f)
		return
	}
	var c core.CoordinationDoc
	if s.Store.Get(core.CoordinationKind, q.Get("coordination"), &c) != nil || c.Answer == nil {
		problem(w, 404, errors.New("diagnóstico não encontrado"))
		return
	}
	var d core.Demand
	if s.Store.Get("demand", c.DemandID, &d) != nil {
		problem(w, 404, errNoDemand)
		return
	}
	if !rights.onProduct(d.ProductID) {
		problem(w, 403, errPolicyForbidden)
		return
	}
	if c.InvalidatedBy != "" {
		problem(w, 409, errors.New("diagnóstico obsoleto por um fato novo; aguarde a nova análise da parada"))
		return
	}
	if c.ActionClaim != "" {
		problem(w, 409, errors.New(actionClaimNote(c)))
		return
	}
	draft := core.DraftPolicy(c.Situation, c.Answer.Recommendation.Action, d)
	// After "Rejeitar e sugerir outra ação" (decision 52) the rule is about the action the person
	// named in place of the recommended one (action), and does not act by itself unless the person
	// says so (mode: ask or never).
	other := q.Get("action")
	if other != "" && other != draft.Action {
		if other == core.ActNone || !core.Contains(core.SituationActions(c.Situation), other) {
			problem(w, 400, engine.ErrNotSuggestible)
			return
		}
		draft = core.DraftPolicy(c.Situation, core.CoordAction{Action: other}, d)
	}
	if mode := q.Get("mode"); mode == core.PolicyAsk || mode == core.PolicyNever {
		draft.Mode = mode
	}
	f := s.form(r, draft, "coordination")
	if have, ok := s.Engine.CoveringPolicy(draft, d); ok {
		f.CoveredID = have.ID
		switch {
		case have.Acts():
			f.Covered = "Já existe uma autorização para o coordenador fazer isso sozinho neste produto, de " + have.AuthorizedBy + "."
		case have.Mode == core.PolicyNever:
			f.Covered = "Já existe uma autorização para o coordenador não recomendar isso neste produto, de " + have.AuthorizedBy + "."
		default:
			f.Covered = "Já existe uma autorização para o coordenador recomendar isso neste produto, de " + have.AuthorizedBy + "."
		}
	}
	if cur, ok := s.Engine.CurrentCoordination(d); ok && other == "" && cur.ID == c.ID && cur.Status == core.CoordDone && cur.Outcome == nil && core.RiskOf(c.Answer.Recommendation.Action.Action) == core.RiskSafe {
		if text := s.Engine.RecommendationOf(c, d); text != "" {
			f.ApplyNow, f.ApplyText = c.ID, text
		}
	}
	respond(w, 200, f)
}

// chatPolicyForm: GET /chat/{id}/policy/{msg}, the dialog prefilled from the suggestion of an answer
// of the chat (only the person of the conversation). The suggestion is read through the closed list
// of the code: a situation or an action out of it leaves the dialog refused.
func (s *Server) chatPolicyForm(w http.ResponseWriter, r *http.Request) {
	rights := s.rightsOf(r)
	if !rights.any() {
		problem(w, 403, errPolicyForbidden)
		return
	}
	p, err := s.Engine.ChatPolicySuggestion(r.PathValue("id"), r.PathValue("msg"), chatOwner(r))
	if err != nil {
		chatProblem(w, err)
		return
	}
	f := s.form(r, p, "chat")
	f.ChatID, f.MessageID = r.PathValue("id"), r.PathValue("msg")
	respond(w, 200, f)
}

// policyInput is what the dialog sends.
type policyInput struct {
	Policy       core.Policy `json:"policy"`
	Origin       string      `json:"origin"`
	Coordination string      `json:"coordination_id"`
	ApplyNow     bool        `json:"apply_now"`
	// NeverAction: besides the rule, the coordinator must not recommend this other action in the
	// same situation and scope (the one a person rejected when naming the action of the rule): a
	// second rule, of mode never.
	NeverAction string `json:"never_action"`
}

// savePolicy: POST /policies (new) and PUT /policies/{id} (edit). The rule comes from the dialog the
// person reviewed; the server checks who may save it and the closed list of conditions.
func (s *Server) savePolicy(w http.ResponseWriter, r *http.Request) {
	var in policyInput
	if !decode(w, r, &in) {
		return
	}
	rights := s.rightsOf(r)
	p := in.Policy
	p.ID = r.PathValue("id")
	// What the person does not set: authorship, revocation and use come from the server.
	p.AuthorizedBy, p.AuthorizedByID, p.AuthorizedAt, p.RevokedBy, p.RevokedAt, p.UsedAt, p.ChangedBy, p.ChangedAt, p.Enabled = "", "", "", "", "", "", "", "", true
	if p.ID != "" {
		var old core.Policy
		if s.Store.Get(core.PolicyKind, p.ID, &old) != nil {
			problem(w, 404, engine.ErrNoPolicy)
			return
		}
		if !rights.covers(old.Scope) {
			problem(w, 403, errPolicyForbidden)
			return
		}
	}
	if !rights.covers(p.Scope) {
		problem(w, 403, errPolicyForbidden)
		return
	}
	origin := strings.TrimSpace(in.Origin)
	if origin != "coordination" && origin != "chat" {
		origin = "screen"
	}
	saved, err := s.Engine.SavePolicy(p, who(r).Name, ownerOf(r), origin)
	if err != nil {
		switch {
		case errors.Is(err, engine.ErrNoPolicy):
			problem(w, 404, err)
		case errors.Is(err, engine.ErrPolicyRevoked), errors.Is(err, engine.ErrPolicyExists):
			problem(w, 409, err)
		default:
			problem(w, 400, err)
		}
		return
	}
	out := map[string]any{"policy": s.policyView(saved, s.productNames(), rights), "message": "Autorização salva. Vale a partir da próxima parada desta situação."}
	if never := strings.TrimSpace(in.NeverAction); never != "" && never != saved.Action && p.ID == "" {
		rule := core.Policy{Situation: saved.Situation, Action: never, Mode: core.PolicyNever, Scope: saved.Scope, Note: saved.Note}
		if _, err := s.Engine.SavePolicy(rule, who(r).Name, ownerOf(r), origin); errors.Is(err, engine.ErrPolicyExists) {
			out["message"] = "Autorização salva. A que deixa de recomendar " + core.PlainAction(never) + " nesta situação já existia."
		} else if err != nil {
			out["message"] = "Autorização salva, mas a que deixa de recomendar " + core.PlainAction(never) + " não foi: " + lowerFirst(err.Error())
		} else {
			out["message"] = "Duas autorizações salvas: a escolhida e a que deixa de recomendar " + core.PlainAction(never) + " nesta situação. Valem a partir da próxima parada."
		}
	}
	if in.ApplyNow && in.Coordination != "" {
		var c core.CoordinationDoc
		if s.Store.Get(core.CoordinationKind, in.Coordination, &c) == nil {
			d, err := s.Engine.ApplyRecommendation(context.WithoutCancel(r.Context()), c.DemandID, c.ID, actor(r))
			if err != nil {
				out["message"] = "Autorização salva, mas a recomendação desta parada não foi aplicada: " + lowerFirst(err.Error())
			} else {
				out["demand"], out["message"] = d, "Autorização salva e recomendação aplicada nesta parada."
			}
		}
	}
	respond(w, 200, out)
}

// revokePolicy: POST /policies/{id}/revoke ends a rule; it stays in the list, revoked.
func (s *Server) revokePolicy(w http.ResponseWriter, r *http.Request) {
	var p core.Policy
	if s.Store.Get(core.PolicyKind, r.PathValue("id"), &p) != nil {
		problem(w, 404, engine.ErrNoPolicy)
		return
	}
	rights := s.rightsOf(r)
	if !rights.covers(p.Scope) {
		problem(w, 403, errPolicyForbidden)
		return
	}
	saved, err := s.Engine.RevokePolicy(p.ID, who(r).Name)
	if err != nil {
		problem(w, 409, err)
		return
	}
	respond(w, 200, map[string]any{"policy": s.policyView(saved, s.productNames(), rights), "message": "Autorização revogada. O coordenador não age mais com ela."})
}

// provePreexisting: POST /demands/{id}/preexisting/prove ("Provar no destino") queues the proof of
// the pending problem n (1 based; 0: every pending one) at the target commit, with the permission to
// conduct the demand (Execute).
func (s *Server) provePreexisting(w http.ResponseWriter, r *http.Request) {
	var in struct {
		N int `json:"n"`
	}
	if !decode(w, r, &in) {
		return
	}
	d, err := s.Engine.Execute(context.WithoutCancel(r.Context()), engine.Action{Kind: core.ActProvePreexisting, Demand: r.PathValue("id"), N: in.N}, actor(r))
	switch {
	case errors.Is(err, engine.ErrForbidden):
		problem(w, 403, errors.New("sem permissão para provar: pede a permissão de conduzir demandas"))
	case err != nil:
		coordinationProblem(w, err)
	default:
		respond(w, 200, map[string]any{"demand": d, "message": "Prova pedida: a verificação roda duas vezes no commit de destino, sem a demanda."})
	}
}

// proofView is the proof of one preexisting problem as its block shows it.
type proofView struct {
	Status          string          `json:"status,omitempty"`
	Text            string          `json:"text,omitempty"`
	Runs            []string        `json:"runs,omitempty"`
	Results         []core.ProofRun `json:"results,omitempty"`
	NeedsValidation bool            `json:"needs_validation,omitempty"`
	// Provable: "Provar no destino" may be offered (the problem waits for a decision, cites a gate,
	// and has no proof waiting or running); Why says why not when it cannot be proven.
	Provable bool   `json:"provable"`
	Why      string `json:"why,omitempty"`
}

// proofsOf are the proofs of the problems of the demand, in their order; nil without a problem.
func proofsOf(d core.Demand) []proofView {
	if d.Preexisting == nil || len(d.Preexisting.Items) == 0 {
		return nil
	}
	out := make([]proofView, len(d.Preexisting.Items))
	for i, it := range d.Preexisting.Items {
		v := proofView{}
		if p := it.Proof; p != nil {
			v.Status, v.Text = p.Status, core.ProofDetail(p)
			v.Results = p.Runs
			if p.Status == core.ProofProven && !it.Proven() {
				v.NeedsValidation = true
				legacy := len(p.Runs) == 0
				for _, run := range p.Runs {
					legacy = legacy || run.CaseResults == nil || run.CaseResults.Version != core.CaseContract
				}
				if legacy {
					v.Text = "Prova legada; precisa de nova validação para decisão automática. Resultado histórico: " + v.Text
				} else {
					v.Text = "Precisa de validação de escopo e ambiente para decisão automática. Resultado registrado: " + v.Text
				}
			}
			for _, r := range p.Runs {
				v.Runs = append(v.Runs, fmt.Sprintf("Execução %d, %s: %s.", r.Attempt, r.Check, r.Detail))
			}
		}
		switch {
		case it.Decision != "" || it.ProofOpen() || !core.Stopped(d):
		case len(it.Checks) == 0:
			v.Why = "Não é possível provar: o problema não cita uma verificação obrigatória do produto."
		case d.Product.Windows():
			v.Why = "Não é possível provar este tipo de verificação: as verificações em VM Windows ainda não são repetidas no commit de destino."
		default:
			v.Provable = true
		}
		out[i] = v
	}
	return out
}

// policyUsesOfDemand are the actions the coordinator took by itself on the demand, by the event
// that records them, for the timeline: the rule in words, and its id for who may see it.
func (s *Server) policyUsesOfDemand(r *http.Request, d core.Demand) map[string]any {
	uses := s.Engine.PolicyUsesOf("", d.ID)
	if len(uses) == 0 {
		return nil
	}
	rights := s.rightsOf(r)
	names := s.productNames()
	out := map[string]any{}
	for _, u := range uses {
		var p core.Policy
		if s.Store.Get(core.PolicyKind, u.PolicyID, &p) != nil || u.EventID == 0 {
			continue
		}
		v := map[string]any{"text": "Autorização de " + p.AuthorizedBy + ", " + core.ShortMoment(stampTime(p.AuthorizedAt)), "summary": core.PolicySummary(p, names)}
		if rights.sees(p) {
			v["policy_id"] = p.ID
		}
		out[fmt.Sprint(u.EventID)] = v
	}
	return out
}

// chatPolicyCard is the card "Autorizar sempre" of an answer of the chat with a suggestion.
type chatPolicyCard struct {
	Text string `json:"text"`
}

// chatPolicyCardOf is the card of the suggestion of m, for who may save a rule; nil otherwise or
// when the suggestion is out of the closed list.
func (s *Server) chatPolicyCardOf(r *http.Request, m core.ChatMessage, mine bool) *chatPolicyCard {
	if !mine || m.Answer == nil || len(m.Answer.PolicySuggestion) == 0 || !s.rightsOf(r).any() {
		return nil
	}
	var sug struct {
		Situation core.Situation `json:"situation"`
		Action    string         `json:"action"`
	}
	if json.Unmarshal(m.Answer.PolicySuggestion, &sug) != nil {
		return nil
	}
	if ok, _ := core.PolicyAccepts(sug.Situation, sug.Action); !ok {
		return nil
	}
	p := core.Policy{Situation: sug.Situation, Action: sug.Action, Mode: core.PolicyAlways}
	return &chatPolicyCard{Text: core.RuleText(p)}
}
