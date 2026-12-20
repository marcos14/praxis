package runner

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func convergenceDemand(on bool) core.Demand {
	return core.Demand{ID: "d1", Title: "Recusar baixa maior que o saldo", Description: "A baixa maior que o saldo deve ser recusada.", Acceptance: "- A baixa maior que o saldo é recusada.\n- O saldo não muda.", Kind: core.Bug, Convergence: on,
		Product: core.Product{TestPatterns: []string{"**/*.test.*"}},
		FindingsLedger: []core.Finding{
			{ID: "QA-01", Title: "Baixa aceita", Criterion: "c", Reproduce: "r", Kind: "defect", State: "open", Basis: core.BasisCriterion, CriterionID: "CA1"},
			{ID: "QA-02", Title: "Saldo infinito vira NaN", Criterion: "c", Reproduce: "r", Kind: "observation", State: "open", Demoted: core.DemotedNoBasis, DemotedNote: "sem base"},
			{ID: "QA-03", Title: "Busca com alfabeto raro", Criterion: "c", Reproduce: "r", Kind: "observation", State: "open", Demoted: core.DemotedOutsideUsage},
		}}
}

// The rule of what returns the demand (decision 92) in the prompts of the stages: the criteria with
// their IDs for every stage, the diff for the testing, what returns the demand for testing and
// review, and the observations on record apart from the known findings.
func TestPromptsFollowTheConvergenceRule(t *testing.T) {
	on, off := convergenceDemand(true), convergenceDemand(false)
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
		p := Prompt(on, stage, nil)
		if !strings.Contains(p, "CRITÉRIOS DA DEMANDA (com identificador)\n") || !strings.Contains(p, "- CA1: A baixa maior que o saldo é recusada.\n- CA2: O saldo não muda.") {
			t.Fatalf("%s without the criteria:\n%s", stage, p)
		}
		if strings.Contains(Prompt(off, stage, nil), "CRITÉRIOS DA DEMANDA") || strings.Contains(Prompt(off, stage, nil), "O QUE DEVOLVE A DEMANDA") {
			t.Fatalf("%s with the rule off", stage)
		}
		checking := stage == core.Testing || stage == core.Review
		if strings.Contains(p, "O QUE DEVOLVE A DEMANDA") != checking || strings.Contains(p, "Exemplo inventado") != checking {
			t.Fatalf("%s: the rule in the prompt", stage)
		}
		if checking && (strings.Contains(p, findingClassNote(stage)) || strings.Contains(p, allDefectsNote) || !strings.Contains(p, "PROBLEMA ANTERIOR À DEMANDA")) {
			t.Fatalf("%s: the old class note under the rule", stage)
		}
		if !checking && stage != core.Development && strings.Contains(p, "OBSERVAÇÕES") {
			t.Fatalf("%s lists observations", stage)
		}
		// Nothing of the later parts of the phase: no proof book, no result of the checks given.
		for _, later := range []string{"livro", "você recebe o resultado"} {
			if strings.Contains(strings.ToLower(p), later) {
				t.Fatalf("%s mentions %q", stage, later)
			}
		}
	}
	dev, qa := Prompt(on, core.Development, nil), Prompt(on, core.Testing, nil)
	if !strings.Contains(dev, "OBSERVAÇÕES REGISTRADAS (fora do escopo desta demanda: não corrija)") || !strings.Contains(qa, "OBSERVAÇÕES JÁ REGISTRADAS (não devolvem a demanda)") || !strings.Contains(qa, core.OutsideUsageTitle+":\n- QA-03") {
		t.Fatal("observations")
	}
	// The known findings the stages preserve are the ones that are not observations.
	known := qa[strings.Index(qa, "ACHADOS CONHECIDOS"):]
	known = known[:strings.Index(known, "OBSERVAÇÕES JÁ REGISTRADAS")]
	if !strings.Contains(known, "QA-01") || strings.Contains(known, "QA-02") {
		t.Fatal(known)
	}
	// The testing receives the diff; with the rule off, as before, it does not.
	if !DiffDelivered(on, core.Testing) || DiffDelivered(off, core.Testing) || DiffDelivered(on, core.Development) || strings.Contains(qa, noDiffNote) {
		t.Fatal("diff of the testing")
	}
	test := on
	test.Kind = core.Test
	if DiffDelivered(test, core.Testing) || strings.Contains(Prompt(test, core.Testing, nil), "O QUE DEVOLVE A DEMANDA") {
		t.Fatal("a test of a card under the rule")
	}
	// The prompt of the rule off is the one of before.
	if !strings.Contains(Prompt(off, core.Testing, nil), "Defeito pede changes_requested com reprodução."+allDefectsNote+findingClassNote(core.Testing)) {
		t.Fatal("the testing with the rule off changed")
	}
}

func TestConvergenceSchemaAsksTheGroundOfEachFinding(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal([]byte(ConvergenceReportSchema), &schema); err != nil {
		t.Fatal(err)
	}
	items := schema["properties"].(map[string]any)["finding_details"].(map[string]any)["items"].(map[string]any)
	required := core.JSON(items["required"])
	for _, name := range []string{"basis", "criterion_id", "base_evidence", "usage", "location"} {
		if _, ok := items["properties"].(map[string]any)[name]; !ok || !strings.Contains(required, `"`+name+`"`) {
			t.Fatal(name)
		}
	}
	on, off := Request{Demand: convergenceDemand(true), Run: core.Run{Stage: core.Testing}}, Request{Demand: convergenceDemand(false), Run: core.Run{Stage: core.Testing}}
	if on.schema() != ConvergenceReportSchema || off.schema() != ReportSchema {
		t.Fatal("schema of the request")
	}
}

func TestReturnPromptKeepsTheRuleShort(t *testing.T) {
	for _, stage := range []core.Stage{core.Development, core.Testing} {
		d := convergenceDemand(true)
		d.CandidateSHA = "b"
		d.Feedback = core.BlockingFeedback(d, "resumo", d.FindingsLedger)
		in := ReturnInput{Demand: d, Stage: stage, Entry: 2, Last: core.Run{Stage: stage, InputSHA: "a", OutputSHA: "a", Iteration: 1, Report: &core.Report{Verdict: "changes_requested"}}}
		p := ReturnPrompt(in)
		if stage == core.Development {
			if !strings.Contains(p, "CORREÇÕES SOLICITADAS") || !strings.Contains(p, "viola o critério CA1") || !strings.Contains(p, "fora do escopo desta demanda: não corrija") || !strings.Contains(p, "Corrija só o que está em CORREÇÕES SOLICITADAS") {
				t.Fatal(p)
			}
			corrections := p[strings.Index(p, "CORREÇÕES SOLICITADAS"):strings.Index(p, "ACHADOS CONHECIDOS")]
			if strings.Contains(corrections, "QA-02") {
				t.Fatal("an observation among the corrections:", corrections)
			}
			continue
		}
		if !strings.Contains(p, "OBSERVAÇÕES JÁ REGISTRADAS") || !strings.Contains(p, "Reabrir uma como defeito só com base nova e válida") || !strings.Contains(p, "O QUE DEVOLVE A DEMANDA") || !strings.Contains(p, "changes_requested só com achado que devolve a demanda") {
			t.Fatal(p)
		}
		others := p[strings.Index(p, "ACHADOS CONHECIDOS"):]
		if strings.Contains(others[:strings.Index(others, "OBSERVAÇÕES")], "QA-02") {
			t.Fatal("an observation among the known findings")
		}
	}
}

// A run on the base without the changes of the demand (adjustment of decision 92 after the first
// batch with real agents): it is not a failed test of the delivery, and for a regression the run on
// the base is the one that passes. Only under the rule; development has no base_evidence.
func TestPromptsSayWhereARunOnTheBaseGoes(t *testing.T) {
	on, off := convergenceDemand(true), convergenceDemand(false)
	for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
		p := Prompt(on, stage, nil)
		for _, want := range []string{"RODADA NA BASE, PARA COMPARAR", "O campo tests traz o que rodou sobre a entrega desta etapa", "não é teste reprovado da entrega", "grave a saída num arquivo da pasta de saída e cite esse arquivo em evidence", "não a liste em tests de um parecer passed"} {
			if !strings.Contains(p, want) {
				t.Fatalf("%s without %q", stage, want)
			}
		}
		if regression := strings.Contains(p, "Na regressão (basis=regression) a rodada na base mostra o contrário"); regression != (stage != core.Development) || (regression && !strings.Contains(p, "pode ir em tests como passed e ser citada pelo comando em base_evidence")) {
			t.Fatalf("%s: the regression in the note", stage)
		}
		if strings.Contains(Prompt(off, stage, nil), "RODADA NA BASE") {
			t.Fatalf("%s with the rule off", stage)
		}
	}
	if strings.Contains(Prompt(on, core.Analysis, nil), "RODADA NA BASE") {
		t.Fatal("analysis")
	}
}
