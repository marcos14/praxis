package forge

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The PR/MR carries the answers of the contract of the analysis and what development assumed after it
// (decision 99); without them, the body of before.
func TestBodyCarriesTheContract(t *testing.T) {
	d := core.Demand{ID: "d1", Title: "T", Description: "D", Acceptance: "CA1"}
	if strings.Contains(Body(d, nil), "Premissas e respostas da análise") {
		t.Fatal("section without a contract")
	}
	d.Contract = &core.Contract{State: core.ContractAnswered, AnsweredBy: "Ana", AnsweredAt: "2026-12-20T10:00:00Z", Questions: []core.ContractQuestion{
		{ID: "Q1", Kind: core.QuestionAsked, Question: "Com os cancelados?", Recommended: "fora", Answer: "fora", Kept: true, By: "Ana", Assumes: "só os ativos", Options: []core.QuestionOption{{ID: "fora", Text: "Sem", Effect: "só ativos"}}}}}
	d.Premises = []core.Premise{{ID: "PD1", Premise: "A coluna fica à direita", Why: "o critério não diz", Stage: core.Development, Iteration: 1}}
	b := Body(d, nil)
	for _, want := range []string{"## Premissas e respostas da análise", "Q1 · Dúvida da análise", "Ana, manteve a recomendada", "Assumido depois da análise", "PD1 (ciclo 1): A coluna fica à direita"} {
		if !strings.Contains(b, want) {
			t.Fatalf("%q missing:\n%s", want, b)
		}
	}
}
