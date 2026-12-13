package core

import "testing"

func TestGateReuseRequiresExplicitDeclarationAndPublicVersion(t *testing.T) {
	p := Product{Platform: "linux", Checks: []Check{{Kind: "unit", Name: "unit", Command: "test"}}}
	if GateReuseIneligible(p) == "" {
		t.Fatal("inferred determinism without opt-in")
	}
	p.GateReuse = &GateReusePolicy{Hermetic: true}
	if ValidateGateReuse(p.GateReuse) == nil || GateReuseIneligible(p) == "" {
		t.Fatal("missing environment version accepted")
	}
	p.GateReuse.EnvironmentVersion = "fixtures-v1"
	if err := ValidateGateReuse(p.GateReuse); err != nil || GateReuseIneligible(p) != "" {
		t.Fatal(err, GateReuseIneligible(p))
	}
	p.GateReuse.EnvironmentVersion = "password=private value"
	if ValidateGateReuse(p.GateReuse) == nil {
		t.Fatal("arbitrary environment values accepted")
	}
}
