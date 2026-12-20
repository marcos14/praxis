package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

func TestOperationalBudgetSurvivesResumeAndOnlyChangedCauseLimitReopens(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	// The rule of before (decision 100 off): proves the behavior with the switch off.
	setAutoRetry(e, "off")
	e.Runner = &timeoutRunner{fakeRunner: f, timeout: true}
	step(t, e, d, a)
	step(t, e, d, a)
	for range 3 {
		step(t, e, d, a)
	}
	if d.Stage != core.Testing || d.Iteration != 1 || !d.ExecutionBudget.Exhausted() || d.TestedSHA != "" || pub.calls != 0 || len(d.GateFeedback) != 1 || d.GateFeedback[0].Reason != "timeout" {
		t.Fatalf("%+v", d)
	}
	e.Store.Put("demand", d.ID, d)
	if err := e.Control(d.ID, "retry", "Ana"); !errors.Is(err, ErrExecutionBudget) {
		t.Fatal(err)
	}
	if _, err := e.guide(d.ID, "Tente novamente", "", "coordenador", false); !errors.Is(err, ErrExecutionBudget) {
		t.Fatal(err)
	}
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.StageTimeoutMinutes++
	e.Store.Put("product", p.ID, p)
	got, err := e.ApplyLimits(d.ID, "Ana")
	if err != nil || !got.ExecutionBudget.Exhausted() || got.Status != "failed" {
		t.Fatal(got.Status, err)
	}
	p.Checks[0].TimeoutSeconds++
	e.Store.Put("product", p.ID, p)
	got, err = e.ApplyLimits(d.ID, "Ana")
	if err != nil || got.ExecutionBudget.Exhausted() || got.Status != "queued" || got.Iteration != 1 {
		t.Fatal(got.Status, err)
	}
}

func TestIntegrationBudgetIsIndependentOfFunctionalCycles(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	d.Product.MaxIterations = 1
	for range 3 {
		e.integrate(d, []string{"Destino avançou"})
	}
	if d.Iteration != 1 || d.Stage != core.Development || d.ExecutionBudget.Integrations != 3 {
		t.Fatal(d)
	}
	e.integrate(d, []string{"Destino avançou"})
	if !d.ExecutionBudget.Exhausted() || d.Status != "failed" || d.CycleLimit {
		t.Fatal(d)
	}
	e.Store.Put("demand", d.ID, d)
	got, err := e.Guide(d.ID, "Integração revista; executar uma nova tentativa", "Ana")
	if err != nil || got.ExecutionBudget.IntegrationLimit != 4 || got.Iteration != 1 || got.Stage != core.Development {
		t.Fatal(got, err)
	}
}

func TestAttemptReservationIsDurableBeforeExecutionAndResourceWaitCostsNothing(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	s := &stopRunner{fakeRunner: f, started: make(chan struct{})}
	e.Runner = s
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Step(ctx, d, a) }()
	<-s.started
	var saved core.Demand
	e.Store.Get("demand", d.ID, &saved)
	if saved.ExecutionBudget.Attempts != 1 {
		t.Fatal("reservation not durable", saved.ExecutionBudget)
	}
	cancel()
	<-done
	e.Runner = &resourceBudgetRunner{f}
	before := d.ExecutionBudget.Attempts
	if err := e.Step(context.Background(), d, a); !errors.Is(err, runner.ErrNoResources) {
		t.Fatal(err)
	}
	if d.ExecutionBudget.Attempts != before {
		t.Fatal(d.ExecutionBudget)
	}
}

type resourceBudgetRunner struct{ *fakeRunner }

func (r *resourceBudgetRunner) Execute(context.Context, runner.Request) (runner.Result, error) {
	return runner.Result{}, runner.ErrNoResources
}

func TestInfrastructureGateCannotBeWaivedOrSpendFunctionalCycle(t *testing.T) {
	err := &runner.InfrastructureError{Err: errors.New("Docker indisponível")}
	if waivable(context.Background(), err) {
		t.Fatal("unexecuted gate waived")
	}
	f := checkFailure(core.CheckResult{Name: "build"}, err, "run")
	if f.Reason != "infrastructure" {
		t.Fatal(f)
	}
	f = checkFailure(core.CheckResult{Name: "build"}, errors.New("exit status 1"), "run")
	if f.Reason != "functional" {
		t.Fatal(f)
	}
	f = checkFailure(core.CheckResult{Name: "build"}, &runner.InfrastructureError{Err: errors.New("linha inválida: segredo-sintetico")}, "run")
	if strings.Contains(core.JSON(f), "segredo-sintetico") {
		t.Fatal("raw diagnostic leaked into structured feedback")
	}
}

// A report by case that the controller refused is operational, but it is not an unavailable
// environment: the feedback names the rule, also when the error is joined to another.
func TestRefusedCaseReportNamesTheRuleInsteadOfTheEnvironment(t *testing.T) {
	refused := &runner.InfrastructureError{Err: &runner.CaseReportError{Rule: "caso 3: o nome do caso contém um valor que a plataforma mascara"}}
	for name, err := range map[string]error{"alone": refused, "joined": caseCheckError(nil, refused, nil, nil), "with exit status": caseCheckError(errors.New("exit status 1"), refused, nil, nil)} {
		f := checkFailure(core.CheckResult{Name: "Navegação"}, err, "run")
		if f.Reason != "infrastructure" || operationalError(err) != "infrastructure" {
			t.Fatal(name, "a refused report must stay operational", f)
		}
		if strings.Contains(f.Message, "indisponível") || !strings.Contains(f.Message, "recusou o relatório por caso") || !strings.Contains(f.Message, "caso 3: o nome do caso") {
			t.Fatal(name, f.Message)
		}
	}
	// Any other infrastructure failure keeps its message.
	if f := checkFailure(core.CheckResult{Name: "build"}, &runner.InfrastructureError{Err: errors.New("Docker indisponível")}, "run"); f.Message != "Ambiente de execução indisponível" {
		t.Fatal(f.Message)
	}
}

func TestTickHonorsOperationalCapWithoutRestartingDevelopment(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// The rule of before (decision 100 off): proves the behavior with the switch off.
	setAutoRetry(e, "off")
	e.Runner = &accountRunner{fakeRunner: f, fail: []string{"read ECONNRESET"}}
	d.Status = "queued"
	d.ExecutionBudget.Init()
	key := operationalKey(*d, "infrastructure", "")
	d.ExecutionBudget.Operational[key] = 2
	d.ExecutionBudget.OperationalLimits[key] = 3
	e.Store.Put("demand", d.ID, d)
	team(t, e, a)
	got := tickDemand(t, e, d.ID)
	if got.Status != "failed" || got.Stage != core.Analysis || got.Iteration != 1 || !got.ExecutionBudget.Exhausted() {
		t.Fatal(got)
	}
}

type confirmingRunner struct {
	*fakeRunner
	finding core.Finding
}

func (f *confirmingRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	result, err := f.fakeRunner.Execute(ctx, r)
	result.Report.FindingDetails = []core.Finding{f.finding}
	return result, err
}

func TestRejectedPatchCannotConfirmFinding(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	step(t, e, d, a)
	step(t, e, d, a)
	finding := core.Finding{ID: "F1", Title: "Total", Criterion: "C1", Reproduce: "Somar", Kind: "defect", State: "open", Discovery: "regression"}
	d.FindingsLedger = []core.Finding{finding}
	f.modifyProduction = true
	finding.State, finding.Evidence = "confirmed", "node --test"
	e.Runner = &confirmingRunner{f, finding}
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil {
		t.Fatal("test writer changed production")
	}
	if d.FindingsLedger[0].State != "open" {
		t.Fatal("rejected patch changed ledger", d.FindingsLedger)
	}
}

func TestTargetIntegrationIsReservedDurablyBeforeMutation(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	d.Stage = core.Publish
	d.ExecutionBudget.Init()
	if err := e.reserveTargetIntegration(d); err != nil {
		t.Fatal(err)
	}
	var saved core.Demand
	e.Store.Get("demand", d.ID, &saved)
	if saved.ExecutionBudget.Integrations != 1 {
		t.Fatal("integration not reserved", saved.ExecutionBudget)
	}
	d.ExecutionBudget.Integrations = d.ExecutionBudget.IntegrationLimit
	if err := e.reserveTargetIntegration(d); !errors.Is(err, ErrExecutionBudget) {
		t.Fatal(err)
	}
}
