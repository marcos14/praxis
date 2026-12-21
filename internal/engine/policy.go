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

// The attempts per cause of the product (core.AttemptsOf; e.attemptsOf, ladder.go) are how many stops
// of a demand by the same cause (the same print, core.PrintStop), on any commit, stop the coordinator
// from acting by itself on that cause (docs/COORDENADOR.md 9.6; docs/COORDENADOR-ATIVO.md 3.3), except
// to ask a person or give up. The development changes the commit every cycle, so counting on the same
// commit never saw a check that blows the same limit cycle after cycle. It is also the occurrence from
// which giving up the cause becomes possible (core.GiveUpConditionsN) and from which the ladder leaves
// only the exits.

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
	// The stops it covers that wait with a current answer are decided again (reevaluate.go).
	e.PolicyChanged(p, by)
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
			sameSet(q.Conditions.Templates, p.Conditions.Templates) && q.Conditions.Strategy == p.Conditions.Strategy && q.Conditions.Template == p.Conditions.Template {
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
		// A strategy is covered by the same strategy, or by any.
		if s := draft.Conditions.Strategy; s != "" && draft.Acts() {
			covered = covered && (q.Conditions.Strategy == s || q.Conditions.Strategy == core.StrategyAny)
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
func (e *Engine) PolicyWords() map[string]any { return e.policyWords(nil) }

// policyWords are PolicyWords with only the authorizations sees keeps (nil: every one).
func (e *Engine) policyWords(sees func(core.Policy) bool) map[string]any {
	set := LoadSettings(e.Store, core.DefaultSettings)
	list, _ := e.Store.Policies()
	names := e.productNames()
	rules := []map[string]any{}
	for _, p := range list {
		if !p.Active() || (sees != nil && !sees(p)) {
			continue
		}
		used, _ := e.Store.PolicyUsesSince(p.ID, "", "")
		rules = append(rules, map[string]any{"autorizacao": core.PolicySummary(p, names), "situacao": p.Situation, "acao": p.Action, "modo": p.Mode,
			"usos": used, "observacao": p.Note})
	}
	perDemand, perDay := set.CoordinatorActionCeilings()
	return map[string]any{"modo_do_coordenador": core.CoordinatorModeWords[set.Mode()], "autorizacoes": rules,
		"tetos": fmt.Sprintf("O coordenador age sozinho no máximo %d vezes por demanda e %d por dia na instalação; não age quando a mesma causa para a demanda tantas vezes quanto as tentativas por causa do produto (%d por padrão), em qualquer commit (a não ser para perguntar a uma pessoa ou desistir), nem retoma quando o último erro é igual ao anterior.", perDemand, perDay, core.DefaultAttempts)}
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
				if k < len(rec.Choices) && rec.Choices[k] == core.PreexistingIgnore && !e.exactPreexistingProven(d, it) {
					f.Unproven++
				}
				k++
			}
		}
	case core.ActDecideUnverifiable:
		f.OwnCode = d.CandidateSHA != "" && d.CandidateSHA != d.BaseSHA
	case core.ActGiveUp:
		// Computed from the ledger now, never taken from the answer (giveup.go).
		if check := e.giveUpCheck(d, c.StopEventID); !check.Allowed {
			f.GiveUp = check.Reason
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
// ceilings of actions per demand and per day, and the same cause repeated in the demand.
func (e *Engine) ceilings(c core.CoordinationDoc, d core.Demand, set core.Settings, now time.Time) string {
	perDemand, perDay := set.CoordinatorActionCeilings()
	if n, err := e.Store.PolicyUsesSince("", d.ID, ""); err != nil || n >= perDemand {
		return fmt.Sprintf("o coordenador já agiu sozinho %d vezes nesta demanda, o teto da instalação", perDemand)
	}
	if n, err := e.Store.PolicyUsesSince("", "", dayStart(now)); err != nil || n >= perDay {
		return fmt.Sprintf("o coordenador já agiu sozinho %d vezes hoje, o teto da instalação", perDay)
	}
	if c.Loop && !loopExit(c) {
		return fmt.Sprintf("a mesma causa parou esta demanda %d vezes, em commits quaisquer; uma pessoa precisa olhar", e.repeats(c))
	}
	return ""
}

// loopExit reports whether c recommends an exit of a cause that repeats (giveup.go): asking a person
// or giving up are what a loop calls for, so the repetition does not stop them.
func loopExit(c core.CoordinationDoc) bool {
	if c.Answer == nil {
		return false
	}
	a := c.Answer.Recommendation.Action.Action
	return a == core.ActAskPerson || a == core.ActGiveUp
}

// repeats is the occurrence of the cause of the stop of c in its demand: how many stops of the
// demand, c's included, have its print, on any commit (attempts.go). 0 when the stop is not in the
// ledger.
func (e *Engine) repeats(c core.CoordinationDoc) int {
	if c.Occurrence > 0 {
		return c.Occurrence
	}
	if s, _, ok := e.CauseOf(c.DemandID, c.StopEventID); ok {
		return s.Occurrence
	}
	return 0
}

// loopMessage is the event of the stop whose cause reached n, the attempts per cause of the product,
// in the demand.
func loopMessage(c core.CoordinationDoc, n int) string {
	cause := ""
	if c.Print != nil && c.Print.Text != "" {
		cause = " (" + lowerFirst(c.Print.Text) + ")"
	}
	return fmt.Sprintf("A mesma causa%s parou esta demanda pela %dª vez, em qualquer commit. O coordenador não age mais sozinho sobre esta causa nesta demanda, a não ser para perguntar a uma pessoa ou desistir; uma pessoa precisa olhar. Fica registrado como problema da plataforma.", cause, n)
}

// match looks for the authorization that lets the coordinator take the recommendation of c on d
// by itself. It returns the one that matches, or why none does ("" when no authorization that acts
// covers the stop: nothing to say).
func (e *Engine) match(c core.CoordinationDoc, d core.Demand, set core.Settings, now time.Time) (core.Policy, string) {
	if c.Answer == nil {
		return core.Policy{}, ""
	}
	rec := c.Answer.Recommendation.Action
	if rec.Action == core.ActNone || c.Situation.HumanOnly() || c.Suppressed != "" || c.Refused != "" {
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
		if reason := modelMayNotAct(c, set); reason != "" {
			return core.Policy{}, reason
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
// recommendation an authorization of mode never covers is taken out; the same cause repeated in the
// demand (loopRepeats, on any commit) is marked; and, in auto, the authorization that matches is kept as pending
// (the action runs after the locks are released, in actByPolicy). It reports whether an action is
// pending: then the notice and the push of the stop wait for it.
func (e *Engine) autonomy(c *core.CoordinationDoc, d core.Demand) bool {
	if p, ok := e.never(*c, d); ok {
		c.Suppressed = p.ID
	}
	if c.Answer != nil && !c.Situation.HumanOnly() && e.repeats(*c) >= e.attemptsOf(d) {
		if !c.Loop {
			c.Loop = true
		}
	}
	set := LoadSettings(e.Store, core.DefaultSettings)
	now := policyClock()
	// The level of trust of the product (trust.go), from its registration now.
	product, level := e.productTrust(d)
	switch level {
	case core.TrustFull:
		ok, why := e.matchFull(*c, d, product, set, now)
		switch {
		case ok:
			c.Autonomy = &core.Autonomy{Status: core.AutonomyPending, Trust: core.TrustFull, TrustBy: product.Trust.SetBy, TrustAt: product.Trust.SetAt, At: core.Now()}
			return true
		case why != "":
			c.Autonomy = &core.Autonomy{Status: core.AutonomySkipped, Reason: why, At: core.Now()}
		}
		return false
	case core.TrustObserve:
		// The product is kept out: an authorization that would act is said, and nothing acts.
		if p, _ := e.match(*c, d, set, now); p.ID != "" {
			c.Autonomy = &core.Autonomy{Status: core.AutonomySkipped, Reason: observeReason, At: core.Now()}
		}
		c.WouldAct = e.wouldAct(*c, d, product, set, now)
		return false
	}
	p, why := e.match(*c, d, set, now)
	switch {
	case p.ID != "":
		c.Autonomy = &core.Autonomy{PolicyID: p.ID, Status: core.AutonomyPending, At: core.Now()}
		return true
	case why != "":
		c.Autonomy = &core.Autonomy{Status: core.AutonomySkipped, Reason: why, At: core.Now()}
	}
	c.WouldAct = e.wouldAct(*c, d, product, set, now)
	return false
}

// observeReason is why the coordinator does not act on a product in the level Observa.
const observeReason = "o produto está no nível Observa: o coordenador não age nele, mesmo com uma autorização"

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
	rec := c.Answer.Recommendation.Action
	var p core.Policy
	var actor Actor
	text := rec.Text
	who := ""
	if c.Autonomy.Trust == core.TrustFull && c.Autonomy.PolicyID == "" {
		// The full trust of the product (trust.go): authorizeFull checks again that it is still the
		// level set then. The text applied is the recommended one.
		actor = Actor{Kind: ActorCoordinator, Name: CoordinatorName, Via: core.ViaAuthorization, Coordination: c.ID,
			Trust: &core.Trust{Level: core.TrustFull, SetBy: c.Autonomy.TrustBy, SetAt: c.Autonomy.TrustAt}}
		who = "O coordenador, em confiança plena do produto, fez: "
	} else {
		if e.Store.Get(core.PolicyKind, c.Autonomy.PolicyID, &p) != nil {
			e.skipAutonomy(id, "a autorização não existe mais")
			return
		}
		actor = Actor{Kind: ActorCoordinator, Name: CoordinatorName, Via: core.ViaAuthorization, Policy: p.ID, AuthorizedBy: p.AuthorizedBy, Coordination: c.ID}
		// A template of the authorization is filled from the stop and goes before the coordinator's text.
		var d0 core.Demand
		if e.Store.Get("demand", c.DemandID, &d0) == nil {
			text = core.PolicyText(p, rec, e.templateValues(c, d0))
		}
		who = "O coordenador, com autorização de " + p.AuthorizedBy + ", fez: "
	}
	_, err := e.Execute(ctx, Action{Kind: rec.Action, Demand: c.DemandID, N: rec.N, Text: text, Choices: rec.Choices, Strategy: rec.Strategy}, actor)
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
			line := who + lowerFirst(fresh.Text) + "."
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
	if c.Autonomy.Reevaluation != "" {
		// Decided again by a derived event (reevaluate.go): the question already has this recommendation.
		return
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
	if core.PlatformStopped(d) {
		return no(core.PlatformStopReason)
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
	if rec.Action != a.Kind || rec.N != a.N || rec.Strategy != a.Strategy || strings.Join(rec.Choices, ",") != strings.Join(a.Choices, ",") {
		return no("a ação não é a recomendada")
	}
	if c.Suppressed != "" {
		return no("uma autorização diz para não recomendar esta ação nesta situação")
	}
	if c.Refused != "" {
		return no("a escada da causa tirou a recomendação: " + strings.TrimSuffix(c.Refused, "."))
	}
	if reason := modelMayNotAct(c, set); reason != "" {
		return no(reason)
	}
	var p core.Policy
	if err := e.Store.Get(core.PolicyKind, actor.Policy, &p); err != nil {
		return no("a autorização não existe mais")
	}
	// The text applied is the recommended one, or the template of the authorization filled from this
	// stop before it (actByPolicy).
	if a.Text != rec.Text && a.Text != core.PolicyText(p, rec, e.templateValues(c, d)) {
		return no("a ação não é a recomendada")
	}
	now := policyClock()
	if reason := e.ceilings(c, d, set, now); reason != "" {
		return no(reason)
	}
	if reason := p.Refuse(e.facts(c, d, p, now)); reason != "" {
		return no(reason)
	}
	// Preserve concrete refusals (such as revocation) before the general stale
	// diagnosis check. The transactional claim remains the final action barrier.
	if _, err := e.recommendationFactBoundary(c, d); err != nil {
		return no("há fatos novos ou uma ação já iniciada desde o diagnóstico")
	}
	return c, p, nil
}

// actedByPolicy records, under policyMu and the decision lock, the action the coordinator just took
// under p on coordination c: the use of the authorization (a rule of mode once is used up), the
// event coordinated with the authorization, the answer and who authorized, and the coordination
// marked acted. Its held notice is not sent: the stop ended by itself.
func (e *Engine) actedByPolicy(c core.CoordinationDoc, p core.Policy, a Action) {
	now := core.Now()
	by := ""
	if c.Rule != "" {
		// Answered by rule, without a model (proof.go): said in the event, so nobody reads it as a model's.
		by = " " + core.RuleNames[c.Rule] + "."
	}
	msg := fmt.Sprintf("O coordenador aplicou sozinho: %s.%s Diagnóstico: %s %s. Autorização de %s, %s: %s.", lowerFirst(c.Text), by, strings.TrimRight(c.Answer.Diagnosis, "."),
		"("+strings.ToLower(core.ConfidenceNames[c.Answer.Confidence])+")", p.AuthorizedBy, core.ShortMoment(parseStamp(p.AuthorizedAt)), strings.TrimSuffix(core.RuleText(p), "."))
	if ev := evidenceText(c.Answer); ev != "" {
		msg += " Evidências: " + ev + "."
	}
	// The counters of the actions by itself, with this one, as the ceilings count them (trust.go).
	var d0 core.Demand
	e.Store.Get("demand", c.DemandID, &d0)
	counters := e.trustCounters(d0, policyClock())
	counters.Actions++
	counters.ActionsToday++
	if a.Kind == core.ActNextRoute {
		counters.RoutesToday++
	}
	ground := "autorização " + p.ID + " de " + p.AuthorizedBy
	eid, _ := e.Store.EventID(c.DemandID, "coordinated", msg)
	if eid > 0 {
		e.Store.MarkEvents(c.DemandID, eid-1, []string{"coordinated"}, CoordinatorName, core.ViaAuthorization)
	}
	use := core.PolicyUse{ID: core.ID(), PolicyID: p.ID, DemandID: c.DemandID, CoordinationID: c.ID, Text: c.Text, AuthorizedBy: p.AuthorizedBy, EventID: eid, At: now,
		ProductID: d0.ProductID, Counters: &counters,
		Action: core.CoordAction{Action: a.Kind, DemandID: a.Demand, N: a.N, Text: a.Text, Choices: a.Choices, Strategy: a.Strategy}}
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
		fresh.Autonomy.Ground, fresh.Autonomy.Counters = ground, &counters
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
