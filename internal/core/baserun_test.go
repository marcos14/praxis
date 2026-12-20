package core

import (
	"strings"
	"testing"
)

// An approval with a failed test is still refused; the message says what to do with a run on the
// base that fails as expected (adjustment of decision 92).
func TestApprovalWithAFailedRunOnTheBaseSaysWhereItGoes(t *testing.T) {
	r := Report{Verdict: "passed", Summary: "ok", Evidence: []Evidence{{Criterion: "CA1", Action: "a", Result: "r"}},
		Tests: []TestEvidence{{Name: "unit", Command: "node --test", Status: "passed"}, {Name: "Teste novo na base sem a correção (esperado falhar)", Command: "node --test base.test.cjs", Status: "failed"}}}
	err := ValidateReport("", Testing, r)
	if err == nil || !strings.HasPrefix(err.Error(), "aprovação recusada: o teste \"Teste novo na base sem a correção (esperado falhar)\" está como failed no parecer; uma aprovação só lista testes que passaram") || !strings.Contains(err.Error(), "uma rodada na base, sem as alterações da demanda, que falha como esperado também fica fora de tests: grave a saída num arquivo da pasta de saída e cite o arquivo em evidence") {
		t.Fatal(err)
	}
	r.Tests = r.Tests[:1]
	r.Evidence = append(r.Evidence, Evidence{Criterion: "CA1", Action: "rodei o teste novo na base, sem a correção", Result: "falhou como esperado", Artifact: "contraprova-base.txt"})
	if err := ValidateReport("", Testing, r); err != nil {
		t.Fatal(err)
	}
}
