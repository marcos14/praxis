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

func at(day, clock string) string { return "2026-12-" + day + "T" + clock + ":00Z" }

func stageRun(demand string, stage core.Stage, status, start, end string) core.Run {
	return core.Run{ID: core.ID(), DemandID: demand, Stage: stage, AgentID: "a", Status: status, StartedAt: start, FinishedAt: end}
}

// flowSample is a period with one run of each class and a demand that goes from the analysis to
// its PR, with records as the controller writes them now and as the v2 wrote them (no class, no
// reopening, no partial delivery).
func flowSample() FlowInput {
	demands := []core.Demand{
		{ID: "d1", ProductID: "p", CreatedAt: at("08", "00:00"), PRURL: "https://forge.test/pr/1"},
		{ID: "d2", ProductID: "p", CreatedAt: at("09", "00:00")},
		{ID: "d3", ProductID: "q", CreatedAt: at("09", "00:00")},
	}
	report := &core.Report{Verdict: "passed"}
	r := func(demand string, stage core.Stage, status, start, end string, change func(*core.Run)) core.Run {
		run := stageRun(demand, stage, status, start, end)
		if status == "passed" || status == "changes_requested" {
			run.Report = report
		}
		if change != nil {
			change(&run)
		}
		return run
	}
	runs := []core.Run{
		// d1: analysis, two rounds of development and testing, review: 7 rounds, 6 with a result.
		r("d1", core.Analysis, "passed", at("10", "10:00"), at("10", "11:00"), nil),
		r("d1", core.Development, "failed", at("10", "12:00"), at("10", "14:00"), func(x *core.Run) {
			x.Error = "agente não conseguiu comprovar a entrega: faltou a base"
		}),
		r("d1", core.Development, "passed", at("10", "15:00"), at("10", "16:00"), nil),
		r("d1", core.Testing, "changes_requested", at("10", "17:00"), at("10", "19:00"), func(x *core.Run) {
			x.Repairs = []core.ReportRepair{{Refusal: "evidência do achado", Result: "corrected"}}
		}),
		r("d1", core.Development, "passed", at("11", "08:00"), at("11", "09:00"), nil),
		r("d1", core.Testing, "passed", at("11", "10:00"), at("11", "14:00"), func(x *core.Run) {
			x.Partial = &core.PartialDelivery{Result: "delivered"}
		}),
		r("d1", core.Review, "passed", at("11", "15:00"), at("11", "16:00"), nil),
		// d1, not stage runs: a triage and a coordination.
		r("d1", core.Triage, "failed", at("10", "09:00"), at("10", "09:30"), nil),
		r("d1", core.Coordination, "failed", at("10", "09:00"), at("10", "09:30"), nil),
		// d2: testing that never gives a result, one run of each class.
		r("d2", core.Testing, "failed", at("12", "08:00"), at("12", "08:01"), func(x *core.Run) {
			x.Error = runner.EnvironmentDown + ": o comando de conferência terminou com código 3; o agente não foi iniciado"
		}),
		r("d2", core.Testing, "failed", at("12", "09:00"), at("12", "10:00"), func(x *core.Run) { x.Error = "parecer ausente ou excede limite" }),
		r("d2", core.Testing, "failed", at("12", "10:00"), at("12", "13:00"), func(x *core.Run) {
			x.Error, x.Lost = "um texto que o controlador passou a escrever", core.LostTimeout
			x.Partial = &core.PartialDelivery{Result: "kept"}
		}),
		r("d2", core.Testing, "interrupted", at("12", "13:00"), at("12", "14:00"), nil),
		r("d2", core.Testing, "failed", at("12", "14:00"), at("12", "15:00"), func(x *core.Run) {
			x.Error = "context canceled: [Praxis] fim"
		}),
		r("d2", core.Testing, "failed", at("12", "15:00"), at("12", "16:00"), func(x *core.Run) {
			x.Error = "container terminou com erro: exit status 1: Claude AI usage limit reached|1797024600"
		}),
		r("d2", core.Testing, "failed", at("12", "16:00"), at("12", "17:00"), func(x *core.Run) { x.Error = "VM travada (sem resposta)" }),
		r("d2", core.Testing, "failed", at("12", "17:00"), at("12", "18:00"), func(x *core.Run) {
			x.Checks = []core.CheckResult{{Name: "e2e", Failure: &core.CheckFailure{Reason: "timeout"}}}
		}),
		r("d2", core.Testing, "failed", at("12", "18:00"), at("12", "19:00"), func(x *core.Run) { x.Error = "falha ao aplicar o patch na worktree" }),
		r("d2", core.Testing, "failed", at("12", "19:00"), at("12", "20:00"), nil),
		r("d2", core.Testing, "failed", at("12", "20:00"), at("12", "20:30"), func(x *core.Run) {
			x.Error, x.Repairs = "parecer ausente ou excede limite", []core.ReportRepair{{Result: "refused"}, {Result: "failed"}}
		}),
		r("d2", core.Testing, "running", at("13", "08:00"), "", nil),
		// Outside the period, and a product the filter leaves out.
		r("d2", core.Analysis, "passed", at("01", "08:00"), at("01", "09:00"), nil),
		r("d3", core.Analysis, "failed", at("12", "08:00"), at("12", "09:00"), func(x *core.Run) { x.Error = "outra" }),
		// A measurement of the controller: its demand is itself.
		{ID: "m1", DemandID: "m1", Stage: core.Testing, Status: "failed", StartedAt: at("12", "08:00"), FinishedAt: at("12", "09:00")},
	}
	events := []core.Event{
		{ID: 1, DemandID: "d1", Kind: "pr_open", CreatedAt: at("12", "00:00")},
		{ID: 2, DemandID: "d2", Kind: "error", CreatedAt: at("13", "10:00")},
		{ID: 3, DemandID: "d2", Kind: "check", CreatedAt: at("13", "11:00")},
		{ID: 4, DemandID: "d2", Kind: "guided", CreatedAt: at("13", "12:00")},
		{ID: 5, DemandID: "d2", Kind: "cycle_limit", CreatedAt: at("14", "10:00")},
		{ID: 6, DemandID: "d2", Kind: "awaiting_approval", CreatedAt: at("01", "10:00")},
		{ID: 7, DemandID: "d3", Kind: "error", CreatedAt: at("13", "10:00")},
	}
	from, _ := time.Parse(time.RFC3339, at("10", "00:00"))
	return FlowInput{Demands: demands, Runs: runs, Events: events, From: from, To: from.AddDate(0, 0, 7), Product: "p"}
}

// The measure of a period (decision 88): every finished round of a stage counts once, as a
// result on the work or in one class of loss; the rounds where no agent started stay out of the
// rate; the first phase's saved rounds, the PR and its time, the stops and the passes come out of
// the same records.
func TestFlowMeasuresThePeriod(t *testing.T) {
	m := Flow(flowSample())
	total := m.Total
	if total.Started != 19 || total.Finished != 18 || total.Running != 1 || total.Functional != 6 || total.Considered != 17 {
		t.Fatalf("%+v", total)
	}
	if *total.FunctionalRate != 0.35 || total.Hours != 23.52 {
		t.Fatal(*total.FunctionalRate, total.Hours)
	}
	want := map[string]int{core.LostEnvironment: 1, core.LostRefused: 2, core.LostTimeout: 1, core.LostRestart: 1, core.LostCancelled: 1, core.LostAccount: 1, core.LostInfrastructure: 1, core.LostGates: 1, core.LostOther: 1, core.LostUnrecorded: 1, core.LostUnfinished: 1}
	if len(total.Lost) != len(core.LostClasses) {
		t.Fatal(total.Lost)
	}
	for class, n := range want {
		if total.Lost[class].Runs != n {
			t.Fatal(class, total.Lost)
		}
	}
	if total.Lost[core.LostUnfinished].Hours != 2 || total.Lost[core.LostTimeout].Hours != 3 {
		t.Fatal(total.Lost)
	}
	if total.Outcomes["passed"] != 5 || total.Outcomes["changes_requested"] != 1 {
		t.Fatal(total.Outcomes)
	}
	if s := total.Saved; s != (FlowSaved{RepairTried: 2, RepairCorrected: 1, PartialTried: 2, PartialDelivered: 1, PartialKept: 1}) {
		t.Fatalf("%+v", s)
	}
	testing := m.Stages[core.Testing]
	if testing.Finished != 13 || testing.Functional != 2 || *testing.FunctionalRate != 0.17 || m.Stages[core.Review].Finished != 1 || *m.Stages[core.Review].FunctionalRate != 1 {
		t.Fatalf("%+v", testing)
	}
	d := m.Demands
	if d.WithRuns != 2 || d.WithPR != 1 || d.PRWithoutEvent != 0 || *d.HoursPerPR != 23.52 || *d.HoursPerPRDemand != 12 || *d.LeadHoursMedian != 96 || *d.LeadHoursMax != 96 {
		t.Fatalf("%+v", d)
	}
	s := m.Stops
	if s.Count != 2 || s.Open != 1 || *s.MedianHours != 2 || s.ByKind["error"].Count != 1 || *s.ByKind["error"].MaxHours != 2 || s.ByKind["cycle_limit"].Open != 1 || s.ByKind["cycle_limit"].MedianHours != nil {
		t.Fatalf("%+v", s)
	}
	if p := m.Passes[core.Development]; p.Demands != 1 || *p.Mean != 2 || p.Max != 2 {
		t.Fatalf("%+v", p)
	}
	if p := m.Passes[core.Testing]; p.Demands != 2 || *p.Mean != 1.5 || p.Max != 2 {
		t.Fatalf("%+v", p)
	}
	if p := m.Passes[core.Review]; p.Demands != 1 || p.Max != 1 {
		t.Fatalf("%+v", p)
	}
}

// A period without runs, and a product without demands, measure zero: no rate, no hours per PR,
// no time, never a division by zero.
func TestFlowOfAnEmptyPeriod(t *testing.T) {
	for _, in := range []FlowInput{func() FlowInput {
		x := flowSample()
		x.From, x.To = x.From.AddDate(1, 0, 0), x.To.AddDate(1, 0, 0)
		return x
	}(), func() FlowInput { x := flowSample(); x.Product = "nenhum"; return x }()} {
		m := Flow(in)
		if m.Total.Finished != 0 || m.Total.FunctionalRate != nil || m.Demands.HoursPerPR != nil || m.Demands.LeadHoursMedian != nil || m.Stops.Count != 0 || m.Passes[core.Testing].Mean != nil || len(m.Stages) != 4 {
			t.Fatalf("%+v", m)
		}
		if _, err := json.Marshal(m); err != nil {
			t.Fatal(err)
		}
	}
}

// A PR opened before the events of PR existed takes the end of the last round of the demand.
func TestFlowPRWithoutItsEvent(t *testing.T) {
	in := flowSample()
	in.Events = nil
	d := Flow(in).Demands
	if d.WithPR != 1 || d.PRWithoutEvent != 1 || *d.LeadHoursMax != 88 {
		t.Fatalf("%+v", d)
	}
}

// Decision 88: a round recorded now keeps the class it recorded, whatever its text says; one of
// before the field is classified by its text.
func TestRunLostUsesTheRecordedClassAndTheTextOnlyForOldRuns(t *testing.T) {
	old := core.Run{Status: "failed", Error: "parecer ausente ou excede limite"}
	if RunLost(old) != core.LostRefused {
		t.Fatal(RunLost(old))
	}
	recorded := old
	recorded.Lost = core.LostTimeout
	if RunLost(recorded) != core.LostTimeout {
		t.Fatal(RunLost(recorded))
	}
	renamed := core.Run{Status: "failed", Error: "um texto que nenhuma regra conhece", Lost: core.LostRefused}
	if RunLost(renamed) != core.LostRefused {
		t.Fatal(RunLost(renamed))
	}
	if RunLost(core.Run{Status: "passed", Lost: core.LostOther}) != "" {
		t.Fatal("a round with a result is never lost")
	}
}

// The class of an error, by its kind, when the stage ends: the errors are the ones the runner and
// Step give.
func TestLostOfTheKindOfTheError(t *testing.T) {
	cases := []struct {
		err       error
		run       core.Run
		cancelled bool
		want      string
	}{
		{&runner.EnvironmentError{Exit: 3}, core.Run{}, false, core.LostEnvironment},
		{&agentError{runner.Refused(errors.New("qualquer recusa"))}, core.Run{}, false, core.LostRefused},
		{errors.New("a recusa original"), core.Run{Repairs: []core.ReportRepair{{Result: "failed"}}}, false, core.LostRefused},
		{runner.StageLimit(5), core.Run{}, false, core.LostTimeout},
		{fmt.Errorf("parada: %w", context.Canceled), core.Run{}, false, core.LostCancelled},
		{errors.New("qualquer"), core.Run{}, true, core.LostCancelled},
		{&agentError{errors.New("container terminou com erro: exit status 1: You've hit your limit")}, core.Run{}, false, core.LostAccount},
		{&agentError{errors.New("container terminou com erro: exit status 1: ECONNRESET")}, core.Run{}, false, core.LostInfrastructure},
		{fmt.Errorf("%w (sem resposta)", runner.ErrVMHung), core.Run{}, false, core.LostInfrastructure},
		{runner.ErrNoResources, core.Run{}, false, core.LostInfrastructure},
		{unfinished("agente não conseguiu comprovar a entrega: x"), core.Run{}, false, core.LostUnfinished},
		{errors.New("falha ao aplicar o patch"), core.Run{}, false, core.LostOther},
	}
	for i, c := range cases {
		if got := lostOf(c.err, c.run, c.cancelled); got != c.want {
			t.Fatal(i, c.err, got)
		}
	}
}

// The texts of history: the errors the code gives today, read as text, fall in their class.
func TestLostByTextReadsTheErrorsOfTheCode(t *testing.T) {
	text := func(err error) core.Run { return core.Run{Status: "failed", Error: err.Error()} }
	refusals := []error{
		core.ValidateReport(core.Bug, core.Analysis, core.Report{Verdict: "passed"}),
		core.ValidateReport(core.Bug, core.Testing, core.Report{Verdict: "passed"}),
		core.ValidateReport(core.Improvement, core.Analysis, core.Report{Verdict: "passed", Plan: []string{"p"}}),
		errors.New("etapa de leitura alterou o código; parecer recusado (arquivos alterados: a.go)"),
		errors.New("testador alterou arquivo fora dos padrões de teste: a.go"),
		errors.New("a entrega contém uma credencial de execução; alteração recusada"),
	}
	if _, err := core.ConsolidateFindings(nil, core.Report{FindingDetails: []core.Finding{{ID: "F1"}}}, core.Testing); err != nil {
		refusals = append(refusals, err)
	}
	for _, err := range refusals {
		if err == nil {
			t.Fatal("the code gave no refusal")
		}
		if got := lostByText(text(err)); got != core.LostRefused {
			t.Fatal(err, got)
		}
	}
	for err, want := range map[error]string{
		&runner.EnvironmentError{Exit: 3, Output: "parecer"}: core.LostEnvironment,
		runner.StageLimit(5):                                                        core.LostTimeout,
		runner.GateLimit(10 * time.Minute):                                          core.LostTimeout,
		unfinished("a análise não seguiu com o pedido: x"):                          core.LostUnfinished,
		unfinished("desenvolvimento não produziu alterações"):                       core.LostUnfinished,
		errors.New("container terminou com erro: exit status 1: socket hang up"):    core.LostInfrastructure,
		errors.New("criação do container: no such image"):                           core.LostInfrastructure,
		errors.New("container terminou com erro: exit status 1: invalid x-api-key"): core.LostAccount,
	} {
		if got := lostByText(text(err)); got != want {
			t.Fatal(err, got)
		}
	}
	if lostByText(core.Run{Status: "blocked"}) != core.LostOther || RunLost(core.Run{Status: "blocked"}) != core.LostOther {
		t.Fatal("a stop before the agent has no report")
	}
	if lostByText(core.Run{Status: "weird"}) != core.LostUnrecorded || lostByText(core.Run{Status: "failed"}) != core.LostUnrecorded {
		t.Fatal("an old record without a cause must stay visible as such")
	}
}

// The texts of the controller that once fell in "other": its git, the boot and the preparation
// of a VM, and the workspace a VM delivered, split between what the agent left there (refused)
// and a transport that broke (infrastructure). Names of files are made up; where the format
// changed, the old one and the current one.
func TestLostByTextOfTheControllerAndTheVM(t *testing.T) {
	cases := []struct{ text, want string }{
		{"git add: fatal: Unable to create '/data/runs/r1/workspace/.git/index.lock': File exists.", core.LostInfrastructure},
		{"git -c: error: could not lock config file", core.LostInfrastructure},
		// The history has these: the git of the controller failed and said nothing.
		{"git add:", core.LostInfrastructure},
		{"git commit: ", core.LostInfrastructure},
		{"git add:\nfatal: unable to write", core.LostInfrastructure},
		{"github: a conta não respondeu", core.LostOther},
		{"git commit: fatal: unable to write new index file", core.LostInfrastructure},
		{"git check-ignore: fatal: not a git repository", core.LostInfrastructure},
		{"git archive: fatal: not a valid object name", core.LostInfrastructure},
		{`git diff --raw: "M\tx"`, core.LostInfrastructure},
		{"a imagem não tem o agente de sessão: o Windows respondeu há 4m0s, mas o marcador de pronto (session.ready) não apareceu no limite de boot de 20m0s (diagnóstico da VM por SSH na saída da execução)", core.LostInfrastructure},
		{"o marcador de pronto do agente de sessão (session.ready) não apareceu em 20m0s: a VM não concluiu o boot ou a imagem não tem o agente de sessão", core.LostInfrastructure},
		{`agente de sessão da imagem incompatível (protocolo "1"; o controlador requer 3 ou mais novo): prepare a imagem com o prepare-runner.cmd atual`, core.LostInfrastructure},
		{"KVM indisponível no host Docker; verifique a virtualização na BIOS", core.LostInfrastructure},
		{"criação da VM: docker: Error response from daemon: conflict", core.LostInfrastructure},
		{`código de saída ilegível: "x"`, core.LostInfrastructure},
		{"VM sem endereço na rede praxis-vm", core.LostInfrastructure},
		{"porta SSH da VM não publicada", core.LostInfrastructure},
		{"VM não entregou workspace completo; parecer não pode aprovar a etapa", core.LostInfrastructure},
		{"empacotar o workspace para a VM: open /data/runs/r1/workspace/a.txt: permission denied", core.LostInfrastructure},
		{"arquivo mudou durante o empacotamento: src/a.txt", core.LostInfrastructure},
		{"arquivo devolvido pela VM com tamanho inválido", core.LostInfrastructure},
		{"pasta do workspace não pôde ser criada para src/a.txt", core.LostInfrastructure},
		{"gravar src/a.txt do workspace devolvido pela VM: tamanho diferente do declarado (3 de 9 bytes)", core.LostInfrastructure},
		{"arquivo do workspace devolvido pela VM está incompleto", core.LostInfrastructure},
		{"arquivo do workspace devolvido pela VM está incompleto ou inválido: unexpected EOF", core.LostInfrastructure},
		{"entrega do workspace devolvida pela VM está incompleta ou inválida: zip: not a valid zip file", core.LostInfrastructure},
		{`lista do workspace devolvida pela VM é inválida: "C\tx"`, core.LostInfrastructure},
		{`arquivo inválido no workspace devolvido pela VM: "saida{\"a\":1}.txt"`, core.LostRefused},
		{`arquivo inválido no workspace devolvido pela VM ("echo ok > nota.txt" aparece mais de uma vez)`, core.LostRefused},
		{`nome inválido no workspace devolvido pela VM: "c:/rascunho.txt"`, core.LostRefused},
		{"caminho fora do workspace devolvido pela VM", core.LostRefused},
		{`arquivo devolvido pela VM excede limite de 1 GB: "dump.bin" tem 2000000000 bytes`, core.LostRefused},
		{"workspace devolvido pela VM excede limite", core.LostRefused},
		{"link ou tipo de arquivo não permitido no workspace devolvido pela VM", core.LostRefused},
		{"remoção fora do workspace recusada: ../fora.txt", core.LostRefused},
		{"cópia da VM excede limite", core.LostRefused},
		{"demanda ligada sem o identificador curto (slug) de uma fonte", core.LostOther},
		{"conflito ao atualizar branch destino em a.txt, e o merge não pôde ser gravado: x", core.LostOther},
	}
	for _, c := range cases {
		if got := lostByText(core.Run{Status: "failed", Error: c.text}); got != c.want {
			t.Errorf("%q: %s, want %s", c.text, got, c.want)
		}
	}
	// A new run takes the type when the error has one, and the text when it has none (the VM
	// kept for the demand returns the failure of its boot as it came).
	boot := errors.New("o marcador de pronto do agente de sessão (session.ready) não apareceu em 20m0s")
	if lostOf(&runner.InfrastructureError{Err: errors.New("outro texto qualquer")}, core.Run{}, false) != core.LostInfrastructure || lostOf(boot, core.Run{}, false) != core.LostInfrastructure {
		t.Fatal("a failure of the boot of a VM is the infrastructure")
	}
	if lostOf(errors.New("arquivo inválido no workspace devolvido pela VM (x)"), core.Run{}, false) != core.LostRefused {
		t.Fatal("a file the agent left is refused")
	}
}

// blockedRunner answers every stage with a stop that asks nothing of a person.
type blockedRunner struct{ *fakeRunner }

func (r *blockedRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	res, err := r.fakeRunner.Execute(ctx, req)
	res.Report.Verdict, res.Report.Summary = "blocked", "faltou a base de teste"
	return res, err
}

// Step records why a round gave no result (Run.Lost) from the kind of its error, and nothing for
// a round with a result; the recovery records a round the restart interrupted.
func TestStepRecordsWhyARoundGaveNoResult(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if run := lastRun(t, e, d); run.Status != "passed" || run.Lost != "" {
		t.Fatalf("%s %q", run.Status, run.Lost)
	}
	e.Runner = &downRunner{fakeRunner: f, down: 1}
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil {
		t.Fatal("the environment was down")
	}
	if run := lastRun(t, e, d); run.Lost != core.LostEnvironment {
		t.Fatalf("%q %q", run.Lost, run.Error)
	}
	e.Runner = &blockedRunner{f}
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil {
		t.Fatal("a development that proved nothing")
	}
	if run := lastRun(t, e, d); run.Lost != core.LostUnfinished || !strings.HasPrefix(run.Error, "agente não conseguiu comprovar a entrega: faltou a base de teste") {
		t.Fatalf("%q %q", run.Lost, run.Error)
	}
	e.Runner = f
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil || d.Stage != core.Testing {
		t.Fatal(err, d.Stage)
	}
	f.modifyProduction = true
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err == nil {
		t.Fatal("the tester changed production")
	}
	if run := lastRun(t, e, d); run.Lost != core.LostRefused {
		t.Fatalf("%q %q", run.Lost, run.Error)
	}
	running := stageRun(d.ID, core.Testing, "running", core.Now(), "")
	e.Store.Put("run", running.ID, running)
	if err := e.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	var interrupted core.Run
	if e.Store.Get("run", running.ID, &interrupted); interrupted.Status != "interrupted" || interrupted.Lost != core.LostRestart {
		t.Fatalf("%s %q", interrupted.Status, interrupted.Lost)
	}
}

// The sessions of the roles in the measure (decision 89, adjustment C of the plan): the rounds that
// resumed the conversation of their role, the ones that started another and the ones from before
// the phase ("sem registro", never counted as zero) apart; per class the new findings per entry of
// testing and review and, per demand that reached its PR, the entries per stage.
func TestFlowComparesTheSessionsOfTheRoles(t *testing.T) {
	in := flowSample()
	finding := func(id string) core.Finding { return core.Finding{ID: id, Kind: "defect", State: "open"} }
	session := func(mode, reason, bench, why string) func(*core.Run) {
		return func(x *core.Run) {
			x.Session = &core.RunSession{Role: core.RoleOf(x.Stage), Mode: mode, Reason: reason, Bench: bench, BenchReason: why}
			x.Times.PreparationMS = map[string]int64{core.BenchWarm: 2000, core.BenchCold: 60000}[bench]
		}
	}
	run := func(stage core.Stage, status, start, end string, findings []core.Finding, change func(*core.Run)) core.Run {
		r := stageRun("d4", stage, status, start, end)
		r.Report = &core.Report{Verdict: status, FindingDetails: findings}
		change(&r)
		return r
	}
	in.Demands = append(in.Demands, core.Demand{ID: "d4", ProductID: "p", CreatedAt: at("10", "00:00"), PRURL: "https://forge.test/pr/4"})
	in.Runs = append(in.Runs,
		run(core.Analysis, "passed", at("13", "08:00"), at("13", "08:10"), nil, session(core.SessionNew, core.SessionFirst, core.BenchCold, core.BenchFirst)),
		run(core.Development, "passed", at("13", "08:10"), at("13", "08:20"), nil, session(core.SessionResumed, "", core.BenchWarm, core.BenchRestored)),
		run(core.Testing, "changes_requested", at("13", "08:20"), at("13", "08:30"), []core.Finding{finding("QA-01"), finding("QA-02")}, session(core.SessionNew, core.SessionFirst, core.BenchCold, core.BenchFirst)),
		run(core.Development, "passed", at("13", "08:30"), at("13", "08:40"), nil, session(core.SessionResumed, "", core.BenchWarm, core.BenchRestored)),
		// The tester comes back: the two findings it already had are not new, one is.
		run(core.Testing, "changes_requested", at("13", "08:40"), at("13", "08:50"), []core.Finding{finding("QA-01"), finding("QA-02"), finding("QA-03")}, session(core.SessionResumed, "", core.BenchWarm, core.BenchRestored)),
		run(core.Development, "passed", at("13", "08:50"), at("13", "09:00"), nil, session(core.SessionResumed, "", core.BenchWarm, core.BenchRestored)),
		run(core.Testing, "passed", at("13", "09:00"), at("13", "09:10"), nil, session(core.SessionResumed, "", core.BenchWarm, core.BenchRestored)),
		run(core.Review, "passed", at("13", "09:10"), at("13", "09:20"), nil, session(core.SessionNew, core.SessionFirst, core.BenchCold, core.BenchFirst)),
	)
	in.Events = append(in.Events, core.Event{ID: 9, DemandID: "d4", Kind: "pr_open", CreatedAt: at("13", "10:00")})
	s := Flow(in).Sessions
	if s.Resumed.Finished != 5 || s.New.Finished != 3 || s.Unrecorded.Finished == 0 {
		t.Fatalf("%+v", s)
	}
	if s.New.CheckEntries != 2 || s.New.NewFindings != 2 || s.Resumed.CheckEntries != 2 || s.Resumed.NewFindings != 1 || s.Resumed.NewFindingsPerEntry == nil || *s.Resumed.NewFindingsPerEntry != 0.5 {
		t.Fatalf("findings: new %+v resumed %+v", s.New, s.Resumed)
	}
	if s.NewReasons[core.SessionFirst] != 3 || s.Warm.Runs != 5 || s.Cold.Runs != 3 || s.ColdReasons[core.BenchFirst] != 3 || s.Warm.PreparationSecondsMedian == nil || *s.Warm.PreparationSecondsMedian != 2 || *s.Cold.PreparationSecondsMedian != 60 {
		t.Fatalf("%+v", s)
	}
	// d4 resumed and went to its PR with 8 entries in 4 stages; d1, from before the phase, has no record.
	if s.Demands.Resumed.WithPR != 1 || s.Demands.Resumed.EntriesPerStage == nil || *s.Demands.Resumed.EntriesPerStage != 2 || s.Demands.Unrecorded.WithPR != 1 || s.Demands.New.WithPR != 0 {
		t.Fatalf("%+v", s.Demands)
	}
	// A period of rounds from before the phase only: nothing is measured as zero in the new classes.
	old := flowSample()
	if s := Flow(old).Sessions; s.Resumed.Finished != 0 || s.Resumed.FunctionalRate != nil || s.Resumed.NewFindingsPerEntry != nil || old.Runs[0].Session != nil || s.Unrecorded.Finished == 0 || s.Unrecorded.CheckEntries == 0 {
		t.Fatalf("%+v", s)
	}
}
