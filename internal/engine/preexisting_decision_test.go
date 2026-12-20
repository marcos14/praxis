package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

var decisionHuman = core.DecisionActor{ID: "person", Name: "Ana", Permission: core.PermDemandsDecide, ProductAuthority: true}

func exactFixture(t *testing.T) (*Engine, core.Demand, core.Run) {
	t.Helper()
	e, d := incidentFixture(t)
	d.Status = core.PreexistingPending
	d.Preexisting = &core.PreexistingBlock{Stage: core.Testing, Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "Known failure", Impact: "Blocks unit", Checks: []string{"unit"}, Cases: []string{"A", "B"}}}}}
	r := incidentRun(d, core.Testing, "A", "B")
	e.Store.Put("demand", d.ID, d)
	e.Store.Put("run", r.ID, r)
	return e, d, r
}

func decisionInput(d core.Demand, r core.Run, id, action, scope string) core.PreexistingDecisionInput {
	i := 0
	return core.PreexistingDecisionInput{RequestID: core.ID(), Fingerprint: core.PreexistingDecisionFingerprint(d), Item: &i, RunID: r.ID, Check: "unit", CaseID: id, Action: action, Scope: scope, ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), Reason: "Treat separately with exact evidence", Reviewer: "Ana"}
}

func saveDecision(t *testing.T, e *Engine, d *core.Demand, r core.Run, id, action string) core.PreexistingDecision {
	t.Helper()
	x, err := e.CreatePreexistingDecision(d.ID, decisionInput(*d, r, id, action, "demand"), decisionHuman)
	if err != nil {
		t.Fatal(err)
	}
	*d = load(t, e, d.ID)
	return x
}
func acceptDecisions(t *testing.T, e *Engine, d *core.Demand, action string) {
	t.Helper()
	out, err := e.DecidePreexisting(d.ID, []string{action}, "Accepted exact targets", decisionHuman.Name)
	if err != nil {
		t.Fatal(err)
	}
	*d = out
}
func copyCheck(c core.CheckResult) core.CheckResult {
	b, _ := json.Marshal(c)
	var out core.CheckResult
	json.Unmarshal(b, &out)
	return out
}
func baselineForDecision(t *testing.T, e *Engine, d core.Demand, r core.Run) string {
	t.Helper()
	r.ID = core.ID()
	r.DemandID = r.ID
	r.Stage = core.HealthStage
	r.InputSHA = d.TargetSHA
	r.Checks[0] = copyCheck(r.Checks[0])
	r.Checks[0].Environment.CommitSHA = d.TargetSHA
	job := core.HealthJob{ID: r.ID, RunID: r.ID, DemandID: d.ID, ProductID: d.ProductID, Product: d.Product, Status: "complete", Role: "target", CommitSHA: d.TargetSHA, Configuration: healthConfiguration(d.Product)}
	e.Store.Put(core.HealthKind, job.ID, job)
	e.Store.Put("run", r.ID, r)
	return r.ID
}

func TestExactDecisionCreationCASAuthAndIdempotency(t *testing.T) {
	e, d, r := exactFixture(t)
	in := decisionInput(d, r, "A", core.PreexistingIgnore, "demand")
	bad := decisionHuman
	bad.Permission = ""
	if _, err := e.CreatePreexistingDecision(d.ID, in, bad); err == nil {
		t.Fatal("unauthorized")
	}
	x, err := e.CreatePreexistingDecision(d.ID, in, decisionHuman)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.CreatePreexistingDecision(d.ID, in, decisionHuman)
	if err != nil || again.ID != x.ID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	in.Reason = "different"
	if _, err = e.CreatePreexistingDecision(d.ID, in, decisionHuman); !errors.Is(err, ErrPreexistingDecisionConflict) {
		t.Fatalf("request key reused: %v", err)
	}
	in.RequestID = core.ID()
	if _, err = e.CreatePreexistingDecision(d.ID, in, decisionHuman); !errors.Is(err, ErrPreexistingDecisionConflict) {
		t.Fatalf("stale fingerprint: %v", err)
	}
	d = load(t, e, d.ID)
	if d.Preexisting.Items[0].Decision != "" || x.Component.Signature != "signature-A" || x.Evidence.RunID != r.ID || x.ByID != decisionHuman.ID {
		t.Fatalf("invented acceptance or missing provenance: %+v", x)
	}
	if _, err = e.RevokePreexistingDecision(x.ID, x.Revision+1, "stale", decisionHuman); !errors.Is(err, ErrPreexistingDecisionConflict) {
		t.Fatal(err)
	}
	x, err = e.RevokePreexistingDecision(x.ID, x.Revision, "obsolete", decisionHuman)
	if err != nil || x.Active(time.Now()) {
		t.Fatal(err, x)
	}
}

func TestExactDecisionPreservesRawFailuresAndBlocksNewOrIncompleteCases(t *testing.T) {
	e, d, r := exactFixture(t)
	saveDecision(t, e, &d, r, "A", core.PreexistingIgnore)
	acceptDecisions(t, e, &d, core.PreexistingIgnore)
	c := copyCheck(r.Checks[0])
	if err := e.applyExactDecisions(d, &c); err != nil {
		t.Fatal(err)
	}
	if c.EffectivePassed == nil || *c.EffectivePassed || len(c.DecisionApplications) != 1 || c.Passed || c.CaseResults.Counts.Failed != 2 {
		t.Fatalf("partial coverage: %+v", c)
	}
	// Add the second exact target to the already accepted item.
	d.Status = "failed"
	e.Store.Put("demand", d.ID, d)
	saveDecision(t, e, &d, r, "B", core.PreexistingIgnore)
	for name, change := range map[string]func(*core.CheckResult){
		"unchanged":           func(*core.CheckResult) {},
		"signature":           func(c *core.CheckResult) { c.CaseResults.Cases[0].Signature = "new" },
		"source":              func(c *core.CheckResult) { c.CaseResults.Cases[0].SourceDigest = "new" },
		"command":             func(c *core.CheckResult) { c.Command = "different" },
		"environment":         func(c *core.CheckResult) { c.Environment.Identity = "new" },
		"unknown environment": func(c *core.CheckResult) { c.Environment.Comparable = false },
		"missing environment": func(c *core.CheckResult) { c.Environment = nil },
		"flaky":               func(c *core.CheckResult) { c.CaseResults.Cases[0].Flaky = true },
		"not run":             func(c *core.CheckResult) { c.CaseResults.Cases[0].Status = "not_run" },
		"truncated":           func(c *core.CheckResult) { c.CaseResults.Truncated = true },
		"timeout":             func(c *core.CheckResult) { c.TimedOut = true },
		"infrastructure":      func(c *core.CheckResult) { c.Failure.Reason = "infrastructure" },
	} {
		t.Run(name, func(t *testing.T) {
			c := copyCheck(r.Checks[0])
			change(&c)
			if err := e.applyExactDecisions(d, &c); err != nil {
				t.Fatal(err)
			}
			accepted := c.EffectivePassed != nil && *c.EffectivePassed
			if accepted != (name == "unchanged") {
				t.Fatalf("accepted=%v %+v", accepted, c)
			}
			if c.Passed {
				t.Fatal("raw failure overwritten")
			}
		})
	}
}

func TestExactProductDecisionRequiresOperationalAdoptionAndCurrentProof(t *testing.T) {
	e, d, r := exactFixture(t)
	in := decisionInput(d, r, "A", core.PreexistingIgnore, "product")
	in.BaselineRunID = baselineForDecision(t, e, d, r)
	x, err := e.CreatePreexistingDecision(d.ID, in, decisionHuman)
	if err != nil {
		t.Fatal(err)
	}
	d = load(t, e, d.ID)
	acceptDecisions(t, e, &d, core.PreexistingIgnore)
	other := d
	other.ID = "other"
	other.Status = core.PreexistingPending
	other.Preexisting = &core.PreexistingBlock{Stage: core.Testing, Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "Same reported case", Checks: []string{"unit"}, Cases: []string{"A"}}}}}
	e.Store.Put("demand", other.ID, other)
	c := copyCheck(r.Checks[0])
	c.CaseResults.Cases = c.CaseResults.Cases[:1]
	c.CaseResults.Total = 1
	c.CaseResults.Counts = core.CaseCounts{Failed: 1}
	e.applyExactDecisions(other, &c)
	if len(c.DecisionApplications) > 0 {
		t.Fatal("gate borrowed global authority")
	}
	if e.exactPreexistingProven(other, other.Preexisting.Items[0]) {
		t.Fatal("model case ID became proof")
	}
	proof := incidentRun(other, core.ProofStage, "A")
	proof.ID = core.ID()
	proof.DemandID = proof.ID
	proof.InputSHA = other.TargetSHA
	proof.Checks[0].Environment.CommitSHA = other.TargetSHA
	proof.Checks = append(proof.Checks, copyCheck(proof.Checks[0]))
	e.Store.Put("run", proof.ID, proof)
	e.Store.Put(core.ProofKind, proof.ID, core.ProofDoc{ID: proof.ID, DemandID: other.ID, Product: &other.Product, TargetSHA: other.TargetSHA, Status: core.ProofDone})
	other.Preexisting.Items[0].Proof = &core.Proof{ID: proof.ID, Status: core.ProofProven}
	e.Store.Put("demand", other.ID, other)
	if !e.exactPreexistingProven(other, other.Preexisting.Items[0]) {
		t.Fatal("comparable proof plus exact decision not recognized")
	}
	// Existing action is the only point that installs the binding.
	acceptDecisions(t, e, &other, core.PreexistingIgnore)
	if !core.Contains(other.Preexisting.Items[0].DecisionIDs, x.ID) {
		t.Fatal("action did not bind exact authority")
	}
	c = copyCheck(proof.Checks[0])
	c.Environment.CommitSHA = other.CandidateSHA
	e.applyExactDecisions(other, &c)
	if c.EffectivePassed == nil || !*c.EffectivePassed {
		t.Fatal("adopted exact exception not applied")
	}
	proof.Checks[0].CaseResults.Cases[0].Signature = "new"
	e.Store.Put("run", proof.ID, proof)
	if e.exactPreexistingProven(other, other.Preexisting.Items[0]) {
		t.Fatal("new signature inherited proof")
	}
}

func TestExactDecisionRevocationAndExpiryInvalidatePublication(t *testing.T) {
	for _, mutation := range []string{"revoke", "expire", "registration"} {
		t.Run(mutation, func(t *testing.T) {
			e, d, r := exactFixture(t)
			x := saveDecision(t, e, &d, r, "A", core.PreexistingIgnore)
			saveDecision(t, e, &d, r, "B", core.PreexistingIgnore)
			acceptDecisions(t, e, &d, core.PreexistingIgnore)
			e.applyExactDecisions(d, &r.Checks[0])
			r.Status = "passed"
			r.Report = &core.Report{Verdict: "passed", Summary: "Covered", Evidence: []core.Evidence{{Criterion: "case", Action: "execute", Result: "known failure"}}, Tests: []core.TestEvidence{{Name: "unit", Command: "tests", Status: "failed", DecisionIDs: []string{x.ID}}}}
			e.Store.Put("run", r.ID, r)
			d.DecisionValidationRunID = r.ID
			d.TestedSHA = d.CandidateSHA
			if err := e.validateDecisionPublication(&d); err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "revoke":
				e.RevokePreexistingDecision(x.ID, x.Revision, "stop", decisionHuman)
			case "expire":
				x.ExpiresAt = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
				e.Store.Put(core.PreexistingDecisionKind, x.ID, x)
			case "registration":
				p := d.Product
				p.TestEnvironmentRevision = "rotated"
				e.Store.Put("product", p.ID, p)
			}
			if err := e.validateDecisionPublication(&d); err == nil {
				t.Fatal("stale acceptance published")
			}
		})
	}
}

func TestExactResolveAllTargetsAndExplicitSourceReplacement(t *testing.T) {
	e, d, r := exactFixture(t)
	a := saveDecision(t, e, &d, r, "A", core.PreexistingResolve)
	b := saveDecision(t, e, &d, r, "B", core.PreexistingResolve)
	acceptDecisions(t, e, &d, core.PreexistingResolve)
	passed := incidentRun(d, core.Testing)
	e.Store.Put("run", passed.ID, passed)
	if err := e.validateResolutions(&d, passed); err != nil {
		t.Fatal(err)
	}
	e.RevokePreexistingDecision(b.ID, b.Revision, "test fixed with new source", decisionHuman)
	if err := e.validateResolutions(&d, passed); err == nil {
		t.Fatal("B obligation vanished when revoked")
	}
	passed.Checks[0].CaseResults.Cases[1].SourceDigest = "new-source"
	e.Store.Put("run", passed.ID, passed)
	d.Status = "failed"
	e.Store.Put("demand", d.ID, d)
	in := decisionInput(d, passed, "B", core.PreexistingResolve, "demand")
	in.Replaces = b.ID
	replacement, err := e.CreatePreexistingDecision(d.ID, in, decisionHuman)
	if err != nil {
		t.Fatal(err)
	}
	d = load(t, e, d.ID)
	if !core.Contains(d.Preexisting.Items[0].DecisionIDs, a.ID) || core.Contains(d.Preexisting.Items[0].DecisionIDs, b.ID) || replacement.Replaces != b.ID {
		t.Fatal("lost obligation or history")
	}
	if err := e.validateResolutions(&d, passed); err == nil {
		t.Fatal("old observation proved replacement")
	}
	fresh := passed
	fresh.ID = core.ID()
	fresh.StartedAt = core.Now()
	fresh.FinishedAt = core.Now()
	e.Store.Put("run", fresh.ID, fresh)
	if err := e.validateResolutions(&d, fresh); err != nil {
		t.Fatal(err)
	}
}

func TestExactWholeCheckIsHumanLocalAndBoundToCommit(t *testing.T) {
	e, d, r := exactFixture(t)
	r.OutputSHA = d.CandidateSHA
	r.InputSHA = d.BaseSHA
	r.Checks[0].CaseResults = nil
	r.Checks[0].Environment = nil
	e.Store.Put("run", r.ID, r)
	in := decisionInput(d, r, "", core.PreexistingIgnore, "demand")
	in.WholeCheck = true
	x, err := e.CreatePreexistingDecision(d.ID, in, decisionHuman)
	if err != nil {
		t.Fatal(err)
	}
	if x.Evidence.CommitSHA != d.CandidateSHA || x.Component.Evidence.CommitSHA != d.CandidateSHA {
		t.Fatal("whole-check evidence used pre-tester commit")
	}
	d = load(t, e, d.ID)
	acceptDecisions(t, e, &d, core.PreexistingIgnore)
	c := copyCheck(r.Checks[0])
	e.applyExactDecisions(d, &c)
	if c.EffectivePassed == nil || !*c.EffectivePassed || !c.DecisionApplications[0].WholeCheck {
		t.Fatal(x, c)
	}
	d.CandidateSHA = strings.Repeat("d", 40)
	c = copyCheck(r.Checks[0])
	e.applyExactDecisions(d, &c)
	if len(c.DecisionApplications) > 0 {
		t.Fatal("opaque exception crossed commit")
	}
}

type exactReportRunner struct {
	*observedCaseRunner
	ids         []string
	failOnly    bool
	preexisting []core.Preexisting
}

func (f *exactReportRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	res, err := f.observedCaseRunner.Execute(ctx, req)
	if req.Run.Stage == core.Analysis && f.preexisting != nil {
		res.Report.Preexisting = f.preexisting
	}
	if len(f.ids) > 0 && (req.Run.Stage == core.Testing || req.Run.Stage == core.Review) {
		res.Report.Tests = []core.TestEvidence{{Name: "unit", Command: "node --test", Status: "failed", DecisionIDs: f.ids}}
	}
	return res, err
}

func TestExactOnlyFailedTestReachesPRWithCanonicalException(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	setContract(e, "off") // the stops of before the contract of the analysis (decision 99)
	// The report of this runner keeps only the test of the decision: the evidence book is not what
	// this proves.
	setEvidenceBook(e, "off")
	d.Product.Platform = "linux"
	d.Product.Health = &core.HealthPolicy{Hermetic: true, EnvironmentVersion: "fixtures-v1", ContextFiles: []string{"README.md"}, MaxRunsPerDay: 4, MaxSecondsPerDay: 2400, MaxRunSeconds: 120}
	e.Store.Put("product", d.ProductID, d.Product)
	e.Store.Put("demand", d.ID, d)
	step(t, e, d, a)
	step(t, e, d, a)
	// Both observed cases use an existing canonical source in this fixture.
	observed := &observedCaseRunner{fakeRunner: f, file: "README.md"}
	full := &exactReportRunner{observedCaseRunner: observed}
	e.Runner = full
	step(t, e, d, a)
	runs, _ := e.Store.Runs(d.ID)
	var failed core.Run
	for _, r := range runs {
		if r.Stage == core.Testing {
			failed = r
		}
	}
	if len(failed.Checks) != 1 {
		t.Fatal("missing canonical failures")
	}
	// Source identity is absent in the stock fixture's synthetic file: use a
	// separate normalized runner fixture below rather than inventing authority.
	if !failed.Checks[0].CaseResults.Comparable {
		t.Fatalf("source is not comparable: %+v", failed.Checks[0].CaseResults)
	}
	d.Status = core.PreexistingPending
	d.Preexisting = &core.PreexistingBlock{Stage: core.Testing, Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "Known cases", Impact: "unit fails", Checks: []string{"unit"}, Cases: failed.Checks[0].CaseResults.FailedIDs()}}}}
	d.Stage = core.Testing
	e.Store.Put("demand", d.ID, d)
	baseline := baselineForDecision(t, e, *d, failed)
	for _, id := range d.Preexisting.Items[0].Cases {
		in := decisionInput(*d, failed, id, core.PreexistingIgnore, "product")
		in.BaselineRunID = baseline
		x, err := e.CreatePreexistingDecision(d.ID, in, decisionHuman)
		if err != nil {
			t.Fatal(err)
		}
		*d = load(t, e, d.ID)
		full.ids = append(full.ids, x.ID)
	}
	acceptDecisions(t, e, d, core.PreexistingIgnore)
	step(t, e, d, a)
	if d.Stage != core.Review {
		t.Fatal(d.Stage, d.Error)
	}
	// Revocation before review returns internally to testing. A new bounded
	// decision and ordinary resume are sufficient; no board move or new cycle.
	var prior core.PreexistingDecision
	e.Store.Get(core.PreexistingDecisionKind, full.ids[0], &prior)
	if _, err := e.RevokePreexistingDecision(prior.ID, prior.Revision, "review new bounded grant", decisionHuman); err != nil {
		t.Fatal(err)
	}
	iteration := d.Iteration
	if err := e.Step(context.Background(), d, stageAgent(a, core.Review)); err == nil || d.Stage != core.Testing || core.Manual(*d) || d.Iteration != iteration {
		t.Fatalf("stale review not redirected: stage=%s err=%v", d.Stage, err)
	}
	d.Status = "failed"
	e.Store.Put("demand", d.ID, d)
	in := decisionInput(*d, failed, prior.Component.CaseID, core.PreexistingIgnore, "product")
	in.BaselineRunID = baseline
	replacement, err := e.CreatePreexistingDecision(d.ID, in, decisionHuman)
	if err != nil {
		t.Fatal(err)
	}
	full.ids[0] = replacement.ID
	if err = e.Control(d.ID, "retry", "Ana"); err != nil {
		t.Fatal(err)
	}
	*d = load(t, e, d.ID)
	step(t, e, d, a)
	if d.Stage != core.Review {
		t.Fatal(d.Stage, d.Error)
	}
	step(t, e, d, a)
	publishBlockedExact(t, e, d, a, pub)
	if pub.calls != 1 || d.Status != "pr_open" {
		t.Fatal(d.Status, pub.calls)
	}
	runs, _ = e.Store.Runs(d.ID)
	for _, r := range runs {
		if r.ID == d.DecisionValidationRunID {
			if r.Report.Tests[0].Status != "failed" || r.Checks[0].Passed || r.Checks[0].EffectivePassed == nil || !*r.Checks[0].EffectivePassed {
				t.Fatal("observed failure hidden")
			}
		}
	}
	// Another demand adopts the reusable domain decision through the existing
	// coordinator/Policy action and independently executes its own complete gates.
	e.Publisher = pub
	full.preexisting = []core.Preexisting{d.Preexisting.Items[0].Preexisting}
	other := &core.Demand{ID: core.ID(), ProductID: d.ProductID, Product: d.Product, Title: "Second demand", Description: "Independent change", Status: "running", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(), StageHarness: map[core.Stage]string{}}
	e.Store.Put("demand", other.ID, other)
	step(t, e, other, a)
	if !strings.Contains(f.prompts[core.Analysis], full.preexisting[0].Cases[0]) || !strings.Contains(f.prompts[core.Analysis], "Nunca gere nem traduza um ID") {
		t.Fatal("reusable canonical case identity missing from analysis context")
	}
	if other.Status != core.PreexistingPending {
		t.Fatal("second analysis did not wait", other.Status)
	}
	proof := core.Run{ID: core.ID(), Stage: core.ProofStage, InputSHA: other.TargetSHA, Status: "complete", StartedAt: core.Now(), FinishedAt: core.Now()}
	proof.DemandID = proof.ID
	for attempt := 1; attempt <= core.ProofAttempts; attempt++ {
		c := copyCheck(failed.Checks[0])
		c.Attempt = attempt
		c.Environment.CommitSHA = other.TargetSHA
		proof.Checks = append(proof.Checks, c)
	}
	e.Store.Put("run", proof.ID, proof)
	e.Store.Put(core.ProofKind, proof.ID, core.ProofDoc{ID: proof.ID, DemandID: other.ID, Product: &other.Product, TargetSHA: other.TargetSHA, Status: core.ProofDone})
	other.Preexisting.Items[0].Proof = &core.Proof{ID: proof.ID, TargetSHA: other.TargetSHA, Status: core.ProofInconclusive}
	e.Store.Put("demand", other.ID, other)
	adoptExactByPolicy(t, e, other)
	for range 4 {
		step(t, e, other, a)
	}
	if other.Status != "pr_open" || pub.calls != 2 || core.Manual(*other) {
		t.Fatal("second demand failed", other.Status, other.Error, pub.calls)
	}
}

func adoptExactByPolicy(t *testing.T, e *Engine, d *core.Demand) {
	t.Helper()
	set := core.DefaultSettings
	set.CoordinatorMode = core.CoordinatorAuto
	// The evidence book as the test set it (decision 94).
	set.EvidenceBook = e.settings().EvidenceBook
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	answer, ok := e.exactDecisionAnswer(*d, core.SitPreexisting)
	if !ok {
		t.Fatal("no exact deterministic answer")
	}
	c := core.CoordinationDoc{DemandID: d.ID, Situation: core.SitPreexisting, Rule: core.RuleProof, Answer: answer}
	if p, _ := e.match(c, *d, set, time.Now()); p.ID != "" {
		t.Fatal("unexpected preexisting operational authority")
	}
	_, err := e.SavePolicy(core.Policy{Situation: core.SitPreexisting, Action: core.ActDecidePreexisting, Mode: core.PolicyAlways, Scope: core.PolicyScope{ProductIDs: []string{d.ProductID}}}, "Ana", "person", "test")
	if err != nil {
		t.Fatal(err)
	}
	stop := e.currentStop(d.ID)
	if stop == 0 {
		stop, _ = e.Store.EventID(d.ID, core.PreexistingPending, "Exact problem awaits decision")
	}
	e.mu.Lock()
	id, acts, answered := e.ruleAnswer(*d, core.PreexistingPending, stop)
	e.mu.Unlock()
	if !answered || !acts {
		var result core.CoordinationDoc
		e.Store.Get(core.CoordinationKind, id, &result)
		t.Fatalf("exact recommendation did not enter existing policy: %+v", result)
	}
	e.actByPolicy(context.Background(), id)
	*d = load(t, e, d.ID)
	uses, err := e.Store.PolicyUses("", d.ID)
	if err != nil || len(uses) != 1 || d.Status != "queued" {
		t.Fatalf("no operational use: %+v %s %v", uses, d.Status, err)
	}
}

func TestExactGateMaximumCaseCountKeepsOnlyCoveredTargets(t *testing.T) {
	e, d, r := exactFixture(t)
	saveDecision(t, e, &d, r, "A", core.PreexistingIgnore)
	saveDecision(t, e, &d, r, "B", core.PreexistingIgnore)
	acceptDecisions(t, e, &d, core.PreexistingIgnore)
	c := copyCheck(r.Checks[0])
	for i := 2; i < 10000; i++ {
		v := c.CaseResults.Cases[0]
		v.CaseID = fmt.Sprintf("new-%d", i)
		v.Signature = "new-failure"
		c.CaseResults.Cases = append(c.CaseResults.Cases, v)
	}
	c.CaseResults.Total = 10000
	c.CaseResults.Counts.Failed = 10000
	if err := e.applyExactDecisions(d, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.DecisionApplications) != 2 || c.EffectivePassed == nil || *c.EffectivePassed || len(c.CaseResults.Cases) != 10000 {
		t.Fatal("large suite lost pending observations")
	}
}

func TestExactResolveOneCaseWithAnotherAcceptedFailure(t *testing.T) {
	e, d, r := exactFixture(t)
	d.Preexisting.Items[0].Cases = []string{"A"}
	d.Preexisting.Items = append(d.Preexisting.Items, core.PreexistingItem{Preexisting: core.Preexisting{Problem: "Other fault", Checks: []string{"unit"}, Cases: []string{"B"}}})
	e.Store.Put("demand", d.ID, d)
	a := saveDecision(t, e, &d, r, "A", core.PreexistingResolve)
	in := decisionInput(d, r, "B", core.PreexistingIgnore, "demand")
	i := 1
	in.Item = &i
	if _, err := e.CreatePreexistingDecision(d.ID, in, decisionHuman); err != nil {
		t.Fatal(err)
	}
	var err error
	d, err = e.DecidePreexisting(d.ID, []string{core.PreexistingResolve, core.PreexistingIgnore}, "different treatment", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	observed := incidentRun(d, core.Testing, "B")
	e.Store.Put("run", observed.ID, observed)
	if err = e.applyExactDecisions(d, &observed.Checks[0]); err != nil {
		t.Fatal(err)
	}
	if observed.Checks[0].EffectivePassed == nil || !*observed.Checks[0].EffectivePassed {
		t.Fatal("B was not covered")
	}
	if err = e.validateResolutions(&d, observed); err != nil {
		t.Fatal("A passed independently of B", err)
	}
	target := core.RecoveryTarget{CommitSHA: d.CandidateSHA, Configuration: healthConfiguration(d.Product)}
	if !recoveredComponent(a.Component, target, observed.Checks[0]) {
		t.Fatal("accepted B erased real recovery of A")
	}
}

type blockedExactPublisher struct {
	next             *fakePublisher
	started, release chan struct{}
}

func (p *blockedExactPublisher) Open(ctx context.Context, d core.Demand, runs []core.Run, token string) (string, error) {
	close(p.started)
	select {
	case <-p.release:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return p.next.Open(ctx, d, runs, token)
}

func TestExactFailedReportCannotGrantItsOwnException(t *testing.T) {
	e, d, r := exactFixture(t)
	x := saveDecision(t, e, &d, r, "A", core.PreexistingIgnore)
	acceptDecisions(t, e, &d, core.PreexistingIgnore)
	report := core.Report{Verdict: "passed", Summary: "Observed", Evidence: []core.Evidence{{Criterion: "criterion", Action: "execute", Result: "failed"}}, Tests: []core.TestEvidence{{Name: "unit", Command: "tests", Status: "failed", DecisionIDs: []string{x.ID}}}}
	if core.ValidateReport(d.Kind, core.Testing, report) == nil {
		t.Fatal("ordinary validator trusted model ID")
	}
	if err := e.validateReportDecisions(d, core.Testing, report, nil, true); err != nil {
		t.Fatal(err)
	}
	if err := e.validateReportDecisions(d, core.Testing, report, &r, false); err == nil {
		t.Fatal("provisional promise became final acceptance")
	}
	report.Tests[0].DecisionIDs = []string{"invented"}
	if err := e.validateReportDecisions(d, core.Testing, report, nil, true); err == nil {
		t.Fatal("forged decision")
	}
}

func publishBlockedExact(t *testing.T, e *Engine, d *core.Demand, a core.Agent, pub *fakePublisher) {
	// A blocked publisher must not retain the scheduler mutex or prevent work
	// on another product. Changes to this product fail promptly at the boundary.
	blocking := &blockedExactPublisher{next: pub, started: make(chan struct{}), release: make(chan struct{})}
	e.Publisher = blocking
	done := make(chan error, 1)
	go func() { done <- e.Step(context.Background(), d, stageAgent(a, d.Stage)) }()
	select {
	case <-blocking.started:
	case <-time.After(10 * time.Second):
		t.Fatal("publisher not reached")
	}
	independent := make(chan error, 1)
	go func() { independent <- e.WithProductRegistration(func() error { return nil }, "independent-product") }()
	select {
	case err := <-independent:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		close(blocking.release)
		t.Fatal("network publication held scheduler lock")
	}
	if err := e.WithProductRegistration(func() error { return nil }, d.ProductID); !errors.Is(err, ErrDecisionPublicationBusy) {
		close(blocking.release)
		t.Fatal("same product crossed publication barrier", err)
	}
	decisions, err := e.Store.PreexistingDecisions(d.ProductID)
	if err != nil {
		close(blocking.release)
		t.Fatal(err)
	}
	for _, x := range decisions {
		if x.Active(time.Now()) {
			if _, err := e.RevokePreexistingDecision(x.ID, x.Revision, "publication running", decisionHuman); !errors.Is(err, ErrDecisionPublicationBusy) {
				close(blocking.release)
				t.Fatal("revocation crossed publication boundary", err)
			}
			break
		}
	}
	close(blocking.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
