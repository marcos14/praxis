package engine

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// Derived events (docs/COORDENADOR.md 9.9; core/reevaluation.go). A stop is decided when its analysis
// arrives; a later change may make the same answer act, or answer the stop:
//
//   - an authorization created or changed, or the level of trust of a product changed: each waiting
//     stop of the scope whose analysis answered, is current (the same stop, nobody decided it, a
//     recommendation present) and is at most core.ReevalMaxAge old runs the acting decision again
//     (autonomy, then actByPolicy), with every check of a fresh answer;
//   - the registration of a product changed (a proposal applied, or the form): the waiting stops whose
//     cause is the check, the stage or the resource that changed get an analysis answered by rule
//     (core.RuleRegistry), which then follows the path of any answer;
//   - an account with the role coordination came back: the reconciler looks at the stops without an
//     analysis at once.
//
// Each change is a document of a durable queue (core.Reevaluation), taken by the tick one at a time,
// retried after a failure and queued again after a restart. No model is called.

var (
	// reevalRetry is the wait after a failed re-evaluation, times its tries; reevalMaxTries, the tries.
	reevalRetry    = time.Minute
	reevalMaxTries = 3
	// reevalClock is the clock of the age of the answers and of the waits. Tests change it.
	reevalClock = time.Now
)

// enqueueReeval records the derived event r in the queue; the next round of the tick takes it.
func (e *Engine) enqueueReeval(r core.Reevaluation) {
	r.ID, r.Status, r.CreatedAt, r.Results = core.ID(), core.ReevalQueued, core.Now(), []core.ReevalResult{}
	if err := e.Store.Put(core.ReevaluationKind, r.ID, r); err != nil {
		slog.Error("evento derivado não gravado", "evento", r.Event, "erro", err)
	}
}

// PolicyChanged makes an authorization that acts, just created or changed, a derived event: the
// stops it covers that wait with a current answer are decided again.
func (e *Engine) PolicyChanged(p core.Policy, by string) {
	if !p.Acts() || !p.Active() {
		return
	}
	e.enqueueReeval(core.Reevaluation{Event: core.ReevalPolicy, Text: fmt.Sprintf("%s salvou a autorização: %s", by, core.PolicySummary(p, e.productNames())), By: by, PolicyID: p.ID})
}

// TrustChanged makes the level of trust of product p, just changed, a derived event (a level that
// observes acts on nothing: no event).
func (e *Engine) TrustChanged(p core.Product, by string) {
	if p.Trust == nil || p.TrustLevel() == core.TrustObserve {
		return
	}
	e.enqueueReeval(core.Reevaluation{Event: core.ReevalTrust, Text: fmt.Sprintf("%s mudou o nível de confiança do produto %s para %s.", by, p.Name, core.TrustNames[p.TrustLevel()]), By: by,
		ProductID: p.ID, TrustAt: p.Trust.SetAt})
}

// AccountBack makes an account with the role coordination that came back (enabled, renewed, out of a
// pause) a derived event: the stops without an analysis are looked at once.
func (e *Engine) AccountBack(text, by string) {
	e.enqueueReeval(core.Reevaluation{Event: core.ReevalAccount, Text: text, By: by})
}

// Reevaluations are the derived events recorded since since (empty: all), the most recent first.
func (e *Engine) Reevaluations(since string) []core.Reevaluation {
	list, _ := e.Store.Reevaluations("")
	out := []core.Reevaluation{}
	for i := len(list) - 1; i >= 0; i-- {
		if since == "" || list[i].CreatedAt >= since {
			out = append(out, list[i])
		}
	}
	return out
}

// recoverReevaluations, at the start, queues again the re-evaluations the restart cut.
func (e *Engine) recoverReevaluations() error {
	list, err := e.Store.Reevaluations(core.ReevalRunning)
	if err != nil {
		return err
	}
	for _, r := range list {
		r.Status = core.ReevalQueued
		if err := e.Store.Put(core.ReevaluationKind, r.ID, r); err != nil {
			return err
		}
	}
	return nil
}

// reevalTick, under mu, notices an account with the role coordination that came back by itself (the
// end of a pause, which has no event), then takes the oldest derived event whose wait is over: an
// account back is handled here (it only makes the reconciler look now); the others run in the
// background, one at a time.
func (e *Engine) reevalTick(ctx context.Context) {
	ready := 1
	if list, ok := e.coordinationAccounts(); ok {
		now := time.Now()
		for _, a := range list {
			// A pause for the limit of use ends by time, with no event.
			if t := parseStamp(a.CooldownUntil); t.IsZero() || !t.After(now) {
				ready = 2
			}
		}
	}
	if e.accountsSeen == 1 && ready == 2 {
		e.enqueueReeval(core.Reevaluation{Event: core.ReevalAccount, Text: "Uma conta com o papel Coordenação voltou a ficar disponível."})
	}
	e.accountsSeen = ready
	if e.reevalBusy {
		return
	}
	list, err := e.Store.Reevaluations(core.ReevalQueued)
	if err != nil || len(list) == 0 {
		return
	}
	now := reevalClock()
	for _, r := range list {
		if t := parseStamp(r.NotBefore); !t.IsZero() && t.After(now) {
			continue
		}
		if r.Event == core.ReevalAccount {
			// The reconciler of this same round opens the analyses of the stops that waited for an account;
			// the coordinations already queued take the account at once in coordTick.
			e.reconciled = time.Time{}
			e.finishReeval(r, nil)
			continue
		}
		r.Status = core.ReevalRunning
		if err := e.Store.Put(core.ReevaluationKind, r.ID, r); err != nil {
			return
		}
		e.reevalBusy = true
		e.wg.Add(1)
		go func(r core.Reevaluation) {
			defer e.wg.Done()
			results, err := e.runReeval(ctx, r)
			e.mu.Lock()
			e.reevalBusy = false
			e.mu.Unlock()
			if ctx.Err() != nil {
				// The controller is stopping: the start queues it again (recoverReevaluations).
				return
			}
			r.Results = results
			e.finishReeval(r, err)
		}(r)
		return
	}
}

// finishReeval records the end of r: done, or failed and queued again after a wait while its tries
// last.
func (e *Engine) finishReeval(r core.Reevaluation, err error) {
	if r.Results == nil {
		r.Results = []core.ReevalResult{}
	}
	if err != nil {
		r.Tries++
		r.Error = err.Error()
		if r.Tries >= reevalMaxTries {
			r.Status, r.FinishedAt = core.ReevalFailed, core.Now()
			e.Store.Event("", "reevaluation", fmt.Sprintf("A reavaliação das paradas depois de “%s” falhou %d vezes e parou: %s.", strings.TrimSuffix(r.Text, "."), r.Tries, strings.TrimSuffix(r.Error, ".")))
		} else {
			r.Status, r.NotBefore = core.ReevalQueued, reevalClock().Add(time.Duration(r.Tries)*reevalRetry).UTC().Format(time.RFC3339Nano)
		}
	} else {
		r.Status, r.FinishedAt, r.Error = core.ReevalDone, core.Now(), ""
		if msg := reevalSummary(r); msg != "" {
			e.Store.Event("", "reevaluation", msg)
		}
	}
	if err := e.Store.Put(core.ReevaluationKind, r.ID, r); err != nil {
		slog.Error("evento derivado não gravado", "id", r.ID, "erro", err)
	}
}

// reevalSummary is the system event of a re-evaluation that did something; empty when it found no
// stop to decide again.
func reevalSummary(r core.Reevaluation) string {
	acted, answered := 0, 0
	for _, x := range r.Results {
		if x.Acted {
			acted++
		}
		if x.Answered {
			answered++
		}
	}
	if len(r.Results) == 0 {
		return ""
	}
	msg := fmt.Sprintf("Reavaliação depois de “%s”: %s %s", strings.TrimSuffix(r.Text, "."), count(len(r.Results), "parada", "paradas"), plural(len(r.Results), "olhada", "olhadas"))
	if answered > 0 {
		msg += fmt.Sprintf(", %d %s por regra", answered, plural(answered, "respondida", "respondidas"))
	}
	if acted > 0 {
		msg += fmt.Sprintf(", %d com ação do coordenador", acted)
	}
	return msg + "."
}

// runReeval decides again the stops the derived event r affects, out of the engine lock.
func (e *Engine) runReeval(ctx context.Context, r core.Reevaluation) ([]core.ReevalResult, error) {
	switch r.Event {
	case core.ReevalPolicy, core.ReevalTrust:
		return e.reevalAnswers(ctx, r)
	case core.ReevalRegistry:
		return e.reevalRegistry(ctx, r)
	}
	return nil, nil
}

// reevalAnswers decides again, for an authorization or a level of trust that changed, every waiting
// stop of its scope with a current answer.
func (e *Engine) reevalAnswers(ctx context.Context, r core.Reevaluation) ([]core.ReevalResult, error) {
	var policy core.Policy
	if r.Event == core.ReevalPolicy {
		if err := e.Store.Get(core.PolicyKind, r.PolicyID, &policy); err != nil || !policy.Active() || !policy.Acts() {
			// Revoked meanwhile: nothing to decide again.
			return nil, nil
		}
	} else {
		var p core.Product
		if err := e.Store.Get("product", r.ProductID, &p); err != nil {
			return nil, nil
		}
		if p.Trust == nil || p.Trust.SetAt != r.TrustAt {
			// The level changed again: the later event decides.
			return nil, nil
		}
	}
	list, err := e.Store.Coordinations("", core.CoordDone)
	if err != nil {
		return nil, err
	}
	since := reevalClock().Add(-2 * core.ReevalMaxAge).UTC().Format(time.RFC3339Nano)
	results := []core.ReevalResult{}
	seen := map[string]bool{}
	for _, c := range list {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		// The newest coordination of each demand is the one of its stop of now.
		if seen[c.DemandID] || c.FinishedAt < since {
			continue
		}
		seen[c.DemandID] = true
		if c.FinishedAt >= r.CreatedAt {
			// Answered after the change: it was decided with it in force.
			continue
		}
		var d core.Demand
		if e.Store.Get("demand", c.DemandID, &d) != nil || c.Answer == nil {
			continue
		}
		if r.Event == core.ReevalPolicy && !policy.Covers(c.Situation, c.Answer.Recommendation.Action.Action, d.ProductID, d.Kind) {
			continue
		}
		if r.Event == core.ReevalTrust && d.ProductID != r.ProductID {
			continue
		}
		res, act, ok := e.reevalOne(c.ID, r)
		if !ok {
			continue
		}
		if act {
			e.actByPolicy(ctx, c.ID)
			res = e.reevalOutcome(res, c.ID)
		}
		results = append(results, res)
	}
	return results, nil
}

// reevalOutcome completes the result of a stop whose action ran (or was refused) in actByPolicy.
func (e *Engine) reevalOutcome(res core.ReevalResult, id string) core.ReevalResult {
	var c core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, id, &c) != nil || c.Autonomy == nil {
		return res
	}
	switch c.Autonomy.Status {
	case core.AutonomyActed:
		res.Acted, res.Text = true, "o coordenador aplicou sozinho: "+lowerFirst(c.Text)
	case core.AutonomySkipped:
		res.Text = "o coordenador não aplicou: " + strings.TrimSuffix(c.Autonomy.Reason, ".")
	}
	return res
}

// reevalBlocked is why the answer of c on d is not decided again (empty: it is): it must be the done
// analysis of the stop of now, nobody decided it, it recommends an action, the ladder did not take it
// out, nothing acted or waits to act on it, and it is at most core.ReevalMaxAge old. say: the reason is
// worth a result (the stop waits, and this is why nothing acts); otherwise the stop is no candidate. Under
// mu.
func (e *Engine) reevalBlocked(c core.CoordinationDoc, d core.Demand) (why string, say bool) {
	switch {
	case c.Status != core.CoordDone || c.Answer == nil || c.Outcome != nil || !core.Stopped(d) || e.currentStop(d.ID) != c.StopEventID:
		// No answer, a person decided, or the stop is over.
		return "fora", false
	case c.Situation.HumanOnly() || c.Answer.Recommendation.Action.Action == core.ActNone || c.Suppressed != "":
		return "sem ação", false
	case c.Autonomy != nil && c.Autonomy.Status != core.AutonomySkipped:
		return "já agiu", false
	case c.Refused != "":
		return "a escada da causa tirou a recomendação", true
	}
	if _, busy := e.active[d.ID]; busy {
		return "a demanda está em execução", true
	}
	if t := parseStamp(c.FinishedAt); t.IsZero() || reevalClock().Sub(t) > core.ReevalMaxAge {
		return fmt.Sprintf("a análise tem mais de %d h: a parada segue com uma pessoa, ou com uma análise nova", int(core.ReevalMaxAge.Hours())), true
	}
	return "", false
}

// reevalOne runs the acting decision again on the answer of coordination id for the derived event r,
// under mu and coordMu, with every check of a fresh answer (autonomy, then actByPolicy by the caller).
// The level of trust read is the one in force now: after a raise, the new one, so the guard of
// authorizeFull (the level unchanged since the decision) holds for this decision and still refuses an
// action decided before a later change. act: an action is pending. ok: the stop is a current one of the
// scope (a result to record); false for a stop left alone without a word (old, decided, ended).
func (e *Engine) reevalOne(id string, r core.Reevaluation) (res core.ReevalResult, act, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	var c core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, id, &c) != nil {
		return res, false, false
	}
	var d core.Demand
	if e.Store.Get("demand", c.DemandID, &d) != nil {
		return res, false, false
	}
	res = core.ReevalResult{DemandID: d.ID, CoordinationID: c.ID}
	if cur, found := e.CurrentCoordination(d); !found || cur.ID != c.ID {
		return res, false, false
	}
	if why, say := e.reevalBlocked(c, d); why != "" {
		res.Text = why
		return res, false, say
	}
	if reason := e.ladderRefusal(c, d, c.Answer); reason != "" {
		res.Text = "a escada da causa recusa a recomendação agora: " + strings.TrimSuffix(reason, ".")
		return res, false, true
	}
	before := ""
	if c.Autonomy != nil {
		before = c.Autonomy.Reason
	}
	c.Autonomy, c.WouldAct = nil, nil
	act = e.autonomy(&c, d)
	if c.Suppressed != "" {
		c.Text = ""
	}
	if c.Autonomy != nil {
		c.Autonomy.Reevaluation = r.ID
	}
	if err := e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
		res.Text = "a análise não pôde ser gravada"
		return res, false, true
	}
	switch {
	case act:
		res.Text = "o coordenador vai aplicar: " + lowerFirst(c.Text)
		e.Store.Event(d.ID, "coordination_reevaluated", fmt.Sprintf("Recomendação reavaliada depois de “%s”: o coordenador vai aplicar sozinho %s, com as mesmas conferências de uma resposta nova.", strings.TrimSuffix(r.Text, "."), lowerFirst(c.Text)))
	case c.Autonomy != nil && c.Autonomy.Reason != "":
		res.Text = "o coordenador não aplica: " + strings.TrimSuffix(c.Autonomy.Reason, ".")
		if c.Autonomy.Reason != before {
			e.Store.Event(d.ID, "coordination_reevaluated", fmt.Sprintf("Recomendação reavaliada depois de “%s”: %s.", strings.TrimSuffix(r.Text, "."), res.Text))
		}
	default:
		res.Text = "nada muda: a recomendação segue com uma pessoa"
	}
	return res, act, true
}

// reevalRegistry answers by rule the waiting stops of the product whose cause the registration just
// changed: a time limit raised (a check that ran out of time, or the stage), a shared resource declared or
// changed (the stops of the recurring cause its proposal answered). The answer then follows the path of
// any answer: the ladder, the authorizations, the level of trust.
func (e *Engine) reevalRegistry(ctx context.Context, r core.Reevaluation) ([]core.ReevalResult, error) {
	if !LoadSettings(e.Store, core.DefaultSettings).Shadow() {
		// The coordinator is off: the change stays in the registration; nobody answers the stops.
		return nil, nil
	}
	demands, err := e.Store.ProductDemands(r.ProductID)
	if err != nil {
		return nil, err
	}
	resourcePrints := e.resourcePrints(r)
	results := []core.ReevalResult{}
	for _, d0 := range demands {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		if !core.Stopped(d0) {
			continue
		}
		res, id, acts, ok := e.registryAnswer(d0.ID, r, resourcePrints)
		if !ok {
			continue
		}
		if acts {
			e.actByPolicy(ctx, id)
			res = e.reevalOutcome(res, id)
		}
		results = append(results, res)
	}
	return results, nil
}

// resourcePrints are the prints of the causes the shared resources of r answer: the recurring causes
// of the product whose proposal declared one of them.
func (e *Engine) resourcePrints(r core.Reevaluation) map[string]string {
	out := map[string]string{}
	if len(r.Resources) == 0 {
		return out
	}
	items, _ := e.Store.RecurringCauses(r.ProductID)
	for _, it := range items {
		var p core.RegistryProposal
		if it.ProposalID == "" || e.Store.Get(core.RegistryProposalKind, it.ProposalID, &p) != nil || p.Kind != core.ProposeSharedResource {
			continue
		}
		for _, c := range r.Resources {
			if core.ResourceKey(c.Resource) == p.Target {
				out[it.Print] = core.ResourceChangeText(c)
			}
		}
	}
	return out
}

// registryAnswer answers by rule the stop of now of the demand id when the change r of the registration
// is what stopped it, under mu: a check that ran out of time whose limit went up, the stage out of time
// whose limit went up (the demand still has the old limit), or the cause of a recurring item whose
// shared resource was declared. A stop a person decided, or where the ladder would refuse the answer, is
// left as it is. id is the coordination; acts, whether an action is pending.
func (e *Engine) registryAnswer(demandID string, r core.Reevaluation, resourcePrints map[string]string) (res core.ReevalResult, id string, acts, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if e.Store.Get("demand", demandID, &d) != nil || !core.Stopped(d) {
		return res, "", false, false
	}
	if _, busy := e.active[d.ID]; busy {
		return res, "", false, false
	}
	stop := e.currentStop(d.ID)
	s, _, found := e.CauseOf(d.ID, stop)
	if stop == 0 || !found {
		return res, "", false, false
	}
	if c, has := e.CurrentCoordination(d); has && (c.Outcome != nil || c.Rule == core.RuleRegistry) {
		// A person decided it, or the rule already answered it.
		return res, "", false, false
	}
	sit := core.Classify(d, "", nil)
	var p core.Product
	if e.Store.Get("product", d.ProductID, &p) != nil {
		return res, "", false, false
	}
	action, change, evidence := "", "", []string{}
	when := core.ShortMoment(parseStamp(r.CreatedAt))
	checks := core.PrintChecks(s.Print)
	for _, l := range r.Limits {
		switch {
		case l.Stage && sit == core.SitStageTimeout:
			evidence = append(evidence, fmt.Sprintf("cadastro: limite da etapa %d min", p.StageTimeoutMinutes), fmt.Sprintf("demanda: limite da etapa %d min", d.Product.StageTimeoutMinutes))
		case !l.Stage && sit == core.SitCheckTimeout && containsFold(checks, l.Check):
			mine := "não definido"
			if c, has := core.FindCheck(d.Product, l.Check); has {
				mine = fmt.Sprintf("%d s", core.CurrentLimit(c))
			}
			evidence = append(evidence, fmt.Sprintf("cadastro: limite da verificação %s %d s", l.Check, l.To), "demanda: limite da verificação "+l.Check+" "+mine)
		default:
			continue
		}
		action = core.ActApplyLimits
		if change != "" {
			change += "; "
		}
		change += core.LimitChangeText(l)
	}
	if action != "" && len(core.LimitChanges(d.Product, p)) == 0 {
		// The demand already has the limits of the registration.
		action = ""
	}
	if text, has := resourcePrints[s.Print.Hash]; action == "" && has && core.Contains(core.SituationActions(sit), core.ActResume) {
		action, change = core.ActResume, text
		evidence = append(evidence, "cadastro: "+text, "causa recorrente: "+s.Print.Text)
	}
	if action == "" {
		return res, "", false, false
	}
	change = fmt.Sprintf("%s em %s, por %s", change, when, r.By)
	answer := core.RegistryAnswer(d, sit, action, change, evidence)
	if err := core.ValidateCoordination(answer, sit, d.ID, 0); err != nil {
		slog.Warn("resposta por regra recusada", "demanda", d.ID, "erro", err)
		return res, "", false, false
	}
	res = core.ReevalResult{DemandID: d.ID}
	kind := e.stopKind(d.ID, stop)
	draft := core.CoordinationDoc{DemandID: d.ID, StopEventID: stop, StopKind: kind, Situation: sit}
	if reason := e.ladderRefusal(draft, d, answer); reason != "" {
		res.Text = "a escada da causa recusaria a resposta por regra: " + strings.TrimSuffix(reason, ".")
		return res, "", false, true
	}
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	open, err := e.Store.Coordinations(d.ID, core.CoordQueued, core.CoordRunning)
	if err != nil {
		return res, "", false, false
	}
	for _, c := range open {
		e.closeCoordination(&c, core.CoordSuperseded, "")
	}
	now := core.Now()
	c := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: stop, StopKind: kind, Situation: sit, CandidateSHA: d.CandidateSHA,
		Print: &s.Print, Occurrence: s.Occurrence, Status: core.CoordDone, Answer: answer, Rule: core.RuleRegistry, CreatedAt: now, StartedAt: now, FinishedAt: now}
	acts = e.recordAnswer(&c, d)
	res.CoordinationID, res.Answered = c.ID, true
	res.Text = "respondida por regra: " + lowerFirst(c.Text)
	if c.Text == "" {
		res.Text = "respondida por regra, sem recomendação"
	}
	return res, c.ID, acts, true
}
