package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// repairRunner is the fake executor with a session: the stage delivers what first leaves in
// the report, and each reopening is answered by the next function of reopen.
type repairRunner struct {
	*fakeRunner
	stage    core.Stage
	first    func(*runner.Result) error
	reopen   []func(runner.Request, runner.Result) (runner.Result, error)
	messages []string
	last     runner.Result
}

func (r *repairRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	res, err := r.fakeRunner.Execute(ctx, req)
	if err != nil || req.Run.Stage != r.stage || r.first == nil {
		return res, err
	}
	err = r.first(&res)
	r.last = res
	return res, err
}

func (r *repairRunner) Repair(_ context.Context, req runner.Request, message string) (runner.Result, error) {
	r.messages = append(r.messages, message)
	if len(r.messages) > len(r.reopen) {
		return runner.Result{}, errors.New("reabertura inesperada")
	}
	res, err := r.reopen[len(r.messages)-1](req, r.last)
	if err == nil || errors.As(err, new(*runner.ReportRefusal)) {
		r.last = res
	}
	return res, err
}

// toStage takes the demand of the fixture to stage, with the plain fake executor.
func toStage(t *testing.T, e *Engine, d *core.Demand, a core.Agent, stage core.Stage) {
	t.Helper()
	for d.Stage != stage {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(d.Stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
}

func lastRun(t *testing.T, e *Engine, d *core.Demand) core.Run {
	t.Helper()
	runs, err := e.Store.Runs(d.ID)
	if err != nil || len(runs) == 0 {
		t.Fatal(err, len(runs))
	}
	last := runs[0]
	for _, r := range runs {
		if r.StartedAt > last.StartedAt {
			last = r
		}
	}
	return last
}

func repairEvents(t *testing.T, e *Engine, d *core.Demand) []string {
	t.Helper()
	events, err := e.Store.Events(d.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range events {
		if ev.Kind == "report_repair" {
			out = append(out, ev.Message)
		}
	}
	return out
}

// A finding whose evidence names no test and no artifact of the report: the rule that cost
// whole testing rounds. The controller says what it refused, the agent corrects the report in
// the same session, and the stage goes on as approved.
func TestRefusedReportIsCorrectedInTheSessionOfTheStage(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	toStage(t, e, d, a, core.Testing)
	finding := core.Finding{ID: "TST-01", Title: "Soma de negativos", Criterion: "A soma aceita negativos.", Reproduce: "node --test", Kind: "defect", State: "confirmed", Discovery: "regression", Evidence: "saida/que-nao-existe.log"}
	r := &repairRunner{fakeRunner: f, stage: core.Testing}
	r.first = func(res *runner.Result) error {
		res.Report.FindingDetails = []core.Finding{finding}
		return nil
	}
	r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){func(req runner.Request, last runner.Result) (runner.Result, error) {
		if req.Run.Stage != core.Testing || req.Workspace == "" {
			t.Error("the reopening did not receive the request of the stage")
		}
		last.Report.FindingDetails[0].Evidence = "node --test"
		return last, nil
	}}
	e.Runner = r
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Review || len(d.FindingsLedger) != 1 || d.FindingsLedger[0].Evidence != "node --test" {
		t.Fatal(d.Stage, d.FindingsLedger)
	}
	const refusal = "evidência do achado TST-01 precisa referenciar um teste aprovado ou artefato deste parecer"
	if len(r.messages) != 1 || !strings.Contains(r.messages[0], refusal) || !strings.Contains(r.messages[0], "CORREÇÃO DO PARECER (1 de 2)") || !strings.Contains(r.messages[0], "Não refaça o trabalho") {
		t.Fatal(r.messages)
	}
	run := lastRun(t, e, d)
	if run.Status != "passed" || len(run.Repairs) != 1 || run.Repairs[0].Refusal != refusal || run.Repairs[0].Result != "corrected" || run.Report.FindingDetails[0].Evidence != "node --test" {
		t.Fatalf("%+v %+v", run.Repairs, run.Status)
	}
	events := repairEvents(t, e, d)
	if len(events) != 2 || !strings.Contains(events[0], refusal) || !strings.Contains(events[0], "correção 1 de 2") || !strings.Contains(events[1], "corrigiu o parecer na mesma sessão") {
		t.Fatal(events)
	}
}

// The rules do not change: a report still refused after the reopenings fails the stage with
// the last refusal, and each reopening is on record.
func TestReportStillRefusedAfterTheReopeningsFailsTheStage(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	toStage(t, e, d, a, core.Testing)
	r := &repairRunner{fakeRunner: f, stage: core.Testing}
	r.first = func(res *runner.Result) error {
		res.Report.FindingDetails = []core.Finding{{ID: "TST-01", Title: "Soma", Criterion: "C", Reproduce: "R", Kind: "defect", State: "confirmed", Discovery: "regression", Evidence: "nada"}}
		return nil
	}
	same := func(_ runner.Request, last runner.Result) (runner.Result, error) { return last, nil }
	// The second answer is refused by the executor itself, with the report it read.
	r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){same, func(_ runner.Request, last runner.Result) (runner.Result, error) {
		return last, runner.Refused(errors.New("aprovação contém teste ausente, pulado ou falho"))
	}}
	e.Runner = r
	err := e.Step(context.Background(), d, stageAgent(a, core.Testing))
	if err == nil || err.Error() != "aprovação contém teste ausente, pulado ou falho" || d.Stage != core.Testing {
		t.Fatal(err, d.Stage)
	}
	run := lastRun(t, e, d)
	if len(r.messages) != runner.MaxRepairs || run.Status != "failed" || len(run.Repairs) != 2 || run.Repairs[0].Result != "refused" || run.Repairs[1].Result != "refused" || !strings.Contains(r.messages[1], "CORREÇÃO DO PARECER (2 de 2)") {
		t.Fatalf("%d %+v %s", len(r.messages), run.Repairs, run.Status)
	}
}

// A report the executor refused when it read it (the form of the report itself) is corrected
// the same way.
func TestReportRefusedByTheExecutorIsCorrectedInTheSession(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	toStage(t, e, d, a, core.Development)
	r := &repairRunner{fakeRunner: f, stage: core.Development}
	r.first = func(res *runner.Result) error {
		return runner.Refused(errors.New("artefato da resolução do achado DEV-01 precisa ser um arquivo regular dentro da saída, sem links nem o próprio report.json"))
	}
	r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){func(_ runner.Request, last runner.Result) (runner.Result, error) { return last, nil }}
	e.Runner = r
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}
	if run := lastRun(t, e, d); d.Stage != core.Testing || len(run.Repairs) != 1 || run.Repairs[0].Result != "corrected" || !strings.Contains(r.messages[0], "artefato da resolução do achado DEV-01") {
		t.Fatal(d.Stage, run.Repairs)
	}
}

// What is wrong may be in the delivery, not in the report: the tester that changed a file of
// production is told which, undoes it in the same session, and the stage is not lost.
func TestTesterUndoesAProductionChangeInTheSession(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	toStage(t, e, d, a, core.Testing)
	f.modifyProduction = true
	r := &repairRunner{fakeRunner: f, stage: core.Testing, first: func(*runner.Result) error { return nil }}
	r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){func(req runner.Request, last runner.Result) (runner.Result, error) {
		if err := os.Remove(filepath.Join(req.Workspace, "production.go")); err != nil {
			t.Error(err)
		}
		os.WriteFile(filepath.Join(req.Workspace, "feature_test.go"), []byte("independent tests\n"), 0644)
		return last, nil
	}}
	e.Runner = r
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if d.Stage != core.Review || len(r.messages) != 1 || !strings.Contains(r.messages[0], "testador alterou arquivo fora dos padrões de teste: production.go") {
		t.Fatal(d.Stage, r.messages)
	}
}

// A reopening that itself fails (the machine that held the session is gone) changes nothing:
// the stage fails with the refusal it was to correct, as before.
func TestFailedReopeningKeepsTheRefusal(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	toStage(t, e, d, a, core.Testing)
	f.modifyProduction = true
	r := &repairRunner{fakeRunner: f, stage: core.Testing, first: func(*runner.Result) error { return nil }}
	r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){func(runner.Request, runner.Result) (runner.Result, error) {
		return runner.Result{}, runner.ErrNoSession
	}}
	e.Runner = r
	err := e.Step(context.Background(), d, stageAgent(a, core.Testing))
	if err == nil || err.Error() != "testador alterou arquivo fora dos padrões de teste: production.go" {
		t.Fatal(err)
	}
	run := lastRun(t, e, d)
	events := repairEvents(t, e, d)
	if len(r.messages) != 1 || len(run.Repairs) != 1 || run.Repairs[0].Result != "failed" || len(events) != 2 || !strings.Contains(events[1], "vale a recusa original") {
		t.Fatalf("%+v %v", run.Repairs, events)
	}
}

// A failure that is not of the report (the machine, the account, the time) reopens nothing.
func TestOnlyAReportRefusalReopensTheSession(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	toStage(t, e, d, a, core.Testing)
	r := &repairRunner{fakeRunner: f, stage: core.Testing, first: func(*runner.Result) error { return errors.New("container terminou com erro: exit status 1") }}
	e.Runner = r
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err == nil || len(r.messages) != 0 {
		t.Fatal(err, r.messages)
	}
	if run := lastRun(t, e, d); len(run.Repairs) != 0 {
		t.Fatal(run.Repairs)
	}
}
