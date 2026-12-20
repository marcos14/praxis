package engine

import (
	"context"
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

// countingRunner counts the checks by name and fails the first ones of unit as told, leaving an
// evidence file and a long output whose end says what failed.
type countingRunner struct {
	*fakeRunner
	calls    map[string]int
	failUnit int
	infra    bool
	envDown  bool
}

func (x *countingRunner) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	if baseCopy(ws) {
		return core.CheckResult{Name: c.Name, Command: c.Command, Passed: true}, nil
	}
	x.calls[c.Name]++
	if c.Name == environmentCheckName {
		if x.envDown {
			return core.CheckResult{Name: c.Name, Command: c.Command, Output: "base de teste não responde"}, errors.New("exit 1")
		}
		return core.CheckResult{Name: c.Name, Command: c.Command, Passed: true}, nil
	}
	if c.Name == "unit" && x.calls[c.Name] <= x.failUnit {
		if x.infra {
			return core.CheckResult{Name: c.Name, Command: c.Command, Output: "container não subiu"}, &runner.InfrastructureError{Err: errors.New("container não subiu")}
		}
		os.MkdirAll(filepath.Join(ws, core.EvidenceDir), 0700)
		os.WriteFile(filepath.Join(ws, core.EvidenceDir, "falha.txt"), []byte("detalhe da falha\n"), 0600)
		return core.CheckResult{Name: c.Name, Command: c.Command, DurationMS: 2000, Output: strings.Repeat("linha de log da compilação\n", 400) + "FALHOU: soma(2,3) devolveu 6"}, errors.New("exit 1")
	}
	return core.CheckResult{Name: c.Name, Command: c.Command, Passed: true, DurationMS: 1500, Output: "ok"}, nil
}

func commitFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *countingRunner, *fakePublisher, func()) {
	t.Helper()
	e, d, a, f, pub := fixture(t)
	cr := &countingRunner{fakeRunner: f, calls: map[string]int{}}
	e.Runner = cr
	step := func() {
		t.Helper()
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(d.Stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	return e, d, a, cr, pub, step
}

func setCommitChecks(e *Engine, v string) {
	s := e.settings()
	s.CommitChecks = v
	e.Store.Put(core.SettingsKind, core.SettingsID, s)
}

func runsOfStage(t *testing.T, e *Engine, d *core.Demand, stage core.Stage) []core.Run {
	t.Helper()
	all, err := e.Store.Runs(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	out := []core.Run{}
	for _, r := range runsByStart(all) {
		if r.Stage == stage {
			out = append(out, r)
		}
	}
	return out
}

// runsByStart orders runs by their start.
func runsByStart(runs []core.Run) []core.Run {
	out := append([]core.Run{}, runs...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && earlier(out[j].StartedAt, out[j-1].StartedAt); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Decision 93: the checks run once, right after development; a tester that changed nothing reuses
// the result, marked as such in the run and in the PR, and testing and review receive it.
func TestCommitChecksRunAfterDevelopmentAndTestingReusesThem(t *testing.T) {
	e, d, _, cr, pub, step := commitFixture(t)
	cr.noTests = true
	step() // analysis
	step() // development
	if d.Stage != core.Testing || cr.calls["unit"] != 1 || len(d.CommitResults) != 1 || !d.CommitResults[0].Passed || d.CommitResults[0].Trigger != core.TriggerDevelopment {
		t.Fatalf("%s %v %+v", d.Stage, cr.calls, d.CommitResults)
	}
	dev := runsOfStage(t, e, d, core.Development)[0]
	if dev.Status != "passed" || dev.CommitChecks == nil || len(dev.CommitChecks.Rounds) != 1 || dev.CommitChecks.Rounds[0].Outcome != core.RoundPassed || len(dev.Checks) != 1 || d.CommitResults[0].RunID != dev.ID {
		t.Fatalf("%+v", dev)
	}
	if !strings.Contains(cr.prompts[core.Development], "VERIFICAÇÕES OFICIAIS DO COMMIT") || !strings.Contains(cr.prompts[core.Development], "rodam logo depois da sua entrega") {
		t.Fatal(cr.prompts[core.Development])
	}
	step() // testing
	if d.Stage != core.Review || cr.calls["unit"] != 1 {
		t.Fatalf("%s %v", d.Stage, cr.calls)
	}
	testing := runsOfStage(t, e, d, core.Testing)[0]
	c := testing.Checks[0]
	if c.Reused == nil || c.Reused.RunID != dev.ID || c.Reused.Trigger != core.TriggerDevelopment || c.Reused.DurationMS != 1500 || !testing.CommitChecks.Rounds[0].Reused || testing.CommitChecks.Rounds[0].SavedMS != 1500 {
		t.Fatalf("%+v", testing)
	}
	p := cr.prompts[core.Testing]
	for _, want := range []string{"VERIFICAÇÕES OFICIAIS DO COMMIT", "já rodaram sobre o commit " + d.CandidateSHA[:12], "- unit: passou", "/input/verificacoes.json", "Não as repita", "só roda as verificações de novo se você tiver mudado arquivos"} {
		if !strings.Contains(p, want) {
			t.Fatalf("without %q:\n%s", want, p)
		}
	}
	if file := string(cr.commitChecks[core.Testing]); !strings.Contains(file, `"origin_run":"`+dev.ID+`"`) || !strings.Contains(file, `"trigger":"development"`) || !strings.Contains(file, `"output_tail":"ok"`) {
		t.Fatal(file)
	}
	step() // review
	if p := cr.prompts[core.Review]; !strings.Contains(p, "VERIFICAÇÕES OFICIAIS DO COMMIT") || strings.Contains(p, "só roda as verificações de novo") || cr.commitChecks[core.Review] == nil {
		t.Fatal(p)
	}
	step() // publish
	if d.Status != "pr_open" || pub.calls != 1 {
		t.Fatal(d.Status, d.Error)
	}
	runs, _ := e.Store.Runs(d.ID)
	if body := forge.Body(*d, runs); !strings.Contains(body, "unit: PASSOU por reuso do resultado do commit; origem "+dev.ID+" (fim do desenvolvimento)") {
		t.Fatal(body)
	}
}

// A tester that writes tests changes the commit: the checks run again on it.
func TestCommitChecksRunAgainWhenTheTesterWritesTests(t *testing.T) {
	e, d, _, cr, _, step := commitFixture(t)
	step()
	step()
	step()
	testing := runsOfStage(t, e, d, core.Testing)[0]
	if d.Stage != core.Review || cr.calls["unit"] != 2 || testing.Checks[0].Reused != nil || testing.CommitChecks.Rounds[0].Trigger != core.TriggerTestingEnd || testing.CommitChecks.Rounds[0].Reused || len(d.CommitResults) != 2 || d.CommitResults[1].SHA != d.CandidateSHA {
		t.Fatalf("%v %+v %+v", cr.calls, testing.CommitChecks, d.CommitResults)
	}
}

// A failure of the code after development goes back to it without a tester, with the end of the
// output and the evidence files of the check; the cycle is counted.
func TestCommitChecksFailureAfterDevelopmentSkipsTester(t *testing.T) {
	e, d, _, cr, _, step := commitFixture(t)
	cr.failUnit = 1
	step()
	step()
	dev := runsOfStage(t, e, d, core.Development)[0]
	if d.Stage != core.Development || d.Iteration != 2 || dev.Status != "changes_requested" || dev.CommitChecks.Rounds[0].Outcome != core.RoundFunctional || len(runsOfStage(t, e, d, core.Testing)) != 0 || cr.prompts[core.Testing] != "" {
		t.Fatalf("%s %d %+v", d.Stage, d.Iteration, dev)
	}
	if len(d.CommitResults) != 1 || d.CommitResults[0].Passed || strings.Join(d.CommitResults[0].Failed, ",") != "unit" {
		t.Fatalf("%+v", d.CommitResults)
	}
	f := d.GateFeedback
	if len(f) != 1 || !strings.HasSuffix(f[0].OutputTail, "FALHOU: soma(2,3) devolveu 6") || len(f[0].OutputTail) > failureTailBytes+10 || len(f[0].Artifacts) != 1 || !strings.HasSuffix(f[0].Artifacts[0], "falha.txt") {
		t.Fatalf("%+v", f)
	}
	step() // development again: the checks pass now
	p := cr.prompts[core.Development]
	if !strings.Contains(p, "RESULTADOS ESTRUTURADOS DAS VERIFICAÇÕES") || !strings.Contains(p, `"output_tail":"[…]`) || !strings.Contains(p, "FALHOU: soma(2,3) devolveu 6") {
		t.Fatal(p)
	}
	if d.Stage != core.Testing || d.GateFeedback != nil || cr.calls["unit"] != 2 {
		t.Fatal(d.Stage, d.GateFeedback, cr.calls)
	}
}

// A round after development that did not end proves nothing: no cycle, the demand goes to testing,
// which runs them before the tester; a tester that changed nothing keeps that round.
func TestCommitChecksOperationalFailureAfterDevelopmentGoesToTesting(t *testing.T) {
	e, d, _, cr, _, step := commitFixture(t)
	cr.failUnit, cr.infra, cr.noTests = 1, true, true
	step()
	step()
	dev := runsOfStage(t, e, d, core.Development)[0]
	if d.Stage != core.Testing || d.Iteration != 1 || len(d.CommitResults) != 0 || dev.Status != "passed" || dev.CommitChecks.Rounds[0].Outcome != core.RoundOperational || d.GateFeedback != nil {
		t.Fatalf("%s %d %+v %+v", d.Stage, d.Iteration, d.CommitResults, dev)
	}
	step()
	testing := runsOfStage(t, e, d, core.Testing)[0]
	if d.Stage != core.Review || cr.calls["unit"] != 2 || len(testing.CommitChecks.Rounds) != 1 || testing.CommitChecks.Rounds[0].Trigger != core.TriggerTestingStart || testing.Checks[0].Reused != nil || !strings.Contains(cr.prompts[core.Testing], "começo dos testes") {
		t.Fatalf("%s %v %+v", d.Stage, cr.calls, testing.CommitChecks)
	}
}

// A failure followed by a check of the environment that fails is not the result of the commit: no
// cycle, and the demand waits for the environment before testing. With the environment up, the
// failure is of the code.
func TestCommitChecksEnvironmentCheckAfterFailure(t *testing.T) {
	for _, down := range []bool{true, false} {
		e, d, _, cr, _, step := commitFixture(t)
		var p core.Product
		e.Store.Get("product", d.ProductID, &p)
		p.EnvironmentCheck = "conferir-base"
		e.Store.Put("product", p.ID, p)
		cr.failUnit, cr.envDown = 1, down
		step()
		step()
		dev := runsOfStage(t, e, d, core.Development)[0]
		if cr.calls[environmentCheckName] != 1 {
			t.Fatal(cr.calls)
		}
		if down {
			if d.Stage != core.Testing || d.Iteration != 1 || d.EnvironmentWait == nil || d.EnvironmentWait.Attempts != 1 || len(d.CommitResults) != 0 || dev.CommitChecks.Rounds[0].Outcome != core.RoundEnvironment || !strings.Contains(d.EnvironmentWait.Reason, "a reprovação não vale como resultado do commit") || !strings.Contains(d.EnvironmentWait.Reason, "base de teste não responde") {
				t.Fatalf("%s %d %+v %+v", d.Stage, d.Iteration, d.EnvironmentWait, dev.CommitChecks)
			}
			continue
		}
		if d.Stage != core.Development || d.Iteration != 2 || d.EnvironmentWait != nil || len(d.CommitResults) != 1 || dev.CommitChecks.Rounds[0].Outcome != core.RoundFunctional {
			t.Fatalf("%s %d %+v", d.Stage, d.Iteration, dev.CommitChecks)
		}
	}
}

// A demand in testing without a result (in course when the rule came) gets one before the tester; a
// failure returns it to development without starting the agent.
func TestCommitChecksTestingStartFailureReturnsWithoutTester(t *testing.T) {
	e, d, _, cr, _, step := commitFixture(t)
	setCommitChecks(e, "off")
	step()
	step()
	if d.Stage != core.Testing || cr.calls["unit"] != 0 || len(d.CommitResults) != 0 {
		t.Fatal(d.Stage, cr.calls)
	}
	setCommitChecks(e, "on")
	cr.failUnit = 1
	step()
	testing := runsOfStage(t, e, d, core.Testing)[0]
	if d.Stage != core.Development || d.Iteration != 2 || !testing.ChecksOnly || testing.Status != "changes_requested" || testing.Report != nil || cr.prompts[core.Testing] != "" || testing.CommitChecks.Rounds[0].Trigger != core.TriggerTestingStart || len(d.GateFeedback) != 1 {
		t.Fatalf("%s %d %+v", d.Stage, d.Iteration, testing)
	}
}

// The key covers the decisions on failures: a decision that changes between development and testing
// makes the checks run again instead of reusing the result.
func TestCommitChecksDecisionChangeForbidsReuse(t *testing.T) {
	e, d, _, cr, _, step := commitFixture(t)
	cr.noTests = true
	step()
	step()
	x := core.PreexistingDecision{ID: core.ID(), Revision: 1, ProductID: d.ProductID, DemandID: d.ID, Action: core.PreexistingIgnore, Scope: "demand", At: core.Now(), Component: core.CauseComponent{Check: "unit", CaseID: "soma"}}
	if err := e.Store.SavePreexistingDecision(x, nil, "decisão de teste"); err != nil {
		t.Fatal(err)
	}
	step()
	testing := runsOfStage(t, e, d, core.Testing)[0]
	if cr.calls["unit"] != 2 || testing.Checks[0].Reused != nil || testing.CommitChecks.Rounds[0].Reused || testing.CommitChecks.Rounds[0].Key == d.CommitResults[0].Key {
		t.Fatalf("%v %+v", cr.calls, testing.CommitChecks)
	}
}

// Off, the checks run only at the end of testing, as before: no round after development, no section
// and no file, no record.
func TestCommitChecksOffKeepsTheChecksAtTheEndOfTesting(t *testing.T) {
	e, d, _, cr, pub, step := commitFixture(t)
	setCommitChecks(e, "off")
	cr.noTests = true
	for range 5 {
		step()
	}
	testing := runsOfStage(t, e, d, core.Testing)[0]
	dev := runsOfStage(t, e, d, core.Development)[0]
	if d.Status != "pr_open" || pub.calls != 1 || cr.calls["unit"] != 1 || len(dev.Checks) != 0 || dev.CommitChecks != nil || testing.CommitChecks != nil || len(testing.Checks) != 1 || testing.Checks[0].Reused != nil || d.CommitResults != nil {
		t.Fatalf("%v %+v %+v", cr.calls, dev, testing)
	}
	for _, s := range []core.Stage{core.Development, core.Testing, core.Review} {
		if strings.Contains(cr.prompts[s], "VERIFICAÇÕES OFICIAIS DO COMMIT") || cr.commitChecks[s] != nil {
			t.Fatal(s, cr.prompts[s])
		}
	}
}

// A run and a demand recorded before decision 93 (without the fields) load and go on: the demand
// in review receives the checks of the testing that approved its commit.
func TestCommitChecksDemandInReviewBeforeTheRule(t *testing.T) {
	e, d, _, cr, pub, step := commitFixture(t)
	setCommitChecks(e, "off")
	step()
	step()
	step()
	if d.Stage != core.Review {
		t.Fatal(d.Stage)
	}
	setCommitChecks(e, "on")
	step()
	if p := cr.prompts[core.Review]; !strings.Contains(p, "VERIFICAÇÕES OFICIAIS DO COMMIT") || !strings.Contains(p, "fim dos testes") {
		t.Fatal(p)
	}
	step()
	if d.Status != "pr_open" || pub.calls != 1 || cr.calls["unit"] != 1 {
		t.Fatal(d.Status, cr.calls)
	}
}

// The flow metrics count the rounds by trigger, executed against reused, and the returns without a
// tester, apart from the testing runs before the rule.
func TestFlowCommitChecks(t *testing.T) {
	e, d, _, cr, _, step := commitFixture(t)
	cr.noTests, cr.failUnit = true, 1
	for range 4 {
		step()
	}
	runs, _ := e.Store.Runs(d.ID)
	old := core.Run{ID: "antiga", Stage: core.Testing, Status: "passed", FinishedAt: core.Now(), Checks: []core.CheckResult{{Name: "unit", Passed: true, DurationMS: 3600000}}}
	m := flowCommitChecks(map[string][]core.Run{d.ID: runs, "outra": {old}}, func(time.Time) bool { return true })
	r := m.Recorded
	if r.Executed[core.TriggerDevelopment] != 2 || r.Reused[core.TriggerTestingEnd] != 1 || r.ReturnedWithoutTester != 1 || r.ChecksOnly != 0 || r.Rounds != 3 {
		t.Fatalf("%+v", r)
	}
	if u := m.Unrecorded; u.Rounds != 1 || u.Executed[core.TriggerTestingEnd] != 1 || u.ExecutedHours[core.TriggerTestingEnd] != 1 {
		t.Fatalf("%+v", u)
	}
}

// The round after development is the same round as before: a VM that freezes once is retried in a
// new VM, and the retried result is the result of the commit.
func TestCommitChecksHungVMAfterDevelopmentIsRetriedOnce(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	h := &hungRunner{fakeRunner: f}
	e.Runner = h
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	h.checkHangs = 1
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	dev := runsOfStage(t, e, d, core.Development)[0]
	if d.Stage != core.Testing || h.checkHangs != 0 || !strings.Contains(eventKinds(t, e, d.ID), "vm_retry") || len(d.CommitResults) != 1 || !d.CommitResults[0].Passed || len(dev.Checks) != 1 || !strings.Contains(dev.Checks[0].Output, "primeira tentativa: VM travada") {
		t.Fatalf("%s %d %+v %+v", d.Stage, h.checkHangs, d.CommitResults, dev.Checks)
	}
}
