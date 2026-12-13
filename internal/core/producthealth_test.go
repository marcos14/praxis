package core

import "testing"

func TestHealthRequiresExplicitLimitsAndWindowsCapability(t *testing.T) {
	if ValidateHealth(nil) != nil || ValidateHealth(&HealthPolicy{}) != nil {
		t.Fatal("default off rejected")
	}
	p := HealthPolicy{Enabled: true, EnvironmentVersion: "fixtures-v1", MaxRunsPerDay: 2, MaxRunSeconds: 120, MaxSecondsPerDay: 240}
	if err := ValidateHealth(&p); err != nil {
		t.Fatal(err)
	}
	p.MaxRunSeconds = 0
	if ValidateHealth(&p) == nil {
		t.Fatal("implicit operational budget")
	}
	p.MaxRunSeconds = 120
	p.Hermetic = true
	if ValidateHealth(&p) == nil {
		t.Fatal("hermetic without declared fixture files")
	}
	p.ContextFiles = []string{"config/test.json"}
	if ValidateHealth(&p) != nil {
		t.Fatal("valid policy refused")
	}
	p.ContextFiles = []string{"../secret"}
	if ValidateHealth(&p) == nil {
		t.Fatal("escaped fixture path")
	}
	if BaselineCapability(Product{Platform: "windows", Checks: []Check{{Name: "unit"}}}) == "" {
		t.Fatal("unverified Windows offered")
	}
}

func TestBaselineComparisonRequiresExactCasesAndObservedEnvironment(t *testing.T) {
	base := &CaseResults{Version: CaseContract, State: "complete", Comparable: true, Adapter: "robot", ToolVersion: "7", Configuration: "config", Inventory: "suite", Cases: []CaseResult{{CaseID: "id", Status: "failed", Signature: "signature", FailureType: "assertion", DurationComplete: true}}}
	candidate := *base
	candidate.Cases = append([]CaseResult(nil), base.Cases...)
	a := &ObservationEnvironment{Version: ObservationContract, Identity: "environment", Comparable: true, CommitSHA: "origin"}
	b := *a
	b.CommitSHA = "candidate"
	if result, _ := CompareCaseFailure("id", base, &candidate, a, &b); result != ProofSame {
		t.Fatal(result)
	}
	base.Cases[0].Signature = "another"
	if result, _ := CompareCaseFailure("id", base, &candidate, a, &b); result != ProofOther {
		t.Fatal(result)
	}
	base.Cases[0].Status = "passed"
	if result, _ := CompareCaseFailure("id", base, &candidate, a, &b); result != ProofPassed {
		t.Fatal(result)
	}
	for _, change := range []func(){func() { base.Inventory = "different" }, func() { a.Comparable = false }, func() { b.Identity = "rotated" }} {
		base.Inventory = "suite"
		a.Comparable = true
		b.Identity = "environment"
		change()
		if result, _ := CompareCaseFailure("id", base, &candidate, a, &b); result != ProofNone {
			t.Fatal(result)
		}
	}
	if (PreexistingItem{Proof: &Proof{Status: ProofProven}}).Proven() {
		t.Fatal("fact granted authority")
	}
}

func TestInterruptedDurationsNeverEstimateACompleteLimit(t *testing.T) {
	for _, samples := range [][]RecordedDuration{
		{{Seconds: 600, TimedOut: true}, {Seconds: 600, TimedOut: true}, {Seconds: 600, TimedOut: true}},
		{{Seconds: 650, DurationComplete: true}, {Seconds: 1200, TimedOut: true}, {Seconds: 1200, TimedOut: true}},
		{{Seconds: 900}, {Seconds: 900}, {Seconds: 900}},
	} {
		if limit, ok := RuleCheckLimit(600, samples, false); ok {
			t.Fatalf("invented complete duration: %d", limit)
		}
	}
}
