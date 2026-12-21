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

func setAutoRetry(e *Engine, v string) {
	s := e.settings()
	s.AutoRetry = v
	e.Store.Put(core.SettingsKind, core.SettingsID, s)
}

// flakyRunner fails the next Executes with errs, in order (nil: the stage runs), and keeps the prompts.
type flakyRunner struct {
	*fakeRunner
	errs    []error
	prompts []string
}

func (r *flakyRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	r.prompts = append(r.prompts, req.Prompt)
	if len(r.errs) > 0 {
		err := r.errs[0]
		r.errs = r.errs[1:]
		if err != nil {
			return runner.Result{}, err
		}
	}
	return r.fakeRunner.Execute(ctx, req)
}

// killed is the error of a harness whose container was stopped from outside in the middle of the stage.
func killed() error { return errors.New("container terminou com erro: exit status 137") }

func shortDelays(t *testing.T, d time.Duration) {
	t.Helper()
	old := recoveryDelays
	recoveryDelays = []time.Duration{d, d, d}
	t.Cleanup(func() { recoveryDelays = old })
}

// recoveryFixture is a demand queued for development, under the scheduler, with a team of accounts.
func recoveryFixture(t *testing.T) (*Engine, *core.Demand, *flakyRunner) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	withSettings(t, e, func(s *core.Settings) { s.RoleSessions = "off" })
	r := &flakyRunner{fakeRunner: f}
	e.Runner = r
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil || d.Stage != core.Development {
		t.Fatal(err, d.Stage, d.Status)
	}
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	team(t, e, a)
	return e, d, r
}

func runCount(t *testing.T, e *Engine, d *core.Demand) int {
	t.Helper()
	runs, _ := e.Store.Runs(d.ID)
	return len(runs)
}

// A harness killed in the middle of development goes back to the queue by itself, after a wait that
// holds no slot: nothing starts before its moment; then the same stage runs from the same commit, without
// a cycle, and the re-entry is recorded as resolved, as a decision without a person, and outside the
// operational count of the budget (which counts the stops a person retried).
func TestAutoRetryHarnessWaitsThenResolves(t *testing.T) {
	shortDelays(t, 400*time.Millisecond)
	e, d, r := recoveryFixture(t)
	r.errs = []error{killed()}
	saved := tickDemand(t, e, d.ID)
	if saved.Status != "queued" || saved.Stage != core.Development || saved.Iteration != 1 || saved.Recovery == nil || saved.Recovery.Pending == nil {
		t.Fatalf("%s %s %+v", saved.Status, saved.Error, saved.Recovery)
	}
	p := saved.Recovery.Pending
	if p.Class != core.RecoverHarness || p.Attempt != 1 || p.Of != 3 || len(saved.Recovery.Lines) != 1 || saved.Recovery.Lines[0].Result != core.RecoveryRetried {
		t.Fatalf("%+v %+v", p, saved.Recovery.Lines)
	}
	ev := lastEvent(t, e, d.ID, "auto_retry")
	if !strings.HasPrefix(ev.Message, "Desenvolvimento, ciclo 1: harness interrompido (container, rede ou provedor) (") || !strings.Contains(ev.Message, "exit status 137") || !strings.Contains(ev.Message, "(1 de 3), do mesmo commit, sem contar ciclo.") {
		t.Fatal(ev.Message)
	}
	if saved.Autonomy == nil || len(saved.Autonomy.Decisions) != 1 || saved.Autonomy.Decisions[0].Kind != core.AutoRetried {
		t.Fatalf("%+v", saved.Autonomy)
	}
	if !strings.Contains(core.AutonomySection(saved), "falha do Praxis: nova tentativa automática da etapa") {
		t.Fatal(core.AutonomySection(saved))
	}
	for k, n := range saved.ExecutionBudget.Operational {
		if n != 0 {
			t.Fatal("a re-entry counted as an operational stop:", k, n)
		}
	}
	runs := runCount(t, e, d)
	if saved = tickDemand(t, e, d.ID); saved.Status != "queued" || runCount(t, e, d) != runs {
		t.Fatal("the stage started before its moment:", saved.Status, runCount(t, e, d))
	}
	time.Sleep(450 * time.Millisecond)
	saved = tickDemand(t, e, d.ID)
	if saved.Stage != core.Testing || saved.Iteration != 1 || saved.Recovery.Pending != nil || saved.Recovery.Lines[0].Result != core.RecoveryResolved || saved.Recovery.Lines[0].EndedAt == "" {
		t.Fatalf("%s %s %+v", saved.Stage, saved.Status, saved.Recovery)
	}
	if kinds := eventKinds(t, e, d.ID); !strings.Contains(kinds, "auto_retry_resolved") || strings.Contains(kinds, "infra_retry") || strings.Contains(kinds, ",error") {
		t.Fatal(kinds)
	}
	if saved.ExecutionBudget.Attempts != 3 {
		t.Fatal("each entry spends an attempt of the budget:", saved.ExecutionBudget.Attempts)
	}
}

// Three re-entries, and the fourth failure stops the demand as a failure of the Praxis: for whoever
// administers (the webhook of the installation and the news), not for the owner nor the coordinator; the
// message says the class, the attempts, the waits and the last error. "Tentar de novo agora" starts the
// re-entries of the class again.
func TestAutoRetryExhaustedStopsAsAFailureOfThePraxis(t *testing.T) {
	shortDelays(t, time.Millisecond)
	e, d, r := recoveryFixture(t)
	c := newChat(t)
	e.NotifyClient, e.NotifyDefault = c.client(), testHook
	r.errs = []error{killed(), killed(), killed(), errors.New("container terminou com erro: exit status 1: fetch failed")}
	var saved core.Demand
	for i := 1; i <= 3; i++ {
		if saved = tickDemand(t, e, d.ID); saved.Status != "queued" || saved.Recovery.Pending.Attempt != i {
			t.Fatalf("%d: %s %+v", i, saved.Status, saved.Recovery)
		}
		time.Sleep(5 * time.Millisecond)
	}
	saved = tickDemand(t, e, d.ID)
	if saved.Status != "failed" || saved.Stage != core.Development || saved.Recovery.Stop == nil || saved.Recovery.Pending != nil {
		t.Fatalf("%s %+v", saved.Status, saved.Recovery)
	}
	s := saved.Recovery.Stop
	if s.Class != core.RecoverHarness || s.Attempts != 3 || len(s.Waits) != 3 || s.Watch != 0 || !strings.Contains(s.Error, "fetch failed") {
		t.Fatalf("%+v", s)
	}
	want := "Falha do Praxis: harness interrompido (container, rede ou provedor). Desenvolvimento, ciclo 1: 3 tentativa(s) automática(s) não resolveram (esperas de 0, 0 e 0 min). Último erro: "
	if !strings.HasPrefix(saved.Error, want) || !strings.Contains(saved.Error, "“Tentar de novo agora”") {
		t.Fatal(saved.Error)
	}
	if cause := core.StopCause("error", saved.Error, true); cause != core.CausePlatform {
		t.Fatal(cause)
	}
	if last := saved.Recovery.Lines[len(saved.Recovery.Lines)-1]; last.Result != core.RecoveryExhausted || len(saved.Recovery.Lines) != 4 {
		t.Fatalf("%+v", saved.Recovery.Lines)
	}
	if ev := lastEvent(t, e, d.ID, core.NoticePraxisFailure); ev.Message != saved.Error {
		t.Fatal(ev.Message)
	}
	e.noticeWG.Wait()
	got := c.messages()
	if len(got) != 1 || got[0].space != "AAAAteste" || !strings.HasPrefix(got[0].text, "*Falha do Praxis*: ") || !strings.Contains(got[0].text, "o dono da demanda não foi chamado") {
		t.Fatalf("%+v", got)
	}
	// Tentar de novo agora: the class has its re-entries again.
	r.errs = []error{killed()}
	if err := e.Control(d.ID, "retry", "Ana"); err != nil {
		t.Fatal(err)
	}
	saved = load(t, e, d.ID)
	if saved.Status != "queued" || saved.Recovery.Stop != nil || saved.Recovery.Tries[core.RecoveryKey(core.RecoverHarness, core.Development, 1)] != 0 {
		t.Fatalf("%s %+v", saved.Status, saved.Recovery)
	}
	if saved = tickDemand(t, e, d.ID); saved.Status != "queued" || saved.Recovery.Pending == nil || saved.Recovery.Pending.Attempt != 1 {
		t.Fatalf("%s %+v", saved.Status, saved.Recovery)
	}
}

// The time limit of the stage re-enters once, right away, and the re-entry is told to continue from
// where the previous one stopped; a second one is cost, the stop of before, for a person to extend.
func TestAutoRetryTimeLimitOnceThenCost(t *testing.T) {
	e, d, r := recoveryFixture(t)
	r.errs = []error{runner.StageLimit(5)}
	saved := tickDemand(t, e, d.ID)
	if saved.Status != "queued" || saved.Recovery.Pending == nil || saved.Recovery.Pending.Class != core.RecoverTimeout || saved.Recovery.Pending.Of != 1 || saved.Recovery.Lines[0].WaitMinutes != 0 {
		t.Fatalf("%s %+v", saved.Status, saved.Recovery)
	}
	if ev := lastEvent(t, e, d.ID, "auto_retry"); !strings.Contains(ev.Message, "Nova tentativa automática agora (1 de 1)") || !strings.Contains(ev.Message, "continua de onde parou") {
		t.Fatal(ev.Message)
	}
	if strings.Contains(r.prompts[len(r.prompts)-1], "RETOMADA DEPOIS DO LIMITE DE TEMPO") {
		t.Fatal("the first entry already had the note of the re-entry")
	}
	r.errs = []error{runner.StageLimit(5)}
	saved = tickDemand(t, e, d.ID)
	if !strings.Contains(r.prompts[len(r.prompts)-1], "RETOMADA DEPOIS DO LIMITE DE TEMPO") {
		t.Fatal("the re-entry after the time limit did not say it continues")
	}
	if saved.Status != "failed" || saved.Error != "limite de tempo da etapa esgotado (5 min)" || saved.Recovery.Stop != nil {
		t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
	}
	if last := saved.Recovery.Lines[len(saved.Recovery.Lines)-1]; last.Result != core.RecoveryCost {
		t.Fatalf("%+v", last)
	}
	if cause := core.StopCause("error", saved.Error, true); cause != core.CauseCost {
		t.Fatal(cause)
	}
}

// Official checks interrupted by the infrastructure (a VM of the checks that hung twice) re-enter testing
// as a person's retry would, without the operational count; the next round passes.
func TestAutoRetryChecksInterrupted(t *testing.T) {
	shortDelays(t, time.Millisecond)
	e, d, a, f, _ := fixture(t)
	setCommitChecks(e, "off")
	h := &hungRunner{fakeRunner: f}
	e.Runner = h
	for range 2 {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	h.checkHangs = 2
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Testing || d.Status != "queued" || d.Recovery == nil || d.Recovery.Pending == nil || d.Recovery.Pending.Class != core.RecoverChecks {
		t.Fatalf("%s %s %q %+v", d.Stage, d.Status, d.Error, d.Recovery)
	}
	if len(d.GateFeedback) != 1 || len(d.Feedback) != 1 || d.TestedSHA != "" {
		t.Fatalf("%+v %+v", d.GateFeedback, d.Feedback)
	}
	for k, n := range d.ExecutionBudget.Operational {
		if n != 0 {
			t.Fatal("a re-entry counted as an operational stop:", k, n)
		}
	}
	if kinds := eventKinds(t, e, d.ID); strings.Contains(kinds, ",error") || !strings.Contains(kinds, "auto_retry") {
		t.Fatal(kinds)
	}
	time.Sleep(5 * time.Millisecond)
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Review {
		t.Fatal(d.Stage, d.Status, d.Error)
	}
}

// An error without a class stops as before, with the same message, and is counted with its text; a cause
// that a re-entry would not fix never re-enters.
func TestAutoRetryUnclassifiedAndNever(t *testing.T) {
	e, d, r := recoveryFixture(t)
	r.errs = []error{errors.New("git fetch: could not resolve host")}
	saved := tickDemand(t, e, d.ID)
	if saved.Status != "failed" || saved.Error != "git fetch: could not resolve host" || saved.Recovery != nil {
		t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
	}
	if ev := lastEvent(t, e, d.ID, "auto_retry_unclassified"); ev.Message != "Desenvolvimento: erro sem classe conhecida; a demanda para como antes. git fetch: could not resolve host" {
		t.Fatal(ev.Message)
	}
	flow := recoveryFlow(t, e)
	if flow.Unclassified != 1 || len(flow.Texts) != 1 || flow.Texts[0].Text != "git fetch: could not resolve host" {
		t.Fatalf("%+v", flow)
	}
	agentErr := func(err error) error { return &agentError{err} }
	for _, c := range []struct {
		stage core.Stage
		err   error
		class string
		never string
	}{
		{core.Development, ErrExecutionBudget, "", neverBudget},
		{core.Testing, agentErr(runner.Refused(errors.New("evidência do achado TST-01 não existe"))), "", neverReport},
		{core.Testing, &runner.InfrastructureError{Err: &runner.CaseReportError{Rule: "caso sem identificador"}}, "", neverConfiguration},
		{core.Development, agentErr(errors.New("container terminou com erro: exit status 1: invalid x-api-key")), "", neverAccess},
		{core.Publish, errors.New("push recusado: 503"), "", neverPublication},
		{core.Development, agentErr(killed()), core.RecoverHarness, ""},
		{core.Development, &runner.InfrastructureError{Err: errors.New("criação do container: No such image")}, core.RecoverContainer, ""},
		{core.Testing, fmt.Errorf("%w: sem sinal de vida", runner.ErrVMHung), core.RecoverVM, ""},
		{core.Testing, runner.ErrGateSessionLost, core.RecoverVM, ""},
		{core.Review, agentErr(runner.StageLimit(5)), core.RecoverTimeout, ""},
		{core.Analysis, &runner.EnvironmentError{Exit: 1}, core.RecoverEnvironment, ""},
		{core.Development, errors.New("git fetch: could not resolve host"), "", ""},
	} {
		class, never := recoveryClass(core.Demand{Stage: c.stage}, c.err)
		if class != c.class || never != c.never {
			t.Errorf("%s %v: %q %q", c.stage, c.err, class, never)
		}
	}
}

// With the rule off, everything is as before: the harness is tried once more by phase 1 and the second
// failure stops with the error, with no record of the recovery and the same events.
func TestAutoRetryOffKeepsTheStopsOfBefore(t *testing.T) {
	e, d, r := recoveryFixture(t)
	setAutoRetry(e, "off")
	r.errs = []error{errors.New("container terminou com erro: exit status 1: socket hang up"), errors.New("container terminou com erro: exit status 1: socket hang up")}
	if saved := tickDemand(t, e, d.ID); saved.Status != "queued" {
		t.Fatal(saved.Status)
	}
	saved := tickDemand(t, e, d.ID)
	if saved.Status != "failed" || saved.Error != "container terminou com erro: exit status 1: socket hang up" || saved.Recovery != nil {
		t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
	}
	raw, _ := json.Marshal(saved)
	if strings.Contains(string(raw), `"recovery"`) {
		t.Fatal("the record of the recovery reached a demand with the rule off")
	}
	kinds := eventKinds(t, e, d.ID)
	if strings.Count(kinds, "infra_retry") != 1 || strings.Contains(kinds, "auto_retry") || strings.Contains(kinds, core.NoticePraxisFailure) {
		t.Fatal(kinds)
	}
	if ev := lastEvent(t, e, d.ID, "infra_retry"); ev.Message != "Falha de infraestrutura; nova tentativa automática (1 de 1). Desenvolvimento: conexão com o provedor interrompida. A etapa recomeça do mesmo commit, sem contar ciclo." {
		t.Fatal(ev.Message)
	}
	if strings.Contains(r.prompts[len(r.prompts)-1], "RETOMADA") {
		t.Fatal("prompt changed with the rule off")
	}
	// The only section the rule adds to a prompt, even on a record of before with a re-entry waiting.
	waiting := core.Demand{Stage: core.Development, Recovery: &core.Recovery{Pending: &core.RecoveryWait{Class: core.RecoverTimeout, Stage: core.Development}}}
	if retrySection(waiting) != "" {
		t.Fatal("the note of the re-entry with the rule off")
	}
	if waiting.AutoRetry = true; retrySection(waiting) == "" {
		t.Fatal("the note of the re-entry with the rule on")
	}
}

// The environment of the product that did not come back after the waits of decision 86 stops as a failure
// of the Praxis; the controller checks it again by itself: while it is still down, quietly, with no new
// stop and no attempt spent; when it comes back, the demand goes on alone and the stop ends.
func TestAutoRetryEnvironmentStopIsWatched(t *testing.T) {
	defer func(old []time.Duration) { environmentDelays = old }(environmentDelays)
	environmentDelays = []time.Duration{time.Millisecond}
	defer func(old time.Duration) { recoveryWatchUnit = old }(recoveryWatchUnit)
	recoveryWatchUnit = time.Millisecond
	e, d, r, tick := environmentFixture(t, 3)
	if saved := tick(); saved.Status != "queued" {
		t.Fatal(saved.Status)
	}
	time.Sleep(3 * time.Millisecond)
	saved := tick()
	if saved.Status != "failed" || !strings.HasPrefix(saved.Error, "Falha do Praxis: ambiente de teste do produto fora do ar. Análise, ciclo 1: o ambiente não voltou depois de 2 conferências seguidas (esperas de 0 min).") ||
		!strings.Contains(saved.Error, "a cada 30 min") || saved.Recovery.Stop == nil || saved.Recovery.Stop.Watch != 30 {
		t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
	}
	errors0, starts0 := strings.Count(eventKinds(t, e, d.ID), ",error"), strings.Count(eventKinds(t, e, d.ID), "stage_started")
	time.Sleep(40 * time.Millisecond)
	// Still down: back at the stop, quietly.
	saved = tick()
	if saved.Status != "failed" || saved.Recovery.Stop == nil || saved.Recovery.Stop.Probing || len(r.requests) != 3 || saved.ExecutionBudget.Attempts != 0 {
		t.Fatalf("%s %+v %d %d", saved.Status, saved.Recovery.Stop, len(r.requests), saved.ExecutionBudget.Attempts)
	}
	if n := strings.Count(eventKinds(t, e, d.ID), ",error"); n != errors0 || strings.Count(eventKinds(t, e, d.ID), "stage_started") != starts0 {
		t.Fatal("the check of the cause recorded a stop or a start:", eventKinds(t, e, d.ID))
	}
	time.Sleep(40 * time.Millisecond)
	// Back: the stage runs and the stop ends.
	saved = tick()
	if saved.Stage == core.Analysis || saved.Recovery.Stop != nil || len(r.requests) != 4 {
		t.Fatalf("%s %s %+v %d", saved.Stage, saved.Status, saved.Recovery, len(r.requests))
	}
	if ev := lastEvent(t, e, d.ID, "auto_retry_resumed"); !strings.Contains(ev.Message, "a causa da falha do Praxis passou (ambiente de teste do produto fora do ar)") {
		t.Fatal(ev.Message)
	}
	flow := recoveryFlow(t, e)
	if flow.Stops.Count != 1 || flow.Stops.Open != 0 || flow.Resumed != 1 || flow.ByClass[core.RecoverEnvironment].Exhausted != 1 {
		t.Fatalf("%+v", flow)
	}
}

// The limit of integrations with the target branch is cost: the stop says what conflicts, and with which
// commit.
func TestAutoRetryIntegrationLimitSaysTheConflict(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	d.AutoRetry, d.Stage = true, core.Development
	d.ExecutionBudget.Init()
	d.ExecutionBudget.Integrations = 3
	recordConflict(d, "0123456789abcdef0123", []string{"src/soma.go", "README.md"})
	e.integrate(d, []string{"conflito"})
	if d.Status != "failed" || d.ExecutionBudget.Blocked != "integration" {
		t.Fatal(d.Status, d.ExecutionBudget.Blocked)
	}
	want := "Limite de tentativas de integração atingido (3 de 3): a branch main mudou de novo. Último conflito: src/soma.go, README.md, com o commit 0123456789ab da branch main."
	if !strings.HasPrefix(d.Error, want) || !strings.Contains(d.Error, "É teto de custo") {
		t.Fatal(d.Error)
	}
	if cause := core.StopCause("error", d.Error, true); cause != core.CauseCost {
		t.Fatal(cause)
	}
}

// The hours of a stage run that failed count in the cost ceiling, as any other: a re-entry is spending.
func TestAutoRetryHoursCountInTheCost(t *testing.T) {
	d := core.Demand{ID: "d1"}
	runs := []core.Run{
		{DemandID: "d1", Stage: core.Development, Status: "failed", Times: core.PhaseTimes{AgentMS: 1_800_000}},
		{DemandID: "d1", Stage: core.Development, Status: "passed", Times: core.PhaseTimes{AgentMS: 1_800_000}},
	}
	if h := costHours(d, runs, time.Now()); h != 1 {
		t.Fatal(h)
	}
}

// recoveryFlow is the measure of decision 100 as the route of flow reads it from the store.
func recoveryFlow(t *testing.T, e *Engine) FlowRecovery {
	t.Helper()
	in, err := ReadFlow(e.Store)
	if err != nil {
		t.Fatal(err)
	}
	in.From, in.To = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	return Flow(in).Recovery
}

// partialRunner makes the next development entries (hangs) run out of time, and the reopening of the
// session delivers report: the partial report of decision 85.
type partialRunner struct {
	*flakyRunner
	hangs  int
	report core.Report
	// blocked: development delivers report itself, in time.
	blocked bool
}

func (r *partialRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if req.Run.Stage == core.Development && r.blocked {
		r.prompts = append(r.prompts, req.Prompt)
		return runner.Result{Report: r.report}, nil
	}
	if req.Run.Stage == core.Development && r.hangs > 0 {
		r.hangs--
		r.prompts = append(r.prompts, req.Prompt)
		<-ctx.Done()
		return runner.Result{}, ctx.Err()
	}
	return r.flakyRunner.Execute(ctx, req)
}

func (r *partialRunner) Repair(context.Context, runner.Request, string) (runner.Result, error) {
	return runner.Result{Report: r.report}, nil
}

// The time of development ends and the partial report says the agent did not finish, with a criterion it
// could not verify: the stage ends by the verdict of the agent, not by the error of the time limit. Its
// class is still the time limit, by the record of the run (decision 85): it goes back once, right away,
// with the note of the re-entry, and passes. A second time limit in the same stage and cycle, with the
// partial report again, is cost, for a person.
func TestAutoRetryPartialReportIsTheTimeLimit(t *testing.T) {
	for _, twice := range []bool{false, true} {
		e, d, r := recoveryFixture(t)
		p := &partialRunner{flakyRunner: r, hangs: 1, report: core.Report{Verdict: "blocked", Summary: "Entrega parcial: o tempo da etapa acabou antes da Fase 3.",
			Evidence: []core.Evidence{{Criterion: "CA1", Action: "node --test", Result: "passou até a Fase 2"}}, Tests: []core.TestEvidence{},
			Unverifiable: []core.Unverifiable{{Criterion: "CA1", Needs: "physical_peripheral", Tried: "a tela", Proven: "o cálculo"}}}}
		if twice {
			p.hangs = 2
		}
		e.Runner = p
		// The criterion the partial report declares was already accepted without verification here, as in
		// the batch: the report has nothing for a person to decide, and the stage ends by its verdict.
		d.Unverifiable = &core.UnverifiableBlock{Items: []core.UnverifiableItem{{Unverifiable: p.report.Unverifiable[0], Decision: core.UnverifiableAccept, By: "Ana", At: core.Now()}}}
		e.Store.Put("demand", d.ID, d)
		stageMinute = 600 * time.Millisecond
		saved := tickDemand(t, e, d.ID)
		stageMinute = time.Minute
		run := lastRun(t, e, &saved)
		if run.Partial == nil || run.Partial.Result != "delivered" || run.Lost != core.LostUnfinished || !strings.Contains(run.Error, "não conseguiu comprovar a entrega") {
			t.Fatalf("not the case of the batch: %s %q %q %+v %s %q", run.Status, run.Lost, run.Error, run.Partial, saved.Status, saved.Error)
		}
		if saved.Status != "queued" || saved.Recovery == nil || saved.Recovery.Pending == nil || saved.Recovery.Pending.Class != core.RecoverTimeout || saved.Recovery.Lines[0].WaitMinutes != 0 {
			t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
		}
		if kinds := eventKinds(t, e, d.ID); strings.Contains(kinds, "auto_retry_unclassified") || strings.Contains(kinds, ",error") {
			t.Fatal(kinds)
		}
		stageMinute = 600 * time.Millisecond
		saved = tickDemand(t, e, d.ID)
		stageMinute = time.Minute
		if !strings.Contains(p.prompts[len(p.prompts)-1], "RETOMADA DEPOIS DO LIMITE DE TEMPO") {
			t.Fatal("the re-entry did not say it continues")
		}
		if !twice {
			if saved.Stage != core.Testing || saved.Iteration != 1 || saved.Recovery.Pending != nil || saved.Recovery.Lines[0].Result != core.RecoveryResolved {
				t.Fatalf("%s %s %q %+v", saved.Stage, saved.Status, saved.Error, saved.Recovery)
			}
			continue
		}
		if saved.Status != "failed" || !strings.HasPrefix(saved.Error, "Limite de tempo da etapa esgotado de novo depois da nova tentativa automática (Desenvolvimento, ciclo 1). O agente entregou o parecer parcial: agente não conseguiu comprovar a entrega") || saved.Recovery.Stop != nil {
			t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
		}
		if last := saved.Recovery.Lines[len(saved.Recovery.Lines)-1]; last.Result != core.RecoveryCost {
			t.Fatalf("%+v", last)
		}
		if cause := core.StopCause("error", saved.Error, true); cause != core.CauseCost {
			t.Fatal(cause)
		}
		if kinds := eventKinds(t, e, d.ID); strings.Contains(kinds, "auto_retry_unclassified") {
			t.Fatal(kinds)
		}
	}
}

// The verdict of the agent itself, without a partial report (it declared it could not prove the
// delivery), is no error of the platform: the stop of before, without the event of an error without a
// class and outside its count.
func TestAutoRetryAgentVerdictIsNotUnclassified(t *testing.T) {
	e, d, r := recoveryFixture(t)
	e.Runner = &partialRunner{flakyRunner: r, blocked: true, report: core.Report{Verdict: "blocked", Summary: "Não consegui reproduzir o cenário pedido.", Evidence: []core.Evidence{{Criterion: "CA1", Action: "node --test", Result: "não reproduziu"}}, Tests: []core.TestEvidence{}}}
	saved := tickDemand(t, e, d.ID)
	if saved.Status != "failed" || !strings.HasPrefix(saved.Error, "agente não conseguiu comprovar a entrega") || saved.Recovery != nil {
		t.Fatalf("%s %q %+v", saved.Status, saved.Error, saved.Recovery)
	}
	if kinds := eventKinds(t, e, d.ID); strings.Contains(kinds, "auto_retry") {
		t.Fatal(kinds)
	}
	if flow := recoveryFlow(t, e); flow.Unclassified != 0 {
		t.Fatalf("%+v", flow)
	}
}

// The stop of a failure of the Praxis is for whoever administers, never for the coordinator: the
// reconciler opens no analysis of it, it is not among the stops that wait for one, and an action of the
// coordinator on it is refused, by an authorization or by the full trust of the product. The same stop
// without the record of the recovery is analysed as always.
func TestPlatformStopIsNotForTheCoordinator(t *testing.T) {
	s := coordFixture(t)
	tick(s.e)
	o := otherDemand(s)
	o.Stage, o.Iteration = core.Development, 1
	o.Recovery = &core.Recovery{Stop: &core.RecoveryStop{Class: core.RecoverContainer, Stage: core.Development, Iteration: 1, Attempts: 3, Waits: []int{2, 10, 30}, Error: "criação do container: No such image", At: core.Now(), Watch: 15,
		NextCheck: time.Now().Add(15 * time.Minute).UTC().Format(time.RFC3339Nano)}}
	if err := s.e.Store.Put("demand", o.ID, o); err != nil {
		t.Fatal(err)
	}
	s.e.platformStop(o)
	if err := s.e.Store.Put("demand", o.ID, o); err != nil {
		t.Fatal(err)
	}
	reconcile(s.e)
	tick(s.e)
	if list := coordinations(t, s.e, o.ID); len(list) != 0 {
		t.Fatalf("the coordinator analysed a failure of the Praxis: %+v", list)
	}
	waiting, err := s.e.WaitingStops()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range waiting {
		if w.Demand.ID == o.ID {
			t.Fatal("a failure of the Praxis waits for an analysis of the coordinator")
		}
	}
	setMode(t, s.e, core.CoordinatorAuto)
	action := Action{Kind: core.ActResume, Demand: o.ID}
	if _, _, err := s.e.authorize(action, Actor{Kind: ActorCoordinator, Name: CoordinatorName}); err == nil || !strings.Contains(err.Error(), "falha do Praxis") {
		t.Fatal(err)
	}
	if _, _, _, err := s.e.authorizeFull(action, Actor{Kind: ActorCoordinator, Name: CoordinatorName}); err == nil || !strings.Contains(err.Error(), "falha do Praxis") {
		t.Fatal(err)
	}
	if kinds := eventKinds(t, s.e, o.ID); !strings.Contains(kinds, core.NoticePraxisFailure) || strings.Contains(kinds, "coordination") || strings.Contains(kinds, "autonomy_skipped") {
		t.Fatal(kinds)
	}
	// "Tentar de novo agora" ends the stop: the next failure of the demand is an ordinary stop again,
	// which the coordinator analyses.
	setMode(t, s.e, core.CoordinatorShadow)
	if err := s.e.Control(o.ID, "retry", "Ada"); err != nil {
		t.Fatal(err)
	}
	var again core.Demand
	s.e.Store.Get("demand", o.ID, &again)
	stop(t, s.e, &again, "limite de tempo da etapa esgotado (5 min)")
	if list := coordinations(t, s.e, o.ID); len(list) != 1 {
		t.Fatalf("%+v", list)
	}
}
