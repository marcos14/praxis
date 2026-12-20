package api

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The switch of the official checks once per commit (decision 93) is saved and kept, and the
// demand serves the results of its commits.
func TestCommitChecksInTheAPI(t *testing.T) {
	ts, s := apiFixture(t)
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"commit_checks":"off"}`, nil); code != 200 || !strings.Contains(body, `"commit_checks":"off"`) {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10}`, nil); code != 200 || !strings.Contains(body, `"commit_checks":"off"`) {
		t.Fatal("a save without the switch changed it:", code, body)
	}
	if code, _ := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10,"commit_checks":"talvez"}`, nil); code != 400 {
		t.Fatal(code)
	}
	d := benchDemand(t, s)
	d.CommitResults = []core.CommitResult{{Key: "k", SHA: "abc", RunID: "r1", Trigger: core.TriggerDevelopment, Passed: true, DurationMS: 900, At: core.Now()}}
	s.Put("demand", d.ID, d)
	code, body := req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	if code != 200 || !strings.Contains(body, `"commit_results":[{"key":"k","sha":"abc","tree":"","run_id":"r1","trigger":"development","passed":true`) {
		t.Fatal(code, body)
	}
}
