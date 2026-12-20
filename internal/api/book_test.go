package api

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The switch of the evidence book (decision 94) and the book of a demand in its detail.
func TestEvidenceBookInTheAPI(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"evidence_book":"off"}`, nil); code != 200 || !strings.Contains(body, `"evidence_book":"off"`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10}`, nil); code != 200 || !strings.Contains(body, `"evidence_book":"off"`) {
		t.Fatal("a save without the switch changed it:", code, body)
	}
	if code, _ := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"evidence_book":"talvez"}`, nil); code != 400 {
		t.Fatal(code)
	}
	d := benchDemand(t, s)
	if _, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); strings.Contains(body, `"evidence_book"`) {
		t.Fatal("a demand without the book shows one:", body)
	}
	s.Put("evidence_book", d.ID, core.EvidenceBook{DemandID: d.ID, Next: 1, Entries: []core.BookEntry{{ID: "E1", CriterionID: "CA1", Kind: core.EvidenceTest, TestFile: "a.test.js", Ref: "npm test", Commit: "abc", Stage: core.Development, RunID: "r1", State: core.BookValid}}})
	code, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	if code != 200 || !strings.Contains(body, `"evidence_book":[{"id":"E1","criterion_id":"CA1"`) {
		t.Fatal(code, body)
	}
}
