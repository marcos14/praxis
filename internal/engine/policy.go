package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/store"
)

// Authorizations of the coordinator (decision 41, phase 2; docs/COORDENADOR.md 9; core/policy.go).
// The coordinator acts by itself only when the mode of the installation is auto and an active
// authorization, saved by the click of a person, covers the stop and allows the recommended action
// under every one of its conditions and the ceilings of the installation. The match is made when the
// answer of the coordination arrives (finishCoordination, which only marks it pending) and again,
// inside the decision lock of the demand and under policyMu, right before the action runs
// (authorize): the stop is still the same, nobody decided it, the authorization is still active and
// the mode is still auto. In any doubt the coordinator does not act, writes why, and the stop goes on
// with the person, with its notice and its question, as in shadow mode.
//
// Nothing the agent writes creates, changes or widens an authorization: the rules are saved only by
// SavePolicy, which the routes of the panel call from the click of a person (api/policy.go).

// CoordinatorName is how the coordinator signs what it does.
const CoordinatorName = "Coordenador"

// loopRepeats is how many stops of the same situation on the same commit stop the coordinator from
// acting by itself on a demand (docs/COORDENADOR.md 9.6).
const loopRepeats = 3

var (
	// ErrPolicyRevoked: an authorization revoked does not change; a new one is made instead.
	ErrPolicyRevoked = errors.New("esta autorização foi revogada: crie outra")
	// ErrNoPolicy: the authorization does not exist.
	ErrNoPolicy = errors.New("autorização não encontrada")
	// errNotAuthorized: the coordinator found no authorization that allows the action now; the
	// error says why in words.
	errNotAuthorized = errors.New("sem autorização")
)

// notAuthorized is why the coordinator did not act, in words.
type notAuthorized struct{ reason string }

func (n notAuthorized) Error() string        { return n.reason }
func (n notAuthorized) Is(target error) bool { return target == errNotAuthorized }

// policyClock is the clock of the conditions of the authorizations; tests change it.
var policyClock = time.Now

// Policies are the authorizations of the installation, the oldest first.
func (e *Engine) Policies() ([]core.Policy, error) { return e.Store.Policies() }

// SavePolicy saves an authorization from the click of a person (by, byID): new when p.ID is empty,
// otherwise the edit of one in force, which becomes authorized by who saved it. The rule is checked
// against the closed list of conditions (core.NormalizePolicy); a decision of a person is refused.
// Every save is an event with who did it.
func (e *Engine) SavePolicy(p core.Policy, by, byID, origin string) (core.Policy, error) {
	if err := core.NormalizePolicy(&p); err != nil {
		return p, err
	}
	e.policyMu.Lock()
	defer e.policyMu.Unlock()
	now := core.Now()
	verb := "criou"
	if p.ID == "" {
		if same, ok := e.samePolicy(p); ok {
			return same, ErrPolicyExists
		}
		p.ID = core.ID()
		p.Origin = origin
	} else {
		var old core.Policy
		if err := e.Store.Get(core.PolicyKind, p.ID, &old); err != nil {
			return p, ErrNoPolicy
		}
		if old.RevokedAt != "" {
			return p, ErrPolicyRevoked
		}
		p.Origin, p.UsedAt = old.Origin, old.UsedAt
		p.ChangedBy, p.ChangedAt = by, now
		verb = "alterou"
	}
	p.AuthorizedBy, p.AuthorizedByID, p.AuthorizedAt, p.Enabled = by, byID, now, true
	p.RevokedBy, p.RevokedAt = "", ""
	if err := e.Store.Put(core.PolicyKind, p.ID, p); err != nil {
		return p, err
	}
	e.Store.Event("", "policy_saved", fmt.Sprintf("%s %s a autorização: %s", by, verb, core.PolicySummary(p, e.productNames())))
	return p, nil
}

// ErrPolicyExists: a new authorization that repeats one in force (the same situation, action, mode,
// products, kinds and approved texts) is refused; its limits are changed in the one that exists.
var ErrPolicyExists = errors.New("já existe uma autorização ativa igual a esta, para a mesma situação, ação e produtos: altere os limites dela na aba Autorizações em vez de criar outra")

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		if !core.Contains(b, x) {
			return false
		}
	}
	return true
}

// samePolicy is the authorization in force that p (new, normalized) would repeat. Under policyMu.
func (e *Engine) samePolicy(p core.Policy) (core.Policy, bool) {
	list, _ := e.Store.Policies()
	for _, q := range list {
		if q.Active() && q.Situation == p.Situation && q.Action == p.Action && q.Mode == p.Mode &&
			sameSet(q.Scope.ProductIDs, p.Scope.ProductIDs) && sameSet(q.Scope.Kinds, p.Scope.Kinds) &&
			sameSet(q.Conditions.Templates, p.Conditions.Templates) {
			return q, true
		}
	}
	return core.Policy{}, false
}

// CoveringPolicy is the authorization in force of the mode of draft (one that acts, for a draft
// that acts) that already covers the action of draft on demand d: saving draft would add nothing
// for that demand. An authorization of guiding covers only the texts it approves.
func (e *Engine) CoveringPolicy(draft core.Policy, d core.Demand) (core.Policy, bool) {
	list, _ := e.Store.Policies()
	for _, q := range list {
		if !q.Active() || !q.Covers(draft.Situation, draft.Action, d.ProductID, d.Kind) {
			continue
		}
		if draft.Acts() != q.Acts() || (!draft.Acts() && q.Mode != draft.Mode) {
			continue
		}
		covered := true
		for _, t := range draft.Conditions.Templates {
			covered = covered && core.Contains(q.Conditions.Templates, t)
		}
		if covered {
			return q, true
		}
	}
	return core.Policy{}, false
}

// RevokePolicy ends an authorization; it stays in the list, revoked, with who revoked it. An action
// already checked against it waits for policyMu and finds it revoked.
func (e *Engine) RevokePolicy(id, by string) (core.Policy, error) {
	e.policyMu.Lock()
	defer e.policyMu.Unlock()
	var p core.Policy
	if err := e.Store.Get(core.PolicyKind, id, &p); err != nil {
		return p, ErrNoPolicy
	}
	if p.RevokedAt != "" {
		return p, ErrPolicyRevoked
	}
	p.RevokedBy, p.RevokedAt, p.Enabled = by, core.Now(), false
	if err := e.Store.Put(core.PolicyKind, p.ID, p); err != nil {
		return p, err
	}
	e.Store.Event("", "policy_revoked", fmt.Sprintf("%s revogou a autorização: %s", by, core.PolicySummary(p, e.productNames())))
	return p, nil
}

// productNames names the products by id, for the rules in words.
func (e *Engine) productNames() map[string]string {
	out := map[string]string{}
	products, _ := store.List[core.Product](e.Store, "product")
	for _, p := range products {
		out[p.ID] = p.Name
	}
	return out
}

// PolicyWords are the mode of the coordinator, its ceilings and the active authorizations in words,
// for the dossier of the coordination and the context of the chat (politicas.json): what the
// coordinator may do by itself, and what it must not recommend.
func (e *Engine) PolicyWords() map[string]any {
	set := LoadSettings(e.Store, core.DefaultSettings)
	list, _ := e.Store.Policies()
	names := e.productNames()
	rules := []map[string]any{}
	for _, p := range list {
		if !p.Active() {
			continue
		}
		used, _ := e.Store.PolicyUsesSince(p.ID, "", "")
		rules = append(rules, map[string]any{"autorizacao": core.PolicySummary(p, names), "situacao": p.Situation, "acao": p.Action, "modo": p.Mode,
			"usos": used, "observacao": p.Note})
	}
	perDemand, perDay := set.CoordinatorActionCeilings()
	return map[string]any{"modo_do_coordenador": core.CoordinatorModeWords[set.Mode()], "autorizacoes": rules,
		"tetos": fmt.Sprintf("O coordenador age sozinho no máximo %d vezes por demanda e %d por dia na instalação; não age quando a mesma situação se repete %d vezes no mesmo commit, nem retoma quando o último erro é igual ao anterior.", perDemand, perDay, loopRepeats)}
}

// facts are what the conditions of an authorization ask of the stop of coordination c of d.
func (e *Engine) facts(c core.CoordinationDoc, d core.Demand, p core.Policy, now time.Time) core.PolicyFacts {
	rec := c.Answer.Recommendation.Action
	f := core.PolicyFacts{Situation: c.Situation, Action: rec, Confidence: c.Answer.Confidence, ProductID: d.ProductID, Kind: d.Kind, Now: now, Iteration: d.Iteration}
	if p.ID != "" {
		f.UsesOnDemand, _ = e.Store.PolicyUsesSince(p.ID, d.ID, "")
		f.UsesToday, _ = e.Store.PolicyUsesSince(p.ID, "", dayStart(now))
	}
	switch rec.Action {
	case core.ActApplyLimits:
		var current core.Product
		if e.Store.Get("product", d.ProductID, &current) == nil {
			f.LimitBelow = limitBelow(d.Product, current)
		}
	case core.ActResume:
		f.SameError = e.sameError(d.ID)
	case core.ActDecidePreexisting:
		k := 0
		if d.Preexisting != nil {
			for _, it := range d.Preexisting.Items {
				if it.Decision != "" {
					continue
				}
				if k < len(rec.Choices) && rec.Choices[k] == core.PreexistingIgnore && !it.Proven() {
					f.Unproven++
				}
				k++
			}
		}
	}
	return f
}

// dayStart is the start of the day of now in the zone of the installation, as the store keeps
// moments.
func dayStart(now time.Time) string {
	day := core.InZone(now)
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location()).UTC().Format(time.RFC3339Nano)
}

// limitBelow reports whether a time limit the demand froze is below the one of the registration
// now: the stage, or a gate that keeps its name.
func limitBelow(snapshot, current core.Product) bool {
	if current.StageTimeoutMinutes > 0 && snapshot.StageTimeoutMinutes < current.StageTimeoutMinutes {
		return true
	}
	for _, c := range snapshot.Checks {
		for _, now := range current.Checks {
			if now.Name == c.Name && now.TimeoutSeconds > 0 && c.TimeoutSeconds < now.TimeoutSeconds {
				return true
			}
		}
	}
	return false
}

// sameError reports whether the latest two stops of the demand are errors with the same message:
// resuming again would repeat the stop.
func (e *Engine) sameError(id string) bool {
	events, err := e.Store.Events(id, 0)
	if err != nil {
		return true
	}
	stops := []core.Event{}
	for _, ev := range events {
		if core.Contains(core.StopKinds, ev.Kind) {
			stops = append(stops, ev)
		}
	}
	if len(stops) < 2 {
		return false
	}
	a, b := stops[len(stops)-1], stops[len(stops)-2]
	return a.Kind == "error" && b.Kind == "error" && strings.TrimSpace(a.Message) == strings.TrimSpace(b.Message)
}

// ceilings says why the installation stops the coordinator from acting by itself on d now: its
// ceilings of actions per demand and per day, and the same situation repeated on the same commit.
func (e *Engine) ceilings(c core.CoordinationDoc, d core.Demand, set core.Settings, now time.Time) string {
	perDemand, perDay := set.CoordinatorActionCeilings()
	if n, err := e.Store.PolicyUsesSince("", d.ID, ""); err != nil || n >= perDemand {
		return fmt.Sprintf("o coordenador já agiu sozinho %d vezes nesta demanda, o teto da instalação", perDemand)
	}
	if n, err := e.Store.PolicyUsesSince("", "", dayStart(now)); err != nil || n >= perDay {
		return fmt.Sprintf("o coordenador já agiu sozinho %d vezes hoje, o teto da instalação", perDay)
	}
	if c.Loop {
		return fmt.Sprintf("a mesma situação se repetiu %d vezes no mesmo commit; uma pessoa precisa olhar", loopRepeats)
	}
	return ""
}

// repeats counts the stops of the demand of c, c's included, in the same situation on the same
// commit of the demand: a coordination of each one.
func (e *Engine) repeats(c core.CoordinationDoc) int {
	if c.CandidateSHA == "" {
		return 0
	}
	list, err := e.Store.Coordinations(c.DemandID)
	if err != nil {
		return 0
	}
	stops := map[int64]bool{c.StopEventID: true}
	for _, o := range list {
		if o.Situation == c.Situation && o.CandidateSHA == c.CandidateSHA && o.Status != core.CoordSuperseded {
			stops[o.StopEventID] = true
		}
	}
	return len(stops)
}

// match looks for the authorization that lets the coordinator take the recommendation of c on d
// by itself. It returns the one that matches, or why none does ("" when no authorization that acts
// covers the stop: nothing to say).
func (e *Engine) match(c core.CoordinationDoc, d core.Demand, set core.Settings, now time.Time) (core.Policy, string) {
	if c.Answer == nil {
		return core.Policy{}, ""
	}
	rec := c.Answer.Recommendation.Action
	if rec.Action == core.ActNone || c.Situation.HumanOnly() || c.Suppressed != "" {
		return core.Policy{}, ""
	}
	list, err := e.Store.Policies()
	if err != nil {
		return core.Policy{}, "as autorizações não puderam ser lidas"
	}
	why := ""
	for _, p := range list {
		if !p.Acts() || !p.Active() || !p.Covers(c.Situation, rec.Action, d.ProductID, d.Kind) {
			continue
		}
		if !set.Auto() {
			return core.Policy{}, ""
		}
		if reason := e.ceilings(c, d, set, now); reason != "" {
			return core.Policy{}, reason
		}
		if reason := p.Refuse(e.facts(c, d, p, now)); reason != "" {
			if why == "" {
				why = reason
			}
			continue
		}
		return p, ""
	}
	return core.Policy{}, why
}

// never is the authorization of mode never that covers the recommendation of c on d: the
// coordinator then does not recommend it (only the diagnosis stays).
func (e *Engine) never(c core.CoordinationDoc, d core.Demand) (core.Policy, bool) {
	if c.Answer == nil || c.Situation.HumanOnly() {
		return core.Policy{}, false
	}
	rec := c.Answer.Recommendation.Action.Action
	list, _ := e.Store.Policies()
	for _, p := range list {
		if p.Mode == core.PolicyNever && p.Active() && p.Covers(c.Situation, rec, d.ProductID, d.Kind) {
			return p, true
		}
	}
	return core.Policy{}, false
}

// autonomy, under mu and coordMu, decides what the answer of c (just done) does by itself: the
// recommendation an authorization of mode never covers is taken out; the same situation repeated
// on the same commit is marked; and, in auto, the authorization that matches is kept as pending
// (the action runs after the locks are released, in actByPolicy). It reports whether an action is
// pending: then the notice and the push of the stop wait for it.
func (e *Engine) autonomy(c *core.CoordinationDoc, d core.Demand) bool {
	if p, ok := e.never(*c, d); ok {
		c.Suppressed = p.ID
	}
	if c.Answer != nil && !c.Situation.HumanOnly() && e.repeats(*c) >= loopRepeats {
		if !c.Loop {
			c.Loop = true
		}
	}
	set := LoadSettings(e.Store, core.DefaultSettings)
	p, why := e.match(*c, d, set, policyClock())
	switch {
	case p.ID != "":
		c.Autonomy = &core.Autonomy{PolicyID: p.ID, Status: core.AutonomyPending, At: core.Now()}
		return true
	case why != "":
		c.Autonomy = &core.Autonomy{Status: core.AutonomySkipped, Reason: why, At: core.Now()}
	}
	return false
}

// skippedMessage is the event of an action the coordinator did not take by itself.
func skippedMessage(reason string) string {
	return "O coordenador não aplicou sozinho: " + strings.TrimSuffix(reason, ".") + ". A recomendação espera uma pessoa."
}

// actByPolicy runs, without the engine lock, the action an authorization allowed when the answer
// of coordination id arrived, through Execute as the coordinator: authorize checks everything again
// right before it runs. When it does not run, the stop goes on with the person: the notice and the
// push that waited go now, with the recommendation.
func (e *Engine) actByPolicy(ctx context.Context, id string) {
	var c core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, id, &c) != nil || c.Autonomy == nil || c.Autonomy.Status != core.AutonomyPending || c.Answer == nil {
		return
	}
	var p core.Policy
	if e.Store.Get(core.PolicyKind, c.Autonomy.PolicyID, &p) != nil {
		e.skipAutonomy(id, "a autorização não existe mais")
		return
	}
	rec := c.Answer.Recommendation.Action
	actor := Actor{Kind: ActorCoordinator, Name: CoordinatorName, Via: core.ViaAuthorization, Policy: p.ID, AuthorizedBy: p.AuthorizedBy, Coordination: c.ID}
	_, err := e.Execute(ctx, Action{Kind: rec.Action, Demand: c.DemandID, N: rec.N, Text: rec.Text, Choices: rec.Choices}, actor)
	if err != nil {
		reason := err.Error()
		var na notAuthorized
		if !errors.As(err, &na) {
			reason = "a ação não pôde ser aplicada (" + strings.TrimSuffix(reason, ".") + ")"
		}
		e.skipAutonomy(id, reason)
		return
	}
	// A proof, or the sources refreshed, leave the demand at its stop: the person still decides, now
	// told what the coordinator did.
	var d core.Demand
	if e.Store.Get("demand", c.DemandID, &d) == nil && core.Stopped(d) && e.currentStop(d.ID) == c.StopEventID {
		e.coordMu.Lock()
		var fresh core.CoordinationDoc
		if e.Store.Get(core.CoordinationKind, id, &fresh) == nil {
			line := "O coordenador, com autorização de " + p.AuthorizedBy + ", fez: " + lowerFirst(fresh.Text) + "."
			e.releaseNotice(&fresh, d, line)
			e.Store.Put(core.CoordinationKind, fresh.ID, fresh)
			e.questionCoordinated(fresh, line)
		}
		e.coordMu.Unlock()
	}
}

// skipAutonomy records that the coordinator did not act on coordination id, with why, and sends
// the notice and the push that waited, with the recommendation.
func (e *Engine) skipAutonomy(id, reason string) {
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	var c core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, id, &c) != nil || c.Autonomy == nil || c.Autonomy.Status != core.AutonomyPending {
		return
	}
	c.Autonomy.Status, c.Autonomy.Reason, c.Autonomy.At = core.AutonomySkipped, reason, core.Now()
	var d core.Demand
	e.Store.Get("demand", c.DemandID, &d)
	line := noticeLine(c)
	e.releaseNotice(&c, d, line)
	if err := e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
		slog.Error("persistência de coordenação", "id", c.ID, "erro", err)
	}
	if core.Stopped(d) && e.currentStop(d.ID) == c.StopEventID {
		e.Store.Event(c.DemandID, "autonomy_skipped", skippedMessage(reason))
	}
	e.questionCoordinated(c, line)
}

// noticeLine is the line of the recommendation of a done coordination in the notice of its stop.
func noticeLine(c core.CoordinationDoc) string {
	if c.Text == "" || c.Answer == nil {
		return ""
	}
	line := "Recomendação do coordenador: " + lowerFirst(c.Text)
	if why := notify.Plain(c.Answer.Recommendation.Why); why != "" {
		line += ". Motivo: " + notify.Clip(why, 300)
	}
	return line
}

// authorize checks, inside the decision lock of the demand and under policyMu, that the coordinator
// may take action a now: the mode is auto, the coordination is the one of the stop of now and nobody
// decided it, its action is the one recommended, the authorization is active and still matches under
// every condition and ceiling, and the action is not a decision of a person.
func (e *Engine) authorize(a Action, actor Actor) (core.CoordinationDoc, core.Policy, error) {
	no := func(reason string) (core.CoordinationDoc, core.Policy, error) {
		return core.CoordinationDoc{}, core.Policy{}, notAuthorized{reason}
	}
	if core.RiskOf(a.Kind) == core.RiskHuman {
		return no("esta decisão é sempre de uma pessoa")
	}
	set := LoadSettings(e.Store, core.DefaultSettings)
	if !set.Auto() {
		return no("o coordenador não está no modo que age com autorização")
	}
	var d core.Demand
	if err := e.Store.Get("demand", a.Demand, &d); err != nil {
		return no("a demanda não foi encontrada")
	}
	c, ok := e.CurrentCoordination(d)
	if !ok || c.ID != actor.Coordination || c.Status != core.CoordDone || c.Answer == nil {
		return no("a parada mudou desde o diagnóstico")
	}
	if c.Outcome != nil {
		return no("uma pessoa já decidiu esta parada")
	}
	if c.Autonomy == nil || c.Autonomy.Status != core.AutonomyPending || c.Autonomy.PolicyID != actor.Policy {
		return no("a ação não estava autorizada no diagnóstico")
	}
	rec := c.Answer.Recommendation.Action
	if rec.Action != a.Kind || rec.N != a.N || rec.Text != a.Text || strings.Join(rec.Choices, ",") != strings.Join(a.Choices, ",") {
		return no("a ação não é a recomendada")
	}
	if c.Suppressed != "" {
		return no("uma autorização diz para não recomendar esta ação nesta situação")
	}
	var p core.Policy
	if err := e.Store.Get(core.PolicyKind, actor.Policy, &p); err != nil {
		return no("a autorização não existe mais")
	}
	now := policyClock()
	if reason := e.ceilings(c, d, set, now); reason != "" {
		return no(reason)
	}
	if reason := p.Refuse(e.facts(c, d, p, now)); reason != "" {
		return no(reason)
	}
	return c, p, nil
}

// actedByPolicy records, under policyMu and the decision lock, the action the coordinator just took
// under p on coordination c: the use of the authorization (a rule of mode once is used up), the
// event coordinated with the authorization, the answer and who authorized, and the coordination
// marked acted. Its held notice is not sent: the stop ended by itself.
func (e *Engine) actedByPolicy(c core.CoordinationDoc, p core.Policy, a Action) {
	now := core.Now()
	msg := fmt.Sprintf("O coordenador aplicou sozinho: %s. Diagnóstico: %s %s. Autorização de %s, %s: %s.", lowerFirst(c.Text), strings.TrimRight(c.Answer.Diagnosis, "."),
		"("+strings.ToLower(core.ConfidenceNames[c.Answer.Confidence])+")", p.AuthorizedBy, core.ShortMoment(parseStamp(p.AuthorizedAt)), strings.TrimSuffix(core.RuleText(p), "."))
	eid, _ := e.Store.EventID(c.DemandID, "coordinated", msg)
	if eid > 0 {
		e.Store.MarkEvents(c.DemandID, eid-1, []string{"coordinated"}, CoordinatorName, core.ViaAuthorization)
	}
	use := core.PolicyUse{ID: core.ID(), PolicyID: p.ID, DemandID: c.DemandID, CoordinationID: c.ID, Text: c.Text, AuthorizedBy: p.AuthorizedBy, EventID: eid, At: now,
		Action: core.CoordAction{Action: a.Kind, DemandID: a.Demand, N: a.N, Text: a.Text, Choices: a.Choices}}
	if err := e.Store.Put(core.PolicyUseKind, use.ID, use); err != nil {
		slog.Error("uso de autorização não gravado", "autorização", p.ID, "erro", err)
	}
	if p.Mode == core.PolicyOnce {
		p.UsedAt = now
		e.Store.Put(core.PolicyKind, p.ID, p)
	}
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	var fresh core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, c.ID, &fresh) == nil && fresh.Autonomy != nil {
		fresh.Autonomy.Status, fresh.Autonomy.At = core.AutonomyActed, now
		var d core.Demand
		if e.Store.Get("demand", fresh.DemandID, &d) == nil && core.Stopped(d) && e.currentStop(d.ID) == fresh.StopEventID {
			// The demand stays at the stop (a proof, the sources): the notice goes after, from
			// actByPolicy, saying what the coordinator did.
		} else {
			fresh.Notice = nil
		}
		e.Store.Put(core.CoordinationKind, fresh.ID, fresh)
	}
}

// recoverAutonomy, at the start, ends the actions the restart left pending: the coordinator does
// not act on an answer older than the restart; the stop goes on with the person.
func (e *Engine) recoverAutonomy() {
	list, err := e.Store.Coordinations("", core.CoordDone)
	if err != nil {
		return
	}
	for _, c := range list {
		if c.Autonomy != nil && c.Autonomy.Status == core.AutonomyPending {
			e.skipAutonomy(c.ID, "o controlador reiniciou antes de aplicar")
		}
	}
}

// NeverRecommend saves, from "Não aplicar" of a person (by), an authorization of mode never for the
// recommendation of the ready coordination coordID of the demand id, in the product of the demand,
// and records it in the outcome of the coordination.
func (e *Engine) NeverRecommend(id, coordID, by, byID string) (core.Policy, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return core.Policy{}, err
	}
	var c core.CoordinationDoc
	if coordID == "" {
		c, _ = e.CurrentCoordination(d)
		coordID = c.ID
	} else if err := e.Store.Get(core.CoordinationKind, coordID, &c); err != nil {
		return core.Policy{}, ErrNoRecommendation
	}
	if c.DemandID != id || c.Answer == nil {
		return core.Policy{}, ErrNoRecommendation
	}
	p, err := e.SavePolicy(core.Policy{Situation: c.Situation, Action: c.Answer.Recommendation.Action.Action, Mode: core.PolicyNever,
		Scope: core.PolicyScope{ProductIDs: []string{d.ProductID}}}, by, byID, "coordination")
	if err != nil {
		return p, err
	}
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	if e.Store.Get(core.CoordinationKind, coordID, &c) == nil && c.Outcome != nil {
		c.Outcome.Never = p.ID
		e.Store.Put(core.CoordinationKind, c.ID, c)
	}
	return p, nil
}

// ChatPolicySuggestion is the rule an answer of the chat suggested (policy_suggestion), as a form
// to review: the situation and the action as written (the save checks them against the closed list),
// the products that exist (none: the product of the demand of the conversation), mode always, the
// default conditions. Only the person of the conversation reads it. It saves nothing.
func (e *Engine) ChatPolicySuggestion(chatID, msgID, owner string) (core.Policy, error) {
	c, t, err := e.chatTurn(chatID, msgID, owner)
	if err != nil {
		return core.Policy{}, err
	}
	var sug struct {
		Situation  core.Situation `json:"situation"`
		Action     string         `json:"action"`
		ProductIDs []string       `json:"product_ids"`
		Note       string         `json:"note"`
	}
	if len(t.Answer.PolicySuggestion) == 0 || json.Unmarshal(t.Answer.PolicySuggestion, &sug) != nil {
		return core.Policy{}, ErrChatNotFound
	}
	p := core.Policy{Situation: sug.Situation, Action: strings.TrimSpace(sug.Action), Mode: core.PolicyAlways, Enabled: true}
	names := e.productNames()
	for _, id := range sug.ProductIDs {
		if names[id] != "" && !core.Contains(p.Scope.ProductIDs, id) {
			p.Scope.ProductIDs = append(p.Scope.ProductIDs, id)
		}
	}
	if len(p.Scope.ProductIDs) == 0 && c.DemandID != "" {
		var d core.Demand
		if e.Store.Get("demand", c.DemandID, &d) == nil {
			p.Scope.ProductIDs = []string{d.ProductID}
		}
	}
	if note := strings.TrimSpace(sug.Note); len([]rune(note)) <= 1000 {
		p.Note = note
	}
	if p.Action == core.ActApplyLimits {
		p.Conditions.OnlyIfLimitBelowProduct = true
	}
	return p, nil
}

// PolicyUsesOf are the uses of the authorizations, newest first, for the screen.
func (e *Engine) PolicyUsesOf(policyID, demandID string) []core.PolicyUse {
	list, _ := e.Store.PolicyUses(policyID, demandID)
	sort.SliceStable(list, func(i, j int) bool { return list[i].At > list[j].At })
	return list
}
