package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// Adjustment of the form of the report (4a1): two independent problems of form come in one refusal and
// are corrected in one reopening, instead of one after the other.
func TestRefusalsOfIndependentChecksComeTogether(t *testing.T) {
	e, d, a, f, _, b := separateFixture(t)
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		// A defect without its reproduction, and a file of the product changed by the tester.
		res.Report.FindingDetails = []core.Finding{{ID: "QA-01", Title: "Total errado", Criterion: "CA2", Kind: "defect", State: "open", Discovery: "late_discovery"}}
		res.Report.Verdict = "passed"
	}
	b.fix = func(req runner.Request, last runner.Result) runner.Result {
		os.Remove(filepath.Join(req.Workspace, "production.go"))
		last.Report.FindingDetails = nil
		return last
	}
	runTo(t, e, d, a, core.Testing)
	f.modifyProduction = true
	step(t, e, d, a)
	if len(b.messages) != 1 || d.Stage != core.Review {
		t.Fatalf("%d reopenings, stage %s: %v", len(b.messages), d.Stage, b.messages)
	}
	m := b.messages[0]
	if !strings.Contains(m, "2 problemas independentes") || !strings.Contains(m, "achado QA-01 precisa de título, critério e reprodução") || !strings.Contains(m, "testador alterou arquivo fora dos padrões de teste: production.go") {
		t.Fatal(m)
	}
	runs := runsOfStage(t, e, d, core.Testing)
	if r := runs[len(runs)-1]; len(r.Repairs) != 1 || r.Repairs[0].Result != "corrected" {
		t.Fatalf("%+v", r.Repairs)
	}
}

// An observation with only its identifier and title is accepted: no reopening, the stage approves.
func TestObservationWithOnlyTitleIsAccepted(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		res.Report.FindingDetails = []core.Finding{{ID: "OBS-01", Title: "O rodapé usa outra fonte", Kind: "observation", State: "confirmed"}}
	}
	runTo(t, e, d, a, core.Testing)
	step(t, e, d, a)
	if len(b.messages) != 0 || d.Stage != core.Review || len(d.FindingsLedger) != 1 || d.FindingsLedger[0].State != "confirmed" || d.FindingsLedger[0].Discovery != "observation" {
		t.Fatalf("%v %s %+v", b.messages, d.Stage, d.FindingsLedger)
	}
}
