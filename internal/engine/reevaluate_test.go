package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func factTick(e *Engine) { e.mu.Lock(); defer e.mu.Unlock(); e.reevalTick(context.Background()) }

func TestFactsVisitAllOldStopsWithDurableCursor(t *testing.T) {
	s := coordFixture(t)
	p := s.d.Product
	p.ID = "many"
	if err := s.e.Store.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour).UTC().Format(time.RFC3339Nano)
	const total = 70
	for i := 0; i < total; i++ {
		d := another(s, &p)
		d.ID = fmt.Sprintf("old-%03d", i)
		d.Status = "failed"
		d.Error = "limite de tempo da etapa esgotado"
		_ = s.e.Store.Put("demand", d.ID, d)
		stop, err := s.e.Store.EventID(d.ID, "error", d.Error)
		if err != nil {
			t.Fatal(err)
		}
		c := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: stop, StopKind: "error", Situation: core.SitStageTimeout, CandidateSHA: d.CandidateSHA, Status: core.CoordDone, CreatedAt: old, FinishedAt: old}
		_ = s.e.Store.Put(core.CoordinationKind, c.ID, c)
	}
	s.e.enqueueReeval(core.Reevaluation{Event: core.ReevalPlatform, ProductID: p.ID, Text: "Contrato novo"})
	r := s.e.Reevaluations("")[0]
	factTick(s.e)
	_ = s.e.Store.Get(core.ReevaluationKind, r.ID, &r)
	if r.Processed != store.ReevaluationBatch || r.Status != core.ReevalQueued {
		t.Fatalf("%+v", r)
	}
	// Recovery resumes the persisted cursor; no analysis is run by the fact worker.
	r.Status = core.ReevalRunning
	_ = s.e.Store.Put(core.ReevaluationKind, r.ID, r)
	if err := s.e.recoverReevaluations(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		factTick(s.e)
	}
	_ = s.e.Store.Get(core.ReevaluationKind, r.ID, &r)
	if r.Status != core.ReevalDone || r.Processed != total || r.Opened != total || len(r.Results) != store.ReevaluationResults || !r.ResultsTruncated {
		t.Fatalf("%+v", r)
	}
	var count int
	err := s.e.Store.DB.QueryRow("SELECT COUNT(*) FROM documents WHERE kind=? AND json_extract(body,'$.reevaluation')=?", core.CoordinationKind, r.ID).Scan(&count)
	if err != nil || count != total {
		t.Fatal(count, err)
	}
	if s.run.calls() != 0 {
		t.Fatal("fact worker spent on harness")
	}
	// An acknowledged fact never creates a second analysis after restart.
	if err = s.e.recoverReevaluations(); err != nil {
		t.Fatal(err)
	}
	factTick(s.e)
	_ = s.e.Store.DB.QueryRow("SELECT COUNT(*) FROM documents WHERE kind=? AND json_extract(body,'$.reevaluation')=?", core.CoordinationKind, r.ID).Scan(&count)
	if count != total {
		t.Fatal(count)
	}
}

func TestNewFactBlocksOldRecommendationBeforeTick(t *testing.T) {
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	var p core.Product
	_ = s.e.Store.Get("product", s.d.ProductID, &p)
	p.RunnerImage = "other-image"
	if err := s.e.Store.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	// Backoff is scheduling, never a postponement of a fact's validity.
	r := s.e.Reevaluations("")[0]
	r.NotBefore = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	_ = s.e.Store.Put(core.ReevaluationKind, r.ID, r)
	if _, err := s.e.readyRecommendation(s.d.ID, c.ID); err == nil {
		t.Fatal("old response remained applicable before tick")
	}
	if _, err := s.e.claimRecommendation(c, load(t, s.e, s.d.ID)); err == nil {
		t.Fatal("claim ignored new fact")
	}
	if got := load(t, s.e, s.d.ID); got.Status != "failed" {
		t.Fatal(got.Status)
	}
}

func TestFactClaimWaitsForStartedActionAndNeverReplays(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	d := load(t, s.e, s.d.ID)
	finish, err := s.e.claimRecommendation(c, d)
	if err != nil {
		t.Fatal(err)
	}
	s.e.enqueueReeval(core.Reevaluation{Event: core.ReevalPlatform, ProductID: d.ProductID})
	r := s.e.Reevaluations("")[0]
	factTick(s.e)
	_ = s.e.Store.Get(core.ReevaluationKind, r.ID, &r)
	if r.Cursor != 0 || r.Opened != 0 {
		t.Fatal("fact overtook running action", r)
	}
	finish()
	if _, err = s.e.claimRecommendation(c, d); err == nil {
		t.Fatal("action replayed")
	}
	r.NotBefore = ""
	_ = s.e.Store.Put(core.ReevaluationKind, r.ID, r)
	factTick(s.e)
	_ = s.e.Store.Get(core.ReevaluationKind, r.ID, &r)
	if r.Opened != 1 {
		t.Fatalf("later fact lost: %+v", r)
	}
}

func TestAccountFactWakesFailureCreatedDuringCooldown(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	a := s.coord
	a.CooldownUntil = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	_ = s.e.Store.Put("agent", a.ID, a)
	d := another(s, nil)
	d.Status = "failed"
	d.Error = "limite de tempo da etapa esgotado"
	_ = s.e.Store.Put("demand", d.ID, d)
	stop, _ := s.e.Store.EventID(d.ID, "error", d.Error)
	c := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: stop, Status: core.CoordFailed, CreatedAt: core.Now(), CandidateSHA: d.CandidateSHA}
	_ = s.e.Store.Put(core.CoordinationKind, c.ID, c)
	prior := reevalClock
	reevalClock = func() time.Time { return time.Now().Add(2 * time.Hour) }
	defer func() { reevalClock = prior }()
	factTick(s.e)
	got, _ := s.e.CurrentCoordination(d)
	if got.ID == c.ID || got.Status != core.CoordQueued || got.Reevaluation == "" {
		t.Fatalf("%+v", got)
	}
}

func TestFactsRespectOffManualDecidedAndChangedStops(t *testing.T) {
	for _, kind := range []string{"off", "manual", "decided", "new-stop"} {
		t.Run(kind, func(t *testing.T) {
			s := coordFixture(t)
			tick(s.e)
			c := coordinations(t, s.e, s.d.ID)[0]
			d := load(t, s.e, s.d.ID)
			s.e.enqueueReeval(core.Reevaluation{Event: core.ReevalPlatform, ProductID: d.ProductID})
			r := s.e.Reevaluations("")[0]
			switch kind {
			case "off":
				set := LoadSettings(s.e.Store, core.DefaultSettings)
				set.CoordinatorMode = core.CoordinatorOff
				_ = s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
			case "manual":
				d.Moves = []core.ManualMove{{To: core.MoveTesting, By: "Ana"}}
				_ = s.e.Store.Put("demand", d.ID, d)
			case "decided":
				c.Outcome = &core.CoordinationOutcome{DecidedBy: "Ana", Declined: true}
				_ = s.e.Store.Put(core.CoordinationKind, c.ID, c)
			case "new-stop":
				_, _ = s.e.Store.EventID(d.ID, "error", d.Error)
			}
			factTick(s.e)
			_ = s.e.Store.Get(core.ReevaluationKind, r.ID, &r)
			if r.Opened != 0 {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestMeasurementFactUsesAuthorizedBudgetWithoutRecovery(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	var p core.Product
	_ = s.e.Store.Get("product", s.d.ProductID, &p)
	proposal := core.RegistryProposal{ID: "measure", ProductID: p.ID, Kind: core.ProposeCheckMeasurement, Check: p.Checks[0].Name, Current: core.CurrentLimit(p.Checks[0]), Seconds: core.CurrentLimit(p.Checks[0]) + 60, Status: core.ProposalApplied, MeasurementJobID: "health-measure"}
	_ = s.e.Store.Put(core.RegistryProposalKind, proposal.ID, proposal)
	p.Checks = append([]core.Check(nil), baselinePrefix(p.Checks, []string{proposal.Check})...)
	p.Checks[len(p.Checks)-1].TimeoutSeconds = proposal.Seconds
	job := core.HealthJob{ID: proposal.MeasurementJobID, RunID: proposal.MeasurementJobID, ProductID: p.ID, DemandID: s.d.ID, Product: p, Configuration: healthConfiguration(p), Status: "complete", Result: "positive", FinishedAt: core.Now(), MeasurementProposalID: proposal.ID}
	if err := s.e.Store.Put(core.HealthKind, job.ID, job); err != nil {
		t.Fatal(err)
	}
	r := s.e.Reevaluations("")[0]
	factTick(s.e)
	_ = s.e.Store.Get(core.ReevaluationKind, r.ID, &r)
	if r.Opened != 1 {
		t.Fatalf("authorized measurement ignored: %+v", r)
	}
	c, _ := s.e.CurrentCoordination(load(t, s.e, s.d.ID))
	if c.Rule != "" || c.Answer != nil || load(t, s.e, s.d.ID).Status != "failed" {
		t.Fatalf("measurement became recovery or approval: %+v", c)
	}
}

func TestIrrelevantFactsOverflowAsksForFreshAnalysis(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	c := coordinations(t, s.e, s.d.ID)[0]
	for i := 0; i < 65; i++ {
		p := core.Policy{ID: core.ID(), Situation: core.SitInfra, Action: core.ActResume, Mode: core.PolicyAlways, Enabled: true}
		_ = s.e.Store.Put(core.PolicyKind, p.ID, p)
	}
	if _, err := s.e.readyRecommendation(s.d.ID, c.ID); err != errFactOverflow {
		t.Fatalf("%v", err)
	}
}

func TestAbsentSourceDoesNotBlockNextFact(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	s.e.enqueueReeval(core.Reevaluation{Event: core.ReevalDecision, SourceKind: core.QuestionKind, SourceID: "deleted", ProductID: s.d.ProductID})
	s.e.enqueueReeval(core.Reevaluation{Event: core.ReevalPlatform, ProductID: s.d.ProductID})
	factTick(s.e)
	factTick(s.e)
	list := s.e.Reevaluations("")
	if list[0].Opened != 1 || list[1].Status != core.ReevalDone {
		t.Fatalf("%+v", list)
	}
}

func TestFactAdmissionCountsStartRatherThanQueuedAge(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	set := LoadSettings(s.e.Store, core.DefaultSettings)
	set.CoordinatorPerHour = 2
	set.CoordinatorPerDemand = 100
	old := time.Now().Add(-72 * time.Hour).UTC().Format(time.RFC3339Nano)
	queued := []core.CoordinationDoc{}
	for i := 0; i < 3; i++ {
		c := core.CoordinationDoc{ID: core.ID(), DemandID: fmt.Sprintf("waiting-%d", i), Status: core.CoordQueued, CreatedAt: old, Reevaluation: "fact"}
		_ = s.e.Store.Put(core.CoordinationKind, c.ID, c)
		queued = append(queued, c)
	}
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	if n, _ := s.e.Store.CoordinationsSince(since, ""); n != 1 {
		t.Fatal("waiting charged", n)
	}
	if !s.e.admitFactAnalysis(&queued[0], set) {
		t.Fatal("first admission refused")
	}
	if n, _ := s.e.Store.CoordinationsSince(since, ""); n != 2 {
		t.Fatal("old queued start escaped ceiling", n)
	}
	if s.e.admitFactAnalysis(&queued[1], set) {
		t.Fatal("hourly ceiling bypassed")
	}
	if queued[1].AdmittedAt != "" {
		t.Fatal("refused start charged")
	}
}

func TestIncidentFactReanalysesWithoutClearingAnotherComponent(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	d := load(t, s.e, s.d.ID)
	stop := s.e.currentStop(d.ID)
	var ledger core.CauseLedger
	_ = s.e.Store.Get(core.LedgerKind, d.ID, &ledger)
	for i := range ledger.Stops {
		if ledger.Stops[i].EventID == stop {
			ledger.Stops[i].ComponentVersion = core.IncidentContract
			ledger.Stops[i].Components = []core.CauseComponent{{ID: "A", Check: "unit"}, {ID: "B", Check: "browser"}}
		}
	}
	_ = s.e.Store.Put(core.LedgerKind, d.ID, ledger)
	it := core.RecurringCause{ID: "incident-A", ProductID: d.ProductID, Version: core.IncidentContract, Status: core.RecurringResolved, Component: &core.CauseComponent{ID: "A", Check: "unit"}, Recovery: &core.IncidentRecovery{Evidence: &core.IncidentEvidence{RunID: "canonical"}}}
	_ = s.e.Store.Put(core.RecurringKind, it.ID, it)
	factTick(s.e)
	c, _ := s.e.CurrentCoordination(d)
	if c.Reevaluation == "" || c.Answer != nil || c.Status != core.CoordQueued {
		t.Fatalf("%+v", c)
	}
	current := load(t, s.e, d.ID)
	if current.Status != "failed" || current.TestedSHA != d.TestedSHA || core.CaseDigest(current.ExecutionBudget) != core.CaseDigest(d.ExecutionBudget) {
		t.Fatal("incident granted approval or reset budget")
	}
	_ = s.e.Store.Get(core.LedgerKind, d.ID, &ledger)
	cause, _ := ledger.StopOf(stop)
	if len(cause.Components) != 2 || cause.Components[1].ID != "B" {
		t.Fatal("other failure hidden")
	}
}

func TestRegistryFactDoesNotPromoteAnOldSnapshotDifference(t *testing.T) {
	for _, change := range []string{"route", "environment"} {
		t.Run(change, func(t *testing.T) {
			s := coordFixture(t)
			s.run.answer = recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActNone})
			tick(s.e)
			var p core.Product
			_ = s.e.Store.Get("product", s.d.ProductID, &p)
			if p.StageTimeoutMinutes != 120 || s.d.Product.StageTimeoutMinutes != 5 {
				t.Fatal("fixture must retain an older frozen limit")
			}
			switch change {
			case "route":
				p.Routes = map[core.Stage][]core.RouteRung{core.Development: {{Harness: "claude"}}}
			case "environment":
				p.RunnerImage = "changed-runner"
			}
			if err := s.e.Store.Put("product", p.ID, p); err != nil {
				t.Fatal(err)
			}
			r := s.e.Reevaluations("")[0]
			if len(r.Limits) != 0 || !r.General {
				t.Fatalf("%+v", r)
			}
			tick(s.e)
			c, _ := s.e.CurrentCoordination(load(t, s.e, s.d.ID))
			if c.Rule != "" || c.Status != core.CoordDone || s.run.calls() != 2 || c.Answer == nil || c.Answer.Recommendation.Action.Action != core.ActNone {
				t.Fatalf("old limit difference became automatic evidence: %+v calls=%d", c, s.run.calls())
			}
			if d := load(t, s.e, s.d.ID); d.Status != "failed" || d.Product.StageTimeoutMinutes != 5 {
				t.Fatal("unrelated fact changed snapshot", d.Status, d.Product.StageTimeoutMinutes)
			}
		})
	}
}

func TestRegistryLimitRuleRequiresItsOwnCurrentFact(t *testing.T) {
	for _, change := range []string{"current", "reduced", "environment", "legacy", "aba"} {
		t.Run(change, func(t *testing.T) {
			s := coordFixture(t)
			tick(s.e)
			var p core.Product
			_ = s.e.Store.Get("product", s.d.ProductID, &p)
			p.StageTimeoutMinutes = 150
			_ = s.e.Store.Put("product", p.ID, p)
			r := s.e.Reevaluations("")[0]
			switch change {
			case "reduced":
				p.StageTimeoutMinutes = 130
				_ = s.e.Store.Put("product", p.ID, p)
			case "environment":
				p.RunnerImage = "other"
				_ = s.e.Store.Put("product", p.ID, p)
			case "legacy":
				r.SourceVersion = ""
				_ = s.e.Store.Put(core.ReevaluationKind, r.ID, r)
			case "aba":
				p.StageTimeoutMinutes = 130
				_ = s.e.Store.Put("product", p.ID, p)
				p.StageTimeoutMinutes = 150
				_ = s.e.Store.Put("product", p.ID, p)
			}
			c, _ := s.e.CurrentCoordination(load(t, s.e, s.d.ID))
			c.Reevaluation = r.ID
			answer, rule := s.e.factRule(c, load(t, s.e, s.d.ID))
			if change == "current" {
				if answer == nil || rule != core.RuleRegistry || answer.Recommendation.Action.Action != core.ActApplyLimits {
					t.Fatalf("current causal increase lost: %+v %s", answer, rule)
				}
				if !strings.Contains(answer.Diagnosis, "de 120 para 150 min") || strings.Contains(answer.Diagnosis, "de 5 para 150 min") || !strings.Contains(strings.Join(answer.RootCause.Evidence, " "), "demanda congelada 5 min; cadastro atual 150 min") {
					t.Fatalf("source edit and frozen snapshot were conflated: %+v", answer)
				}
			} else if answer != nil || rule != "" {
				t.Fatalf("obsolete or unversioned fact granted a rule: %+v %s", answer, rule)
			}
		})
	}
}

func TestFactTransfersHeldNoticeWithoutRenewingDeadline(t *testing.T) {
	s := coordFixture(t)
	old, _ := s.e.CurrentCoordination(load(t, s.e, s.d.ID))
	if old.Notice == nil {
		t.Fatal("fixture has no held notice")
	}
	original := time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339Nano)
	old.CreatedAt = original
	_ = s.e.Store.Put(core.CoordinationKind, old.ID, old)
	setProduct(t, s, func(p *core.Product) { p.RunnerImage = "new-environment" })
	factTick(s.e)
	fresh, _ := s.e.CurrentCoordination(load(t, s.e, s.d.ID))
	var stale core.CoordinationDoc
	_ = s.e.Store.Get(core.CoordinationKind, old.ID, &stale)
	if fresh.ID == old.ID || stale.Notice != nil || fresh.Notice == nil || fresh.Notice.Since != original || coordSince(fresh) != parseStamp(original) {
		t.Fatalf("notice lost or deadline renewed: old=%+v fresh=%+v", stale.Notice, fresh.Notice)
	}
	previous := fresh.ID
	setProduct(t, s, func(p *core.Product) { p.RunnerImage = "second-environment" })
	factTick(s.e)
	fresh, _ = s.e.CurrentCoordination(load(t, s.e, s.d.ID))
	if fresh.ID == previous || fresh.Notice == nil || fresh.Notice.Since != original || coordSince(fresh) != parseStamp(original) {
		t.Fatalf("second invalidation renewed notice deadline: %+v", fresh)
	}
	tick(s.e)
	if messages := waitMessages(s.chat, 1); len(messages) != 1 {
		t.Fatalf("notice missing: %+v", messages)
	}
	setProduct(t, s, func(p *core.Product) { p.RunnerImage = "another-environment" })
	factTick(s.e)
	fresh, _ = s.e.CurrentCoordination(load(t, s.e, s.d.ID))
	if fresh.Notice != nil {
		t.Fatal("sent notice was recreated")
	}
}
