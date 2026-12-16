package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// Coordinator (decision 41, phase 1; docs/COORDENADOR.md 7): the coordination of the stop of a
// demand as the panel shows it, the routes that apply or decline its recommendation, the dossier,
// and the screen "Coordenador" of the administration. Every phrase comes ready from here: the
// panel shows them and decides nothing (docs/COORDENADOR.md 4.1). With the mode off nothing of it
// reaches a screen.

// coordinationView is the coordination of the stop of a demand for the panel.
type coordinationView struct {
	ID string `json:"id"`
	// State: preparing (queued or running), ready, failed or superseded.
	State     string `json:"state"`
	CreatedAt string `json:"created_at"`
	// Risk is the class of the recommendation: safe (a button applies it), judgment (the person
	// marks the recommended option) or human (only a summary).
	Risk  string `json:"risk"`
	Title string `json:"title"`
	// Note is the text of a state without an answer (preparing, failed, superseded).
	Note        string             `json:"note,omitempty"`
	Cause       string             `json:"cause,omitempty"`
	Confidence  string             `json:"confidence,omitempty"`
	Level       int                `json:"level,omitempty"` // 1 to 3, the marks of the confidence
	Diagnosis   string             `json:"diagnosis,omitempty"`
	History     string             `json:"history,omitempty"`
	Evidence    []coordinationCite `json:"evidence,omitempty"`
	Points      []string           `json:"points,omitempty"` // human: the points of attention
	AskHuman    string             `json:"ask_human,omitempty"`
	Recommended string             `json:"recommendation,omitempty"`
	Why         string             `json:"why,omitempty"`
	Expected    string             `json:"expected,omitempty"`
	RiskText    string             `json:"risk_text,omitempty"`
	// Effect says, before applying a safe recommendation, what happens once applied.
	Effect string `json:"effect,omitempty"`
	// Permission is the one the recommended action asks of a person: without it the panel offers
	// neither "Aplicar recomendação" nor "Não aplicar".
	Permission string `json:"permission,omitempty"`
	// Mark tells the decision of the stop which option is the recommended one (judgment): act is
	// the decision of the panel (cycles, guide, decide_preexisting), with its parameters.
	Mark         *coordinationMark `json:"mark,omitempty"`
	Alternatives []coordinationAlt `json:"alternatives,omitempty"`
	Outcome      string            `json:"outcome,omitempty"`
	// ActionNote records that this recommendation has already started an action.
	// It exposes no claim identifier and never implies success without an outcome.
	ActionNote string `json:"action_note,omitempty"`
	// Phase 2 (policy.go). Authorizable: the recommendation may become an authorization ("Sempre
	// nesta situação", for who may save one: the page says it in authorize). Autonomy says what the
	// coordinator did, or will do, by itself, or why it did not.
	Authorizable bool   `json:"authorizable,omitempty"`
	Autonomy     string `json:"autonomy,omitempty"`
	AutonomyTone string `json:"autonomy_tone,omitempty"`
	// Repeat says which occurrence of its cause in the demand the stop is ("3ª parada pela mesma
	// causa nesta demanda"), from the second on (engine/attempts.go); Attempts, how many actions were
	// tried for it before.
	Repeat   string `json:"repeat,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	// Ladder is the ladder of the cause in words (core.LadderState): which stop by it of how many the
	// product allows, and what the next one leaves. Refused is why the ladder took the recommendation
	// out (engine/ladder.go). Strategy is the strategy of the recommended guidance, in words.
	Ladder   string `json:"ladder,omitempty"`
	Refused  string `json:"refused,omitempty"`
	Strategy string `json:"strategy,omitempty"`
	// Rule says the stop was answered by rule, without a model and without an account
	// ("Respondida por regra, sem modelo: prova confirmada"); empty when an agent answered.
	Rule string `json:"rule,omitempty"`
	// Reevaluated identifies the fact that opened this fresh analysis.
	Reevaluated string `json:"reevaluated,omitempty"`
	// Answered says the model analysed it, in one short clause ("Analisado pelo modelo z-ai/glm-5.3 em
	// 4 s"); empty when an agent or a rule answered.
	Answered string `json:"answered,omitempty"`
	// Code is the analysis of the code the model commissioned to an agent account for this answer
	// (engine/codeask.go): the question and the answer, to be read on the page of the demand.
	Code *codeView `json:"code,omitempty"`
	// The level of trust of the product of the demand (core/trust.go): TrustLevel its key, Trust its
	// name, TrustCeiling the ceiling of full trust near or reached, in words (empty in the other levels
	// and far from them), and WouldAct what full trust would have done with this answer where the
	// coordinator did not act ("agiria: retomar" / "não agiria: …").
	TrustLevel   string               `json:"trust_level,omitempty"`
	Trust        string               `json:"trust,omitempty"`
	TrustCeiling string               `json:"trust_ceiling,omitempty"`
	WouldAct     string               `json:"would_act,omitempty"`
	Doc          core.CoordinationDoc `json:"-"`
}

// codeView is an analysis of code as the page of the demand shows it.
type codeView struct {
	Question   string   `json:"question"`
	Account    string   `json:"account,omitempty"`
	Answer     string   `json:"answer,omitempty"`
	Evidence   []string `json:"evidence,omitempty"`
	Confidence string   `json:"confidence,omitempty"`
}

// codeOf is the analysis of code that served the answer of c, if any.
func codeOf(c core.CoordinationDoc) *codeView {
	a, ok := c.ServedCode()
	if !ok || a.Answer == nil {
		return nil
	}
	return &codeView{Question: a.Question, Account: a.Agent, Answer: a.Answer.Answer, Evidence: a.Answer.Evidence, Confidence: core.ConfidenceNames[a.Answer.Confidence]}
}

// answeredBy is the clause of an answer of the model, with the analysis of code it commissioned
// ("Analisado pelo modelo z-ai/glm-5.3 em 95 s, com análise de código por Conta C"); empty for any
// other.
func answeredBy(c core.CoordinationDoc) string {
	if c.Answerer != core.AnswererModel || c.Status != core.CoordDone {
		return ""
	}
	out := core.ModelRunText(c.ModelRun)
	if code := core.CodeAnalysisText(c); out != "" && code != "" {
		out += ", " + code
	}
	return out
}

type coordinationMark struct {
	Act      string   `json:"act"`
	N        int      `json:"n,omitempty"`
	Text     string   `json:"text,omitempty"`
	Choices  []string `json:"choices,omitempty"`
	Strategy string   `json:"strategy,omitempty"`
}
type coordinationAlt struct {
	Action string `json:"action"`
	WhyNot string `json:"why_not"`
}

// panelActs are the decisions of the panel that take a recommendation of the class judgment.
var panelActs = map[string]string{core.ActMoreCycles: "cycles", core.ActGuide: "guide", core.ActDecidePreexisting: "decide_preexisting", core.ActDecideUnverifiable: "decide_unverifiable"}

// actionNames name the actions an alternative may cite, for the person.
var actionNames = map[string]string{
	core.ActRecheckPrerequisites: "Conferir novamente os pré-requisitos",
	core.ActNone:                 "Não fazer nada agora", core.ActResume: "Retomar como está", core.ActPause: "Pausar", core.ActApplyLimits: "Aplicar os limites do cadastro",
	core.ActMoreCycles: "Permitir mais ciclos", core.ActGuide: "Orientar e retomar", core.ActDecidePreexisting: "Decidir os problemas preexistentes",
	core.ActProvePreexisting: "Provar que o problema já existia", core.ActRefreshSources: "Atualizar as fontes", core.ActIncludeSource: "Incluir uma fonte",
	core.ActCancel: "Cancelar a demanda", core.ActMove: "Mover o card", core.ActApproveProposal: "Aprovar a proposta",
	core.ActDecideUnverifiable: "Decidir os critérios não verificáveis", core.ActAskPerson: "Perguntar a uma pessoa", core.ActGiveUp: "Encerrar sem conclusão", core.ActReopen: "Reabrir com orientação",
	core.ActNextRoute: "Trocar a rota",
}

// decidedNames say what a person did, in the past.
var decidedNames = map[string]string{
	core.ActRecheckPrerequisites: "pediu nova conferência dos pré-requisitos",
	core.ActDismissPrerequisites: "dispensou itens dos pré-requisitos",
	core.ActResume:               "retomou", core.ActPause: "pausou", core.ActCancel: "cancelou a demanda", core.ActPrioritize: "priorizou", core.ActDeprioritize: "removeu a prioridade",
	core.ActApplyLimits: "aplicou os limites do cadastro", core.ActMoreCycles: "permitiu mais ciclos", core.ActGuide: "orientou e retomou",
	core.ActDecidePreexisting: "decidiu os problemas preexistentes", core.ActRefreshSources: "atualizou as fontes", core.ActIncludeSource: "incluiu uma fonte",
	core.ActMove: "moveu o card", core.ActApproveProposal: "aprovou a proposta", core.ActReturnProposal: "devolveu a proposta",
	core.ActAcceptRule: "aceitou a mudança de regra", core.ActConvertRule: "converteu em melhoria", core.ActCreateLink: "criou a demanda ligada", core.ActSkipLink: "seguiu sem a demanda ligada",
	core.ActDecideUnverifiable: "decidiu os critérios não verificáveis", core.ActAskPerson: "fez uma pergunta a uma pessoa", core.ActGiveUp: "encerrou a demanda sem conclusão", core.ActReopen: "reabriu com orientação",
	core.ActNextRoute: "trocou a rota",
}

var levels = map[string]int{"low": 1, "medium": 2, "high": 3}

// coordinatorOn reads the mode in force.
func (s *Server) coordinatorOn() bool {
	return engine.LoadSettings(s.Store, s.Defaults).Shadow()
}

// coordinationOf is the view of the coordination of the stop the demand is in, when the mode is
// on and there is one.
func (s *Server) coordinationOf(d core.Demand) *coordinationView {
	if s.Engine == nil || !s.coordinatorOn() {
		return nil
	}
	c, ok := s.Engine.CurrentCoordination(d)
	if !ok {
		return nil
	}
	v := s.coordinationView(c, d)
	return &v
}

func (s *Server) coordinationView(c core.CoordinationDoc, d core.Demand) coordinationView {
	v := coordinationView{ID: c.ID, CreatedAt: c.CreatedAt, Risk: core.RiskHuman, Doc: c, ActionNote: actionClaimNote(c)}
	if c.InvalidatedBy != "" {
		v.State, v.Title = "superseded", "Diagnóstico obsoleto"
		v.Note = "Um fato novo invalidou esta análise. Ela permanece no histórico e não pode ser aplicada."
		if fact := s.reevaluationText(c.InvalidatedBy); fact != "" {
			v.Note += " Fato novo: " + fact + "."
		}
		return v
	}
	if fact := s.reevaluationText(c.Reevaluation); fact != "" {
		v.Reevaluated = "Nova análise depois de: " + fact + "."
	}
	switch c.Status {
	case core.CoordQueued, core.CoordRunning:
		v.State, v.Title = "preparing", "Diagnóstico em preparo"
		v.Note = "O coordenador está lendo a demanda. O motivo da parada já está abaixo e as opções funcionam sem esperar por ele."
		if c.Reevaluation != "" {
			v.Title = "Nova análise da parada"
			v.Note = "Um fato novo iniciou outra análise dos dados atuais. Ela aguarda os limites e a capacidade do coordenador; as opções abaixo continuam disponíveis."
			if c.Status == core.CoordRunning {
				v.Note = "O coordenador está analisando novamente a parada com os fatos atuais. As opções abaixo continuam disponíveis."
			}
			if fact := s.reevaluationText(c.Reevaluation); fact != "" {
				v.Note += " Fato novo: " + fact + "."
			}
		}
		if n := len(c.Failures); n > 0 && c.Status == core.CoordQueued {
			// A run failed: the next one waits its turn (engine/coordinator.go).
			last := strings.TrimSuffix(c.Failures[n-1].Reason, ".")
			times := "uma vez"
			if n > 1 {
				times = fmt.Sprintf("%d vezes", n)
			}
			v.Note = fmt.Sprintf("A análise falhou %s (%s) e será tentada de novo", times, last)
			if t, err := time.Parse(time.RFC3339Nano, c.NotBefore); err == nil && t.After(time.Now()) {
				v.Note += " às " + core.ClockText(t, time.Now())
			}
			v.Note += ". As opções abaixo funcionam sem esperar por ela."
		}
		return v
	case core.CoordFailed:
		v.State, v.Title = "failed", "O coordenador não conseguiu analisar esta parada"
		v.Note = "A decisão segue com você, como antes: o motivo da parada e as opções estão abaixo."
		if c.Error != "" {
			v.Note = "Motivo: " + c.Error + ". " + v.Note
		}
		return v
	case core.CoordSuperseded:
		v.State, v.Title = "superseded", "Diagnóstico interrompido"
		v.Note = "A análise desta parada parou antes do fim (o coordenador foi desligado ou a parada mudou). A decisão segue com você, como antes."
		return v
	}
	a := c.Answer
	if a == nil {
		v.State, v.Title = "failed", "O coordenador não conseguiu analisar esta parada"
		return v
	}
	v.State, v.Diagnosis, v.History, v.AskHuman = "ready", a.Diagnosis, a.History, a.AskHuman
	s.trustOfView(&v, c, d)
	v.Confidence, v.Level = core.ConfidenceNames[a.Confidence], levels[a.Confidence]
	v.Rule, v.Answered = core.RuleNames[c.Rule], answeredBy(c)
	if v.Answered != "" {
		v.Code = codeOf(c)
	}
	if c.Situation.HumanOnly() {
		v.Title, v.Points = "Resumo do coordenador", c.Findings
		if len(v.Points) == 0 && a.Recommendation.Risk != "" {
			v.Points = []string{a.Recommendation.Risk}
		}
		v.Diagnosis, v.History, v.Confidence, v.Level = a.Diagnosis, "", "", 0
		v.Cause = "A decisão é sua"
		if c.Situation == core.SitAwaitingApproval {
			v.Cause = "A aprovação é sua"
		}
		return v
	}
	if name := core.CauseNames[a.RootCause.Kind]; name != "" {
		v.Cause = "Causa: " + name
	}
	if ls, attempts, ok := s.Engine.CauseOf(d.ID, c.StopEventID); ok {
		if ls.Occurrence > 1 {
			v.Repeat, v.Attempts = core.RepeatText(ls.Occurrence), len(attempts)
		}
		v.Ladder = core.LadderState(ls.Occurrence, s.Engine.AttemptsOf(d))
	}
	v.Evidence = s.citations(a.RootCause.Evidence, d.ID)
	for _, alt := range a.Alternatives {
		name := actionNames[alt.Action]
		if name == "" {
			name = alt.Action
		}
		v.Alternatives = append(v.Alternatives, coordinationAlt{Action: name, WhyNot: alt.WhyNot})
	}
	rec := a.Recommendation.Action
	v.Recommended = s.Engine.RecommendationOf(c, d)
	if v.Recommended == "" {
		v.Title = "Não encontrei a causa"
		if a.RootCause.Kind != "unknown" {
			v.Title = "Diagnóstico do coordenador"
		}
		var never core.Policy
		if c.Suppressed != "" && s.Store.Get(core.PolicyKind, c.Suppressed, &never) == nil {
			v.Title = "Diagnóstico do coordenador"
			v.Note = fmt.Sprintf("Sem recomendação: a autorização de %s diz para não recomendar %s nesta situação. A decisão é sua.", never.AuthorizedBy, core.PlainAction(never.Action))
		}
		if c.Refused != "" {
			// The ladder of the cause took it out (engine/ladder.go): the diagnosis stays.
			v.Title, v.Refused = "Diagnóstico do coordenador", c.Refused
			v.Note = core.RefusedText(c.Refused) + " O coordenador propôs " + core.PlainAction(c.RefusedAction) + ", e o controlador recusou: " + strings.TrimSuffix(c.Refused, ".") + "."
		}
		return v
	}
	v.Strategy = core.StrategyNames[rec.Strategy]
	v.Authorizable, _ = core.PolicyAccepts(c.Situation, rec.Action)
	if v.TrustLevel == core.TrustFull {
		// In full trust an authorization adds nothing: the ceilings of the product are the limit.
		v.Authorizable = false
	}
	if au := c.Autonomy; au != nil {
		var p core.Policy
		s.Store.Get(core.PolicyKind, au.PolicyID, &p)
		ground := "com autorização de " + p.AuthorizedBy
		if au.Trust == core.TrustFull && au.PolicyID == "" {
			ground = "em confiança plena do produto (ligada por " + au.TrustBy + ")"
		}
		switch au.Status {
		case core.AutonomyPending:
			v.Autonomy, v.AutonomyTone = "O coordenador vai aplicar sozinho, "+ground+".", "auto"
		case core.AutonomyActed:
			v.Autonomy, v.AutonomyTone = "O coordenador aplicou sozinho, "+ground+".", "auto"
			if au.Trust == core.TrustFull && au.Counters != nil {
				var prod core.Product
				if s.Store.Get("product", d.ProductID, &prod) == nil {
					v.Autonomy += " Tetos: " + core.CountersText(prod.Ceilings(), *au.Counters) + "."
				}
			}
		case core.AutonomySkipped:
			v.Autonomy, v.AutonomyTone = "O coordenador não aplicou sozinho: "+strings.TrimSuffix(au.Reason, ".")+". A recomendação espera você.", "human"
		}
	}
	v.Title = "Diagnóstico do coordenador"
	v.Risk, v.Why, v.Expected, v.RiskText = core.RiskOf(rec.Action), a.Recommendation.Why, a.Recommendation.Expected, a.Recommendation.Risk
	v.Permission = core.ActionPerm[rec.Action]
	if v.Risk == core.RiskSafe {
		v.Effect = "Ao aplicar, " + lowerFirst(core.RecommendationEffect(rec, d.Stage))
		if rec.Action == core.ActNextRoute {
			if o := s.Engine.NextRouteOf(d); o.To > 0 {
				v.Effect = fmt.Sprintf("Ao aplicar, a etapa de %s passa para o degrau %d da rota (%s) e a demanda volta para a fila.", strings.ToLower(core.StageNames[o.Stage]), o.To, core.RungText(o.Rung))
			}
		}
	}
	if act := panelActs[rec.Action]; act != "" {
		v.Mark = &coordinationMark{Act: act, N: rec.N, Text: rec.Text, Choices: rec.Choices, Strategy: rec.Strategy}
	}
	if o := c.Outcome; o != nil {
		switch {
		case o.Declined && o.Reason != "":
			v.Outcome = fmt.Sprintf("%s não aplicou: “%s”.", o.DecidedBy, o.Reason)
		case o.Declined:
			v.Outcome = o.DecidedBy + " não aplicou a recomendação."
		case c.ActionClaim != "":
			by := o.DecidedBy
			if o.ByCoordinator() {
				by = "O coordenador"
			}
			if what := decidedNames[o.Action.Action]; what != "" {
				v.Outcome = strings.TrimSpace(by+" "+what) + "."
			}
		}
		if o.Never != "" {
			v.Outcome += " E pediu para o coordenador nunca recomendar isto nesta situação."
		}
	}
	if c.ActionClaim != "" {
		v.Authorizable, v.Permission, v.Mark, v.Effect = false, "", nil, ""
		// A failed or interrupted autonomous attempt is not an invitation to apply
		// the same recommendation again from the screen.
		v.Autonomy, v.AutonomyTone = "", ""
	}
	return v
}

func actionClaimNote(c core.CoordinationDoc) string {
	if c.ActionClaim == "" {
		return ""
	}
	if c.Outcome != nil {
		return "A ação desta recomendação já foi iniciada. Confira o resultado registrado."
	}
	if c.ActionFinishedAt == "" {
		return "Ação iniciada. Aguarde o resultado; esta recomendação não pode ser aplicada de novo."
	}
	return "A ação desta recomendação já foi iniciada, sem resultado de decisão registrado. Confira o resultado ou solicite uma nova análise."
}

// authorizedBy is who saved the authorization id ("" when it is gone).
func (s *Server) authorizedBy(id string) string {
	var p core.Policy
	if id == "" || s.Store.Get(core.PolicyKind, id, &p) != nil {
		return ""
	}
	return p.AuthorizedBy
}

// demandCoordination: GET /demands/{id}/coordination, the coordination of the stop of now (null
// without one, and always with the mode off).
func (s *Server) demandCoordination(w http.ResponseWriter, r *http.Request) {
	var d core.Demand
	if err := s.Store.Get("demand", r.PathValue("id"), &d); err != nil {
		problem(w, 404, errors.New("demanda não encontrada"))
		return
	}
	respond(w, 200, map[string]any{"coordination": s.coordinationOf(d)})
}

// actor is the person of the request as the engine records who acted: from the screen.
func actor(r *http.Request) engine.Actor {
	a := who(r)
	return engine.Actor{Kind: engine.ActorHuman, Name: a.Name, Via: core.ViaScreen, Permissions: a.Permissions, UserID: ownerOf(r)}
}

// applyRecommendation: POST /demands/{id}/coordination/apply applies the recommendation of the
// class safe of the coordination named, with the permission the action asks of the person.
func (s *Server) applyRecommendation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Coordination string `json:"coordination_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	before, _ := s.currentRecommendation(id)
	d, err := s.Engine.ApplyRecommendation(context.WithoutCancel(r.Context()), id, in.Coordination, actor(r))
	if err != nil {
		coordinationProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"demand": d, "message": "Recomendação aplicada: " + lowerFirst(before) + "."})
}

// acceptRecommendation: POST /demands/{id}/coordination/accept applies the recommendation of the
// coordination named as it was written, also one of the class judgment (the orientation, the cycles
// or the choices of the coordinator): the menu of the tab Recomendações shows each one before the
// person confirms. It asks the permission of the recommended action.
func (s *Server) acceptRecommendation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Coordination string `json:"coordination_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	before, _ := s.currentRecommendation(id)
	d, err := s.Engine.AcceptRecommendation(context.WithoutCancel(r.Context()), id, in.Coordination, actor(r))
	if err != nil {
		coordinationProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"demand": d, "message": "Recomendação aceita: " + lowerFirst(before) + "."})
}

// currentRecommendation is the sentence of the recommendation of the stop of now.
func (s *Server) currentRecommendation(id string) (string, bool) {
	var d core.Demand
	if s.Store.Get("demand", id, &d) != nil {
		return "a recomendação", false
	}
	v := s.coordinationOf(d)
	if v == nil || v.Recommended == "" {
		return "a recomendação", false
	}
	return v.Recommended, true
}

// declineRecommendation: POST /demands/{id}/coordination/decline records "Não aplicar", with an
// optional reason; the decision of the stop stays open.
func (s *Server) declineRecommendation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Coordination string `json:"coordination_id"`
		Reason       string `json:"reason"`
		// Never: "Nunca recomendar isto nesta situação", an authorization of mode never in the
		// product of the demand, for who may save one (policy.go).
		Never bool `json:"never"`
		// Suggest: the action the coordinator should have recommended, another one of the situation
		// ("Rejeitar e sugerir outra ação"); empty when the person names none.
		Suggest string `json:"suggest"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	if in.Never {
		var d core.Demand
		if s.Store.Get("demand", id, &d) != nil {
			problem(w, 404, errNoDemand)
			return
		}
		if !s.rightsOf(r).onProduct(d.ProductID) {
			problem(w, 403, errPolicyForbidden)
			return
		}
	}
	if err := s.Engine.DeclineSuggesting(id, in.Coordination, in.Reason, strings.TrimSpace(in.Suggest), actor(r)); err != nil {
		if errors.Is(err, engine.ErrNotSuggestible) {
			problem(w, 400, err)
			return
		}
		coordinationProblem(w, err)
		return
	}
	out := map[string]any{"ok": true}
	if in.Never {
		if _, err := s.Engine.NeverRecommend(id, in.Coordination, who(r).Name, ownerOf(r)); err != nil {
			out["message"] = "Recusa registrada, mas a autorização para não recomendar não foi salva: " + lowerFirst(err.Error())
		} else {
			out["message"] = "Recusa registrada. O coordenador não recomenda mais isto nesta situação, neste produto; a autorização está em Coordenador, Autorizações."
		}
	}
	respond(w, 200, out)
}

func coordinationProblem(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("demanda não encontrada"))
	case errors.Is(err, engine.ErrForbidden):
		problem(w, 403, errors.New("sem permissão para aplicar esta recomendação: ela pede a permissão da própria ação"))
	case errors.Is(err, engine.ErrNotSafe):
		problem(w, 400, err)
	default:
		problem(w, 409, err)
	}
}

// dossier: GET /demands/{id}/dossier, the dossier the coordinator reads (engine.Dossier), with the
// same rule of reading as the demand. Already masked.
func (s *Server) dossier(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	d, err := s.Engine.Dossier(ctx, r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, errors.New("demanda não encontrada"))
		return
	}
	if err != nil {
		problem(w, 500, err)
		return
	}
	files := map[string]string{}
	for name, b := range d.Files {
		files[name] = string(b)
	}
	respond(w, 200, map[string]any{"files": files, "change_patch": string(d.Patch), "change_patch_cut": d.PatchCut})
}

// The screen "Coordenador" (coordinator.manage).

type coordinatorRecent struct {
	ID             string `json:"id"`
	DemandID       string `json:"demand_id"`
	Title          string `json:"title"`
	Ref            string `json:"ref,omitempty"`
	Product        string `json:"product"`
	Situation      string `json:"situation"`
	Recommendation string `json:"recommendation"`
	Risk           string `json:"risk"`
	Decided        string `json:"decided"`
	Agreed         *bool  `json:"agreed,omitempty"`
	Auto           bool   `json:"auto,omitempty"` // the coordinator applied it by itself
	CreatedAt      string `json:"created_at"`
	ProductID      string `json:"product_id,omitempty"`
	// Rule: answered by rule, without a model ("Respondida por regra, sem modelo: prova confirmada").
	Rule string `json:"rule,omitempty"`
	// Answered: who analysed it, when it was the model ("Analisado pelo modelo z-ai/glm-5.3 em 4 s").
	Answered string `json:"answered,omitempty"`
	// Menu is what a person may do with the recommendation from the row; nil when its stop does not
	// wait for a decision with a recommendation any more.
	Menu *recentMenu `json:"menu,omitempty"`
	// State says where the recommendation of the row is: waiting (a person still decides the stop),
	// progress (an analysis, a proof or the coordinator is on it) or handled (nothing more to do
	// with it: decided, declined, replaced or over). StateLabel is it in words.
	State      string `json:"state"`
	StateLabel string `json:"state_label"`
	// Reevaluated identifies the new fact that opened this analysis or invalidated it.
	Reevaluated string `json:"reevaluated,omitempty"`
}

// recentMenu is the menu of a row of the tab Recomendações (decision 52): the recommendation of a
// stop that still waits for a person, with what the confirmation shows before it is accepted.
type recentMenu struct {
	// Group joins the rows of the same recommendation: the situation and the action.
	Group string `json:"group"`
	// Permission is the one the recommended action asks of a person, to accept or to reject it.
	Permission string `json:"permission"`
	// Accept: the recommendation can still be applied (a proof asked for is not asked again).
	Accept bool `json:"accept"`
	// Authorize: the recommendation may become an authorization, and this person may save one in the
	// product of the demand.
	Authorize  bool   `json:"authorize"`
	Diagnosis  string `json:"diagnosis"`
	Confidence string `json:"confidence"`
	Why        string `json:"why,omitempty"`
	// Detail is what goes to the demand with the action, written by the coordinator: the
	// orientation (guide, more cycles, the decision of the problems).
	Detail string `json:"detail,omitempty"`
	Effect string `json:"effect,omitempty"`
	// Action names the recommended action in a sentence that goes on ("orientar e retomar").
	Action string `json:"action"`
	// Others are the other actions the coordinator may recommend in the situation.
	Others []recentOption `json:"others"`
}
type recentOption struct {
	Action string `json:"action"`
	Label  string `json:"label"`
}
type coordinatorAgreement struct {
	Situation string `json:"situation"`
	Cases     int    `json:"cases"`
	Agreed    int    `json:"agreed"`
	Percent   int    `json:"percent"`
	// Enough: 20 cases or more with 90% or more (the criterion of the plan to authorize the
	// coordinator to act by itself); only information here.
	Enough bool `json:"enough"`
	// Auto: the stops the coordinator resolved by itself under an authorization, out of Cases.
	Auto int `json:"auto"`
	// Rule: the stops answered by rule, without a model (a proof confirmed), whoever decided them; out
	// of Cases and of Auto.
	Rule int `json:"rule"`
	// Cases and Agreed split by who answered: an agent account (and the answers before the model
	// existed) or the model in the controller.
	AgentCases   int `json:"agent_cases"`
	AgentAgreed  int `json:"agent_agreed"`
	AgentPercent int `json:"agent_percent"`
	ModelCases   int `json:"model_cases"`
	ModelAgreed  int `json:"model_agreed"`
	ModelPercent int `json:"model_percent"`
}
type coordinatorIssue struct {
	Issue   string              `json:"issue"`
	Count   int                 `json:"count"`
	Demands []coordinatorDemand `json:"demands"`
	Last    string              `json:"last"`
}
type coordinatorDemand struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Ref   string `json:"ref,omitempty"`
}

const (
	coordinatorRecentMax = 50
	issueDays            = 30
)

var spaces = regexp.MustCompile(`\s+`)

// analyzeWaiting: POST /coordinator/waiting sends to the coordinator the stops that wait without an
// analysis (engine/waiting.go), in the name of who asked. Each one is a run of an agent, under the
// ceilings; 409 when none went to the queue and something stayed out.
func (s *Server) analyzeWaiting(w http.ResponseWriter, r *http.Request) {
	out, err := s.Engine.AnalyzeWaiting(who(r).Name)
	if err != nil {
		problem(w, 500, err)
		return
	}
	if out.Queued == 0 && out.Left > 0 {
		problem(w, 409, errors.New("nenhuma parada foi para análise: "+out.Reason))
		return
	}
	respond(w, 200, out)
}

// coordinator: GET /coordinator, the mode, the ceilings, whether an account can coordinate, and
// the three tabs of the screen.
func (s *Server) coordinator(w http.ResponseWriter, r *http.Request) {
	set := engine.LoadSettings(s.Store, s.Defaults)
	perDemand, perHour, minutes := set.CoordinatorCeilings()
	out := map[string]any{"mode": set.Mode(), "per_demand": perDemand, "per_hour": perHour, "minutes": minutes, "ready": s.Engine.CoordinatorReady()}
	// Phase 2: the ceilings of the actions by itself, the modes in words and how many authorizations
	// act by itself now (the confirmation of "Age com autorização" says it).
	out["actions_per_demand"], out["actions_per_day"] = set.CoordinatorActionCeilings()
	out["modes"] = modeWords()
	// The model of the coordinator (engine/coordmodel.go): its settings, and whether one is configured
	// in the environment (without one the page shows them disabled, with the reason).
	for k, v := range modelSettings(set) {
		out[k] = v
	}
	out["model_configured"] = s.Engine.LLM != nil
	acting := 0
	if list, err := s.Engine.Policies(); err == nil {
		for _, p := range list {
			if p.Acts() && p.Active() {
				acting++
			}
		}
	}
	out["policies_acting"] = acting
	// The ladder of the installation (the products that set none) and the notifications on the
	// devices: what is saved, and the defaults of the plan that an empty field keeps.
	out["ladder"], out["ladder_default"] = set.Ladder, core.DefaultLadder
	out["push_every"], out["push_morning"] = int(set.PushInterval()/time.Minute), set.Morning()
	// The chat (chat.go): its limits, and what is missing for it to exist.
	// chat_by_model: the model answers the conversation now (engine/chatmodel.go).
	out["chat"], out["chat_ready"], out["chat_by_model"], out["chat_answerer"] = chatSettingsOf(set), s.Engine.ChatReady(), s.Engine.ChatModelAnswers(), set.ChatBy()
	if !s.Engine.ChatReady() {
		missing := "Nenhuma conta ativa tem o papel Conversa. Sem ela, o Praxis não responde perguntas e nada da conversa aparece no painel: marque o papel no cadastro de uma conta, em Agentes."
		if s.Engine.LLM != nil {
			missing = "Nenhuma conta ativa tem o papel Conversa, e o modelo não responde a conversa (quem responde está em contas de agente, ou o teto de gasto do modelo por dia é zero). Sem um dos dois, o Praxis não responde perguntas e nada da conversa aparece no painel."
		}
		out["chat_missing"] = missing
	}
	if !s.Engine.CoordinatorReady() {
		out["missing"] = "Nenhuma conta ativa tem o papel Coordenação. Sem ela, o coordenador não analisa nenhuma parada, nem para só recomendar: marque o papel no cadastro de uma conta, em Agentes."
	}
	// The stops that wait for a person without an analysis (they stopped before the coordinator was
	// on, or their analysis failed): the screen offers to ask for them.
	if waiting, err := s.Engine.WaitingStops(); err == nil {
		out["waiting"] = len(waiting)
	}
	list, err := s.Store.Coordinations("")
	if err != nil {
		problem(w, 500, err)
		return
	}
	demands := map[string]core.Demand{}
	demand := func(id string) core.Demand {
		d, ok := demands[id]
		if !ok {
			s.Store.Get("demand", id, &d)
			demands[id] = d
		}
		return d
	}
	// The coordination of the stop each demand is in now: only it takes a decision from the row.
	currents := map[string]core.CoordinationDoc{}
	currentDoc := func(d core.Demand) core.CoordinationDoc {
		c, ok := currents[d.ID]
		if !ok {
			c, _ = s.Engine.CurrentCoordination(d)
			currents[d.ID] = c
		}
		return c
	}
	current := func(d core.Demand) string { return currentDoc(d).ID }
	rights := s.rightsOf(r)
	recent := []coordinatorRecent{}
	bySit := map[core.Situation]*coordinatorAgreement{}
	issues := map[string]*coordinatorIssue{}
	since := time.Now().AddDate(0, 0, -issueDays).UTC().Format(time.RFC3339Nano)
	for _, c := range list {
		if c.Status == core.CoordSuperseded && c.RunID == "" && c.InvalidatedBy == "" {
			continue
		}
		d := demand(c.DemandID)
		if len(recent) < coordinatorRecentMax {
			row := s.recentRow(c, d)
			row.Menu = s.recentMenuOf(c, d, current, rights)
			if c.Outcome == nil && c.ActionClaim == "" && c.Status == core.CoordDone && current(d) == c.ID {
				// A proof asked for does not decide the stop, but the row says it is on its way.
				if asked := proofAsked(d); asked != "" {
					row.Decided = asked
				}
			}
			rowState(&row, c, d, currentDoc(d))
			recent = append(recent, row)
		}
		if c.Status != core.CoordDone || c.Answer == nil {
			continue
		}
		if o := c.Outcome; o != nil && o.Agreed != nil {
			a := bySit[c.Situation]
			if a == nil {
				a = &coordinatorAgreement{Situation: core.SituationNames[c.Situation]}
				bySit[c.Situation] = a
			}
			// What the coordinator did by itself is apart: the agreement measures the people. So is a
			// stop answered by rule, without a model: it says nothing of the model.
			switch {
			case c.Rule != "":
				a.Rule++
			case o.ByCoordinator():
				a.Auto++
			default:
				a.Cases++
				if *o.Agreed {
					a.Agreed++
				}
				// Split by who answered: the switch of the model is turned on looking at its own.
				if c.Answerer == core.AnswererModel {
					a.ModelCases++
					if *o.Agreed {
						a.ModelAgreed++
					}
				} else {
					a.AgentCases++
					if *o.Agreed {
						a.AgentAgreed++
					}
				}
			}
		}
		if c.Loop && c.CreatedAt >= since {
			issue := "A mesma situação (" + strings.ToLower(core.SituationNames[c.Situation]) + ") se repetiu 3 vezes no mesmo commit da demanda; o coordenador parou de agir sozinho nela."
			key := strings.ToLower(issue)
			g := issues[key]
			if g == nil {
				g = &coordinatorIssue{Issue: issue, Demands: []coordinatorDemand{}, Last: c.CreatedAt}
				issues[key] = g
			}
			g.Count++
			seen := false
			for _, x := range g.Demands {
				seen = seen || x.ID == d.ID
			}
			if !seen && d.ID != "" {
				g.Demands = append(g.Demands, coordinatorDemand{ID: d.ID, Title: d.Title, Ref: d.Ref})
			}
		}
		if issue := strings.TrimSpace(c.Answer.PlatformIssue); issue != "" && c.CreatedAt >= since {
			key := strings.ToLower(spaces.ReplaceAllString(issue, " "))
			g := issues[key]
			if g == nil {
				g = &coordinatorIssue{Issue: issue, Demands: []coordinatorDemand{}, Last: c.CreatedAt}
				issues[key] = g
			}
			g.Count++
			seen := false
			for _, x := range g.Demands {
				seen = seen || x.ID == d.ID
			}
			if !seen && d.ID != "" {
				g.Demands = append(g.Demands, coordinatorDemand{ID: d.ID, Title: d.Title, Ref: d.Ref})
			}
		}
	}
	agreement := []coordinatorAgreement{}
	for _, a := range bySit {
		if a.Cases > 0 {
			a.Percent = a.Agreed * 100 / a.Cases
		}
		if a.AgentCases > 0 {
			a.AgentPercent = a.AgentAgreed * 100 / a.AgentCases
		}
		if a.ModelCases > 0 {
			a.ModelPercent = a.ModelAgreed * 100 / a.ModelCases
		}
		a.Enough = a.Cases >= 20 && a.Agreed*100 >= 90*a.Cases
		agreement = append(agreement, *a)
	}
	sort.Slice(agreement, func(i, j int) bool {
		if agreement[i].Cases != agreement[j].Cases {
			return agreement[i].Cases > agreement[j].Cases
		}
		return agreement[i].Situation < agreement[j].Situation
	})
	platform := []coordinatorIssue{}
	for _, g := range issues {
		platform = append(platform, *g)
	}
	sort.Slice(platform, func(i, j int) bool {
		if platform[i].Count != platform[j].Count {
			return platform[i].Count > platform[j].Count
		}
		return platform[i].Last > platform[j].Last
	})
	out["recent"], out["agreement"], out["platform"] = recent, agreement, platform
	// The recurring causes counted by the controller, the proposals of a change of the registration and
	// the derived events (registry.go): they take the place of the causes grouped by the text.
	reevaluations, reevaluationsTotal, err := s.reevaluationViews()
	if err != nil {
		problem(w, 500, err)
		return
	}
	out["recurring"], out["proposals"], out["reevaluations"] = s.recurringViews(r, ""), s.proposalViews(r, ""), reevaluations
	out["reevaluations_total"], out["reevaluations_truncated"] = reevaluationsTotal, reevaluationsTotal > len(reevaluations)
	out["response"] = s.responseTimes()
	// How the coordinator is doing now: who answers, the stops that wait and why, the accounts with the
	// role and the alert (engine/health.go).
	out["health"] = s.Engine.CoordinatorHealth()
	respond(w, 200, out)
}

// recentRow is one coordination in the tab Recomendações.
func (s *Server) recentRow(c core.CoordinationDoc, d core.Demand) coordinatorRecent {
	row := coordinatorRecent{ID: c.ID, DemandID: c.DemandID, Title: d.Title, Ref: d.Ref, Product: d.Product.Name, ProductID: d.ProductID, Situation: core.SituationNames[c.Situation], Risk: core.RiskHuman, CreatedAt: c.CreatedAt,
		Rule: core.RuleNames[c.Rule], Answered: answeredBy(c)}
	if row.Title == "" {
		row.Title = "Demanda removida"
	}
	if fact := s.reevaluationText(c.Reevaluation); fact != "" {
		row.Reevaluated = "Nova análise depois de: " + fact
	} else if c.Autonomy != nil && c.Autonomy.Reevaluation != "" {
		if fact := s.reevaluationText(c.Autonomy.Reevaluation); fact != "" {
			row.Reevaluated = "Reavaliação registrada no histórico: " + fact
		}
	}
	if c.InvalidatedBy != "" {
		row.Recommendation = "Diagnóstico obsoleto"
		row.Decided = "Invalidado por um fato novo; a resposta anterior não pode ser aplicada"
		if fact := s.reevaluationText(c.InvalidatedBy); fact != "" {
			row.Reevaluated = "Invalidada depois de: " + fact
		}
		return row
	}
	switch c.Status {
	case core.CoordQueued, core.CoordRunning:
		row.Recommendation = "Diagnóstico em preparo"
	case core.CoordFailed:
		row.Recommendation = "Não analisou a parada"
		if c.Error != "" {
			row.Recommendation += ": " + c.Error
		}
	case core.CoordSuperseded:
		row.Recommendation = "Interrompido antes do fim"
	default:
		switch rec := s.Engine.RecommendationOf(c, d); {
		case c.Situation.HumanOnly():
			row.Recommendation = "Só resumo: a decisão é de uma pessoa"
		case rec == "":
			row.Recommendation = "Sem recomendação"
		default:
			row.Recommendation, row.Risk = rec, core.RiskOf(c.Answer.Recommendation.Action.Action)
		}
	}
	row.Decided = "Sem decisão ainda"
	if o := c.Outcome; o != nil {
		row.Agreed = o.Agreed
		what := decidedNames[o.Action.Action]
		switch {
		case o.AppliedByPolicy != "":
			row.Decided = "Coordenador, com autorização de " + s.authorizedBy(o.AppliedByPolicy) + ", aplicou sozinho: " + what
			row.Auto = true
		case o.AppliedByTrust != "":
			row.Decided = "Coordenador, em confiança plena do produto (ligada por " + o.AppliedByTrust + "), aplicou sozinho: " + what
			row.Auto = true
		case o.Declined && o.Action.Action == "":
			row.Decided = o.DecidedBy + " não aplicou"
			if o.Reason != "" {
				row.Decided += ": “" + o.Reason + "”"
			}
			if o.Suggested != "" {
				row.Decided += ". Sugeriu " + core.PlainAction(o.Suggested)
			}
		case o.Agreed != nil && *o.Agreed:
			row.Decided = o.DecidedBy + " seguiu: " + what
		case o.Agreed != nil:
			row.Decided = o.DecidedBy + " decidiu diferente: " + what
		default:
			row.Decided = o.DecidedBy + " " + what
		}
	} else if c.ActionClaim != "" {
		row.Decided = actionClaimNote(c)
	} else if c.Status == core.CoordDone && !core.Stopped(d) {
		row.Decided = "A parada terminou sem passar pela decisão"
	}
	return row
}

func (s *Server) reevaluationText(id string) string {
	if id == "" {
		return ""
	}
	var re core.Reevaluation
	if s.Store.Get(core.ReevaluationKind, id, &re) != nil {
		return ""
	}
	return strings.TrimSuffix(re.Text, ".")
}

// proofAsked says, for a demand at the stop of a preexisting problem, the proof in the target commit
// of the first problem still undecided that has one: who asked for it and where it is.
func proofAsked(d core.Demand) string {
	if d.Preexisting == nil || !core.Stopped(d) {
		return ""
	}
	for _, it := range d.Preexisting.Items {
		if it.Decision == "" && it.Proof != nil {
			return it.Proof.By + " pediu a prova. " + core.ProofText(it.Proof) + " A decisão continua com uma pessoa."
		}
	}
	return ""
}

// proofOpen reports a proof of the demand that waits or runs.
func proofOpen(d core.Demand) bool {
	if d.Preexisting == nil {
		return false
	}
	for _, it := range d.Preexisting.Items {
		if it.ProofOpen() {
			return true
		}
	}
	return false
}

// rowState says where the recommendation of the row of c is, for the label of the row and for the
// tab to keep apart what still waits for a person. cur is the coordination of the stop the demand is
// in now. A row whose stop was analysed again, or that the demand left, says so.
func rowState(row *coordinatorRecent, c core.CoordinationDoc, d core.Demand, cur core.CoordinationDoc) {
	set := func(state, label string) { row.State, row.StateLabel = state, label }
	switch {
	case c.InvalidatedBy != "":
		set("handled", "Obsoleta")
	case c.Status == core.CoordQueued || c.Status == core.CoordRunning:
		set("progress", "Em análise")
	case c.Status != core.CoordDone:
		set("handled", "Sem análise")
	case c.Outcome != nil && c.Outcome.ByCoordinator():
		set("handled", "Feita pelo coordenador")
	case c.Outcome != nil && c.Outcome.Declined && c.Outcome.Action.Action == "":
		set("handled", "Recusada")
	case c.Outcome != nil:
		set("handled", "Decidida")
	case c.ActionClaim != "" && c.ActionFinishedAt == "":
		set("progress", "Ação iniciada")
	case c.ActionClaim != "":
		set("handled", "Ação já iniciada")
	case !core.Stopped(d):
		set("handled", "Encerrada")
	case cur.ID != c.ID:
		set("handled", "Substituída")
		row.Decided = "A parada terminou sem passar pela decisão"
		if cur.ID != "" && cur.StopEventID == c.StopEventID {
			row.Decided = "Substituída por uma análise mais nova desta parada"
		}
	case c.Autonomy != nil && c.Autonomy.Status == core.AutonomyPending:
		set("progress", "Coordenador aplicando")
	case proofOpen(d):
		set("progress", "Prova em andamento")
	default:
		set("waiting", "Aguarda decisão")
	}
}

// recentMenuOf is the menu of the row of coordination c of d: only for the coordination of the stop
// the demand is in now (current), answered with a recommendation, that nobody decided or declined
// and that the coordinator is not taking by itself. With the coordinator off there is none.
func (s *Server) recentMenuOf(c core.CoordinationDoc, d core.Demand, current func(core.Demand) string, rights policyRights) *recentMenu {
	a := c.Answer
	if c.InvalidatedBy != "" || c.ActionClaim != "" || c.Status != core.CoordDone || a == nil || c.Outcome != nil || c.Suppressed != "" || c.Situation.HumanOnly() || !s.coordinatorOn() {
		return nil
	}
	rec := a.Recommendation.Action
	// While a proof runs there is nothing to decide about the recommendation: the coordinator reads
	// the proof and analyses the stop again.
	if rec.Action == core.ActNone || core.RiskOf(rec.Action) == core.RiskHuman || current(d) != c.ID || proofOpen(d) {
		return nil
	}
	if au := c.Autonomy; au != nil && au.Status != core.AutonomySkipped {
		return nil
	}
	m := &recentMenu{Group: string(c.Situation) + "/" + rec.Action, Permission: core.ActionPerm[rec.Action], Accept: true,
		Diagnosis: a.Diagnosis, Confidence: core.ConfidenceNames[a.Confidence], Why: a.Recommendation.Why, Detail: rec.Text,
		Effect: core.RecommendationEffect(rec, d.Stage), Action: core.PlainAction(rec.Action), Others: []recentOption{}}
	if ok, _ := core.PolicyAccepts(c.Situation, rec.Action); ok {
		// In full trust an authorization adds nothing (core/trust.go): none is offered.
		m.Authorize = rights.onProduct(d.ProductID) && s.productLevel(d.ProductID) != core.TrustFull
	}
	if rec.Action == core.ActProvePreexisting {
		// A proof that gave its answer is not asked again from here; one that ended inconclusive
		// (time, infrastructure) may be.
		m.Accept = false
		if d.Preexisting != nil {
			for _, it := range d.Preexisting.Items {
				m.Accept = m.Accept || (it.Decision == "" && (it.Proof == nil || it.Proof.Status == core.ProofInconclusive))
			}
		}
	}
	// The actions of the situation itself; the two exits of every stop (asking a person, giving up) are
	// decided on the page of the demand, not suggested from the row.
	for _, other := range core.SituationActions(c.Situation) {
		if other == core.ActNextRoute && s.Engine.NextRouteOf(d).To == 0 {
			// No next rung on the route of the stage: nothing to change to.
			continue
		}
		if other != rec.Action && other != core.ActNone && other != core.ActAskPerson && other != core.ActGiveUp {
			m.Others = append(m.Others, recentOption{Action: other, Label: actionNames[other]})
		}
	}
	return m
}

// saveCoordinator: PUT /coordinator changes the mode (off, shadow or auto: auto acts only under an
// authorization, engine/policy.go) and the ceilings. The other limits are kept as they are.
func (s *Server) saveCoordinator(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Mode      string `json:"mode"`
		PerDemand int    `json:"per_demand"`
		PerHour   int    `json:"per_hour"`
		Minutes   int    `json:"minutes"`
		// The ceilings of the actions by itself (phase 2); zero keeps the saved ones.
		ActionsPerDemand int `json:"actions_per_demand"`
		ActionsPerDay    int `json:"actions_per_day"`
		// The ladder of the installation: sent, it replaces the saved one; ladder_default goes back to
		// the times of the plan. Neither: the saved one stays.
		Ladder        *core.Ladder `json:"ladder"`
		LadderDefault bool         `json:"ladder_default"`
		// The ceiling of notifications per person (minutes) and the hour of the summary of the
		// morning; zero or empty keeps the saved ones.
		PushEvery   int    `json:"push_every"`
		PushMorning string `json:"push_morning"`
		// The limits of the chat; a zero keeps the saved one.
		Chat *chatSettings `json:"chat"`
		// The model of the coordinator (engine/coordmodel.go): who answers the stops (model or
		// agents), whether an answer of the model may act under an authorization, and the ceiling of
		// its spend per day in dollars (0: no use). Empty or absent keeps the saved one.
		Answerer       string   `json:"answerer"`
		ModelActs      *bool    `json:"model_acts"`
		ModelDailyCost *float64 `json:"model_daily_cost"`
		// The ceiling of the analyses of code the model commissions per hour (engine/codeask.go; 0
		// turns them off). Absent keeps the saved one.
		CodePerHour *int `json:"code_per_hour"`
	}
	if !decode(w, r, &in) {
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	set := engine.LoadSettings(s.Store, s.Defaults)
	ladderBefore := core.JSON(set.Ladder)
	chatBefore := set.ChatBy()
	if c := in.Chat; c != nil {
		saved := set
		set.ChatPerUser, set.ChatPerHour, set.ChatMinutes, set.ChatHistoryKiB, set.ChatRetentionDays = c.PerUser, c.PerHour, c.Minutes, c.HistoryKiB, c.RetentionDays
		set.ChatAnswerer = c.Answerer
		keepChat(&set, saved)
	}
	switch {
	case in.LadderDefault:
		set.Ladder = nil
	case in.Ladder != nil:
		set.Ladder = in.Ladder
	}
	if in.PushEvery != 0 {
		set.PushEvery = in.PushEvery
	}
	if in.PushMorning = strings.TrimSpace(in.PushMorning); in.PushMorning != "" {
		set.PushMorning = in.PushMorning
	}
	set.CoordinatorMode = strings.TrimSpace(in.Mode)
	if in.PerDemand != 0 {
		set.CoordinatorPerDemand = in.PerDemand
	}
	if in.PerHour != 0 {
		set.CoordinatorPerHour = in.PerHour
	}
	if in.Minutes != 0 {
		set.CoordinatorMinutes = in.Minutes
	}
	if in.ActionsPerDemand != 0 {
		set.CoordinatorActionsPerDemand = in.ActionsPerDemand
	}
	if in.ActionsPerDay != 0 {
		set.CoordinatorActionsPerDay = in.ActionsPerDay
	}
	modelBefore := core.JSON(modelSettings(set))
	if in.Answerer = strings.TrimSpace(in.Answerer); in.Answerer != "" {
		set.CoordinatorAnswerer = in.Answerer
	}
	if in.ModelActs != nil {
		set.CoordinatorModelActs = *in.ModelActs
	}
	if in.ModelDailyCost != nil {
		v := *in.ModelDailyCost
		set.CoordinatorModelDailyCost = &v
	}
	if in.CodePerHour != nil {
		v := *in.CodePerHour
		set.CoordinatorCodePerHour = &v
	}
	if set.CoordinatorMode == "" {
		problem(w, 400, errors.New("modo do coordenador: use off, shadow ou auto"))
		return
	}
	if err := set.Validate(); err != nil {
		problem(w, 400, err)
		return
	}
	if err := s.Store.Put(core.SettingsKind, core.SettingsID, set); err != nil {
		problem(w, 500, err)
		return
	}
	perDemand, perHour, minutes := set.CoordinatorCeilings()
	mode := map[string]string{core.CoordinatorOff: "desligado", core.CoordinatorShadow: "só recomenda", core.CoordinatorAuto: "age com autorização"}[set.Mode()]
	perAct, perDay := set.CoordinatorActionCeilings()
	msg := fmt.Sprintf("%s · coordenador %s, até %d coordenação(ões) por demanda por dia e %d por hora, até %d min por análise, até %d ação(ões) sozinho por demanda e %d por dia; avisos no aparelho: no máximo 1 a cada %d min por pessoa, resumo da manhã às %s", who(r).Name, mode, perDemand, perHour, minutes, perAct, perDay, int(set.PushInterval()/time.Minute), set.Morning())
	if in.Chat != nil {
		l := set.ChatLimits()
		msg += fmt.Sprintf("; conversa: até %d perguntas por pessoa e %d na instalação por hora, prazo de %d min, histórico de %d KiB, guardada por %d dias", l.PerUser, l.PerHour, l.Minutes, l.HistoryKiB, l.RetentionDays)
		if set.ChatBy() != chatBefore {
			msg += "; quem responde a conversa: " + map[string]string{core.AnswerByModel: "o modelo, com as contas com o papel Conversa como reserva", core.AnswerByAgents: "as contas com o papel Conversa"}[set.ChatBy()]
		}
	}
	if core.JSON(set.Ladder) != ladderBefore {
		msg += "; escada padrão " + map[bool]string{true: "voltou aos tempos padrão", false: "alterada"}[set.Ladder == nil]
	}
	if core.JSON(modelSettings(set)) != modelBefore {
		answerer := map[string]string{core.AnswerByModel: "o modelo, com as contas de agente como reserva", core.AnswerByAgents: "as contas de agente"}[set.Answerer()]
		acts := "só recomenda"
		if set.CoordinatorModelActs {
			acts = "pode agir com autorização"
		}
		code := fmt.Sprintf("até %d por hora", set.CodePerHour())
		if set.CodePerHour() == 0 {
			code = "desligada"
		}
		msg += fmt.Sprintf("; quem responde as paradas: %s; o modelo %s; teto de gasto do modelo: %s por dia; análise de código pedida pelo modelo: %s", answerer, acts, strings.Replace(fmt.Sprintf("US$ %.2f", set.ModelDailyCost()), ".", ",", 1), code)
	}
	s.Store.Event("", "settings_saved", msg)
	out := map[string]any{"mode": set.Mode(), "per_demand": perDemand, "per_hour": perHour, "minutes": minutes, "actions_per_demand": perAct, "actions_per_day": perDay, "ladder": set.Ladder, "push_every": int(set.PushInterval() / time.Minute), "push_morning": set.Morning(), "chat": chatSettingsOf(set), "chat_answerer": set.ChatBy()}
	for k, v := range modelSettings(set) {
		out[k] = v
	}
	respond(w, 200, out)
}

// keepCoordinator keeps in settings saved by PUT /settings what only PUT /coordinator changes:
// the mode, always, and the ceilings a client that does not know them sent as zero.
func keepCoordinator(in *core.Settings, saved core.Settings) {
	in.CoordinatorMode = saved.CoordinatorMode
	if in.CoordinatorPerDemand == 0 {
		in.CoordinatorPerDemand = saved.CoordinatorPerDemand
	}
	if in.CoordinatorPerHour == 0 {
		in.CoordinatorPerHour = saved.CoordinatorPerHour
	}
	if in.CoordinatorMinutes == 0 {
		in.CoordinatorMinutes = saved.CoordinatorMinutes
	}
	if in.CoordinatorActionsPerDemand == 0 {
		in.CoordinatorActionsPerDemand = saved.CoordinatorActionsPerDemand
	}
	if in.CoordinatorActionsPerDay == 0 {
		in.CoordinatorActionsPerDay = saved.CoordinatorActionsPerDay
	}
	// The notifications on the devices are set on the screen "Coordenador" too.
	if in.PushEvery == 0 {
		in.PushEvery = saved.PushEvery
	}
	if in.PushMorning == "" {
		in.PushMorning = saved.PushMorning
	}
	// The limits of the chat too (chat.go).
	keepChat(in, saved)
	// And the model of the coordinator (engine/coordmodel.go): only PUT /coordinator changes it.
	in.CoordinatorAnswerer, in.CoordinatorModelActs, in.CoordinatorModelDailyCost = saved.CoordinatorAnswerer, saved.CoordinatorModelActs, saved.CoordinatorModelDailyCost
	in.CoordinatorCodePerHour = saved.CoordinatorCodePerHour
	// So does who answers the conversation (engine/chatmodel.go).
	in.ChatAnswerer = saved.ChatAnswerer
}

// modelSettings are the settings of the model of the coordinator as the page shows them.
func modelSettings(set core.Settings) map[string]any {
	return map[string]any{"answerer": set.Answerer(), "model_acts": set.CoordinatorModelActs, "model_daily_cost": set.ModelDailyCost(),
		"model_daily_cost_default": core.DefaultModelDailyCost, "model_daily_cost_max": core.MaxModelDailyCost,
		"code_per_hour": set.CodePerHour(), "code_per_hour_default": core.DefaultCodePerHour, "code_per_hour_max": core.MaxCodePerHour}
}

// keepChat keeps the limits of the chat that a client sent as zero (or does not know).
func keepChat(in *core.Settings, saved core.Settings) {
	for _, f := range []struct {
		in    *int
		saved int
	}{{&in.ChatPerUser, saved.ChatPerUser}, {&in.ChatPerHour, saved.ChatPerHour}, {&in.ChatMinutes, saved.ChatMinutes},
		{&in.ChatHistoryKiB, saved.ChatHistoryKiB}, {&in.ChatRetentionDays, saved.ChatRetentionDays}} {
		if *f.in == 0 {
			*f.in = f.saved
		}
	}
	if in.ChatAnswerer == "" {
		in.ChatAnswerer = saved.ChatAnswerer
	}
}

// decideAround runs a decision of a person only (proposal, rule, linked demand) through the engine,
// which records the actor and, at a stop with a ready coordination, its outcome.
func (s *Server) decideAround(r *http.Request, action string, run func() error) error {
	id := r.PathValue("id")
	return s.Engine.Decide(id, actor(r), core.Decision(action, id, 0, "", nil), run)
}

// lowerFirst is a sentence that goes on after a colon.
func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToLower(string(r[0])) + string(r[1:])
}

// boardCoordinations are the coordinations the board needs: none with the coordinator off; the
// latest ones by demand and stop, whatever their status, otherwise.
type boardCoordination struct {
	s      *Server
	latest map[string][]core.CoordinationDoc
}

func (s *Server) boardCoordinations() boardCoordination {
	b := boardCoordination{s: s}
	if s.Engine == nil || !s.coordinatorOn() {
		return b
	}
	list, err := s.Store.CurrentStopCoordinations()
	if err != nil {
		return b
	}
	b.latest = map[string][]core.CoordinationDoc{}
	for _, c := range list {
		b.latest[c.DemandID] = append(b.latest[c.DemandID], c)
	}
	return b
}

// line is the recommendation of the stop of now of a card as the card and the next step write it
// ("Recomendação: aplicar ..."), and its class; empty
// without a ready coordination with a recommendation for this stop.
func (b boardCoordination) line(d core.Demand) (string, string) {
	list := b.latest[d.ID]
	if len(list) == 0 || !core.Stopped(d) {
		return "", ""
	}
	stop, _ := b.s.Store.LastEventID(d.ID, core.StopKinds...)
	for _, c := range list {
		if c.StopEventID != stop {
			continue
		}
		// A newer queued, failed or invalidated analysis makes every earlier answer
		// of this stop historical. Never fall back to one of those recommendations.
		if c.Status != core.CoordDone || c.InvalidatedBy != "" || c.ActionClaim != "" || c.Answer == nil || c.Situation.HumanOnly() {
			return "", ""
		}
		if rec := b.s.Engine.RecommendationOf(c, d); rec != "" {
			return "Recomendação: " + lowerFirst(rec) + ".", core.RiskOf(c.Answer.Recommendation.Action.Action)
		}
		return "", ""
	}
	return "", ""
}

// coordinationCite is one evidence of a diagnosis; RunID, when the text names a run of the demand
// (its id, or the first 8 characters of it), lets the panel open that run.
type coordinationCite struct {
	Text  string `json:"text"`
	RunID string `json:"run_id,omitempty"`
}

func (s *Server) citations(evidence []string, demandID string) []coordinationCite {
	if len(evidence) == 0 {
		return nil
	}
	runs, _ := s.Store.Runs(demandID)
	out := make([]coordinationCite, 0, len(evidence))
	for _, e := range evidence {
		c := coordinationCite{Text: e}
		for _, r := range runs {
			if len(r.ID) >= 8 && strings.Contains(e, r.ID[:8]) {
				c.RunID = r.ID
				break
			}
		}
		out = append(out, c)
	}
	return out
}
