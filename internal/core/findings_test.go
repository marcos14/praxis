package core

import (
	"strings"
	"testing"
)

func TestFindingResolutionNeedsCurrentEvidenceAndCannotBeDemoted(t *testing.T) {
	f := Finding{ID: "F1", Title: "Total incorreto", Criterion: "Calcular total", Reproduce: "Somar dois itens", Kind: "defect", State: "open", Discovery: "regression"}
	for _, state := range []string{"open", "corrected", "pending_decision"} {
		f.State = state
		f.Evidence = "test total"
		if _, err := ConsolidateFindings([]Finding{f}, Report{Verdict: "passed"}, Testing); err == nil {
			t.Fatal("unresolved accepted", state)
		}
	}
	f.State = "confirmed"
	f.Evidence = "test total"
	r := Report{Verdict: "passed", FindingDetails: []Finding{f}, Tests: []TestEvidence{{Command: "test total", Status: "passed"}}}
	ledger, err := ConsolidateFindings(nil, r, Testing)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ConsolidateFindings(ledger, Report{Verdict: "passed"}, Review); err == nil {
		t.Fatal("old confirmation reused without current proof")
	}
	f.Kind = "observation"
	f.Justification = "Não importa"
	r.FindingDetails = []Finding{f}
	if _, err = ConsolidateFindings(ledger, r, Review); err == nil {
		t.Fatal("model dismissed a known defect")
	}
	f.Kind = "preexisting"
	f.State = "pending_decision"
	r.FindingDetails = []Finding{f}
	if _, err = ConsolidateFindings(nil, r, Testing); err == nil {
		t.Fatal("pending human decision accepted")
	}
	f.Kind = "defect"
	f.State = "confirmed"
	r.FindingDetails = []Finding{f}
	r.Tests = nil
	if _, err = ConsolidateFindings(nil, r, Review); err == nil {
		t.Fatal("arbitrary evidence accepted")
	}
}

// A round that words the criterion of a known finding again keeps the registered criterion
// and is not refused: two testing rounds of a real card were lost to a missing pair of quotes.
// Development cannot confirm a resolution, but a report that says so is not lost for it: the
// finding goes on record as corrected, and a testing approval still needs its confirmation.
func TestDevelopmentConfirmationIsRecordedAsCorrected(t *testing.T) {
	finding := Finding{ID: "DEV-01", Title: "Soma", Criterion: "A soma aceita negativos.", Reproduce: "go test", Kind: "defect", State: "confirmed", Discovery: "regression", Evidence: "go test"}
	report := Report{Verdict: "passed", FindingDetails: []Finding{finding}, Tests: []TestEvidence{{Name: "unit", Command: "go test", Status: "passed"}}}
	ledger, err := ConsolidateFindings(nil, report, Development)
	if err != nil || len(ledger) != 1 || ledger[0].State != "corrected" || report.FindingDetails[0].State != "confirmed" {
		t.Fatal(ledger, err)
	}
	// The tester that only repeats the finding as corrected does not approve.
	repeated := report
	repeated.FindingDetails = []Finding{ledger[0]}
	if _, err = ConsolidateFindings(ledger, repeated, Testing); err == nil || !strings.Contains(err.Error(), "achado DEV-01 ainda não tem resolução confirmada") {
		t.Fatal(err)
	}
	if ledger, err = ConsolidateFindings(ledger, report, Testing); err != nil || ledger[0].State != "confirmed" {
		t.Fatal(ledger, err)
	}
}

func TestKnownFindingKeepsTheRegisteredCriterion(t *testing.T) {
	known := Finding{ID: "F1", Title: "Total", Criterion: "o total 'soma' os itens de emissão", Reproduce: "Somar dois itens", Kind: "defect", State: "open", Discovery: "regression"}
	again := known
	again.Criterion = "o total soma os itens"
	again.Title = "Total incorreto"
	other := Finding{ID: "F2", Title: "Outro", Criterion: "o total soma os itens", Reproduce: "Somar", Kind: "observation", State: "open", Discovery: "observation"}
	ledger, err := ConsolidateFindings([]Finding{known}, Report{Verdict: "changes_requested", FindingDetails: []Finding{again, other}}, Testing)
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger) != 2 || ledger[0].Criterion != known.Criterion || ledger[0].Title != "Total incorreto" || ledger[1].Criterion != other.Criterion {
		t.Fatalf("ledger: %+v", ledger)
	}
	// The protection stays: a known defect is not dismissed by a new wording.
	again.Kind, again.Justification = "observation", "Não importa"
	if _, err = ConsolidateFindings([]Finding{known}, Report{Verdict: "changes_requested", FindingDetails: []Finding{again}}, Testing); err == nil {
		t.Fatal("known defect dismissed")
	}
}

func TestLegacyFindingsRemainCompatible(t *testing.T) {
	if _, err := ConsolidateFindings(nil, Report{Verdict: "passed", Findings: []string{"[OBSERVAÇÃO] registro antigo"}}, Testing); err != nil {
		t.Fatal(err)
	}
}

func TestFindingEvidenceUsesExactCommandOrArtifactAndDeveloperCannotConfirm(t *testing.T) {
	for _, tc := range []struct {
		name, reference, state string
		stage                  Stage
		wantOK                 bool
	}{
		{"developer command", "go test ./total", "corrected", Development, true},
		{"tester command", "go test ./total", "confirmed", Testing, true},
		{"reviewer artifact", "tests/total.txt", "confirmed", Review, true},
		{"test name", "Teste do total", "corrected", Development, false},
		{"prose", "O teste do total passou", "confirmed", Review, false},
		{"different command", "go test ./total -v", "confirmed", Testing, false},
		{"failed command", "go test ./failing", "corrected", Development, false},
		// Accepted, but on record as corrected, not confirmed (decision 83):
		// TestDevelopmentConfirmationIsRecordedAsCorrected.
		{"developer confirmation", "go test ./total", "confirmed", Development, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := Finding{ID: "F1", Title: "Total incorreto", Criterion: "Calcular total", Reproduce: "Somar dois itens", Kind: "defect", State: tc.state, Discovery: "regression", Evidence: tc.reference}
			r := Report{Verdict: "passed", FindingDetails: []Finding{f}, Tests: []TestEvidence{{Name: "Teste do total", Command: "go test ./total", Status: "passed"}, {Name: "Falha", Command: "go test ./failing", Status: "failed"}}, Evidence: []Evidence{{Artifact: "tests/total.txt"}}}
			_, err := ConsolidateFindings(nil, r, tc.stage)
			if (err == nil) != tc.wantOK {
				t.Fatalf("want accepted=%v, got %v", tc.wantOK, err)
			}
		})
	}
}

func TestPhaseTimeoutClassification(t *testing.T) {
	for _, text := range []string{"limite de tempo de execução do agente esgotado", "limite de tempo de preparação e transferência esgotado", "limite de tempo de coleta esgotado"} {
		if got := Classify(Demand{Status: "failed", Error: text}, "", nil); got != SitStageTimeout {
			t.Fatal(text, got)
		}
	}
	if got := Classify(Demand{Status: "failed", Error: "limite de tempo de verificações esgotado"}, "", nil); got != SitCheckTimeout {
		t.Fatal(got)
	}
}
