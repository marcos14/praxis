package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// Facts enter the existing durable queue in the transaction of their source.
// They invalidate diagnoses and request new analysis; they never execute an old
// recommendation merely because permission changed.
var reevalClock = time.Now

const factContract = "stop-facts-v1"

var errFactActionRunning = errors.New("ação já admitida ainda em andamento")
var errFactOverflow = errors.New("há muitos fatos posteriores ao diagnóstico; solicite uma nova análise da parada")

func (e *Engine) recommendationFactBoundary(c core.CoordinationDoc, d core.Demand) (int64, error) {
	if c.InvalidatedBy != "" || c.ActionClaim != "" {
		return 0, store.ErrFactClaim
	}
	facts, boundary, err := e.Store.FactsAfterCoordination(c, d)
	if err != nil {
		return 0, err
	}
	if len(facts) > store.ReevaluationResults {
		return 0, errFactOverflow
	}
	var ledger core.CauseLedger
	err = e.Store.Get(core.LedgerKind, d.ID, &ledger)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	cause, has := ledger.StopOf(c.StopEventID)
	if !has && c.Print != nil {
		cause.Print = *c.Print
		has = true
	}
	if !has {
		cause, err = e.Store.StopFactsForReevaluation(d.ID, c.StopEventID)
		if err != nil {
			return 0, err
		}
		has = true
	}
	for _, r := range facts {
		if r.EventBoundary < c.StopEventID && r.Event != core.ReevalAccount || r.StopEventID != 0 && r.StopEventID != c.StopEventID {
			continue
		}
		if r.SourceKind != "" && r.SourceKind != "fact_contract" {
			var raw json.RawMessage
			err = e.Store.Get(r.SourceKind, r.SourceID, &raw)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return 0, err
			}
		}
		if e.factAffects(r, d, c, c.Situation, cause, has) {
			return 0, store.ErrFactClaim
		}
	}
	return boundary, nil
}

func (e *Engine) claimRecommendation(c core.CoordinationDoc, d core.Demand) (func(), error) {
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	boundary, err := e.recommendationFactBoundary(c, d)
	if err != nil {
		return nil, err
	}
	claim, err := e.Store.ClaimCoordination(c, boundary)
	if err != nil {
		return nil, err
	}
	return func() {
		e.coordMu.Lock()
		defer e.coordMu.Unlock()
		if err := e.Store.FinishCoordinationClaim(c.ID, claim); err != nil {
			slog.Error("fim da ação admitida não gravado", "erro", err)
		}
	}, nil
}

func (e *Engine) enqueueReeval(r core.Reevaluation) {
	if err := e.Store.EnqueueReevaluation(r); err != nil {
		slog.Error("fato não gravado", "erro", err)
	}
}

// Compatibility notifications enrich an already durable fact; they cannot lose
// it and never create another event for the same save.
func (e *Engine) PolicyChanged(p core.Policy, by string) {
	e.Store.AnnotateReevaluation(core.PolicyKind, p.ID, by, "")
}
func (e *Engine) TrustChanged(p core.Product, by string) {
	e.Store.AnnotateReevaluation("product", p.ID, by, "")
}
func (e *Engine) AccountBack(text, by string) {
	e.enqueueReeval(core.Reevaluation{Event: core.ReevalAccount, Text: text, By: by})
}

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

func (e *Engine) recoverReevaluations() error {
	if err := e.Store.RecoverCoordinationClaims(); err != nil {
		return err
	}
	list, err := e.Store.Reevaluations(core.ReevalRunning)
	if err != nil {
		return err
	}
	for _, r := range list {
		r.Status = core.ReevalQueued
		if err = e.Store.Put(core.ReevaluationKind, r.ID, r); err != nil {
			return err
		}
	}
	return e.Store.PlatformFacts(factContract)
}

// One bounded page per tick, under the controller's mutation lock. Only small
// persisted documents are read; no filesystem, Git, network or model runs here.
func (e *Engine) reevalTick(ctx context.Context) {
	if e.drain != nil || !LoadSettings(e.Store, core.DefaultSettings).Shadow() {
		return
	}
	r, err := e.Store.NextReevaluation(reevalClock())
	if err != nil {
		return
	}
	if r.SourceKind == core.QuestionKind {
		var q core.QuestionDoc
		if e.Store.Get(core.QuestionKind, r.SourceID, &q) == nil && q.Ask != nil {
			e.recurringAnswered(q, q.Ask.RepliedBy)
		}
	}
	if r.SourceKind != "" && r.SourceKind != "fact_contract" {
		var raw json.RawMessage
		err = e.Store.Get(r.SourceKind, r.SourceID, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			r.Status, r.FinishedAt = core.ReevalDone, core.Now()
			_ = e.Store.Put(core.ReevaluationKind, r.ID, r)
			return
		}
		if err != nil {
			e.retryFact(r, err)
			return
		}
	}
	if r.Boundary == 0 {
		if err = e.Store.InitReevaluation(&r); err != nil {
			e.retryFact(r, err)
			return
		}
	}
	page, err := e.Store.ReevaluationCandidates(r)
	if err != nil {
		e.retryFact(r, err)
		return
	}
	for _, item := range page {
		if ctx.Err() != nil {
			return
		}
		if _, busy := e.active[item.ID]; busy {
			r.NotBefore = reevalClock().Add(time.Minute).UTC().Format(time.RFC3339Nano)
			_ = e.Store.Put(core.ReevaluationKind, r.ID, r)
			return
		}
		e.coordMu.Lock()
		fresh, stale, err := e.freshFactAnalysis(r, item.ID)
		if err != nil {
			e.coordMu.Unlock()
			e.retryFact(r, err)
			return
		}
		r.Cursor, r.Processed = item.Sequence, r.Processed+1
		if fresh != nil {
			r.Opened++
			result := core.ReevalResult{DemandID: item.ID, CoordinationID: fresh.ID, Text: "diagnóstico anterior invalidado; nova análise agendada com os fatos atuais"}
			if len(r.Results) < store.ReevaluationResults {
				r.Results = append(r.Results, result)
			} else {
				r.ResultsTruncated = true
			}
		}
		err = e.Store.CommitReevaluation(r, stale, fresh)
		e.coordMu.Unlock()
		if err != nil {
			e.retryFact(r, err)
			return
		}
	}
	if len(page) < store.ReevaluationBatch {
		r.Cursor, r.Status, r.FinishedAt = r.Boundary, core.ReevalDone, core.Now()
	}
	_ = e.Store.Put(core.ReevaluationKind, r.ID, r)
}

func (e *Engine) retryFact(r core.Reevaluation, err error) {
	// Reload the last committed cursor: a failed transaction did not acknowledge
	// the in-memory candidate, and saving it here would silently lose that stop.
	var saved core.Reevaluation
	if e.Store.Get(core.ReevaluationKind, r.ID, &saved) != nil {
		return
	}
	r = saved
	r.Error = "não foi possível reconstruir os fatos; a fila tentará novamente"
	if !errors.Is(err, errFactActionRunning) {
		r.Tries++
	}
	r.NotBefore = reevalClock().Add(time.Minute).UTC().Format(time.RFC3339Nano)
	if r.Tries >= 3 {
		r.Status = core.ReevalFailed
		r.FinishedAt = core.Now()
	}
	_ = e.Store.Put(core.ReevaluationKind, r.ID, r)
}

func (e *Engine) freshFactAnalysis(r core.Reevaluation, id string) (*core.CoordinationDoc, []core.CoordinationDoc, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return nil, nil, err
	}
	stop, err := e.Store.LastEventID(d.ID, core.StopKinds...)
	if err != nil {
		return nil, nil, err
	}
	if !core.Stopped(d) || core.Manual(d) || stop == 0 || stop > r.EventBoundary || r.StopEventID != 0 && stop != r.StopEventID || r.CandidateSHA != "" && r.CandidateSHA != d.CandidateSHA {
		return nil, nil, nil
	}
	sit := core.Classify(d, "", nil)
	if !sit.Coordinated() || sit.HumanOnly() {
		return nil, nil, nil
	}
	c, err := e.Store.CurrentStopCoordination(id, stop)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	if c.ActionClaim != "" && c.ActionFinishedAt == "" {
		return nil, nil, errFactActionRunning
	}
	if c.ID != "" && (c.Outcome != nil || c.CandidateSHA != d.CandidateSHA || c.Reevaluation == r.ID) {
		return nil, nil, nil
	}
	// An analysis created after this fact already reconstructs its current inputs.
	if r.Event != core.ReevalAccount && c.ID != "" && c.InvalidatedBy == "" {
		after, err := e.Store.CoordinationAfterFact(c.ID, r.ID)
		if err != nil {
			return nil, nil, err
		}
		if after {
			return nil, nil, nil
		}
	}
	var ledger core.CauseLedger
	err = e.Store.Get(core.LedgerKind, d.ID, &ledger)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	cause, hasCause := ledger.StopOf(stop)
	if !hasCause {
		cause, err = e.Store.StopFactsForReevaluation(d.ID, stop)
		if err != nil {
			return nil, nil, err
		}
		hasCause = true
		if c.Print != nil {
			cause.Print = *c.Print
			cause.Occurrence = c.Occurrence
		}
	}
	if !e.factAffects(r, d, c, sit, cause, hasCause) {
		return nil, nil, nil
	}
	pending := 0
	if d.Preexisting != nil {
		for _, it := range d.Preexisting.Items {
			if it.Decision == "" {
				pending++
			}
		}
	}
	if sit == core.SitUnverifiable {
		pending = len(core.PendingUnverifiable(d))
	}
	fresh := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: stop, StopKind: e.stopKind(d.ID, stop), Situation: sit, Pending: pending, CandidateSHA: d.CandidateSHA, Status: core.CoordQueued, CreatedAt: core.Now(), Waited: true, Reevaluation: r.ID}
	if c.Notice != nil {
		notice := *c.Notice
		if notice.Since == "" {
			notice.Since = c.CreatedAt
		}
		fresh.Notice = &notice
	}
	if hasCause {
		fresh.Print, fresh.Occurrence = &cause.Print, cause.Occurrence
	}
	stale := []core.CoordinationDoc{}
	if c.ID != "" {
		stale = append(stale, c)
	}
	return &fresh, stale, nil
}

func (e *Engine) factAffects(r core.Reevaluation, d core.Demand, c core.CoordinationDoc, sit core.Situation, cause core.LedgerStop, hasCause bool) bool {
	switch r.Event {
	case core.ReevalPolicy:
		var p core.Policy
		if e.Store.Get(core.PolicyKind, r.PolicyID, &p) != nil {
			return false
		}
		return p.Covers(sit, p.Action, d.ProductID, d.Kind)
	case core.ReevalTrust:
		return d.ProductID == r.ProductID
	case core.ReevalRegistry:
		if r.General {
			return true
		}
		for _, l := range r.Limits {
			if l.Stage && sit == core.SitStageTimeout || !l.Stage && hasCause && containsFold(core.PrintChecks(cause.Print), l.Check) {
				return true
			}
		}
		return len(r.Resources) > 0 && hasCause && e.resourceFactMatches(d, cause, r)
	case core.ReevalAccount:
		if r.SourceID != "" {
			var a core.Agent
			if e.Store.Get("agent", r.SourceID, &a) != nil || !a.Enabled || a.CredentialID == "" || a.Quarantine != nil || !core.Contains(stagesOf(a.Roles), string(core.Coordination)) {
				return false
			}
			if t := parseStamp(a.CooldownUntil); t.After(reevalClock()) {
				return false
			}
		}
		return c.ID == "" || c.Status == core.CoordFailed || c.Status == core.CoordSuperseded
	case core.ReevalProof:
		var p core.ProofDoc
		return e.Store.Get(core.ProofKind, r.SourceID, &p) == nil && p.Status == core.ProofDone && p.DemandID == d.ID && p.StopEventID == e.currentStop(d.ID) && p.TargetSHA == d.TargetSHA
	case core.ReevalIncident:
		var it core.RecurringCause
		return hasCause && e.Store.Get(core.RecurringKind, r.SourceID, &it) == nil && it.MatchesStop(cause)
	case core.ReevalDecision:
		if r.SourceKind == core.QuestionKind {
			var q core.QuestionDoc
			if e.Store.Get(core.QuestionKind, r.SourceID, &q) != nil || q.Ask == nil || q.Ask.Reply == "" || q.DemandID == d.ID {
				return false
			}
			items, _ := e.Store.RecurringCauses(d.ProductID)
			for _, it := range items {
				if it.Question != nil && it.Question.QuestionID == q.ID && it.Question.At == q.Ask.At && hasCause && it.UnambiguousStop(cause) {
					return true
				}
			}
			return false
		}
		var x core.PreexistingDecision
		if e.Store.Get(core.PreexistingDecisionKind, r.SourceID, &x) != nil || x.ProductID != d.ProductID || x.Kind != d.Kind {
			return false
		}
		if x.Scope == "demand" {
			return x.DemandID == d.ID && x.ItemFingerprint == core.PreexistingItemFingerprint(d, x.Item)
		}
		for _, component := range cause.Components {
			if component.ID == x.Component.ID {
				return true
			}
		}
		if d.Preexisting != nil {
			for _, it := range d.Preexisting.Items {
				if core.Contains(it.Cases, x.Component.CaseID) && core.Contains(it.Checks, x.Component.Check) {
					return true
				}
			}
		}
		return false
	case core.ReevalHealth:
		var job core.HealthJob
		if e.Store.Get(core.HealthKind, r.SourceID, &job) != nil || job.ProductID != d.ProductID {
			return false
		}
		var p core.Product
		if e.Store.Get("product", d.ProductID, &p) != nil {
			return false
		}
		if job.MeasurementProposalID != "" {
			var proposal core.RegistryProposal
			if e.Store.Get(core.RegistryProposalKind, job.MeasurementProposalID, &proposal) != nil || proposal.Kind != core.ProposeCheckMeasurement || proposal.MeasurementJobID != job.ID || proposal.ProductID != p.ID || proposal.Status != core.ProposalApplied || proposal.Seconds <= proposal.Current {
				return false
			}
			check, ok := core.FindCheck(p, proposal.Check)
			if !ok || core.CurrentLimit(check) != proposal.Current {
				return false
			}
			p.Checks = append([]core.Check(nil), baselinePrefix(p.Checks, []string{proposal.Check})...)
			for i := range p.Checks {
				if p.Checks[i].Name == proposal.Check {
					p.Checks[i].TimeoutSeconds = proposal.Seconds
				}
			}
		}
		if healthConfiguration(p) != job.Configuration || p.TestEnvironmentRevision != job.Product.TestEnvironmentRevision {
			return false
		}
		if job.DemandID == d.ID {
			return true
		}
		if !hasCause {
			return false
		}
		if len(cause.Components) == 0 {
			for _, check := range job.Product.Checks {
				if containsFold(core.PrintChecks(cause.Print), check.Name) {
					return true
				}
			}
		}
		for _, component := range cause.Components {
			for _, check := range job.Product.Checks {
				if check.Name == component.Check {
					return true
				}
			}
		}
		return false
	case core.ReevalPlatform:
		return true
	}
	return false
}

func (e *Engine) resourceFactMatches(d core.Demand, cause core.LedgerStop, r core.Reevaluation) bool {
	items, _ := e.Store.RecurringCauses(d.ProductID)
	for _, it := range items {
		if !it.MatchesStop(cause) || it.ProposalID == "" {
			continue
		}
		var p core.RegistryProposal
		if e.Store.Get(core.RegistryProposalKind, it.ProposalID, &p) != nil || p.Kind != core.ProposeSharedResource {
			continue
		}
		for _, change := range r.Resources {
			if core.ResourceKey(change.Resource) == p.Target {
				return true
			}
		}
	}
	return false
}

// A new deterministic answer uses the current snapshot/registration or an exact
// currently applicable decision. The old answer is never consulted.
func (e *Engine) factRule(c core.CoordinationDoc, d core.Demand) (*core.CoordinationAnswer, string) {
	var r core.Reevaluation
	if c.Reevaluation == "" || e.Store.Get(core.ReevaluationKind, c.Reevaluation, &r) != nil {
		return nil, ""
	}
	if r.Event == core.ReevalRegistry {
		if r.SourceKind != "product" || r.SourceID != d.ProductID || len(r.Limits) == 0 || !e.Store.ReevaluationSourceMatches(r) {
			return nil, ""
		}
		var p core.Product
		if e.Store.Get("product", d.ProductID, &p) != nil {
			return nil, ""
		}
		changes := []string{}
		evidence := []string{}
		limits, _ := core.RegistryChanges(d.Product, p)
		for _, l := range limits {
			causal := false
			var observed core.LimitChange
			for _, changed := range r.Limits {
				if changed.To > changed.From && changed.To == l.To && changed.Stage == l.Stage && (l.Stage || strings.EqualFold(changed.Check, l.Check)) {
					causal = true
					observed = changed
					break
				}
			}
			if !causal {
				continue
			}
			if l.Stage && c.Situation == core.SitStageTimeout || !l.Stage && c.Situation == core.SitCheckTimeout && c.Print != nil && containsFold(core.PrintChecks(*c.Print), l.Check) {
				changes = append(changes, core.LimitChangeText(observed))
				unit, target := "s", "verificação "+l.Check
				if l.Stage {
					unit, target = "min", "etapa"
				}
				evidence = append(evidence, "alteração do cadastro: "+core.LimitChangeText(observed), fmt.Sprintf("limite da %s: demanda congelada %d %s; cadastro atual %d %s", target, l.From, unit, l.To, unit))
			}
		}
		if len(changes) > 0 {
			return core.RegistryAnswer(d, c.Situation, core.ActApplyLimits, strings.Join(changes, "; ")+" em "+core.ShortMoment(parseStamp(r.CreatedAt))+" (cadastro atual; por "+r.By+")", evidence), core.RuleRegistry
		}
	}
	if r.Event == core.ReevalProof || r.Event == core.ReevalDecision && r.SourceKind != core.QuestionKind {
		if a, ok := e.exactDecisionAnswer(d, c.Situation); ok {
			return a, core.RuleProof
		}
	}
	return nil, ""
}

// Admission is separate from invalidation: no account or an hourly ceiling can
// leave an obsolete answer executable or discard cards beyond the first page.
func (e *Engine) admitFactAnalysis(c *core.CoordinationDoc, set core.Settings) bool {
	if c.Reevaluation == "" || c.AdmittedAt != "" {
		return true
	}
	now := time.Now()
	day := core.InZone(now)
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location()).UTC().Format(time.RFC3339Nano)
	perDemand, perHour, _ := set.CoordinatorCeilings()
	if n, err := e.Store.CoordinationsSince(start, c.DemandID); err != nil || n >= perDemand {
		return false
	}
	if n, err := e.Store.CoordinationsSince(now.Add(-time.Hour).UTC().Format(time.RFC3339Nano), ""); err != nil || n >= perHour {
		return false
	}
	c.AdmittedAt = core.Now()
	return e.Store.Put(core.CoordinationKind, c.ID, *c) == nil
}

func (e *Engine) answerFactRule(ctx context.Context, c core.CoordinationDoc) bool {
	if c.Reevaluation == "" {
		return false
	}
	var d core.Demand
	if e.Store.Get("demand", c.DemandID, &d) != nil {
		return false
	}
	a, rule := e.factRule(c, d)
	if a == nil {
		return false
	}
	if err := core.ValidateCoordination(a, c.Situation, d.ID, c.Pending); err != nil {
		return false
	}
	c.Answer, c.Rule, c.Status, c.StartedAt, c.FinishedAt = a, rule, core.CoordDone, core.Now(), core.Now()
	e.coordMu.Lock()
	acts := e.recordAnswer(&c, d)
	e.coordMu.Unlock()
	if acts {
		e.wg.Add(1)
		go func() { defer e.wg.Done(); e.actByPolicy(ctx, c.ID) }()
	}
	return true
}
