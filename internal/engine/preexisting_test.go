package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// preRunner declares preexisting problems in the analysis, with the verdict the test sets.
type preRunner struct {
	*ruleRunner
	problems []core.Preexisting
	verdict  string
}

func (r *preRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	res, err := r.ruleRunner.Execute(ctx, req)
	if req.Run.Stage == core.Analysis {
		res.Report.Preexisting = append([]core.Preexisting{}, r.problems...)
		if r.verdict != "" {
			res.Report.Verdict = r.verdict
		}
	}
	return res, err
}

func failingUnit() core.Preexisting {
	return core.Preexisting{Problem: "ProdutoIT.precoCalculado falha na base compartilhada", Where: "api/src/test/java/ProdutoIT.java:365", Reproduce: "mvn verify -Dit.test=ProdutoIT", Impact: "a verificação unit reprova", Checks: []string{"UNIT"}}
}

// A bug whose analysis declares a preexisting problem stops before development, is never
// scheduled, and goes on once a human decides. Ignored, the gate it makes fail is waived: the
// failure is recorded and the demand reaches its PR.
func TestBugPreexistingIgnoredWaivesTheGate(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	pr := &preRunner{ruleRunner: &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule(), core.Review: keepsRule()}}, problems: []core.Preexisting{failingUnit()}}
	e.Runner = pr
	d.Kind = core.Bug
	step(t, e, d, a)
	if d.Stage != core.Analysis || d.Status != core.PreexistingPending || core.Column(*d) != "analysis" || d.Preexisting == nil || len(d.Preexisting.Items) != 1 {
		t.Fatalf("%+v", d)
	}
	if got := d.Preexisting.Items[0].Checks; len(got) != 1 || got[0] != "unit" {
		t.Fatal("check name not normalized", got)
	}
	if !strings.Contains(eventKinds(t, e, d.ID), "stage_completed,preexisting_pending") {
		t.Fatal(eventKinds(t, e, d.ID))
	}
	e.Store.Put("agent", a.ID, a)
	tickAndWait(e)
	if saved := load(t, e, d.ID); saved.Status != core.PreexistingPending || len(pr.patches) != 1 {
		t.Fatal("scheduler took a demand waiting for a decision", saved.Status)
	}
	if _, err := e.DecidePreexisting(d.ID, nil, "", "Ana"); err == nil {
		t.Fatal("decided without a choice")
	}
	if _, err := e.DecidePreexisting(d.ID, []string{"talvez"}, "", "Ana"); err == nil {
		t.Fatal("accepted an invalid choice")
	}
	decided, err := e.DecidePreexisting(d.ID, []string{core.PreexistingIgnore}, "Corrigido no card 1890.", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	it := decided.Preexisting.Items[0]
	if decided.Stage != core.Development || decided.Status != "queued" || it.Decision != core.PreexistingIgnore || it.By != "Ana" || it.Text != "Corrigido no card 1890." {
		t.Fatalf("%+v", decided)
	}
	if _, err = e.DecidePreexisting(d.ID, []string{core.PreexistingIgnore}, "", "Ana"); !errors.Is(err, ErrNoPreexisting) {
		t.Fatal("decided twice", err)
	}
	*d = decided
	f.failCheck = true
	untilPR(t, e, d, a)
	if pub.calls != 1 {
		t.Fatal(pub.calls)
	}
	if p := f.prompts[core.Development]; !strings.Contains(p, "A IGNORAR") || strings.Contains(p, "A RESOLVER") {
		t.Fatal("decision missing from development", p)
	}
	runs, _ := e.Store.Runs(d.ID)
	waived := false
	for _, r := range runs {
		for _, c := range r.Checks {
			waived = waived || (c.Waived && !c.Passed)
		}
	}
	if !waived {
		t.Fatal("gate not recorded as waived")
	}
}

// The analysis of an improvement that stops only for a preexisting problem goes on as approved:
// the problem is decided with the proposal. Resolved, it is part of the request and the failing
// gate still holds the demand.
func TestImprovementPreexistingDecidedWithTheProposal(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	pr := &preRunner{ruleRunner: &ruleRunner{fakeRunner: f}, problems: []core.Preexisting{failingUnit()}, verdict: "blocked"}
	e.Runner = pr
	d.Kind = core.Improvement
	step(t, e, d, a)
	if d.Status != core.AwaitingApproval || !core.PreexistingUndecided(*d) {
		t.Fatalf("%+v", d)
	}
	if p := f.prompts[core.Analysis]; !strings.Contains(p, "PROBLEMAS PREEXISTENTES") || strings.Contains(p, "Uma aprovação com teste failed") {
		t.Fatal("analysis prompt", p)
	}
	if _, err := e.ApproveProposal(d.ID, "Bruno", nil); err == nil {
		t.Fatal("approved without deciding the preexisting problem")
	}
	approved, err := e.ApproveProposal(d.ID, "Bruno", []string{core.PreexistingResolve})
	if err != nil {
		t.Fatal(err)
	}
	if approved.Stage != core.Development || approved.Preexisting.Items[0].Decision != core.PreexistingResolve {
		t.Fatalf("%+v", approved)
	}
	*d = approved
	step(t, e, d, a)
	if p := f.prompts[core.Development]; !strings.Contains(p, "A RESOLVER") || !strings.Contains(p, "Uma aprovação com teste failed") {
		t.Fatal("development prompt", p)
	}
	f.failCheck = true
	step(t, e, d, a)
	if d.Stage != core.Development || len(d.Feedback) == 0 {
		t.Fatalf("a resolved problem waived the gate: %+v", d)
	}
}

// A declaration that cites a check the product does not have is refused.
func TestPreexistingWithUnknownCheckIsRefused(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	p := failingUnit()
	p.Checks = []string{"Integração inexistente"}
	e.Runner = &preRunner{ruleRunner: &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule()}}, problems: []core.Preexisting{p}}
	d.Kind = core.Bug
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil || !strings.Contains(err.Error(), "não é uma verificação obrigatória") {
		t.Fatal(err)
	}
}

// A gate that did not finish proves nothing: a waiver does not cover it.
func TestWaivableOnlyForTheGateOwnFailure(t *testing.T) {
	ctx := context.Background()
	if !waivable(ctx, errors.New("exit status 1")) {
		t.Fatal("command failure")
	}
	for _, err := range []error{runner.ErrVMHung, runner.ErrGateSessionLost, runner.ErrNoResources, runner.StageLimit(5)} {
		if waivable(ctx, err) {
			t.Fatal("waived", err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if waivable(cancelled, errors.New("exit status 1")) {
		t.Fatal("waived after cancellation")
	}
}
