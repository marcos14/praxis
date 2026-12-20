package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// The rule of what returns a demand to development (decision 92), with the fake executor.

func convergenceFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *fakeRunner) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	d.Acceptance = "- A baixa maior que o saldo é recusada.\n- O saldo não muda."
	d.Description = "A baixa de estoque maior que o saldo deve ser recusada."
	e.Store.Put("demand", d.ID, d)
	return e, d, a, f
}

// groundedRequest makes a report that asks for corrections carry a finding the rule of what
// returns the demand accepts: it violates CA1 and a failed test of the report reproduces it.
func groundedRequest(r *core.Report) {
	r.Tests = append(r.Tests, core.TestEvidence{Name: "reprodução", Command: "node reproduz.js", Status: "failed"})
	r.FindingDetails = append(r.FindingDetails, core.Finding{ID: "CA1-falha", Title: "Critério CA1 não atendido", Criterion: "c", Reproduce: "node reproduz.js", Kind: "defect", State: "open", Discovery: "late_discovery", Evidence: "node reproduz.js", Basis: core.BasisCriterion, CriterionID: "CA1"})
}

func grounded(id string, over func(*core.Finding)) core.Finding {
	f := core.Finding{ID: id, Title: "Achado " + id, Criterion: "c", Reproduce: "node repro.js", Kind: "defect", State: "open", Discovery: "late_discovery", Evidence: "node repro.js"}
	if over != nil {
		over(&f)
	}
	return f
}

// asking makes the report of the stage ask for corrections with the findings, reproduced by a failed
// test and with the base shown by a passed one.
func asking(fs ...core.Finding) func(*runner.Result) error {
	return func(res *runner.Result) error {
		res.Report.Verdict, res.Report.Summary = "changes_requested", "Pede correções."
		res.Report.Tests = append(res.Report.Tests, core.TestEvidence{Name: "repro", Command: "node repro.js", Status: "failed"}, core.TestEvidence{Name: "base", Command: "node base.js", Status: "passed"})
		res.Report.FindingDetails = fs
		for _, f := range fs {
			res.Report.Findings = append(res.Report.Findings, "[DEFEITO] "+f.Title)
		}
		return nil
	}
}

// asObservations is the correction a tester makes when the rule refused it: the findings go as
// observations, the ground kept, and the report approves.
func asObservations(_ runner.Request, last runner.Result) (runner.Result, error) {
	last.Report.Verdict = "passed"
	last.Report.Tests = []core.TestEvidence{{Name: "unit", Command: "node --test", Status: "passed"}}
	for i := range last.Report.FindingDetails {
		last.Report.FindingDetails[i].Kind, last.Report.FindingDetails[i].Justification = "observation", "Não viola critério de aceite nem é regressão no uso conhecido."
	}
	return last, nil
}

func TestConvergenceUngroundedFindingIsCorrectedInTheSession(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	toStage(t, e, d, a, core.Testing)
	r := &repairRunner{fakeRunner: f, stage: core.Testing, first: asking(grounded("SB-01", nil))}
	r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){asObservations}
	e.Runner = r
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if p := f.prompts[core.Testing]; !strings.Contains(p, "O QUE DEVOLVE A DEMANDA") || !strings.Contains(p, "- CA1: A baixa maior que o saldo é recusada.") {
		t.Fatal(p)
	}
	if len(r.messages) != 1 || !strings.Contains(r.messages[0], "regra de convergência") || !strings.Contains(r.messages[0], "“SB-01”") || !strings.Contains(r.messages[0], "verdict=passed") {
		t.Fatal(r.messages)
	}
	run := lastRun(t, e, d)
	if d.Stage != core.Review || len(d.FindingsLedger) != 1 || d.FindingsLedger[0].Kind != "observation" || run.Convergence == nil || run.Convergence.Observations != 1 || run.Lost != "" {
		t.Fatalf("%s %+v %+v", d.Stage, d.FindingsLedger, run.Convergence)
	}
}

func TestConvergenceDevelopmentReceivesOnlyWhatReturnsTheDemand(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	toStage(t, e, d, a, core.Testing)
	e.Runner = &repairRunner{fakeRunner: f, stage: core.Testing, first: asking(
		grounded("MIX-01", func(f *core.Finding) { f.Basis, f.CriterionID = core.BasisCriterion, "CA1" }),
		grounded("MIX-02", func(f *core.Finding) { f.Title = "Saldo infinito vira NaN" }),
	)}
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	run := lastRun(t, e, d)
	if d.Stage != core.Development || run.Status != "changes_requested" || run.Convergence.Blocking[core.BasisCriterion] != 1 || run.Convergence.Demoted[core.DemotedNoBasis] != 1 {
		t.Fatalf("%s %s %+v", d.Stage, run.Status, run.Convergence)
	}
	feedback := strings.Join(d.Feedback, "\n")
	if !strings.Contains(feedback, "MIX-01") || !strings.Contains(feedback, "viola o critério CA1: “A baixa maior que o saldo é recusada.”") || strings.Contains(feedback, "MIX-02") || strings.Contains(feedback, "NaN") {
		t.Fatal(feedback)
	}
	if run.Report.FindingDetails[1].Kind != "observation" || run.Report.FindingDetails[1].Demoted != core.DemotedNoBasis {
		t.Fatal(run.Report.FindingDetails)
	}
	events, _ := e.Store.Events(d.ID, 0)
	seen := false
	for _, ev := range events {
		seen = seen || (ev.Kind == "convergence" && strings.Contains(ev.Message, "“MIX-02”"))
	}
	if !seen {
		t.Fatal("no event of the observation")
	}
	e.Runner = f
	if err := e.Step(context.Background(), d, stageAgent(a, core.Development)); err != nil {
		t.Fatal(err)
	}
	p := f.prompts[core.Development]
	out := p[strings.Index(p, "OBSERVAÇÕES REGISTRADAS (fora do escopo desta demanda: não corrija)"):]
	if !strings.Contains(out, "MIX-02") || !strings.Contains(p, "viola o critério CA1") || !strings.Contains(p, "Registrados pelo controlador como observação (não devolvem a demanda e não são correção pedida): MIX-02") {
		t.Fatal(p)
	}
	// What whoever merges sees: the finding that returned the demand with its criterion, once
	// confirmed, and the observation, masked like the rest.
	for i := range d.FindingsLedger {
		if d.FindingsLedger[i].ID == "MIX-01" {
			d.FindingsLedger[i].State = "confirmed"
		} else {
			d.FindingsLedger[i].Reproduce = "curl -d api_key=abcdef123456"
		}
	}
	body := forge.Body(*d, nil)
	for _, want := range []string{"Achados que devolveram a demanda e foram corrigidos\n\n- MIX-01: Achado MIX-01. viola o critério CA1", "Observações registradas (não devolveram a demanda e não foram corrigidas nela)\n\n- MIX-02: Saldo infinito vira NaN", "[REDACTED]"} {
		if !strings.Contains(body, want) {
			t.Fatalf("without %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "abcdef123456") {
		t.Fatal("a secret in the PR")
	}
}

// Adjustment i: a regression returns the demand only in the known use of the product.
func TestConvergenceRegressionNeedsAKnownUse(t *testing.T) {
	regression := func(id, usage string) core.Finding {
		return grounded(id, func(f *core.Finding) {
			f.Basis, f.BaseEvidence, f.Usage, f.Discovery = core.BasisRegression, "node base.js", usage, "regression"
		})
	}
	for _, c := range []struct {
		name, usage string
		returns     bool
	}{
		{"sem uso", "", false},
		{"pedido que não existe", "pedido: uma frase que o pedido não tem", false},
		{"linha que não existe na base", "README.md:9", false},
		{"pedido", "pedido: “a baixa de estoque maior que o saldo”", true},
		{"arquivo da base", "README.md:1", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, d, a, f := convergenceFixture(t)
			toStage(t, e, d, a, core.Testing)
			r := &repairRunner{fakeRunner: f, stage: core.Testing, first: asking(regression("REG-01", c.usage))}
			r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){asObservations}
			e.Runner = r
			if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
				t.Fatal(err)
			}
			if c.returns {
				if d.Stage != core.Development || !strings.Contains(strings.Join(d.Feedback, "\n"), "regressão causada pela mudança") || len(r.messages) != 0 {
					t.Fatal(d.Stage, d.Feedback, r.messages)
				}
				return
			}
			// Refused in the session, kept by the tester as an observation: in its own group.
			if d.Stage != core.Review || d.FindingsLedger[0].Demoted != core.DemotedOutsideUsage {
				t.Fatal(d.Stage, d.FindingsLedger)
			}
			if !strings.Contains(forge.Body(*d, nil), core.OutsideUsageTitle) {
				t.Fatal("the PR without the group")
			}
		})
	}
	// Beside a finding that returns the demand, the regression outside the use is an observation
	// of its group by the controller, and development never receives it.
	e, d, a, f := convergenceFixture(t)
	toStage(t, e, d, a, core.Testing)
	e.Runner = &repairRunner{fakeRunner: f, stage: core.Testing, first: asking(grounded("CA-01", func(f *core.Finding) { f.Basis, f.CriterionID = core.BasisCriterion, "CA2" }), regression("REG-02", ""))}
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	run := lastRun(t, e, d)
	if d.Stage != core.Development || strings.Contains(strings.Join(d.Feedback, "\n"), "REG-02") || run.Convergence.Demoted[core.DemotedOutsideUsage] != 1 {
		t.Fatal(d.Stage, d.Feedback, run.Convergence)
	}
}

// Adjustment e: a report refused by the rule after the corrections in the session is a stage lost
// to a refusal, with the reason of the rule.
func TestConvergenceRefusalExhausted(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	toStage(t, e, d, a, core.Testing)
	same := func(_ runner.Request, last runner.Result) (runner.Result, error) { return last, nil }
	r := &repairRunner{fakeRunner: f, stage: core.Testing, first: asking(grounded("SB-01", nil))}
	r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){same, same}
	e.Runner = r
	err := e.Step(context.Background(), d, stageAgent(a, core.Testing))
	var refusal *runner.ReportRefusal
	if !errors.As(err, &refusal) || !strings.HasPrefix(err.Error(), "parecer inválido: pela regra de convergência") || !strings.Contains(err.Error(), "“SB-01”") {
		t.Fatal(err)
	}
	run := lastRun(t, e, d)
	if run.Lost != core.LostRefused || len(run.Repairs) != runner.MaxRepairs || run.Convergence == nil || run.Convergence.Refused == "" || d.Stage != core.Testing {
		t.Fatalf("%s %+v %+v", run.Lost, run.Repairs, run.Convergence)
	}
	if core.Classify(core.Demand{Status: "failed"}, err.Error(), nil) != core.SitReportRejected {
		t.Fatal("not a rejected report for the coordinator")
	}
	m := flowConvergence(map[string][]core.Run{d.ID: {run}}, func(time.Time) bool { return true })
	if m.Recorded.Refused != 1 || m.Recorded.Entries != 1 {
		t.Fatalf("%+v", m.Recorded)
	}
}

// The switch off brings back the rule of before: any defect returns the demand, the whole findings
// go to development, and nothing is recorded.
func TestConvergenceOffKeepsTheRuleOfBefore(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	s := core.DefaultSettings
	s.Convergence = "off"
	e.Store.Put(core.SettingsKind, core.SettingsID, s)
	toStage(t, e, d, a, core.Testing)
	e.Runner = &repairRunner{fakeRunner: f, stage: core.Testing, first: asking(grounded("SB-01", nil))}
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if p := f.prompts[core.Testing]; p == "" || strings.Contains(p, "O QUE DEVOLVE A DEMANDA") || strings.Contains(p, "CRITÉRIOS DA DEMANDA") {
		t.Fatal("the rule in the prompt with the switch off")
	}
	run := lastRun(t, e, d)
	if d.Stage != core.Development || run.Convergence != nil || strings.Join(d.Feedback, "\n") != "Pede correções.\n[DEFEITO] Achado SB-01" || d.FindingsLedger[0].Kind != "defect" {
		t.Fatal(d.Stage, run.Convergence, d.Feedback, d.FindingsLedger)
	}
	if strings.Contains(forge.Body(*d, nil), "Observações registradas") {
		t.Fatal("the PR changed with the switch off")
	}
}

// Adjustment h: a demand in course when the rule was published, with a defect opened before it
// (no ground). The next entry of testing confirms it, or keeps it as an observation with a
// justification; asking for corrections only for it is refused in the session, with the ways out.
func TestConvergenceLegacyDefectAtTheNextEntry(t *testing.T) {
	e, d, a, f := convergenceFixture(t)
	toStage(t, e, d, a, core.Testing)
	legacy := core.Finding{ID: "QA-01", Title: "Saldo com notação científica", Criterion: "c", Reproduce: "r", Kind: "defect", State: "corrected", Discovery: "late_discovery", Evidence: "node --test"}
	d.FindingsLedger = []core.Finding{legacy}
	reopened := legacy
	reopened.State, reopened.Evidence = "open", "node repro.js"
	r := &repairRunner{fakeRunner: f, stage: core.Testing, first: asking(reopened)}
	r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){asObservations}
	e.Runner = r
	if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
		t.Fatal(err)
	}
	if p := f.prompts[core.Testing]; !strings.Contains(p, "QA-01") {
		t.Fatal("the legacy defect is not among the known findings")
	}
	if len(r.messages) != 1 || d.Stage != core.Review || d.FindingsLedger[0].Kind != "observation" {
		t.Fatal(r.messages, d.Stage, d.FindingsLedger)
	}
	// Omitted from an approval, it holds it as before, with what to do in the refusal.
	e2, d2, a2, f2 := convergenceFixture(t)
	toStage(t, e2, d2, a2, core.Testing)
	d2.FindingsLedger = []core.Finding{legacy}
	same := func(_ runner.Request, last runner.Result) (runner.Result, error) { return last, nil }
	r2 := &repairRunner{fakeRunner: f2, stage: core.Testing, first: func(*runner.Result) error { return nil }}
	r2.reopen = []func(runner.Request, runner.Result) (runner.Result, error){same, same}
	e2.Runner = r2
	if err := e2.Step(context.Background(), d2, stageAgent(a2, core.Testing)); err == nil || !strings.Contains(err.Error(), "kind=observation") {
		t.Fatal(err)
	}
}

func TestFlowConvergenceComparesWithTheEntriesBefore(t *testing.T) {
	at := "2026-12-20T10:00:00Z"
	runs := []core.Run{
		{ID: "1", Stage: core.Testing, Status: "changes_requested", StartedAt: at, FinishedAt: at, Report: &core.Report{FindingDetails: []core.Finding{{ID: "A", Kind: "defect"}, {ID: "B", Kind: "defect"}}}, Times: core.PhaseTimes{AgentMS: 600000}},
		{ID: "2", Stage: core.Testing, Status: "changes_requested", StartedAt: "2026-12-20T11:00:00Z", FinishedAt: "2026-12-20T11:00:00Z", Report: &core.Report{FindingDetails: []core.Finding{{ID: "A", Kind: "defect"}, {ID: "C", Kind: "observation", Demoted: core.DemotedOutsideUsage}}}, Convergence: &core.RunConvergence{Blocking: map[string]int{core.BasisCriterion: 1}, Demoted: map[string]int{core.DemotedOutsideUsage: 1}}, Times: core.PhaseTimes{AgentMS: 120000}},
		{ID: "3", Stage: core.Review, Status: "passed", StartedAt: "2026-12-20T12:00:00Z", FinishedAt: "2026-12-20T12:00:00Z", Report: &core.Report{}, Convergence: &core.RunConvergence{Observations: 2, Reopened: 1}},
		{ID: "4", Stage: core.Development, Status: "passed", StartedAt: at, FinishedAt: at, Report: &core.Report{}},
	}
	m := flowConvergence(map[string][]core.Run{"d": runs}, func(time.Time) bool { return true })
	u, r := m.Unrecorded, m.Recorded
	if u.Entries != 1 || u.Returned != 1 || u.NewDefects != 2 || *u.NewDefectsPerEntry != 2 || u.BlockingPerEntry != nil || *u.AgentMinutesMedian[core.Testing] != 10 {
		t.Fatalf("%+v", u)
	}
	if r.Entries != 2 || r.Returned != 1 || r.NewDefects != 0 || r.Blocking != 1 || r.BlockingByBasis[core.BasisCriterion] != 1 || r.Demoted[core.DemotedOutsideUsage] != 1 || r.Observations != 2 || r.Reopened != 1 || *r.BlockingPerEntry != 0.5 || *r.AgentMinutesMedian[core.Testing] != 2 {
		t.Fatalf("%+v", r)
	}
}

// A tester that proves its new test on the base without the correction (adjustment of decision 92):
// with the run on the base in a file of the output, the approval is accepted with no correction; with
// it listed as a failed test, the refusal says where it goes and one correction in the session fixes it.
func TestConvergenceRunOnTheBaseGoesToAFileOfTheOutput(t *testing.T) {
	counterproof := func(res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, core.Evidence{Criterion: "CA1", Action: "rodei o teste novo na base, sem a correção", Result: "falhou como esperado", Artifact: "contraprova-base.txt"})
	}
	for _, listed := range []bool{false, true} {
		e, d, a, f := convergenceFixture(t)
		toStage(t, e, d, a, core.Testing)
		r := &repairRunner{fakeRunner: f, stage: core.Testing, first: func(res *runner.Result) error {
			if listed {
				res.Report.Tests = append(res.Report.Tests, core.TestEvidence{Name: "Teste novo na base sem a correção (esperado falhar)", Command: "node --test base.test.cjs", Status: "failed"})
			} else {
				counterproof(res)
			}
			return nil
		}}
		r.reopen = []func(runner.Request, runner.Result) (runner.Result, error){func(_ runner.Request, last runner.Result) (runner.Result, error) {
			last.Report.Tests = last.Report.Tests[:len(last.Report.Tests)-1]
			counterproof(&last)
			return last, nil
		}}
		e.Runner = r
		if err := e.Step(context.Background(), d, stageAgent(a, core.Testing)); err != nil {
			t.Fatal(err)
		}
		run := lastRun(t, e, d)
		if d.Stage != core.Review || run.Status != "passed" {
			t.Fatalf("listed=%v: %s %s %s", listed, d.Stage, run.Status, run.Error)
		}
		if !listed && (len(r.messages) != 0 || len(run.Repairs) != 0) {
			t.Fatal("a counterproof in a file needed a correction:", r.messages)
		}
		if listed && (len(r.messages) != 1 || !strings.Contains(r.messages[0], "uma rodada na base, sem as alterações da demanda, que falha como esperado também fica fora de tests")) {
			t.Fatal(r.messages)
		}
	}
}
