package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// The arbitration of a finding (decision 98), with the fake executor.

// arbRunner is the fake executor whose testing returns the demand by CA1 with a new finding per entry
// (one defect per entry, the pattern of the batches) until approve, and whose arbiter answers by mode:
// holds, overturns, hang (never answers), invalid (a report out of the schema).
type arbRunner struct {
	*fakeRunner
	mode     string
	returns  int
	approve  bool
	impasse  bool
	arbiters []runner.Request
}

var arbTitles = []string{"Soma sem comentário de negativos", "Campo vazio aceito sem recusa", "Resultado sem arredondamento fixo", "Mensagem de erro em inglês", "Total com vírgula trocada", "Data no formato americano"}

func (r *arbRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if req.Arbitration != "" {
		r.arbiters = append(r.arbiters, req)
		switch r.mode {
		case "hang":
			<-ctx.Done()
			return runner.Result{}, ctx.Err()
		case "invalid":
			return runner.Result{Report: core.Report{Verdict: "passed", Summary: "x"}}, runner.Refused(errors.New("parecer sem arbitration"))
		}
		holds := r.mode == "holds"
		a := &core.ArbitrationAnswer{Holds: holds, CriterionID: req.Arbitration, Reason: "O critério " + req.Arbitration + " só pede recusar a baixa maior que o saldo; o achado exige outra regra.", Evidence: []string{"input/dossie/achado/repro.txt", "estoque.go:12"}}
		if holds {
			a.Reason, a.Missing = "O critério "+req.Arbitration+" pede a recusa e a evidência mostra a baixa aceita.", "Recusar a baixa maior que o saldo com a mensagem de saldo insuficiente, conferível pelo teste de baixa."
		}
		return runner.Result{Report: core.Report{Verdict: "passed", Summary: "decidido", Arbitration: a}}, nil
	}
	res, err := r.fakeRunner.Execute(ctx, req)
	if err != nil || req.Run.Stage != core.Testing {
		return res, err
	}
	if r.approve {
		// The findings that still return the demand are confirmed; the observations stay as they are.
		for _, f := range req.Demand.FindingsLedger {
			if f.Kind == "defect" && f.Demoted == "" {
				f.State, f.Justification, f.Evidence = "confirmed", "Correção conferida.", "node --test"
				res.Report.FindingDetails = append(res.Report.FindingDetails, f)
			}
		}
		return res, err
	}
	output := filepath.Join(req.Workspace, "..", "output")
	os.MkdirAll(output, 0777)
	os.WriteFile(filepath.Join(output, "repro.txt"), []byte("baixa aceita no candidato\n"), 0644)
	f := grounded(fmt.Sprintf("QA-%02d", r.returns+1), func(f *core.Finding) {
		f.Basis, f.CriterionID, f.Title, f.Evidence = core.BasisCriterion, "CA1", arbTitles[r.returns%len(arbTitles)], "repro.txt"
	})
	r.returns++
	asking(f)(&res)
	if r.impasse {
		res.Report.Impasse = "Desenvolvimento e testes leem o critério CA1 de formas que não cabem juntas."
	}
	return res, nil
}

// arbFixture is the demand of convergenceFixture with accounts of coordination: one of each harness
// unless only says which.
func arbFixture(t *testing.T, mode string, harnesses ...string) (*Engine, *core.Demand, core.Agent, *arbRunner) {
	t.Helper()
	e, d, a, f := convergenceFixture(t)
	if len(harnesses) == 0 {
		harnesses = []string{"codex", "claude"}
	}
	for i, h := range harnesses {
		c := a
		c.ID, c.Name, c.Harness, c.Roles = fmt.Sprintf("arbitro-%d", i+1), fmt.Sprintf("Árbitro %d", i+1), h, []core.Stage{core.Coordination}
		e.Store.Put("agent", c.ID, c)
	}
	r := &arbRunner{fakeRunner: f, mode: mode}
	e.Runner = r
	return e, d, a, r
}

// returnTimes runs development and testing until the demand returned n times or stopped.
func returnTimes(t *testing.T, e *Engine, d *core.Demand, a core.Agent, r *arbRunner, n int) {
	t.Helper()
	for i := 0; i < 4*n+4 && r.returns < n; i++ {
		if d.Status == "failed" {
			t.Fatalf("stopped: %s", d.Error)
		}
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(d.Stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
}

// One defect per entry by the same criterion: the third return calls the arbiter, of the other
// harness, in a run of its own; overturned, the finding is an observation, a decision without a person
// in the PR, and the testing runs again without spending a cycle, told how the criterion is read.
func TestArbitrationOverturnsAtTheThirdReturn(t *testing.T) {
	e, d, a, r := arbFixture(t, "overturns")
	toStage(t, e, d, a, core.Testing)
	returnTimes(t, e, d, a, r, 2)
	if len(r.arbiters) != 0 || len(d.Arbitrations) != 0 || d.Iteration != 3 {
		t.Fatal(len(r.arbiters), d.Arbitrations, d.Iteration)
	}
	returnTimes(t, e, d, a, r, 3)
	if len(r.arbiters) != 1 || len(d.Arbitrations) != 1 {
		t.Fatal(len(r.arbiters), d.Arbitrations)
	}
	x, req := d.Arbitrations[0], r.arbiters[0]
	if x.ID != "A1" || x.Trigger != core.ArbRepeated || x.Result != core.ArbOverturned || x.FindingID != "QA-03" || x.CriterionID != "CA1" || x.Returns != 3 ||
		x.ArbiterAgent != "arbitro-1" || x.ArbiterHarness != "codex" || x.Choice != "outro harness" || x.FinderHarness != "claude" || x.ArbiterRun == "" || x.Reason == "" {
		t.Fatalf("%+v", x)
	}
	if req.Demand.Product.Platform != "linux" || !req.CodeQuestion || req.Agent.ID != "arbitro-1" || req.Session != "" || len(req.Sources) == 0 || string(req.Dossier["achado/repro.txt"]) != "baixa aceita no candidato\n" || len(req.Dossier) != 1 {
		t.Fatalf("%+v", req)
	}
	for _, want := range []string{"CRITÉRIO ARBITRADO\nCA1: A baixa maior que o saldo é recusada.", "Identificador: QA-03", "DEVOLUÇÕES PELO CRITÉRIO E ENTREGAS DEPOIS DELAS", "Ciclo 1 · Testes devolveu pelo critério CA1: QA-01", "Ciclo 2 · Testes devolveu pelo critério CA1: QA-02"} {
		if !strings.Contains(req.Prompt, want) {
			t.Fatalf("without %q:\n%s", want, req.Prompt)
		}
	}
	var arbRun core.Run
	if e.Store.Get("run", x.ArbiterRun, &arbRun) != nil || arbRun.DemandID != d.ID+"#A1" || arbRun.Stage != core.Coordination || arbRun.Status != "passed" {
		t.Fatalf("%+v", arbRun)
	}
	// The testing runs again, without spending a cycle; the finding is an observation.
	if d.Stage != core.Testing || d.Status != "queued" || d.Iteration != 3 {
		t.Fatal(d.Stage, d.Status, d.Iteration)
	}
	for _, f := range d.FindingsLedger {
		if f.ID == "QA-03" && (f.Kind != "observation" || f.Demoted != core.DemotedArbitrated) {
			t.Fatalf("%+v", f)
		}
	}
	if d.Autonomy == nil || len(d.Autonomy.Decisions) != 1 || d.Autonomy.Decisions[0].Kind != core.AutoArbitrated || !strings.Contains(d.Autonomy.Decisions[0].Text, "Arbitragem A1") {
		t.Fatalf("%+v", d.Autonomy)
	}
	run := lastRun(t, e, d)
	if run.Convergence.Blocking[core.BasisCriterion] != 0 || run.Convergence.Demoted[core.DemotedArbitrated] != 1 || len(core.ReturnedCriteria(run)) != 0 {
		t.Fatalf("%+v", run.Convergence)
	}
	if ev := eventsOf(t, e, d.ID, "arbitration"); len(ev) != 3 || !strings.Contains(ev[0].Message, "a conta Árbitro 1 (codex, outro harness) arbitra se ele vale, em até 10 min") || !strings.Contains(ev[2].Message, "entra de novo, sem gastar ciclo") {
		t.Fatalf("%+v", ev)
	}
	// The next testing is told how the criterion is read, and approves.
	r.approve = true
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if p := r.prompts[core.Testing]; !strings.Contains(p, "LEITURA DOS CRITÉRIOS (decidida por arbitragem)") || !strings.Contains(p, "achado QA-03 (Resultado sem arredondamento fixo): NÃO VALE") {
		t.Fatal(p)
	}
	body := forge.Body(*d, nil)
	for _, want := range []string{"## Decisões tomadas sem uma pessoa", "achado derrubado por arbitragem", "## Arbitragens de achados (decididas sem uma pessoa)", "A1 (terceira devolução pelo mesmo critério, critério CA1, achado QA-03"} {
		if !strings.Contains(body, want) {
			t.Fatalf("without %q:\n%s", want, body)
		}
	}
}

// Upheld: development receives the text of the arbiter with the findings, a cycle is spent, and a later
// return by the same finding only spends a cycle.
func TestArbitrationUpheldGoesToDevelopmentOnce(t *testing.T) {
	e, d, a, r := arbFixture(t, "holds")
	toStage(t, e, d, a, core.Testing)
	returnTimes(t, e, d, a, r, 3)
	if len(d.Arbitrations) != 1 || d.Arbitrations[0].Result != core.ArbUpheld || d.Stage != core.Development || d.Iteration != 4 {
		t.Fatal(d.Arbitrations, d.Stage, d.Iteration)
	}
	feedback := strings.Join(d.Feedback, "\n")
	if !strings.Contains(feedback, "QA-03") || !strings.Contains(feedback, "Arbitragem A1: o árbitro decidiu que o achado QA-03 vale pelo critério CA1. O que falta para o critério: Recusar a baixa") {
		t.Fatal(feedback)
	}
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if p := r.prompts[core.Development]; !strings.Contains(p, "Arbitragem A1: o árbitro decidiu") {
		t.Fatal(p)
	}
	// The same finding again (same identifier): only a cycle.
	r.returns = 2
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if len(r.arbiters) != 1 || len(d.Arbitrations) != 1 || d.Stage != core.Development || d.Iteration != 5 {
		t.Fatal(len(r.arbiters), d.Arbitrations, d.Stage, d.Iteration)
	}
}

// Only Claude Code in the installation: another account of the same harness arbitrates, never the ones
// that found or corrected the finding. With no such account: no arbitration, recorded once, the demand
// goes on counting cycles, and no stop.
func TestArbitrationAccountChoice(t *testing.T) {
	e, d, a, r := arbFixture(t, "overturns", "claude")
	toStage(t, e, d, a, core.Testing)
	returnTimes(t, e, d, a, r, 3)
	if len(d.Arbitrations) != 1 || d.Arbitrations[0].ArbiterAgent != "arbitro-1" || d.Arbitrations[0].Choice != "outra conta do mesmo harness" {
		t.Fatalf("%+v", d.Arbitrations)
	}
	e, d, a, r = arbFixture(t, "overturns", []string{}...)
	// No account of the role coordination besides the ones of the demand: the author is one.
	for _, id := range []string{"arbitro-1", "arbitro-2"} {
		e.Store.Delete("agent", id)
	}
	dev := a
	dev.Roles = append(append([]core.Stage{}, core.AgentStages...), core.Coordination)
	e.Store.Put("agent", dev.ID, dev)
	toStage(t, e, d, a, core.Testing)
	returnTimes(t, e, d, a, r, 4)
	// One record per finding: QA-03 at the third return, QA-04 at the fourth.
	if len(r.arbiters) != 0 || len(d.Arbitrations) != 2 || d.Arbitrations[0].Result != core.ArbNoAccount || d.Arbitrations[1].FindingID != "QA-04" || d.Status == "failed" || d.Iteration != 5 {
		t.Fatalf("%+v %s %d", d.Arbitrations, d.Status, d.Iteration)
	}
	if line := core.ArbitrationLine(d.Arbitrations[0]); !strings.Contains(line, "não houve arbitragem (nenhuma conta com o papel coordenação livre") {
		t.Fatal(line)
	}
}

// An arbiter that gives no result (time, a report out of the schema): the demand goes on as without
// the arbitration, and the next return of the criterion tries again.
func TestArbitrationFailureLeavesTheDemandAsWithoutIt(t *testing.T) {
	for _, mode := range []string{"hang", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			old := arbitrationTimeout
			arbitrationTimeout = 300 * time.Millisecond
			if mode == "invalid" {
				// This arbiter answers at once and the failure is its answer, never the time: on a
				// loaded machine the writes around it took the 300 ms and the failure was read as
				// the limit.
				arbitrationTimeout = time.Minute
			}
			defer func() { arbitrationTimeout = old }()
			e, d, a, r := arbFixture(t, mode)
			toStage(t, e, d, a, core.Testing)
			returnTimes(t, e, d, a, r, 4)
			if len(d.Arbitrations) != 2 || d.Arbitrations[0].Result != core.ArbFailed || d.Arbitrations[1].Result != core.ArbFailed || d.Status == "failed" {
				t.Fatalf("%+v %s", d.Arbitrations, d.Status)
			}
			why := map[string]string{"hang": "passou do limite de 0 min", "invalid": "não seguiu o formato pedido"}[mode]
			if !strings.Contains(d.Arbitrations[0].Why, why) || d.Arbitrations[0].DurationMS <= 0 {
				t.Fatalf("%+v", d.Arbitrations[0])
			}
			run := lastRun(t, e, d)
			if run.Status != "changes_requested" || run.Error != "" {
				t.Fatalf("%+v", run)
			}
		})
	}
}

// The impasse no longer waits for a person: the arbiter decides it; with the switch off, the impasse
// stops as before and the bytes of the prompts are the ones of before.
func TestArbitrationDecidesTheImpasseAndOffKeepsTheStop(t *testing.T) {
	e, d, a, r := arbFixture(t, "holds")
	r.impasse = true
	toStage(t, e, d, a, core.Testing)
	returnTimes(t, e, d, a, r, 1)
	if len(d.Arbitrations) != 1 || d.Arbitrations[0].Trigger != core.ArbImpasse || d.Arbitrations[0].Returns != 1 || d.Impasse || d.Status == "failed" || d.Stage != core.Development {
		t.Fatalf("%+v %v %s %s", d.Arbitrations, d.Impasse, d.Status, d.Stage)
	}
	e, d, a, r = arbFixture(t, "holds")
	set := LoadSettings(e.Store, core.DefaultSettings)
	set.Arbitration = "off"
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	r.impasse = true
	toStage(t, e, d, a, core.Testing)
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if !d.Impasse || d.Status != "failed" || len(d.Arbitrations) != 0 || len(r.arbiters) != 0 {
		t.Fatalf("%v %s", d.Impasse, d.Status)
	}
}
