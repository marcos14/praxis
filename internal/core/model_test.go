package core

import "testing"

func TestReportRequiresEvidenceAndExecutedTests(t *testing.T) {
	r := Report{Verdict: "passed", Summary: "Tudo certo"}
	if ValidateReport(Testing, r) == nil {
		t.Fatal("approved without evidence")
	}
	r.Evidence = []Evidence{{Criterion: "C1", Action: "executar", Result: "ok"}}
	r.Tests = []TestEvidence{{Name: "teste", Command: "go test ./...", Status: "not_run"}}
	if ValidateReport(Testing, r) == nil {
		t.Fatal("approved skipped test")
	}
	r.Tests[0].Status = "passed"
	if err := ValidateReport(Testing, r); err != nil {
		t.Fatal(err)
	}
}
func TestTestPaths(t *testing.T) {
	p := []string{"tests/**", "**/*_test.go", "**/*.spec.*"}
	for _, f := range []string{"internal/api/server_test.go", "tests/browser/cart.js", "index.spec.ts"} {
		if !TestPath(p, f) {
			t.Fatal("rejected", f)
		}
	}
	for _, f := range []string{"internal/api/server.go", "../tests/escape.go", "/tests/escape.go", "testsecret.go"} {
		if TestPath(p, f) {
			t.Fatal("allowed", f)
		}
	}
}
