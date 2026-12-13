package core

import "testing"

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

func TestLegacyFindingsRemainCompatible(t *testing.T) {
	if _, err := ConsolidateFindings(nil, Report{Verdict: "passed", Findings: []string{"[OBSERVAÇÃO] registro antigo"}}, Testing); err != nil {
		t.Fatal(err)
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
