package engine

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// teamRunner lets a test change the report of a stage, see its request and count the gates.
type teamRunner struct {
	*fakeRunner
	report   func(core.Stage, *core.Report)
	requests map[core.Stage]runner.Request
	fail     map[core.Stage]bool
	checked  []string
}

func (r *teamRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if r.requests == nil {
		r.requests = map[core.Stage]runner.Request{}
	}
	r.requests[req.Run.Stage] = req
	if r.fail[req.Run.Stage] {
		os.WriteFile(filepath.Join(req.Progress, "andamento.md"), []byte("analisei a rotina X\n"), 0600)
		return runner.Result{}, errors.New("interrompida")
	}
	res, err := r.fakeRunner.Execute(ctx, req)
	if r.report != nil {
		r.report(req.Run.Stage, &res.Report)
	}
	return res, err
}

func (r *teamRunner) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	r.checked = append(r.checked, c.Name)
	return r.fakeRunner.Check(ctx, d, ws, c, live)
}

// The tester and the reviewer receive what the stages before them did, without the plan.
func TestLaterStagesReceiveTheHistoryOfTheDemand(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	r := &teamRunner{fakeRunner: f, report: func(s core.Stage, rep *core.Report) {
		if s == core.Development {
			rep.Summary = "implementei a rotina de limite"
			rep.Findings = []string{"não rodei a consulta na base"}
		}
	}}
	e.Runner = r
	step(t, e, d, a)
	if strings.Contains(f.prompts[core.Analysis], "HISTÓRICO DA DEMANDA") {
		t.Fatal("the first stage has no history")
	}
	step(t, e, d, a)
	step(t, e, d, a)
	step(t, e, d, a)
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		p := f.prompts[stage]
		for _, want := range []string{"HISTÓRICO DA DEMANDA", "[Ciclo 1] Desenvolvimento", "implementei a rotina de limite", "não rodei a consulta na base", "IMPASSE ENTRE ETAPAS", "NOTAS DO SEU PAPEL"} {
			if !strings.Contains(p, want) {
				t.Fatalf("%s without %q:\n%s", stage, want, p)
			}
		}
	}
	if p := f.prompts[core.Review]; !strings.Contains(p, "[Ciclo 1] Testes") || !strings.Contains(p, "Verificação obrigatória \"unit\": passou") || !strings.Contains(p, "unit: passed (node --test)") {
		t.Fatal(p)
	}
}

// An impasse stops the demand without spending a cycle; a human settles it with a text that
// every later stage receives.
func TestImpasseWaitsForAHumanWithoutSpendingACycle(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// The impasse waits for a person with the arbitration (decision 98) off; with it on, the arbiter
	// decides it (TestArbitrationDecidesTheImpasseAndOffKeepsTheStop).
	withSettings(t, e, func(s *core.Settings) { s.Arbitration = "off" })
	stuck := true
	r := &teamRunner{fakeRunner: f, report: func(s core.Stage, rep *core.Report) {
		if s == core.Review && stuck {
			rep.Verdict, rep.Impasse = "changes_requested", "a homologação pede X; os testes recusaram X no ciclo 2"
			rep.Findings = []string{"[DEFEITO] falta X"}
			groundedRequest(rep)
		}
	}}
	e.Runner = r
	for d.Stage != core.Review {
		step(t, e, d, a)
	}
	step(t, e, d, a)
	if d.Status != "failed" || !d.Impasse || d.Iteration != 1 || d.Stage != core.Review || !core.CycleLimitReached(*d) || !strings.HasPrefix(d.Error, "Impasse entre etapas. a homologação pede X") {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(eventKinds(t, e, d.ID), "impasse") {
		t.Fatal(eventKinds(t, e, d.ID))
	}
	if _, err := e.MoreCycles(d.ID, 1, " ", "Ana"); err == nil || !strings.Contains(err.Error(), "orientação") {
		t.Fatal("impasse settled without guidance:", err)
	}
	got, err := e.MoreCycles(d.ID, 1, "vale a correção mínima", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if got.Impasse || got.Stage != core.Development || got.Status != "queued" || got.Iteration != 2 || got.Product.MaxIterations != 3 || len(got.HumanNotes) != 1 || got.HumanNotes[0].By != "Ana" {
		t.Fatalf("%+v", got)
	}
	*d, stuck = got, false
	d.Status = "running"
	step(t, e, d, a)
	if p := f.prompts[core.Development]; !strings.Contains(p, "ORIENTAÇÕES HUMANAS") || !strings.Contains(p, "vale a correção mínima") || !strings.Contains(p, "RETRABALHO COM FOCO") || !strings.Contains(p, "Impasse apontado: a homologação pede X") {
		t.Fatal(p)
	}
}

// A changes_requested without impasse is a normal rework.
func TestReworkWithoutImpasseSpendsACycle(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	e.Runner = &teamRunner{fakeRunner: f, report: func(s core.Stage, rep *core.Report) {
		if s == core.Review {
			rep.Verdict = "changes_requested"
			groundedRequest(rep)
		}
	}}
	for d.Stage != core.Review {
		step(t, e, d, a)
	}
	step(t, e, d, a)
	if d.Impasse || d.Stage != core.Development || d.Iteration != 2 {
		t.Fatalf("%+v", d)
	}
}

// A gate with paths runs only for a demand that changed a file of them.
func TestGateWithPathsIsSkippedWhenNothingOfItChanged(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// About the round at the end of testing: without the checks once per commit (decision 93).
	setCommitChecks(e, "off")
	r := &teamRunner{fakeRunner: f}
	e.Runner = r
	d.Product.Checks = []core.Check{
		{Name: "sql", Kind: "integration", Command: "run-sql", TimeoutSeconds: 60, Paths: []string{"Scripts/**"}},
		{Name: "unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60, Paths: []string{"**/*.txt"}},
		{Name: "always", Kind: "build", Command: "build", TimeoutSeconds: 60},
	}
	for d.Stage != core.Review {
		step(t, e, d, a)
	}
	if strings.Join(r.checked, ",") != "unit,always" {
		t.Fatal(r.checked)
	}
	runs, _ := e.Store.Runs(d.ID)
	for _, run := range runs {
		if run.Stage != core.Testing {
			continue
		}
		if len(run.Checks) != 3 || !run.Checks[0].Skipped || !run.Checks[0].Passed || run.Checks[1].Skipped || run.Checks[2].Skipped || !strings.Contains(run.Checks[0].Output, "Scripts/**") {
			t.Fatalf("%+v", run.Checks)
		}
	}
	if d.TestedSHA == "" {
		t.Fatal("skipped gate held the demand")
	}
}

// The working notes of an interrupted stage are still there for the next run of that stage,
// and go away once the stage delivers its report. With the sessions per role off: with them, the
// notes are the role's (TestRoleNotesOutliveTheStage).
func TestProgressNotesOutliveAnInterruptedStage(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	set := core.DefaultSettings
	set.RoleSessions = "off"
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	r := &teamRunner{fakeRunner: f, fail: map[core.Stage]bool{core.Analysis: true}}
	e.Runner = r
	if err := e.Step(context.Background(), d, a); err == nil {
		t.Fatal("interrupted stage passed")
	}
	dir := runner.ProgressDir(e.Root, *d)
	if r.requests[core.Analysis].Progress != dir {
		t.Fatal(r.requests[core.Analysis].Progress, dir)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "andamento.md")); err != nil || !strings.Contains(string(b), "rotina X") {
		t.Fatal("notes lost:", err)
	}
	r.fail = nil
	step(t, e, d, a)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("notes of a finished stage kept:", err)
	}
}

// The notes of a role (decision 89) are there for every entry of the role: after an interrupted
// stage and after one that delivered, until the demand ends. The draft of the work goes with the
// delivery.
func TestRoleNotesOutliveTheStage(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	r := &teamRunner{fakeRunner: f, fail: map[core.Stage]bool{core.Analysis: true}}
	e.Runner = r
	if err := e.Step(context.Background(), d, a); err == nil {
		t.Fatal("interrupted stage passed")
	}
	dir := filepath.Join(runner.RoleDir(e.Root, d.ID, core.RoleDev), "notas")
	if r.requests[core.Analysis].Progress != dir {
		t.Fatal(r.requests[core.Analysis].Progress, dir)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "andamento.md")); err != nil || !strings.Contains(string(b), "rotina X") {
		t.Fatal("notes lost:", err)
	}
	r.fail = nil
	step(t, e, d, a)
	if b, err := os.ReadFile(filepath.Join(dir, "andamento.md")); err != nil || !strings.Contains(string(b), "rotina X") {
		t.Fatal("the notes of the role went with the stage:", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "parcial.patch")); !os.IsNotExist(err) {
		t.Fatal("draft kept after the delivery")
	}
}
