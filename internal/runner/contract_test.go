package runner

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func contractImprovement() core.Demand {
	d := convergenceDemand(true)
	d.Kind, d.FindingsLedger = core.Improvement, nil
	return d
}

// The prompts of decision 99: the analysis asks every question at once and declares the criteria the
// platform cannot verify; development records what it assumed; testing and review do not change; off,
// the bytes of before.
func TestPromptsOfTheContract(t *testing.T) {
	for _, d := range []core.Demand{convergenceDemand(true), contractImprovement()} {
		for _, separate := range []bool{false, true} {
			off := d
			off.Separate = separate
			on := off
			on.ContractRule = true
			for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
				p, q := Prompt(on, stage, nil), Prompt(off, stage, nil)
				switch stage {
				case core.Analysis:
					if !strings.Contains(p, analysisContractNote) || strings.Contains(q, analysisContractNote) {
						t.Fatalf("%s %s: the note of the contract", d.Kind, stage)
					}
					if separate != strings.Contains(p, analysisSeparateNote) || separate == strings.Contains(p, preexistingNote) || !strings.Contains(q, preexistingNote) {
						t.Fatalf("%s separate %v: the problems older than the demand in the analysis", d.Kind, separate)
					}
					// Measured for the report of the part (go test -v): the bytes of the analysis, on and off.
					t.Logf("análise de %s, separação %v: %d bytes com o contrato, %d sem (%+d)", d.Kind, separate, len(p), len(q), len(p)-len(q))
				case core.Development:
					if !strings.Contains(p, premisesNote) || strings.Contains(q, premisesNote) || strings.Replace(p, premisesNote, "", 1) != q {
						t.Fatalf("%s: development", d.Kind)
					}
				default:
					if p != q {
						t.Fatalf("%s %s changed", d.Kind, stage)
					}
				}
			}
		}
	}
}

// The schema: questions in the analysis and premises in development, required as the strict output
// wants; off, and in the other stages, the schema of before.
func TestSchemaOfTheContract(t *testing.T) {
	props := func(schema string) (map[string]any, string) {
		var s map[string]any
		if err := json.Unmarshal([]byte(schema), &s); err != nil {
			t.Fatal(err)
		}
		return s["properties"].(map[string]any), core.JSON(s["required"])
	}
	d := convergenceDemand(true)
	off := map[core.Stage]string{}
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
		off[stage] = Request{Demand: d, Run: core.Run{Stage: stage}}.schema()
	}
	d.ContractRule = true
	for stage, before := range off {
		on := Request{Demand: d, Run: core.Run{Stage: stage}}.schema()
		p, required := props(on)
		switch stage {
		case core.Analysis:
			q := p["questions"].(map[string]any)["items"].(map[string]any)
			if !strings.Contains(required, `"questions"`) || !strings.Contains(core.JSON(q["required"]), `"recommended"`) || !strings.Contains(core.JSON(q["required"]), `"searched"`) {
				t.Fatal(on)
			}
			if !strings.Contains(core.JSON(p["unverifiable"]), "Na análise") || strings.Contains(before, "Na análise (seção CONTRATO") {
				t.Fatal("the unverifiable of the analysis")
			}
		case core.Development:
			if !strings.Contains(required, `"premises"`) || p["questions"] != nil {
				t.Fatal(on)
			}
		default:
			if on != before {
				t.Fatalf("%s changed", stage)
			}
		}
		if strings.Contains(before, `"questions"`) || strings.Contains(before, `"premises"`) {
			t.Fatalf("%s: the schema of before changed", stage)
		}
	}
	// With the separation on, the analysis declares the criteria a problem older than the demand keeps
	// from being proved.
	d.Separate = true
	p, _ := props(Request{Demand: d, Run: core.Run{Stage: core.Analysis}}.schema())
	if !strings.Contains(core.JSON(p["preexisting"]), `"criteria"`) || !strings.Contains(core.JSON(p["preexisting"]), `"base_evidence"`) {
		t.Fatal("the analysis without the criteria of a problem older than the demand")
	}
}

// The arbiter reads the answers of the contract with the criterion; without a contract, the prompt of
// before.
func TestArbitrationPromptCarriesTheContract(t *testing.T) {
	d := convergenceDemand(true)
	in := ArbitrationInput{CriterionID: "CA1", Criterion: "A baixa maior que o saldo é recusada.", Stage: core.Testing, Finding: core.Finding{ID: "QA-01", Title: "Baixa aceita"}}
	before := ArbitrationPrompt(d, in, nil)
	d.Contract = &core.Contract{State: core.ContractAnswered, Questions: []core.ContractQuestion{{ID: "Q1", Kind: core.QuestionAsked, Question: "A baixa parcial vale?", Answer: "nao", Options: []core.QuestionOption{{ID: "nao", Text: "Não vale", Effect: "recusa"}}}}}
	after := ArbitrationPrompt(d, in, nil)
	if strings.Contains(before, "CONTRATO DA ANÁLISE") || !strings.Contains(after, "\n\nCONTRATO DA ANÁLISE\n") || !strings.Contains(after, "Q1 (dúvida da análise) A baixa parcial vale? Resposta: Não vale") {
		t.Fatal(after)
	}
}
