package runner

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The prompts of decision 95: the section of a problem older than the demand and the class of a finding
// are rewritten, not added to, and only for the stages after the analysis.
func TestPromptsOfTheSeparation(t *testing.T) {
	for _, convergence := range []bool{false, true} {
		on, off := convergenceDemand(convergence), convergenceDemand(convergence)
		on.Separate = true
		for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
			p, q := Prompt(on, stage, nil), Prompt(off, stage, nil)
			if stage == core.Analysis {
				if p != q {
					t.Fatal("the analysis changed")
				}
				continue
			}
			if !strings.Contains(p, separateLaterNote) || strings.Contains(p, laterPreexistingNote) || !strings.Contains(q, laterPreexistingNote) || strings.Contains(q, separateLaterNote) {
				t.Fatalf("%s %v: the section of a problem older than the demand", stage, convergence)
			}
			if stage != core.Development && (strings.Contains(p, preexistingClassNote(stage)) || !strings.Contains(p, separateClassNote(stage)) || !strings.Contains(q, preexistingClassNote(stage))) {
				t.Fatalf("%s %v: the class of a finding", stage, convergence)
			}
			// Measured for the report of the part (go test -v): the bytes of each prompt, on and off.
			t.Logf("%s, regra do que devolve %v: %d bytes ligada, %d desligada (%+d)", stage, convergence, len(p), len(q), len(p)-len(q))
		}
	}
	test := convergenceDemand(true)
	test.Kind, test.Separate = core.Test, true
	if strings.Contains(Prompt(test, core.Testing, nil), separateLaterNote) {
		t.Fatal("a test of a card under the rule")
	}
}

// The schema of a stage after the analysis asks criteria and base_evidence of each item, required as
// the strict output wants; off, or in the analysis, the schema of before.
func TestSchemaOfTheSeparation(t *testing.T) {
	items := func(schema string) map[string]any {
		var s map[string]any
		if err := json.Unmarshal([]byte(schema), &s); err != nil {
			t.Fatal(err)
		}
		return s["properties"].(map[string]any)["preexisting"].(map[string]any)["items"].(map[string]any)
	}
	for _, convergence := range []bool{false, true} {
		d := convergenceDemand(convergence)
		off := Request{Demand: d, Run: core.Run{Stage: core.Testing}}.schema()
		d.Separate = true
		on := Request{Demand: d, Run: core.Run{Stage: core.Testing}}.schema()
		analysis := Request{Demand: d, Run: core.Run{Stage: core.Analysis}}.schema()
		it := items(on)
		required := core.JSON(it["required"])
		if !strings.Contains(required, `"criteria"`) || !strings.Contains(required, `"base_evidence"`) || it["properties"].(map[string]any)["criteria"] == nil {
			t.Fatal(required)
		}
		for _, s := range []string{off, analysis} {
			if strings.Contains(core.JSON(items(s)["required"]), "criteria") {
				t.Fatal("the schema of before changed")
			}
		}
		if again := (Request{Demand: d, Run: core.Run{Stage: core.Testing}}).schema(); again != on {
			t.Fatal("not the same schema twice")
		}
	}
}

// The problems already treated and the reservations, to the stage that has to know them.
func TestSeparatedSection(t *testing.T) {
	d := convergenceDemand(true)
	d.Separate, d.Iteration = true, 1
	if SeparatedSection(d, core.Testing) != "" {
		t.Fatal("section without a record")
	}
	d.Autonomy = &core.AutoDecisions{Problems: []core.SeparatedProblem{{ID: "P1", Preexisting: core.Preexisting{Problem: "A tela não abre", Where: "Tela de relatórios"}, Stage: core.Development, Verified: true, FollowRef: "X-A1"}, {ID: "P2", Preexisting: core.Preexisting{Problem: "Sem reprodução"}}},
		Reservations: []core.CriterionReservation{{Criterion: "CA2", Text: "O saldo não muda.", Problem: "P1", Stage: core.Development, State: core.ReservationPending, Iteration: 1}}}
	qa := SeparatedSection(d, core.Testing)
	if !strings.Contains(qa, "- P1 (desenvolvimento, card X-A1): A tela não abre. Onde: Tela de relatórios.") || strings.Contains(qa, "P2") || !strings.Contains(qa, "RESSALVAS PENDENTES DE CONFERÊNCIA") || !strings.Contains(qa, "- CA2: O saldo não muda. (problema P1, declarado por desenvolvimento)") {
		t.Fatal(qa)
	}
	if strings.Contains(SeparatedSection(d, core.Review), "RESSALVAS PENDENTES") {
		t.Fatal("review checks no pending reservation")
	}
	d.Autonomy.Reservations[0].State = core.ReservationAccepted
	if rv := SeparatedSection(d, core.Review); !strings.Contains(rv, "CRITÉRIOS COM RESSALVA") || !strings.Contains(rv, "- CA2: O saldo não muda. (problema P1)") {
		t.Fatal(rv)
	}
	d.Separate = false
	if SeparatedSection(d, core.Review) != "" {
		t.Fatal("section with the rule off")
	}
}
