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
func TestAnalysisMayListPlannedTests(t *testing.T) {
	r := Report{Verdict: "passed", Summary: "Viável", Plan: []string{"implementar"}, Tests: []TestEvidence{{Name: "build", Command: "make", Status: "not_run"}}}
	if err := ValidateReport(Analysis, r); err != nil {
		t.Fatal(err)
	}
	if ValidateReport(Development, r) == nil {
		t.Fatal("development approved a test that was not run")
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
func TestProductPlatform(t *testing.T) {
	base := Product{Name: "P", RepoURL: "https://example.test/r.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "o/r", Checks: []Check{{Name: "build", Kind: "build", Command: "msbuild"}}}
	p := base
	p.VMImage = "ignored"
	if err := ValidateProduct(&p); err != nil || p.Platform != "linux" || p.VMImage != "" || p.Windows() {
		t.Fatal("linux must stay the default", p.Platform, p.VMImage, err)
	}
	for _, image := range []string{"", "../outra", "Com Espaco", "a;rm -rf"} {
		p = base
		p.Platform, p.VMImage = "windows", image
		if ValidateProduct(&p) == nil {
			t.Fatal("accepted VM image", image)
		}
	}
	p = base
	p.Platform, p.VMImage = "windows", "windows11_delphi_12.3"
	if err := ValidateProduct(&p); err != nil || !p.Windows() {
		t.Fatal(err)
	}
	p.Platform = "macos"
	if ValidateProduct(&p) == nil {
		t.Fatal("accepted unknown platform")
	}
}
