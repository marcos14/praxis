package core

import (
	"testing"
)

// Historical proof labels, including legacy "same" runs, cannot produce an
// automatic exception without current case/environment/decision authority.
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
	if _, ok := ProvenAnswer(d, sit); ok {
		t.Fatal("legacy proof became an automatic exception")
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
