package engine

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// The official check that reproves the same failures of the same code again (decision 106).

// sumFails: the case "soma" passes on the base and fails with the demand, always the same way.
func sumFails(base bool, _ string) map[string]string {
	if base {
		return nil
	}
	return map[string]string{"soma": "expected 3, received 4"}
}

// A check the base does not cover returns the demand once. When development delivers the same code and
// the check reproves the same case, the demand does not go round again: the check goes on with a
// reservation, testing and review receive the failure to judge, the PR/MR is a draft that says so and
// never says the failure is not of the demand. The same failure at the end of testing, on the commit
// with the tests of the tester, stays under the reservation.
func TestStalledCheckGoesOnWithAReservation(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	g.cases = sumFails
	runTo(t, e, d, a, core.Development)
	step(t, e, d, a)
	if d.Stage != core.Development || len(d.GateFeedback) != 1 || d.Iteration != 2 {
		t.Fatalf("the first failure returns the demand: %s cycle %d %+v", d.Stage, d.Iteration, d.GateFeedback)
	}
	if core.HumanCheck(*d) || d.Autonomy != nil && len(d.Autonomy.Whole) != 0 {
		t.Fatalf("nothing is reserved on the first failure: %+v", d.Autonomy)
	}
	step(t, e, d, a)
	devs := runsOfStage(t, e, d, core.Development)
	if d.Stage != core.Testing || len(devs) != 2 || len(d.GateFeedback) != 0 || d.Iteration != 2 {
		t.Fatalf("the same failure of the same code goes on: %s cycle %d runs %d %+v", d.Stage, d.Iteration, len(devs), d.GateFeedback)
	}
	second := devs[1]
	if second.Status != "passed" || len(second.Checks) != 1 || !second.Checks[0].BaseStalled() || !second.Checks[0].BaseCovered() || second.Checks[0].Passed {
		t.Fatalf("%s %+v", second.Status, second.Checks)
	}
	if len(d.Autonomy.Whole) != 1 || !d.Autonomy.Whole[0].Stalled || d.Autonomy.Whole[0].Check != "unit" || len(d.Autonomy.Whole[0].Cases) != 1 || d.Autonomy.Whole[0].Cases[0] != "soma" || len(d.Autonomy.Whole[0].Keys) != 1 || !hasKind(d.Autonomy.Decisions, core.AutoStalled) {
		t.Fatalf("%+v", d.Autonomy)
	}
	res := core.LatestResult(*d, d.CandidateSHA)
	if res == nil || !res.Passed || len(res.Stalled) != 1 || res.Stalled[0] != "unit" || len(res.Failed) != 0 {
		t.Fatalf("%+v", res)
	}
	assertCommitEvent(t, e, d.ID, "(fim do desenvolvimento): não devolveram a demanda: unit reprovou de novo as mesmas falhas no mesmo código e segue com ressalva; o resultado vale")
	if len(followUps(t, e)) != 0 || len(d.Autonomy.Problems) != 0 {
		t.Fatalf("a reservation is no problem older than the demand: %+v", d.Autonomy.Problems)
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || len(runsOfStage(t, e, d, core.Development)) != 2 || !core.HumanCheck(*d) || !d.HumanCheck {
		t.Fatalf("%s %s dev %d human %v", d.Status, d.Error, len(runsOfStage(t, e, d, core.Development)), core.HumanCheck(*d))
	}
	// The tester wrote tests: the end of testing ran the checks on another commit and the same failure
	// stayed under the reservation.
	tested := lastStage(t, e, d, core.Testing)
	if tested.Status != "passed" || len(tested.Checks) != 1 || !tested.Checks[0].BaseStalled() {
		t.Fatalf("testing %s %+v", tested.Status, tested.Checks)
	}
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		req := g.requests[stage]
		if len(req) == 0 || !strings.Contains(req[0].Prompt, "VERIFICAÇÃO REPROVADA QUE SEGUE COM RESSALVA") || !strings.Contains(req[0].Prompt, "unit: reprovou no commit") || !strings.Contains(req[0].Prompt, "nos casos: soma") || strings.Contains(req[0].Prompt, "; não é desta demanda") {
			t.Fatalf("%s did not receive the failure to judge", stage)
		}
	}
	runs, _ := e.Store.Runs(d.ID)
	body := forge.Body(*d, runs)
	for _, want := range []string{"**Verificação unit** (reprovada, seguiu com ressalva, decidido sem uma pessoa)", "nos casos soma", "Esta ressalva não diz que a falha não é da demanda", core.AutonomyNames[core.AutoStalled]} {
		if !strings.Contains(body, want) {
			t.Fatalf("the PR/MR lacks %q:\n%s", want, body)
		}
	}
	// Never said to be older than the demand, and one decision only: the round at the end of testing
	// repeated a failure the demand already carried.
	if strings.Contains(body, "; não é desta demanda") || strings.Contains(body, "falhou também na base") || strings.Contains(body, "já falhavam antes dela") || strings.Contains(body, "**D2") {
		t.Fatal(body)
	}
	if !strings.Contains(body, "reprovaram e seguiram com ressalva, sem que a plataforma soubesse dizer se a falha é desta demanda") {
		t.Fatal(body)
	}
	if n := len(d.Autonomy.Whole); n != 2 || d.Autonomy.Whole[1].SHA != d.CandidateSHA || d.Autonomy.Whole[0].SHA == d.CandidateSHA {
		t.Fatalf("the candidate with the tests of the tester keeps the reservation: %+v", d.Autonomy.Whole)
	}
	if len(g.baseRuns()) != 1 {
		t.Fatalf("the base ran %d times", len(g.baseRuns()))
	}
}

// A failure of a case that had not failed on this code returns the demand again. The round whose
// failures are all of cases that already failed on it is released, whatever their messages (decision
// 107) and even when no round before had all of them at once.
func TestStalledNeedsTheSameFailures(t *testing.T) {
	e, d, a, g, _ := baselineFixture(t)
	g.cases = func(base bool, ws string) map[string]string {
		if base {
			return nil
		}
		switch len(runsOfStage(t, e, d, core.Development)) {
		case 1:
			return map[string]string{"soma": "expected 3, received 4"}
		case 2:
			// A case that had not failed on this code: a new failure.
			return map[string]string{"relatorio": "tela de relatórios: erro 500"}
		}
		// The two of them, the first with another message: nothing new.
		return map[string]string{"soma": "expected 3, received 9", "relatorio": "tela de relatórios: erro 500"}
	}
	runTo(t, e, d, a, core.Development)
	for i := 0; i < 2; i++ {
		step(t, e, d, a)
		if d.Stage != core.Development || len(d.GateFeedback) != 1 || core.HumanCheck(*d) {
			t.Fatalf("round %d: a new failure returns the demand: %s %+v", i+1, d.Stage, d.GateFeedback)
		}
	}
	if d.Iteration != 3 || d.Autonomy != nil && len(d.Autonomy.Whole) != 0 {
		t.Fatalf("cycle %d %+v", d.Iteration, d.Autonomy)
	}
	step(t, e, d, a)
	if d.Stage != core.Testing || len(d.Autonomy.Whole) != 1 || len(d.Autonomy.Whole[0].Keys) != 2 {
		t.Fatalf("%s %+v", d.Stage, d.Autonomy)
	}
}

// A case the base covered in a round, that fails with another message in the next round of the same
// code, is no new failure (decision 107): the base no longer covers it, and the round is released with
// it under the reservation instead of returning the demand for the timing of a run.
func TestStalledKnowsACaseTheBaseCoveredBefore(t *testing.T) {
	e, d, a, g, _ := baselineFixture(t)
	g.cases = func(base bool, ws string) map[string]string {
		if base {
			return reportsFail(nil)
		}
		if len(runsOfStage(t, e, d, core.Development)) == 1 {
			return map[string]string{"relatorio": "tela de relatórios: erro 500", "soma": "expected 3, received 4"}
		}
		return map[string]string{"relatorio": "tela de relatórios: erro 502", "soma": "expected 3, received 4"}
	}
	runTo(t, e, d, a, core.Development)
	step(t, e, d, a)
	if d.Stage != core.Development || len(d.GateFeedback) != 1 || core.HumanCheck(*d) {
		t.Fatalf("the first round returns the demand for its own failure: %s %+v", d.Stage, d.GateFeedback)
	}
	step(t, e, d, a)
	if d.Stage != core.Testing || !core.HumanCheck(*d) || len(d.Autonomy.Whole) != 1 || !d.Autonomy.Whole[0].Stalled || len(d.Autonomy.Whole[0].Keys) != 2 {
		t.Fatalf("%s %+v", d.Stage, d.Autonomy)
	}
}

// A whole check that passes on the base and fails with the demand returns it; the same code failing
// again goes on with the reservation, and nothing says the failure is older than the demand: no problem
// separated, no follow-up card, the words of the PR/MR.
func TestStalledWholeCheckIsNeverSaidOlderThanTheDemand(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	g.whole = func(base bool, _ string) bool { return !base }
	runTo(t, e, d, a, core.Development)
	step(t, e, d, a)
	if d.Stage != core.Development || core.HumanCheck(*d) {
		t.Fatalf("%s %+v", d.Stage, d.Autonomy)
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || !d.HumanCheck || len(runsOfStage(t, e, d, core.Development)) != 2 || len(d.Autonomy.Problems) != 0 || len(followUps(t, e)) != 0 {
		t.Fatalf("%s %s %+v", d.Status, d.Error, d.Autonomy)
	}
	runs, _ := e.Store.Runs(d.ID)
	body := forge.Body(*d, runs)
	if !strings.Contains(body, "**Verificação unit** (reprovada, seguiu com ressalva, decidido sem uma pessoa)") || !strings.Contains(body, "a verificação reprovou, no commit") || strings.Contains(body, "falha inteira com e sem a demanda") || strings.Contains(body, core.BaseWholeLine) {
		t.Fatal(body)
	}
}

// A build that fails only with the demand always returns it: nobody can test a code that does not build.
func TestStalledNeverReleasesABuild(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	d.Product.Checks[0].Kind = "build"
	g.whole = func(base bool, _ string) bool { return !base }
	runTo(t, e, d, a, core.Development)
	for i := 0; i < 3; i++ {
		step(t, e, d, a)
	}
	if d.Stage != core.Development || d.TestedSHA != "" || pub.calls != 0 || core.HumanCheck(*d) || len(runsOfStage(t, e, d, core.Development)) != 3 {
		t.Fatalf("%s %s runs %d %+v", d.Stage, d.Status, len(runsOfStage(t, e, d, core.Development)), d.Autonomy)
	}
}

// What a round cannot compare with another one never releases it: a failure that is not of the code,
// a suite that did not end, a build.
func TestUnresolvedSaysWhatCanBeCompared(t *testing.T) {
	functional := &core.CheckFailure{Reason: "functional"}
	cases := func(state string, list ...core.CaseResult) *core.CaseResults {
		return &core.CaseResults{ReportState: "valid", State: state, Cases: list}
	}
	failed := func(id, sig string) core.CaseResult {
		return core.CaseResult{CaseID: id, Name: "caso " + id, Status: "failed", Signature: sig}
	}
	yes := true
	list, ok := unresolved([]core.CheckResult{
		{Name: "build", Kind: "build", Passed: true},
		{Name: "aceita", Failure: functional, EffectivePassed: &yes},
		{Name: "coberta", Failure: functional, Baseline: &core.CheckBaseline{Result: core.BaseCovered}},
		{Name: "e2e", Failure: functional, CaseResults: cases("complete", failed("a", "s1"), failed("b", "s2"), core.CaseResult{CaseID: "c", Status: "passed"}),
			BaselineApplications: []core.BaselineApplication{{CaseID: "a"}}, Baseline: &core.CheckBaseline{Result: core.BaseNotCovered}},
		{Name: "integração", Failure: functional},
	})
	if !ok || len(list) != 2 || list[0].index != 3 || len(list[0].keys) != 1 || list[0].keys[0] != core.GateKey("e2e", "b", "") || list[0].cases[0] != "caso b" || list[1].keys[0] != core.GateKey("integração", "", "") {
		t.Fatalf("%v %+v", ok, list)
	}
	for name, c := range map[string]core.CheckResult{
		"time limit":       {Name: "e2e", Failure: &core.CheckFailure{Reason: "timeout"}},
		"infrastructure":   {Name: "e2e", Failure: &core.CheckFailure{Reason: "infrastructure"}},
		"build":            {Name: "compilar", Kind: "build", Failure: functional},
		"incomplete suite": {Name: "e2e", Failure: functional, CaseResults: cases("incomplete", failed("a", "s1"))},
		"cut suite":        {Name: "e2e", Failure: functional, CaseResults: &core.CaseResults{ReportState: "valid", State: "complete", Truncated: true, Cases: []core.CaseResult{failed("a", "s1")}}},
	} {
		if _, ok := unresolved([]core.CheckResult{c}); ok {
			t.Errorf("%s: a round that cannot be compared was accepted", name)
		}
	}
}

// The section testing and review receive names the cases the base did not cover, and nothing for a
// stage that has no such check.
func TestStalledSectionOfTheStages(t *testing.T) {
	d := core.Demand{CommitChecks: true}
	c := core.CheckResult{Name: "e2e", Baseline: &core.CheckBaseline{Result: core.BaseStalled},
		CaseResults:          &core.CaseResults{ReportState: "valid", State: "complete", Total: 2, Cases: []core.CaseResult{{CaseID: "a", Name: "abre", Status: "failed"}, {CaseID: "b", Name: "soma", Status: "failed"}}},
		BaselineApplications: []core.BaselineApplication{{CaseID: "a"}}}
	in := &runner.CommitChecksInput{SHA: "0123456789abcdef", RunID: "r1", Trigger: core.TriggerDevelopment, Checks: []core.CheckResult{c}}
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		text := runner.CommitChecksSection(d, stage, in)
		if !strings.Contains(text, "VERIFICAÇÃO REPROVADA QUE SEGUE COM RESSALVA") || !strings.Contains(text, "nos casos: soma.") || strings.Contains(text, "abre") || strings.Contains(text, "; não é desta demanda") || !strings.Contains(text, "não devolveram a demanda") {
			t.Fatalf("%s:\n%s", stage, text)
		}
	}
	if text := runner.CommitChecksSection(d, core.Development, in); strings.Contains(text, "SEGUE COM RESSALVA") {
		t.Fatal(text)
	}
	in.Checks[0].Baseline = &core.CheckBaseline{Result: core.BaseCovered}
	if text := runner.CommitChecksSection(d, core.Testing, in); strings.Contains(text, "SEGUE COM RESSALVA") || !strings.Contains(text, "não é desta demanda") {
		t.Fatal(text)
	}
}

// The base covers a failure whose message differs from the one of the candidate only in how many times
// the tool repeated a step while it waited (decision 107): the same failure, the same signature.
func TestBaselineCoversTheSameFailureWithAnotherRepeatCount(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	g.cases = func(base bool, _ string) map[string]string {
		times := "18"
		if base {
			times = "19"
		}
		return map[string]string{"relatorio": "tela de relatórios: erro 500\nCall log:\n  - waiting for the screen\n    " + times + " × locator resolved to <div>…</div>"}
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || len(runsOfStage(t, e, d, core.Development)) != 1 || core.HumanCheck(*d) {
		t.Fatalf("%s %s dev %d", d.Status, d.Error, len(runsOfStage(t, e, d, core.Development)))
	}
	if dev := lastStage(t, e, d, core.Development); len(dev.Checks) != 1 || dev.Checks[0].Baseline == nil || dev.Checks[0].Baseline.Result != core.BaseCovered {
		t.Fatalf("%+v", dev.Checks)
	}
}
