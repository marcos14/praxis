package core

import (
	"strings"
	"testing"
)

// The answer by rule exists only when every undecided problem is proven, and it is an answer the
// rules of the coordinator accept: ignore each pending problem, high confidence, unknown cause.
func TestProvenAnswer(t *testing.T) {
	proven := &Proof{Status: ProofProven, TargetSHA: "abc1234def", Runs: []ProofRun{
		{Attempt: 1, Check: "unit", Result: ProofSame, Detail: "falhou nos casos do problema", Seconds: 12},
		{Attempt: 2, Check: "unit", Result: ProofSame, Detail: "falhou nos casos do problema", Seconds: 11}}}
	d := Demand{ID: "d1", Status: PreexistingPending, Preexisting: &PreexistingBlock{Items: []PreexistingItem{
		{Preexisting: Preexisting{Problem: "O teste de arredondamento falha.", Checks: []string{"unit"}}, Proof: proven},
		{Preexisting: Preexisting{Problem: "Já decidido."}, Decision: PreexistingResolve},
		{Preexisting: Preexisting{Problem: "A integração cai.", Checks: []string{"unit"}}, Proof: proven},
	}}}
	sit := Classify(d, "", nil)
	a, ok := ProvenAnswer(d, sit)
	if !ok {
		t.Fatal("not answered")
	}
	if err := ValidateCoordination(a, sit, d.ID, 2); err != nil {
		t.Fatal(err)
	}
	if a.Confidence != "high" || a.RootCause.Kind != "unknown" || strings.Join(a.Recommendation.Action.Choices, ",") != "ignore,ignore" || len(a.RootCause.Evidence) != 4 ||
		!strings.Contains(a.RootCause.Evidence[0], "abc1234") || !strings.Contains(a.Diagnosis, "Os 2 problemas preexistentes pendentes acontecem no commit de destino (abc1234)") {
		t.Fatalf("%+v", a)
	}
	for name, p := range map[string]*Proof{"without proof": nil, "unstable": {Status: ProofUnstable}, "inconclusive": {Status: ProofInconclusive}, "not proven": {Status: ProofNotProven}} {
		mixed := d
		mixed.Preexisting = &PreexistingBlock{Items: append([]PreexistingItem{}, d.Preexisting.Items...)}
		mixed.Preexisting.Items[2].Proof = p
		if _, ok := ProvenAnswer(mixed, sit); ok {
			t.Fatalf("%s: answered by rule", name)
		}
	}
	if _, ok := ProvenAnswer(Demand{ID: "d2", Status: PreexistingPending}, sit); ok {
		t.Fatal("no problem")
	}
}
