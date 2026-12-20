package runner

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The arbiter of a finding (decision 98).

func arbitrationDemand() core.Demand {
	d := convergenceDemand(true)
	d.Arbitrations = []core.Arbitration{
		{ID: "A1", Trigger: core.ArbRepeated, FindingID: "QA-04", FindingTitle: "Campo vazio aceito sem recusa", CriterionID: "CA1", Result: core.ArbOverturned, Reason: "O critério só pede recusar a baixa maior que o saldo; o campo vazio não está nele."},
		{ID: "A2", Trigger: core.ArbImpasse, FindingID: "QA-01", FindingTitle: "Baixa aceita", CriterionID: "CA1", Result: core.ArbUpheld, Missing: "Recusar a baixa com quantidade maior que o saldo e mostrar a mensagem de saldo insuficiente."},
		{ID: "A3", Trigger: core.ArbRepeated, FindingID: "QA-05", CriterionID: "CA2", Result: core.ArbNoAccount, Why: "sem conta"},
	}
	return d
}

// With the arbitration off, or with no arbitration decided, every stage receives the bytes of before;
// with one, testing and review are told how the criteria are read, development too, and the hash of
// the base of the prompt of return does not change for it (it goes apart, as the observations).
func TestArbitrationReadingInThePrompts(t *testing.T) {
	d := arbitrationDemand()
	plain := convergenceDemand(true)
	for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
		if Prompt(d, stage, nil) != Prompt(plain, stage, nil) {
			t.Fatal("arbitration off changed the prompt of", stage)
		}
		on := plain
		on.Arbitrate = true
		on.Arbitrations = []core.Arbitration{{ID: "A1", Result: core.ArbFailed}}
		if Prompt(on, stage, nil) != Prompt(plain, stage, nil) {
			t.Fatal("an arbitration without result changed the prompt of", stage)
		}
		d.Arbitrate = true
		p := Prompt(d, stage, nil)
		for _, want := range []string{"LEITURA DOS CRITÉRIOS (decidida por arbitragem)", "- A1 · critério CA1 · achado QA-04 (Campo vazio aceito sem recusa): NÃO VALE. Por quê: O critério só pede", "- A2 · critério CA1 · achado QA-01 (Baixa aceita): VALE. Falta: Recusar a baixa"} {
			if !strings.Contains(p, want) {
				t.Fatalf("%s without %q", stage, want)
			}
		}
		if strings.Contains(p, "- A3 ·") || strings.Contains(p, "não volta, nem com outro identificador") != (stage != core.Development) {
			t.Fatal(stage)
		}
		if StablePrompt(d, stage, nil) != StablePrompt(plain, stage, nil) {
			t.Fatal("the arbitrations changed the base of the prompt of return of", stage)
		}
		back := ReturnPrompt(ReturnInput{Demand: d, Stage: stage, Entry: 2, Last: core.Run{Stage: stage, Iteration: 1}})
		if !strings.Contains(back, "LEITURA DOS CRITÉRIOS (decidida por arbitragem)") {
			t.Fatal("return prompt without the reading:", stage)
		}
		d.Arbitrate = false
	}
}

// The prompt of the arbiter: the criterion, the finding with its evidence, the returns and the proofs;
// read-only; its size with long texts stays bounded. Its schema and its validation are its own.
func TestArbitrationPromptAndReport(t *testing.T) {
	d := convergenceDemand(true)
	f := core.Finding{ID: "QA-07", Title: "Campo vazio aceito sem recusa", Criterion: "O campo vazio deveria ser recusado.", Reproduce: "node repro.js", Evidence: "reproducao.txt", Basis: core.BasisCriterion, CriterionID: "CA1"}
	in := ArbitrationInput{CriterionID: "CA1", Criterion: "A baixa maior que o saldo é recusada.", Finding: f, Stage: core.Testing, Trigger: core.ArbRepeated,
		History: []string{"Ciclo 1 · Testes devolveu pelo critério CA1: QA-01", "Ciclo 2 · Desenvolvimento entregou: recusa a baixa"}, Proofs: []string{"E1 · test · node --test · válida · passou"}, Files: []string{"reproducao.txt"}}
	p := ArbitrationPrompt(d, in, []SourceCopy{{DemandSource: core.DemandSource{Slug: "produto", Name: "Produto", Commit: "cccccccccccc"}}})
	for _, want := range []string{"Você é o árbitro de um achado", "Não altere arquivos: /fontes é somente leitura", "CRITÉRIO ARBITRADO\nCA1: A baixa maior que o saldo é recusada.", "Identificador: QA-07", "Arquivos da evidência, em input/dossie/achado: reproducao.txt",
		"DEVOLUÇÕES PELO CRITÉRIO E ENTREGAS DEPOIS DELAS", "PROVAS DO CRITÉRIO NO LIVRO DE EVIDÊNCIAS", "arbitration.criterion_id: CA1.", "/fontes/produto: Produto, commit cccccccccccc"} {
		if !strings.Contains(p, want) {
			t.Fatalf("without %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "IMPASSE DECLARADO") {
		t.Fatal("impasse without one")
	}
	t.Logf("prompt do árbitro: %d bytes", len(p))
	// The variable parts are bounded: long texts and many lines do not grow it past a ceiling.
	long := strings.Repeat("texto longo do achado ", 2000)
	big := in
	big.Finding.Title, big.Finding.Criterion, big.Finding.Reproduce, big.Finding.Justification, big.Criterion, big.Impasse = long, long, long, long, long, long
	for i := 0; i < 40; i++ {
		big.History = append(big.History, long)
		big.Proofs = append(big.Proofs, long)
	}
	d.Description = long
	pb := ArbitrationPrompt(d, big, nil)
	t.Logf("prompt do árbitro no limite: %d bytes", len(pb))
	if len(pb) > 32<<10 {
		t.Fatal(len(pb))
	}
	r := Request{CodeQuestion: true, Arbitration: "CA1"}
	if r.schema() != ArbitrationSchema {
		t.Fatal("schema")
	}
	if (Request{CodeQuestion: true}).schema() != CodeAnswerSchema {
		t.Fatal("code question schema")
	}
	ok := core.Report{Verdict: "passed", Summary: "vale", Arbitration: &core.ArbitrationAnswer{Holds: false, CriterionID: "CA1", Reason: "O critério não pede recusar o campo vazio.", Evidence: []string{"src/a.js:1"}}}
	if err := ValidateArbitrationReport(ok, "CA1"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateArbitrationReport(core.Report{Verdict: "blocked", Summary: "não dá"}, "CA1"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateArbitrationReport(core.Report{Verdict: "changes_requested", Summary: "x"}, "CA1"); err == nil {
		t.Fatal("verdict")
	}
	ok.Arbitration.CriterionID = "CA2"
	if err := ValidateArbitrationReport(ok, "CA1"); err == nil {
		t.Fatal("criterion")
	}
}
