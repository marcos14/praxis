package core

import (
	"strings"
	"testing"
)

// A declaration of a linked demand is checked only in the analysis: a slug, a title, the contract
// and at least one criterion, within the limits.
func TestLinkedDemandDeclaration(t *testing.T) {
	ok := LinkRequest{Source: "@api", Title: "Expor o status", Contract: "GET /status", AcceptanceCriteria: []string{"devolve 200"}}
	report := Report{Verdict: "passed", Summary: "ok", Plan: []string{"fase 1"}, LinkedDemand: &ok}
	if err := ValidateReport("", Analysis, report); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]LinkRequest{
		"slug":      {Source: "API X", Title: "t", Contract: "c", AcceptanceCriteria: []string{"a"}},
		"title":     {Source: "api", Title: " ", Contract: "c", AcceptanceCriteria: []string{"a"}},
		"long":      {Source: "api", Title: strings.Repeat("é", MaxLinkTitle+1), Contract: "c", AcceptanceCriteria: []string{"a"}},
		"contract":  {Source: "api", Title: "t", AcceptanceCriteria: []string{"a"}},
		"criteria":  {Source: "api", Title: "t", Contract: "c"},
		"empty one": {Source: "api", Title: "t", Contract: "c", AcceptanceCriteria: []string{"a", " "}},
	} {
		report.LinkedDemand = &bad
		if err := ValidateReport("", Analysis, report); err == nil || !strings.Contains(err.Error(), "demanda ligada") {
			t.Fatal(name, err)
		}
	}
	// Elsewhere the field is not checked: the runner and the engine discard it.
	report.Evidence = []Evidence{{Criterion: "c", Action: "a", Result: "r"}}
	if err := ValidateReport("", Review, report); err != nil {
		t.Fatal(err)
	}
}

// Only a demand at development with a created linked demand and no published commit waits.
func TestWaitsLinkedPR(t *testing.T) {
	d := Demand{Stage: Development, Link: &DemandLink{Decision: &LinkDecision{Action: LinkCreated, DemandID: "x"}}}
	if !WaitsLinkedPR(d) || LinkUndecided(d) {
		t.Fatal(d)
	}
	for _, change := range []func(*Demand){
		func(d *Demand) { d.Stage = Analysis },
		func(d *Demand) { d.Link.Commit = "abc" },
		func(d *Demand) { d.Link.Decision.Action = LinkSkipped },
		func(d *Demand) { d.Link.Decision = nil },
	} {
		c := Demand{Stage: Development, Link: &DemandLink{Decision: &LinkDecision{Action: LinkCreated, DemandID: "x"}}}
		change(&c)
		if WaitsLinkedPR(c) {
			t.Fatalf("%+v", c.Link)
		}
	}
	if !LinkUndecided(Demand{Link: &DemandLink{}}) || LinkUndecided(Demand{}) {
		t.Fatal("undecided")
	}
}
