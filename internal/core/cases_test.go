package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCaseSummaryBoundedAndNotComparableWhenTruncated(t *testing.T) {
	r := &CaseResults{Version: CaseContract, State: "complete", ReportState: "valid", Comparable: true, Total: 100, Counts: CaseCounts{Passed: 99, Failed: 1}, Inventory: "inventory", Configuration: "configuration"}
	for i := 0; i < 100; i++ {
		r.Cases = append(r.Cases, CaseResult{CaseID: CaseDigest(i), Status: "passed", Message: strings.Repeat("x", 2000)})
	}
	r.Cases[99].Status = "failed"
	summary := r.Summary()
	b, _ := json.Marshal(summary)
	if len(b) > 32<<10 || !summary.Truncated || summary.Total != 100 || summary.Counts.Failed != 1 || summary.Cases[0].Status != "failed" || ComparableCases(r, summary) {
		t.Fatalf("%d %+v", len(b), summary)
	}
	if len(r.Cases) != 100 || !r.Comparable {
		t.Fatal("summary mutated full observations")
	}
}

func TestCaseIDSeparatesNamespacesAndKeepsNumbers(t *testing.T) {
	id := StableCaseID("p", "check", "playwright", "suite.js", "chrome", []string{"S"}, "case 1", "")
	others := []string{
		StableCaseID("other", "check", "playwright", "suite.js", "chrome", []string{"S"}, "case 1", ""),
		StableCaseID("p", "other", "playwright", "suite.js", "chrome", []string{"S"}, "case 1", ""),
		StableCaseID("p", "check", "playwright", "other.js", "chrome", []string{"S"}, "case 1", ""),
		StableCaseID("p", "check", "playwright", "suite.js", "firefox", []string{"S"}, "case 1", ""),
		StableCaseID("p", "check", "playwright", "suite.js", "chrome", []string{"S"}, "case 2", ""),
		StableCaseID("p", "check", "playwright", "suite.js", "chrome", []string{"S"}, "case 1", "repeat:1"),
	}
	for _, other := range others {
		if id == other {
			t.Fatal("identity collision")
		}
	}
}
