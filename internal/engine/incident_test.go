package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func incidentFixture(t *testing.T) (*Engine, core.Demand) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p := core.Product{ID: "product", Name: "Produto", RepoURL: "https://example.invalid/product", Platform: "linux", RunnerImage: "runner:test", Owner: "owner", OwnerBackup: "backup", Checks: []core.Check{{Name: "unit", Kind: "unit", Command: "tests", TimeoutSeconds: 60}}, Health: &core.HealthPolicy{Hermetic: true, EnvironmentVersion: "fixtures-v1", ContextFiles: []string{"fixtures.json"}, MaxRunsPerDay: 4, MaxRunSeconds: 120, MaxSecondsPerDay: 600}}
	d := core.Demand{ID: "demand", ProductID: p.ID, Product: p, Status: "failed", Stage: core.Testing, CandidateSHA: strings.Repeat("a", 40), TargetSHA: strings.Repeat("b", 40), BaseSHA: strings.Repeat("c", 40)}
	if err = s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	return &Engine{Store: s, Root: t.TempDir()}, d
}

func reloadIncident(t *testing.T, e *Engine, id string) core.RecurringCause {
	t.Helper()
	var it core.RecurringCause
	if err := e.Store.Get(core.RecurringKind, id, &it); err != nil {
		t.Fatal(err)
	}
	return it
}

func incidentRun(d core.Demand, stage core.Stage, failed ...string) core.Run {
	yes := true
	o := &core.ObservationEnvironment{Version: core.ObservationContract, Identity: "identity", Comparable: true, Runtime: "runtime", Image: "image", Sources: "fixtures", EnvironmentVersion: "fixtures-v1", Configuration: healthConfiguration(d.Product), CommitSHA: d.CandidateSHA, ObservedAt: core.Now()}
	cases := &core.CaseResults{Version: core.CaseContract, State: "complete", ReportState: "valid", Comparable: true, Total: 2, Adapter: "robot", ToolVersion: "1", Configuration: "case-config", Inventory: "inventory", Evidence: []string{"gates/01-unit/casos-normalizados.json"}}
	for _, id := range []string{"A", "B"} {
		item := core.CaseResult{CaseID: id, Name: id, Status: "passed", SourceDigest: "source", DurationComplete: true}
		if core.Contains(failed, id) {
			item.Status, item.Signature, item.FailureType = "failed", "signature-"+id, "assertion"
			cases.Counts.Failed++
		} else {
			cases.Counts.Passed++
		}
		cases.Cases = append(cases.Cases, item)
	}
	c := core.CheckResult{Name: "unit", Kind: "unit", Command: "tests", Passed: len(failed) == 0, DurationComplete: &yes, CaseResults: cases, Environment: o}
	if !c.Passed {
		c.Failure = &core.CheckFailure{Reason: "functional"}
	}
	return core.Run{ID: core.ID(), DemandID: d.ID, Stage: stage, InputSHA: d.CandidateSHA, Status: "changes_requested", StartedAt: core.Now(), FinishedAt: core.Now(), Checks: []core.CheckResult{c}}
}

func incidentStop(t *testing.T, e *Engine, d core.Demand, r core.Run) core.LedgerStop {
	t.Helper()
	d.Stage = r.Stage
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.Put("run", r.ID, r); err != nil {
		t.Fatal(err)
	}
	id, err := e.Store.EventID(d.ID, "cycle_limit", "Limite de ciclos atingido")
	if err != nil {
		t.Fatal(err)
	}
	e.recordStop(d, "cycle_limit", "Limite de ciclos atingido", id)
	e.recurringStop(d, id)
	s, _, ok := e.CauseOf(d.ID, id)
	if !ok {
		t.Fatal("missing stop")
	}
	return s
}

func createCaseIncident(t *testing.T, e *Engine, d core.Demand) (core.RecurringCause, core.Demand) {
	t.Helper()
	for i := 0; i < 3; i++ {
		d.ID = fmt.Sprintf("demand-%d", i)
		incidentStop(t, e, d, incidentRun(d, core.Testing, "A"))
	}
	items, _ := e.Store.RecurringCauses(d.ProductID)
	if len(items) != 1 {
		t.Fatalf("incidents: %+v", items)
	}
	return items[0], d
}

func armIncident(t *testing.T, e *Engine, it core.RecurringCause, d core.Demand, role string) core.RecurringCause {
	t.Helper()
	got, err := e.UpdateIncident(it.ID, core.IncidentUpdate{Revision: it.Revision, Status: core.RecurringRecovering, Reason: "Verificar reparo", DemandID: d.ID, Role: role}, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestIncidentComponentsAcrossStagesAndFailureSets(t *testing.T) {
	e, d := incidentFixture(t)
	var stops []core.LedgerStop
	for i, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
		d.ID = fmt.Sprintf("d-%d", i)
		r := incidentRun(d, stage, "A")
		if i != 1 {
			r = incidentRun(d, stage, "A", "B")
		}
		if i == 2 {
			r.Checks[0].Environment.Configuration = "different-gate-set"
			d.Product.Checks = append(d.Product.Checks, core.Check{Name: "other", Command: "other", Kind: "unit"})
		}
		stops = append(stops, incidentStop(t, e, d, r))
	}
	items, _ := e.Store.RecurringCauses(d.ProductID)
	if len(items) != 1 || items[0].Component.CaseID != "A" || len(items[0].Demands) != 3 || len(items[0].Stops) != 3 {
		t.Fatalf("grouping: %+v", items)
	}
	if stops[0].Print.Hash == stops[1].Print.Hash {
		t.Fatal("detailed stage audit lost")
	}
	if _, ok := e.RecurringOf(d, stops[2].EventID); ok {
		t.Fatal("ambiguous stop shared question")
	}
	if list := e.RecurringsOf(d, stops[2].EventID); len(list) != 1 {
		t.Fatal(list)
	}
	dossier, err := e.Dossier(context.Background(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dossier.Files["incidentes.json"]), items[0].ID) {
		t.Fatal("incident absent from dossier")
	}
	// Another signature in the same case is not this incident.
	r := incidentRun(d, core.Testing, "A")
	r.Checks[0].CaseResults.Cases[0].Signature = "another"
	c := componentsForRun(d, r)
	if c[0].ID == items[0].Component.ID {
		t.Fatal("different signatures merged")
	}
}

func TestIncidentMissingIdentityLegacyAndBoundedComponents(t *testing.T) {
	e, d := incidentFixture(t)
	r := incidentRun(d, core.Testing, "A")
	r.Checks[0].Environment = nil
	c := componentsForRun(d, r)
	if len(c) != 1 || c[0].IdentityState != "absent" || !c[0].Groupable {
		t.Fatal(c)
	}
	r.Checks[0].CaseResults.Comparable = false
	r.Checks[0].Environment = incidentRun(d, core.Testing).Checks[0].Environment
	if got := componentsForRun(d, r); got[0].IdentityState != "incomplete" {
		t.Fatal(got)
	}
	r.Checks[0].CaseResults = nil
	r.Checks[0].Failure = &core.CheckFailure{Reason: "infrastructure"}
	if got := componentsForRun(d, r); got[0].Groupable {
		t.Fatal("generic infrastructure correlated as one defect")
	}
	r = incidentRun(d, core.Testing, "A")
	for i := 0; i < 300; i++ {
		item := r.Checks[0].CaseResults.Cases[0]
		item.CaseID = fmt.Sprint(i)
		r.Checks[0].CaseResults.Cases = append(r.Checks[0].CaseResults.Cases, item)
	}
	s := incidentStop(t, e, d, r)
	b, _ := json.Marshal(s.Components)
	if !s.ComponentsTruncated || s.ComponentsTotal <= len(s.Components) || len(s.Components) > 128 || len(b) > 66<<10 {
		t.Fatal("unbounded or implicit truncation", len(b), len(s.Components), s.ComponentsTotal)
	}
	legacy := core.RecurringCause{Status: core.RecurringResolved}
	if !strings.Contains(legacy.RecoveryLabel(), "não comprovada") {
		t.Fatal(legacy.RecoveryLabel())
	}
	if legacy.MatchesStop(s) {
		t.Fatal("legacy acquired modern identity")
	}
}

func TestIncidentRecoveryProofIsPerComponentAndReopens(t *testing.T) {
	e, d := incidentFixture(t)
	it, d := createCaseIncident(t, e, d)
	it = armIncident(t, e, it, d, "candidate")
	// A passed; B still fails. The demand stays stopped and B stays a defect.
	r := incidentRun(d, core.Testing, "B")
	if err := e.Store.Put("run", r.ID, r); err != nil {
		t.Fatal(err)
	}
	e.observeIncidentRun(d, r)
	it = reloadIncident(t, e, it.ID)
	if it.Status != core.RecurringResolved || it.Recovery.Evidence == nil || it.Recovery.Evidence.RunID != r.ID {
		t.Fatalf("not recovered: %+v", it)
	}
	var saved core.Demand
	e.Store.Get("demand", d.ID, &saved)
	if saved.Status != "failed" || saved.TestedSHA != "" {
		t.Fatal("incident approved/resumed demand")
	}
	// A reappears after a proven recovery. No human state or budget resolves it.
	r = incidentRun(d, core.Testing, "A")
	e.Store.Put("run", r.ID, r)
	e.observeIncidentRun(d, r)
	it = reloadIncident(t, e, it.ID)
	if it.Status != core.RecurringOpen || it.ResolvedAt != "" || len(it.History) < 4 {
		t.Fatalf("recurrence: %+v", it)
	}
	if it.History[len(it.History)-2].Evidence == nil {
		t.Fatal("historical recovery lost")
	}
}

func TestIncidentRecoveryRejectsIncompleteStaleAndAlteredEvidence(t *testing.T) {
	for _, name := range []string{"old-run", "old-start", "waived", "skipped", "reused", "timeout", "interrupted", "truncated", "not-run", "flaky", "expected", "source-changed", "configuration-changed", "tool-changed", "command-changed", "environment-stale", "missing-case"} {
		t.Run(name, func(t *testing.T) {
			e, d := incidentFixture(t)
			it, d := createCaseIncident(t, e, d)
			r := incidentRun(d, core.Testing)
			if name == "old-run" {
				e.Store.Put("run", r.ID, r)
			}
			it = armIncident(t, e, it, d, "candidate")
			if name != "old-start" {
				r.StartedAt = core.Now()
			}
			c := &r.Checks[0]
			switch name {
			case "waived":
				c.Waived = true
			case "skipped":
				c.Skipped = true
			case "reused":
				c.Reused = &core.ReusedCheck{}
			case "timeout":
				c.TimedOut = true
			case "interrupted":
				r.Times.Interrupted = true
			case "truncated":
				c.CaseResults.Truncated = true
			case "not-run":
				c.CaseResults.Counts.NotRun = 1
			case "flaky":
				c.CaseResults.Cases[0].Flaky = true
			case "expected":
				c.CaseResults.Cases[0].ExpectedFailure = true
			case "source-changed":
				c.CaseResults.Cases[0].SourceDigest = "changed"
			case "configuration-changed":
				c.CaseResults.Configuration = "changed"
			case "tool-changed":
				c.CaseResults.ToolVersion = "2"
			case "command-changed":
				c.Command = "echo done"
			case "environment-stale":
				c.Environment.Configuration = "stale"
			case "missing-case":
				c.CaseResults.Cases[0].CaseID = "C"
			}
			e.Store.Put("run", r.ID, r)
			e.observeIncidentRun(d, r)
			it = reloadIncident(t, e, it.ID)
			if it.Status == core.RecurringResolved {
				t.Fatal("invalid evidence resolved incident")
			}
		})
	}
}

func TestIncidentRecoveryTargetsCurrentEnvironmentAndDocumentOwnership(t *testing.T) {
	for _, stage := range []core.Stage{core.HealthStage, core.ProofStage} {
		t.Run(string(stage), func(t *testing.T) {
			e, d := incidentFixture(t)
			it, d := createCaseIncident(t, e, d)
			// A repair changes the image/configuration; target arming does not resolve.
			p := d.Product
			p.RunnerImage = "runner:fixed"
			e.Store.Put("product", p.ID, p)
			if _, err := e.UpdateIncident(it.ID, core.IncidentUpdate{Revision: it.Revision, Status: core.RecurringRecovering, Reason: "Reparo", DemandID: d.ID, Role: "candidate"}, "Ana"); err == nil {
				t.Fatal("frozen candidate claimed current environment")
			}
			it = armIncident(t, e, it, d, "target")
			observedDemand := d
			observedDemand.Product = p
			observedDemand.CandidateSHA = d.TargetSHA
			r := incidentRun(observedDemand, stage, "B")
			r.DemandID = r.ID
			r.Checks[0].Environment.Identity = "new-environment"
			r.Checks[0].Environment.Image = "new-image"
			r.Status = "done"
			e.Store.Put("run", r.ID, r)
			e.observeIncidentRun(observedDemand, r)
			it = reloadIncident(t, e, it.ID)
			if it.Status == core.RecurringResolved {
				t.Fatal("ownerless documentary run resolved")
			}
			if stage == core.HealthStage {
				e.Store.Put(core.HealthKind, r.ID, core.HealthJob{ID: r.ID, RunID: r.ID, ProductID: p.ID, DemandID: d.ID, Product: p, CommitSHA: d.TargetSHA, Role: "target", Configuration: healthConfiguration(p), Status: "complete"})
			} else {
				e.Store.Put(core.ProofKind, r.ID, core.ProofDoc{ID: r.ID, DemandID: d.ID, Product: &p, TargetSHA: d.TargetSHA, Status: core.ProofDone})
			}
			e.observeIncidentRun(observedDemand, r)
			it = reloadIncident(t, e, it.ID)
			if it.Status != core.RecurringResolved || it.Recovery.Evidence.DocumentID != r.ID {
				t.Fatalf("documentary evidence: %+v", it)
			}
			r2 := incidentRun(observedDemand, stage, "A")
			r2.DemandID = r2.ID
			r2.Checks[0].Environment.Identity = "new-environment"
			r2.Checks[0].Environment.Image = "new-image"
			r2.Status = "done"
			if stage == core.HealthStage {
				e.Store.Put(core.HealthKind, r2.ID, core.HealthJob{ID: r2.ID, RunID: r2.ID, ProductID: p.ID, DemandID: d.ID, Product: p, CommitSHA: d.TargetSHA, Role: "target", Configuration: healthConfiguration(p), Status: "complete"})
			} else {
				e.Store.Put(core.ProofKind, r2.ID, core.ProofDoc{ID: r2.ID, DemandID: d.ID, Product: &p, TargetSHA: d.TargetSHA, Status: core.ProofDone})
			}
			e.Store.Put("run", r2.ID, r2)
			e.observeIncidentRun(observedDemand, r2)
			it = reloadIncident(t, e, it.ID)
			if it.Status != core.RecurringOpen {
				t.Fatal("documentary recurrence invisible", it.Status)
			}
			runs, _ := e.Store.Runs(d.ID)
			for _, v := range runs {
				if v.Stage == stage {
					t.Fatal("documentary run mixed into demand")
				}
			}
		})
	}
}

func TestIncidentStateConflictMitigationAndQuietClosure(t *testing.T) {
	e, d := incidentFixture(t)
	it, d := createCaseIncident(t, e, d)
	update := core.IncidentUpdate{Revision: it.Revision, Status: core.RecurringFixing, Reason: "Corrigir a fixture"}
	got, err := e.UpdateIncident(it.ID, update, "Ana")
	if err != nil || got.Status != core.RecurringFixing || got.ResolvedAt != "" {
		t.Fatal(got, err)
	}
	if _, err = e.UpdateIncident(it.ID, update, "Bruno"); !errors.Is(err, ErrIncidentConflict) {
		t.Fatal("stale state accepted", err)
	}
	old := d.Product
	p := old
	p.Checks[0].TimeoutSeconds = 120
	e.RegistryChanged(old, p, "Ana", "")
	it = reloadIncident(t, e, it.ID)
	if it.Status == core.RecurringResolved {
		t.Fatal("registration resolved")
	}
	it.LastAt = time.Now().Add(-8 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	e.Store.Put(core.RecurringKind, it.ID, it)
	e.recurringTick()
	it = reloadIncident(t, e, it.ID)
	if it.Status != core.RecurringClosed || !strings.Contains(it.RecoveryLabel(), "não comprovada") {
		t.Fatal(it)
	}
	// Known cause returns as a new linked episode, even in one card.
	d.ID = "new-demand"
	incidentStop(t, e, d, incidentRun(d, core.Review, "A"))
	items, _ := e.Store.RecurringCauses(d.ProductID)
	if len(items) != 2 || items[1].PreviousID != it.ID || items[1].Status != core.RecurringOpen {
		t.Fatal(items)
	}
}

func TestIncidentTerminalOrderAndRestartBarrier(t *testing.T) {
	for _, mode := range []string{"candidate", "health-incomplete", "health-restart", "proof-incomplete"} {
		t.Run(mode, func(t *testing.T) {
			e, d := incidentFixture(t)
			it, d := createCaseIncident(t, e, d)
			role := "candidate"
			stage := core.Testing
			if strings.HasPrefix(mode, "health") {
				role, stage = "target", core.HealthStage
			}
			if mode == "proof-incomplete" {
				role, stage = "target", core.ProofStage
				d.Preexisting = &core.PreexistingBlock{}
				e.Store.Put("demand", d.ID, d)
			}
			it = armIncident(t, e, it, d, role)
			observedDemand := d
			if role == "target" {
				observedDemand.CandidateSHA = d.TargetSHA
			}
			older := incidentRun(observedDemand, stage)
			register := func(r *core.Run, status string) {
				if stage == core.HealthStage {
					r.DemandID = r.ID
					e.Store.Put(core.HealthKind, r.ID, core.HealthJob{ID: r.ID, RunID: r.ID, ProductID: d.ProductID, DemandID: d.ID, Product: d.Product, CommitSHA: d.TargetSHA, Role: "target", Configuration: healthConfiguration(d.Product), Status: status})
				}
				if stage == core.ProofStage {
					r.DemandID = r.ID
					e.Store.Put(core.ProofKind, r.ID, core.ProofDoc{ID: r.ID, DemandID: d.ID, Product: &d.Product, TargetSHA: d.TargetSHA, Status: core.ProofDone})
				}
				e.Store.Put("run", r.ID, *r)
			}
			register(&older, "complete")
			newer := incidentRun(observedDemand, stage, "A")
			newer.Times.Interrupted = true
			newer.Status = "interrupted"
			register(&newer, "incomplete")
			switch mode {
			case "health-incomplete":
				var j core.HealthJob
				e.Store.Get(core.HealthKind, newer.ID, &j)
				e.closeHealth(&j, "incomplete", "interrompida")
			case "health-restart":
				var j core.HealthJob
				e.Store.Get(core.HealthKind, newer.ID, &j)
				j.Status = "running"
				e.Store.Put(core.HealthKind, j.ID, j)
				newer.Status, newer.FinishedAt = "running", ""
				e.Store.Put("run", newer.ID, newer)
				if err := e.recoverHealth(); err != nil {
					t.Fatal(err)
				}
			case "proof-incomplete":
				var doc core.ProofDoc
				e.Store.Get(core.ProofKind, newer.ID, &doc)
				e.endProof(doc, nil, "interrompida")
			default:
				e.observeIncidentRun(observedDemand, newer)
			}
			e.observeIncidentRun(observedDemand, older)
			it = reloadIncident(t, e, it.ID)
			if it.Status == core.RecurringResolved || it.Recovery.LastRunID != newer.ID {
				t.Fatalf("stale success won: %+v", it)
			}
			// In the reverse direction, an older failure cannot overwrite newer success.
			good := incidentRun(observedDemand, stage)
			register(&good, "complete")
			e.observeIncidentRun(observedDemand, good)
			last := incidentRun(observedDemand, stage)
			register(&last, "complete")
			e.observeIncidentRun(observedDemand, last)
			e.observeIncidentRun(observedDemand, newer)
			it = reloadIncident(t, e, it.ID)
			if it.Status != core.RecurringResolved || it.Recovery.LastRunID != last.ID {
				t.Fatalf("stale failure won: %+v", it)
			}
		})
	}
}

func TestIncidentTimeoutRequiresObservedCompletion(t *testing.T) {
	_, d := incidentFixture(t)
	r := incidentRun(d, core.Testing, "B")
	check := r.Checks[0]
	c := core.CauseComponent{Class: "timeout"}
	target := core.RecoveryTarget{CommitSHA: d.CandidateSHA, Configuration: healthConfiguration(d.Product)}
	if !recoveredComponent(c, target, check) {
		t.Fatal("complete suite failed B should still prove timeout ended")
	}
	check.CaseResults = nil
	if recoveredComponent(c, target, check) {
		t.Fatal("early command failure claimed complete suite")
	}
	check.Passed = true
	check.Failure = nil
	if !recoveredComponent(c, target, check) {
		t.Fatal("successful whole gate cannot prove timeout ended")
	}
}

func TestIncidentStepRelapseOpensOnlyOneActiveEpisode(t *testing.T) {
	e, d := incidentFixture(t)
	it, d := createCaseIncident(t, e, d)
	it = armIncident(t, e, it, d, "candidate")
	r := incidentRun(d, core.Testing)
	e.Store.Put("run", r.ID, r)
	e.observeIncidentRun(d, r)
	it = reloadIncident(t, e, it.ID)
	if it.Status != core.RecurringResolved {
		t.Fatal(it.Status)
	}
	r = incidentRun(d, core.Testing, "A")
	incidentStop(t, e, d, r)
	e.observeIncidentRun(d, r)
	items, _ := e.Store.RecurringCauses(d.ProductID)
	n := 0
	for _, item := range items {
		if item.Active() {
			n++
		}
	}
	if len(items) != 2 || n != 1 || reloadIncident(t, e, it.ID).Status != core.RecurringResolved {
		t.Fatalf("duplicated active relapse: %+v", items)
	}
}
