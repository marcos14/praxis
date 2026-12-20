package core

import (
	"strings"
	"testing"
)

// The arbitration of a finding (decision 98).

func TestValidateArbitrationAnswer(t *testing.T) {
	ok := &ArbitrationAnswer{Holds: true, CriterionID: "ca2", Reason: "O critério CA2 pede o campo opcional com padrão zero.", Missing: "Aceitar o campo vazio e gravar zero, conferível pelo teste do cadastro.", Evidence: []string{"src/cadastro.js:40"}}
	if err := ValidateArbitrationAnswer(ok, "CA2"); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*ArbitrationAnswer){
		"outro critério":  func(a *ArbitrationAnswer) { a.CriterionID = "CA1" },
		"sem porquê":      func(a *ArbitrationAnswer) { a.Reason = "vale" },
		"sem o que falta": func(a *ArbitrationAnswer) { a.Missing = "" },
		"sem evidência":   func(a *ArbitrationAnswer) { a.Evidence = nil },
	} {
		x := *ok
		change(&x)
		if err := ValidateArbitrationAnswer(&x, "CA2"); err == nil {
			t.Fatal(name)
		}
	}
	// A finding that does not hold needs no "missing".
	x := *ok
	x.Holds, x.Missing = false, ""
	if err := ValidateArbitrationAnswer(&x, "CA2"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateArbitrationAnswer(nil, "CA2"); err == nil {
		t.Fatal("nil")
	}
}

// The same finding is recognized by its identifier, or on the same criterion by its title.
func TestSameFindingAfterAnArbitration(t *testing.T) {
	a := Arbitration{ID: "A1", FindingID: "QA-03", FindingTitle: "Campo vazio do desconto aceito sem recusa", CriterionID: "CA2", Result: ArbOverturned, Reason: "O critério diz que o campo é opcional com padrão zero."}
	for _, f := range []Finding{
		{ID: "QA-03"},
		{ID: "QA-07", Basis: BasisCriterion, CriterionID: "ca2", Title: "Campo vazio do desconto aceito sem recusa"},
		{ID: "QA-08", Basis: BasisCriterion, CriterionID: "CA2", Title: "Desconto: campo vazio aceito sem recusa nenhuma"},
	} {
		if !SameFinding(a, f) {
			t.Fatal(f)
		}
	}
	for _, f := range []Finding{
		{ID: "QA-09", Basis: BasisCriterion, CriterionID: "CA1", Title: "Campo vazio do desconto aceito sem recusa"},
		{ID: "QA-10", Basis: BasisCriterion, CriterionID: "CA2", Title: "Total arredondado para baixo"},
		{ID: "QA-11", Basis: BasisRegression, Title: "Campo vazio do desconto aceito sem recusa"},
	} {
		if SameFinding(a, f) {
			t.Fatal(f)
		}
	}
	d := Demand{Arbitrations: []Arbitration{{ID: "A1", FindingID: "X", CriterionID: "CA1", Result: ArbFailed}, a}}
	if NextArbitration(d) != "A2" || ArbitrationOf(d, Finding{ID: "X"}) != nil || Overturned(d, Finding{ID: "QA-03"}) == nil {
		t.Fatal("record")
	}
	d.Arbitrations[1].ID = "A2"
	if NextArbitration(d) != "A3" {
		t.Fatal(NextArbitration(d))
	}
}

// A finding the arbiter overturned is not raised again: the judgment makes it an observation, with the
// arbitration in the note, only when the arbitration governs the demand.
func TestJudgeFindingsDemotesAnOverturnedFinding(t *testing.T) {
	d := Demand{Acceptance: "- O desconto é opcional, com padrão zero.\n- O total soma os itens.", Convergence: true}
	d.Arbitrations = []Arbitration{{ID: "A1", FindingID: "QA-03", FindingTitle: "Campo vazio do desconto aceito sem recusa", CriterionID: "CA1", Result: ArbOverturned, Reason: "O critério diz que o campo é opcional com padrão zero."}}
	again := Finding{ID: "QA-05", Title: "Campo vazio do desconto aceito sem recusa", Criterion: "c", Reproduce: "node r.js", Kind: "defect", State: "open", Evidence: "node r.js", Basis: BasisCriterion, CriterionID: "CA1"}
	other := Finding{ID: "QA-06", Title: "Total sem o último item", Criterion: "c", Reproduce: "node t.js", Kind: "defect", State: "open", Evidence: "node t.js", Basis: BasisCriterion, CriterionID: "CA2"}
	r := Report{Verdict: "changes_requested", Summary: "s", Tests: []TestEvidence{{Command: "node r.js", Status: "failed"}, {Command: "node t.js", Status: "failed"}}, FindingDetails: []Finding{again, other}}
	// Off: as before, both return the demand.
	_, rec, err := JudgeFindings(d, r, nil)
	if err != nil || rec.Blocking[BasisCriterion] != 2 {
		t.Fatal(err, rec)
	}
	d.Arbitrate = true
	out, rec, err := JudgeFindings(d, r, nil)
	if err != nil || rec.Blocking[BasisCriterion] != 1 || rec.Demoted[DemotedArbitrated] != 1 {
		t.Fatal(err, rec)
	}
	if f := out.FindingDetails[0]; f.Kind != "observation" || f.Demoted != DemotedArbitrated || !strings.Contains(f.DemotedNote, "a arbitragem A1 decidiu que este achado não vale pelo critério CA1") {
		t.Fatal(f)
	}
	// Alone, it is refused in the session, with the arbitration in the reason.
	r.FindingDetails = []Finding{again}
	if _, _, err = JudgeFindings(d, r, nil); err == nil || !strings.Contains(err.Error(), "a arbitragem A1 decidiu") {
		t.Fatal(err)
	}
}

func TestArbitrationLinesForThePR(t *testing.T) {
	d := Demand{Arbitrations: []Arbitration{
		{ID: "A1", Trigger: ArbRepeated, FindingID: "QA-03", FindingTitle: "Campo vazio aceito", CriterionID: "CA2", Result: ArbOverturned, Reason: "O critério diz que o campo é opcional.", ArbiterName: "Conta B", ArbiterHarness: "claude", Choice: "outra conta do mesmo harness"},
		{ID: "A2", Trigger: ArbImpasse, FindingID: "QA-04", FindingTitle: "Total errado", CriterionID: "CA1", Result: ArbUpheld, Missing: "Somar o frete ao total."},
		{ID: "A3", Trigger: ArbRepeated, FindingID: "QA-05", FindingTitle: "x", CriterionID: "CA1", Result: ArbNoAccount, Why: "nenhuma conta livre"},
	}}
	s := ArbitrationSection(d)
	for _, want := range []string{"## Arbitragens de achados (decididas sem uma pessoa)", "A1 (terceira devolução pelo mesmo critério, critério CA2, achado QA-03 “Campo vazio aceito”): o árbitro derrubou o achado, que ficou como observação. Por quê: O critério diz que o campo é opcional. Árbitro: conta Conta B (claude, outra conta do mesmo harness).",
		"A2 (impasse declarado, critério CA1, achado QA-04 “Total errado”): o árbitro manteve o achado. Falta: Somar o frete ao total.", "A3 (terceira devolução pelo mesmo critério, critério CA1, achado QA-05 “x”): não houve arbitragem (nenhuma conta livre); a demanda seguiu contando ciclos"} {
		if !strings.Contains(s, want) {
			t.Fatalf("without %q:\n%s", want, s)
		}
	}
	if ArbitrationSection(Demand{}) != "" {
		t.Fatal("empty")
	}
}
