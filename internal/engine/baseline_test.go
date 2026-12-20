package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// A failed official check compared with the commit of the target, without the demand (decision 96).

// baseCall is one check the fake ran: on the base (the copy without feature.txt, which the fake
// development writes) or on the candidate, and the candidate the executor was told.
type baseCall struct {
	base      bool
	candidate string
	check     string
}

// baseRunner answers the checks with a report of the cases "relatorio" and "soma": the failure message
// of each failed one (the same message gives the same signature), on the base or on the candidate.
// With whole, the check gives no cases and fails whole where whole says.
type baseRunner struct {
	*bookRunner
	cases func(base bool, workspace string) map[string]string
	whole func(base bool, workspace string) bool
	// output is the output of a whole check, on the base or on the candidate ("build failed" without it).
	output func(base bool) string
	calls  []baseCall
}

func (g *baseRunner) Check(_ context.Context, d core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	_, err := os.Stat(filepath.Join(workspace, "feature.txt"))
	base := err != nil
	g.calls = append(g.calls, baseCall{base: base, candidate: d.CandidateSHA, check: c.Name})
	if g.whole != nil {
		if g.whole(base, workspace) {
			out := "build failed"
			if g.output != nil {
				out = g.output(base)
			}
			return core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Output: out}, errors.New("exit status 1")
		}
		return core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: true}, nil
	}
	fails := g.cases(base, workspace)
	report := runner.GuestCaseReport{Version: core.CaseContract, Adapter: "robot", ToolVersion: "7.5.1", Configuration: `["suite.robot"]`, Complete: true, Expected: 2}
	for _, name := range []string{"relatorio", "soma"} {
		row := runner.GuestCase{File: "tests/suite.robot", Suite: []string{"Suite"}, Name: name, SourceDigest: strings.Repeat("a", 64), Status: "passed", Attempts: []runner.GuestAttempt{{Status: "passed", DurationMS: 10, DurationComplete: true}}}
		if msg, ok := fails[name]; ok {
			row.Status = "failed"
			row.Attempts = []runner.GuestAttempt{{Status: "failed", FailureType: "assertion", Message: msg, DurationMS: 10, DurationComplete: true}}
		}
		report.Cases = append(report.Cases, row)
	}
	dir := filepath.Join(workspace, core.EvidenceDir)
	os.MkdirAll(dir, 0700)
	b, _ := json.Marshal(report)
	os.WriteFile(filepath.Join(dir, runner.CaseManifest), b, 0600)
	r := core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: len(fails) == 0, DurationMS: 30, Output: "suite completed"}
	if len(fails) > 0 {
		return r, errors.New("exit status 1")
	}
	return r, nil
}

func (g *baseRunner) baseRuns() []baseCall {
	out := []baseCall{}
	for _, c := range g.calls {
		if c.base {
			out = append(out, c)
		}
	}
	return out
}

func baselineFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *baseRunner, *fakePublisher) {
	e, d, a, _, pub, b := separateFixture(t)
	g := &baseRunner{bookRunner: b}
	e.Runner = g
	b.shape[core.Testing] = func(_ runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
	}
	return e, d, a, g, pub
}

// The screen of reports fails on the base and on the candidate, the same way: older than the demand.
func reportsFail(map[string]string) map[string]string {
	return map[string]string{"relatorio": "tela de relatórios: erro 500"}
}

func lastStage(t *testing.T, e *Engine, d *core.Demand, stage core.Stage) core.Run {
	runs := runsOfStage(t, e, d, stage)
	if len(runs) == 0 {
		t.Fatalf("no run of %s", stage)
	}
	return runs[len(runs)-1]
}

// A check that fails in a case that also fails on the base, with the same signature, does not return
// the demand at the end of development nor at the end of testing: it is separated with its follow-up
// card on hold, written in the PR/MR, and the base runs once for the demand (once per key).
func TestBaselineCoveredCaseGoesOnWithoutCycle(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	g.cases = func(bool, string) map[string]string { return reportsFail(nil) }
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || len(runsOfStage(t, e, d, core.Development)) != 1 || len(d.GateFeedback) != 0 {
		t.Fatalf("%s %s dev runs %d feedback %+v", d.Status, d.Error, len(runsOfStage(t, e, d, core.Development)), d.GateFeedback)
	}
	if core.HumanCheck(*d) {
		t.Fatal("a check covered by cases is no human check")
	}
	bases := g.baseRuns()
	if len(bases) != 1 || bases[0].candidate != targetOf(*d) || bases[0].candidate == d.CandidateSHA {
		t.Fatalf("the base ran %+v (target %s)", bases, targetOf(*d))
	}
	if d.Autonomy == nil || len(d.Autonomy.Problems) != 1 || d.Autonomy.Problems[0].Gate == nil || len(d.Autonomy.Problems[0].Gate.Cases) != 1 || d.Autonomy.Problems[0].FollowUp == "" {
		t.Fatalf("%+v", d.Autonomy)
	}
	cards := followUps(t, e)
	if len(cards) != 1 || cards[0].Status != "paused" || len(cards[0].FollowUp.Gates) != 1 || !strings.Contains(cards[0].Description, "decisão 96") {
		t.Fatalf("%+v", cards)
	}
	runs, _ := e.Store.Runs(d.ID)
	body := forge.Body(*d, runs)
	if !strings.Contains(body, "## Decisões tomadas sem uma pessoa") || !strings.Contains(body, "falhou também na base (mesmo caso e assinatura); separado em "+cards[0].Ref) {
		t.Fatal(body)
	}
	dev := lastStage(t, e, d, core.Development)
	testing := lastStage(t, e, d, core.Testing)
	if dev.Baseline == nil || len(dev.Baseline.Rounds) != 1 || len(dev.Baseline.Rounds[0].Executed) != 1 || dev.Baseline.Rounds[0].Trigger != core.TriggerDevelopment || dev.Baseline.Rounds[0].Cases != 1 {
		t.Fatalf("development %+v", dev.Baseline)
	}
	if testing.Status != "passed" || testing.Baseline == nil || len(testing.Baseline.Rounds) != 1 || len(testing.Baseline.Rounds[0].Reused) != 1 || len(testing.Baseline.Rounds[0].Executed) != 0 || testing.Baseline.Rounds[0].Trigger != core.TriggerTestingEnd {
		t.Fatalf("testing %s %+v", testing.Status, testing.Baseline)
	}
	for _, c := range testing.Checks {
		if !c.BaseCovered() || c.Baseline.Result != core.BaseCovered || len(c.BaselineApplications) != 1 || c.BaselineApplications[0].FollowRef != cards[0].Ref || c.EffectivePassed != nil {
			t.Fatalf("%+v", c)
		}
	}
	if kinds := eventKinds(t, e, d.ID); !strings.Contains(kinds, "baseline") || strings.Contains(kinds, core.PreexistingPending) {
		t.Fatal(kinds)
	}
	// The round says what happened, never "passaram" (part 4b).
	assertCommitEvent(t, e, d.ID, "(fim do desenvolvimento): não devolveram a demanda: unit falhou só em casos que também falham sem a demanda, no commit de destino; o resultado vale")
	in, _ := ReadFlow(e.Store)
	in.From, in.To = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	m := Flow(in).Autonomy.Baseline
	if m.Rounds != 2 || m.Executed != 1 || m.Reused != 1 || m.Covered != 2 || m.Cases != 2 || m.NotCovered != 0 {
		t.Fatalf("%+v", m)
	}
}

// A case that passes on the base is a defect of the demand: it returns to development, as before, and
// nothing is separated. The base is not run again to confirm.
func TestBaselinePassedAtBaseReturnsTheDemand(t *testing.T) {
	e, d, a, g, _ := baselineFixture(t)
	g.cases = func(base bool, _ string) map[string]string {
		if base {
			return nil
		}
		return map[string]string{"soma": "expected 3, received 4"}
	}
	runTo(t, e, d, a, core.Development)
	for i := 0; i < 3 && len(runsOfStage(t, e, d, core.Development)) < 2 && d.Stage != core.Testing; i++ {
		step(t, e, d, a)
	}
	if d.Stage != core.Development || len(d.GateFeedback) != 1 || len(d.GateFeedback[0].Cases) != 1 || !strings.Contains(d.GateFeedback[0].Message, "passou ou não falhou na base") {
		t.Fatalf("%s %+v", d.Stage, d.GateFeedback)
	}
	if (d.Autonomy != nil && len(d.Autonomy.Problems) != 0) || len(followUps(t, e)) != 0 || len(g.baseRuns()) != 1 {
		t.Fatalf("%+v %d", d.Autonomy, len(g.baseRuns()))
	}
}

// When some cases fail on the base and one does not, the check still returns the demand, with only the
// case of the demand to correct; the covered one is separated, and once the demand corrects its case
// the check stops returning it, citing the same problem.
func TestBaselinePartialCoverageReturnsOnlyTheCaseOfTheDemand(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	g.cases = func(base bool, _ string) map[string]string {
		out := reportsFail(nil)
		if !base && len(runsOfStage(t, e, d, core.Development)) < 2 {
			out["soma"] = "expected 3, received 4"
		}
		return out
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	devs := runsOfStage(t, e, d, core.Development)
	if d.Status != "pr_open" || pub.calls != 1 || len(devs) != 2 {
		t.Fatalf("%s %s %d", d.Status, d.Error, len(devs))
	}
	first := devs[0]
	if len(first.Checks) != 1 || first.Checks[0].BaseCovered() || first.Checks[0].Baseline.Result != core.BaseNotCovered || len(first.Checks[0].BaselineApplications) != 1 {
		t.Fatalf("%+v", first.Checks)
	}
	if len(d.Autonomy.Problems) != 1 || len(followUps(t, e)) != 1 {
		t.Fatalf("one problem for the same case: %+v", d.Autonomy.Problems)
	}
	if req := g.requests[core.Development]; len(req) != 2 || !strings.Contains(req[1].Prompt, "não são para corrigir aqui") {
		t.Fatalf("development did not receive the covered case apart: %d", len(req))
	}
	if len(g.baseRuns()) != 1 {
		t.Fatalf("the base ran %d times", len(g.baseRuns()))
	}
}

// The base result answers a round only by the same case and signature: when the failure changes on a
// later round (the mutable database), the comparison is made again and the demand returns.
func TestBaselineCoverageIsNotAPermanentWaiver(t *testing.T) {
	e, d, a, g, _ := baselineFixture(t)
	g.cases = func(base bool, ws string) map[string]string {
		if _, err := os.Stat(filepath.Join(ws, "feature_test.go")); err == nil && !base {
			return map[string]string{"relatorio": "tela de relatórios: tempo esgotado"}
		}
		return reportsFail(nil)
	}
	runTo(t, e, d, a, core.Testing)
	for i := 0; i < 3 && d.Stage == core.Testing; i++ {
		step(t, e, d, a)
	}
	if d.Stage != core.Development || len(d.GateFeedback) != 1 || !strings.Contains(d.GateFeedback[0].Message, "outra assinatura") {
		t.Fatalf("%s %+v", d.Stage, d.GateFeedback)
	}
	if len(g.baseRuns()) != 1 {
		t.Fatalf("the base ran %d times", len(g.baseRuns()))
	}
}

// The end of testing with the commit checks of decision 93 off (the old path of the gates): a covered
// failure does not return the demand there either.
func TestBaselineCoveredAtTestingEndWithoutCommitChecks(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	setCommitChecks(e, "off")
	g.cases = func(base bool, ws string) map[string]string {
		_, tested := os.Stat(filepath.Join(ws, "feature_test.go"))
		if base || tested == nil {
			return reportsFail(nil)
		}
		return nil
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || len(runsOfStage(t, e, d, core.Development)) != 1 || len(runsOfStage(t, e, d, core.Testing)) != 1 {
		t.Fatalf("%s %s", d.Status, d.Error)
	}
	if r := lastStage(t, e, d, core.Testing); r.Baseline == nil || len(r.Baseline.Rounds[0].Covered) != 1 {
		t.Fatalf("%+v", r.Baseline)
	}
}

// A check without cases that fails whole on the base and on the candidate showed nothing about the
// demand: it goes on with a reservation, a draft PR/MR that says so in simple words.
func TestBaselineWholeCheckGoesOnAsHumanCheck(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	g.whole = func(bool, string) bool { return true }
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || len(runsOfStage(t, e, d, core.Development)) != 1 || !core.HumanCheck(*d) || !d.HumanCheck {
		t.Fatalf("%s %s %v", d.Status, d.Error, core.HumanCheck(*d))
	}
	runs, _ := e.Store.Runs(d.ID)
	body := forge.Body(*d, runs)
	if !strings.Contains(body, "esta verificação não mostrou nada sobre esta demanda: ela falha inteira com e sem a demanda") || !strings.Contains(body, core.BaseWholeLine) || strings.Contains(body, "não é desta demanda") {
		t.Fatal(body)
	}
	if len(d.Autonomy.Whole) == 0 || d.Autonomy.Decisions[len(d.Autonomy.Decisions)-1].Kind != core.AutoWhole && !hasKind(d.Autonomy.Decisions, core.AutoWhole) {
		t.Fatalf("%+v", d.Autonomy)
	}
	if cards := followUps(t, e); len(cards) != 1 || cards[0].FollowUp.Gates[0] != core.GateKey("unit", "", "") {
		t.Fatalf("%+v", cards)
	}
	assertCommitEvent(t, e, d.ID, "(fim do desenvolvimento): não devolveram a demanda: unit falhou inteira com e sem a demanda; o resultado vale")
}

// assertCommitEvent: some commit_checks event of id has want, and none says the checks passed while a
// check failed.
func assertCommitEvent(t *testing.T, e *Engine, id, want string) {
	t.Helper()
	found := false
	for _, ev := range eventsOf(t, e, id, "commit_checks") {
		found = found || strings.Contains(ev.Message, want)
		if strings.Contains(ev.Message, ": passaram") {
			t.Fatalf("a round with a failed check said it passed: %s", ev.Message)
		}
	}
	if !found {
		t.Fatalf("no event with %q: %+v", want, eventsOf(t, e, id, "commit_checks"))
	}
}

func hasKind(list []core.AutoDecision, kind string) bool {
	for _, x := range list {
		if x.Kind == kind {
			return true
		}
	}
	return false
}

// A whole check that passes on the base is of the demand: never released.
func TestBaselineWholeCheckPassingAtBaseIsNeverReleased(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	g.whole = func(base bool, _ string) bool { return !base }
	b := g.bookRunner
	b.shape[core.Testing] = func(_ runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		res.Report.Preexisting = []core.Preexisting{failingUnit()}
	}
	runTo(t, e, d, a, core.Development)
	for i := 0; i < 3 && len(runsOfStage(t, e, d, core.Development)) < 2 && d.Stage != core.Testing; i++ {
		step(t, e, d, a)
	}
	if d.TestedSHA != "" || d.Stage != core.Development || pub.calls != 0 || (d.Autonomy != nil && len(d.Autonomy.Problems) != 0) || len(followUps(t, e)) != 0 || core.HumanCheck(*d) {
		t.Fatalf("%s %s %+v", d.Stage, d.Status, d.Autonomy)
	}
}

// A second demand of the product on the same target reuses the result of the base, and cites the card.
func TestBaselineSecondDemandReusesTheBase(t *testing.T) {
	e, d, a, g, _ := baselineFixture(t)
	g.cases = func(bool, string) map[string]string { return reportsFail(nil) }
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || len(g.baseRuns()) != 1 {
		t.Fatalf("%s %d", d.Status, len(g.baseRuns()))
	}
	second := &core.Demand{ID: core.ID(), ProductID: d.ProductID, Product: d.Product, Title: "Segunda demanda", Description: "Outra especificação independente", Acceptance: d.Acceptance, Status: "running", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(), StageHarness: map[core.Stage]string{}}
	e.Store.Put("demand", second.ID, second)
	runTo(t, e, second, a, core.Publish)
	step(t, e, second, a)
	if second.Status != "pr_open" || targetOf(*second) != targetOf(*d) {
		t.Fatalf("%s %s", second.Status, second.Error)
	}
	if len(g.baseRuns()) != 1 {
		t.Fatalf("the second demand ran the base again: %d", len(g.baseRuns()))
	}
	dev := lastStage(t, e, second, core.Development)
	if dev.Baseline == nil || len(dev.Baseline.Rounds[0].Reused) != 1 {
		t.Fatalf("%+v", dev.Baseline)
	}
	if len(followUps(t, e)) != 1 || second.Autonomy == nil || !second.Autonomy.Problems[0].Cited || !hasKind(second.Autonomy.Decisions, core.AutoSeparateCited) {
		t.Fatalf("%+v", second.Autonomy)
	}
}

// A stage that declares the failure of an official check under the rule releases nothing and stops
// nothing: the item is an observation, the blocked report is corrected in the session, and the check
// that passes is just a check that passed.
func TestBaselineDeclaredGateItemIsAnObservation(t *testing.T) {
	e, d, a, g, _ := baselineFixture(t)
	g.cases = func(bool, string) map[string]string { return nil }
	b := g.bookRunner
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		if strings.Contains(req.Prompt, "use verdict=blocked, entregue o resto do trabalho e preencha checks") || !strings.Contains(req.Prompt, "o controlador roda a verificação que falhou no commit de destino") {
			t.Error("testing with the stop of decision 35")
		}
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		gate := failingUnit()
		gate.Checks = []string{"unit"}
		res.Report.Preexisting = []core.Preexisting{gate}
		res.Report.Verdict = "blocked"
	}
	b.fix = func(_ runner.Request, last runner.Result) runner.Result {
		last.Report.Verdict = "passed"
		return last
	}
	runTo(t, e, d, a, core.Review)
	if d.Status == core.PreexistingPending || d.Preexisting != nil || len(b.messages) != 1 || !strings.Contains(b.messages[0], "o controlador roda a verificação que falhou no commit de destino") {
		t.Fatalf("%s %+v %v", d.Status, d.Preexisting, b.messages)
	}
	if len(d.Autonomy.Problems) != 1 || d.Autonomy.Problems[0].Verified || d.Autonomy.Problems[0].FollowUp != "" || len(followUps(t, e)) != 0 || len(core.WaivedChecks(*d)) != 0 {
		t.Fatalf("%+v", d.Autonomy.Problems)
	}
}

// With the rule off, the old path: no base runs, the failure returns the demand.
func TestBaselineSwitchOffRunsNoBase(t *testing.T) {
	e, d, a, g, _ := baselineFixture(t)
	setSeparate(e, "off")
	g.cases = func(bool, string) map[string]string { return reportsFail(nil) }
	runTo(t, e, d, a, core.Development)
	for i := 0; i < 3 && len(runsOfStage(t, e, d, core.Development)) < 2 && d.Stage != core.Testing; i++ {
		step(t, e, d, a)
	}
	if len(g.baseRuns()) != 0 || d.Stage != core.Development || len(d.GateFeedback) != 1 {
		t.Fatalf("%d %s", len(g.baseRuns()), d.Stage)
	}
	if r := runsOfStage(t, e, d, core.Development)[0]; r.Baseline != nil || r.Checks[0].Baseline != nil {
		t.Fatal("a comparison with the rule off")
	}
}

// Old records load as before: a run and a demand without the fields of decision 96.
func TestBaselineOldRecordsLoadAsBefore(t *testing.T) {
	var c core.CheckResult
	if err := json.Unmarshal([]byte(`{"name":"unit","passed":false,"failure":{"reason":"functional"}}`), &c); err != nil || c.BaseCovered() || c.Baseline != nil || core.BaselineLine(c) != "" {
		t.Fatal(err)
	}
	var d core.Demand
	if err := json.Unmarshal([]byte(`{"id":"x","candidate_sha":"c","autonomy":{"decisions":[]}}`), &d); err != nil || core.HumanCheck(d) || len(d.Baselines) != 0 {
		t.Fatal(err)
	}
}

// A whole check that fails with and without the demand shows nothing about it: testing receives the two
// outputs, compares them and returns the demand by a regression that appears only with it, citing the
// two excerpts; development sees them; on its next commit the check fails whole on both sides again,
// is covered again (the base is not run again), testing compares again and approves, and the PR/MR
// goes as a human check that says the comparison was asked, never that the failure is not of the demand.
func TestBaselineWholeCheckComparedByTheStages(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	g.whole = func(bool, string) bool { return true }
	baseOut := "FAIL relatorio.test.js (tela de relatórios: erro 500)\ntests 2, failed 1"
	g.output = func(base bool) string {
		if base || d.Iteration > 1 {
			return baseOut
		}
		return "FAIL relatorio.test.js (tela de relatórios: erro 500)\nFAIL soma.test.js (esperado 3, recebido 4)\ntests 2, failed 2"
	}
	b := g.bookRunner
	type checks struct {
		Checks []struct {
			Name           string   `json:"name"`
			Result         string   `json:"result"`
			OutputTail     string   `json:"output_tail"`
			BaseCommit     string   `json:"base_commit"`
			BaseRun        string   `json:"base_run"`
			BaseOutputTail *string  `json:"base_output_tail"`
			BaseArtifacts  []string `json:"base_artifacts"`
		} `json:"checks"`
	}
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		var in checks
		if err := json.Unmarshal(req.CommitChecks, &in); err != nil || len(in.Checks) != 1 {
			t.Fatalf("%v %s", err, req.CommitChecks)
		}
		c := in.Checks[0]
		if c.BaseOutputTail == nil || *c.BaseOutputTail != baseOut || c.BaseCommit != targetOf(req.Demand) || c.BaseRun == "" || !strings.Contains(c.Result, core.BaseWholeLine) || strings.Contains(c.Result, "não é desta demanda") {
			t.Fatalf("%+v", c)
		}
		if !strings.Contains(req.Prompt, "VERIFICAÇÃO QUE FALHOU INTEIRA COM E SEM A DEMANDA") || !strings.Contains(req.Prompt, "basis=regression") || !strings.Contains(req.Prompt, "Não rode a verificação de novo nos dois commits") {
			t.Fatal("testing without the comparison of the two outputs")
		}
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		if !strings.Contains(c.OutputTail, "soma.test.js") {
			// The same output on both sides: nothing only of the demand, and the finding confirmed.
			res.Report.Tests = append(res.Report.Tests, core.TestEvidence{Name: "comparação das saídas", Command: "comparar output_tail e base_output_tail de unit", Status: "passed"})
			res.Report.FindingDetails = []core.Finding{{ID: "REG-01", Title: "soma.test.js falha só com a demanda", Criterion: "c", Reproduce: "Comparar as duas saídas de unit", Kind: "defect", State: "confirmed", Discovery: "regression", Evidence: "comparar output_tail e base_output_tail de unit"}}
			return
		}
		out := filepath.Join(e.Root, "runs", req.Run.ID, "output")
		os.MkdirAll(out, 0755)
		os.WriteFile(filepath.Join(out, "unit-base.txt"), []byte(*c.BaseOutputTail), 0644)
		os.WriteFile(filepath.Join(out, "unit-candidato.txt"), []byte(c.OutputTail), 0644)
		res.Report.Verdict, res.Report.Summary = "changes_requested", "A verificação unit falha em soma.test.js só com a demanda."
		res.Report.FindingDetails = []core.Finding{{ID: "REG-01", Title: "soma.test.js falha só com a demanda", Criterion: "c", Reproduce: "Comparar output_tail e base_output_tail da verificação unit em verificacoes.json", Kind: "defect", State: "open", Discovery: "regression",
			Basis: core.BasisRegression, BaseEvidence: "unit-base.txt", Evidence: "unit-candidato.txt", Usage: "README.md:1"}}
		res.Report.Findings = []string{"[DEFEITO] soma.test.js falha só com a demanda"}
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || !core.HumanCheck(*d) || !d.HumanCheck {
		t.Fatalf("%s %s %v", d.Status, d.Error, core.HumanCheck(*d))
	}
	tests := runsOfStage(t, e, d, core.Testing)
	devs := runsOfStage(t, e, d, core.Development)
	if len(tests) != 2 || tests[0].Status != "changes_requested" || tests[1].Status != "passed" || len(devs) != 2 || d.Iteration != 2 {
		t.Fatalf("testing %d %v, development %d, cycle %d", len(tests), tests[0].Status, len(devs), d.Iteration)
	}
	if tests[0].Convergence == nil || tests[0].Convergence.Blocking[core.BasisRegression] != 1 {
		t.Fatalf("the regression did not return the demand: %+v", tests[0].Convergence)
	}
	// Development back from testing sees the finding and the two outputs; its first entry, nothing.
	reqs := b.requests[core.Development]
	if len(reqs[0].CommitChecks) != 0 || strings.Contains(reqs[0].Prompt, "FALHOU INTEIRA COM E SEM A DEMANDA") {
		t.Fatal("development received a comparison before any")
	}
	back := reqs[len(reqs)-1]
	var in checks
	if err := json.Unmarshal(back.CommitChecks, &in); err != nil || len(in.Checks) != 1 || in.Checks[0].BaseOutputTail == nil || !strings.Contains(in.Checks[0].OutputTail, "soma.test.js") {
		t.Fatalf("%v %s", err, back.CommitChecks)
	}
	if !strings.Contains(back.Prompt, "use os dois para o achado que a cita") || !strings.Contains(strings.Join(back.Demand.Feedback, "\n"), "REG-01") {
		t.Fatal("development without the two outputs or the finding")
	}
	// The base ran once; the check was covered at both ends of development, without a cycle of its own.
	if len(g.baseRuns()) != 1 {
		t.Fatalf("the base ran %d times", len(g.baseRuns()))
	}
	for _, r := range devs {
		if r.Baseline == nil || len(r.Baseline.Rounds) == 0 || len(r.Baseline.Rounds[0].Whole) != 1 {
			t.Fatalf("%+v", r.Baseline)
		}
	}
	runs, _ := e.Store.Runs(d.ID)
	body := forge.Body(*d, runs)
	if !strings.Contains(body, "A comparação das duas saídas, com e sem a demanda, foi pedida aos testes e à homologação.") || strings.Contains(body, "não é desta demanda") || strings.Contains(body, "alguém comparou") {
		t.Fatal(body)
	}
	events, _ := e.Store.Events(d.ID, 0)
	for _, ev := range events {
		if ev.Kind == "baseline" && strings.Contains(ev.Message, "não é desta demanda") {
			t.Fatal(ev.Message)
		}
	}
}

// A demand whose regression in a whole check is never corrected is not a loop without end: each entry
// of testing compares again and returns it, and the limit of cycles stops it as before.
func TestBaselineWholeCheckComparisonKeepsTheCycleLimit(t *testing.T) {
	e, d, a, g, pub := baselineFixture(t)
	// The limit of cycles of the product, as before the cost ceiling (decision 97), which replaces it
	// when on (cost_test.go).
	withSettings(t, e, func(s *core.Settings) { s.CostCeiling = "off" })
	g.whole = func(bool, string) bool { return true }
	g.output = func(base bool) string {
		if base {
			return "FAIL relatorio.test.js\ntests 2, failed 1"
		}
		return "FAIL relatorio.test.js\nFAIL soma.test.js\ntests 2, failed 2"
	}
	g.bookRunner.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		out := filepath.Join(e.Root, "runs", req.Run.ID, "output")
		os.MkdirAll(out, 0755)
		os.WriteFile(filepath.Join(out, "unit-base.txt"), []byte("FAIL relatorio.test.js"), 0644)
		os.WriteFile(filepath.Join(out, "unit-candidato.txt"), []byte("FAIL soma.test.js"), 0644)
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		res.Report.Verdict, res.Report.Summary = "changes_requested", "soma.test.js falha só com a demanda."
		res.Report.FindingDetails = []core.Finding{{ID: "REG-01", Title: "soma.test.js falha só com a demanda", Criterion: "c", Reproduce: "Comparar as duas saídas de unit", Kind: "defect", State: "open", Discovery: "regression",
			Basis: core.BasisRegression, BaseEvidence: "unit-base.txt", Evidence: "unit-candidato.txt", Usage: "README.md:1"}}
		res.Report.Findings = []string{"[DEFEITO] soma.test.js falha só com a demanda"}
	}
	for i := 0; i < 20 && d.Status != "failed" && d.Status != "pr_open"; i++ {
		step(t, e, d, a)
	}
	if d.Status != "failed" || !d.CycleLimit || pub.calls != 0 || d.Iteration != d.Product.MaxIterations || len(runsOfStage(t, e, d, core.Testing)) != d.Product.MaxIterations {
		t.Fatalf("%s %v cycle %d, testing %d", d.Status, d.CycleLimit, d.Iteration, len(runsOfStage(t, e, d, core.Testing)))
	}
	if len(g.baseRuns()) != 1 {
		t.Fatalf("the base ran %d times", len(g.baseRuns()))
	}
}
