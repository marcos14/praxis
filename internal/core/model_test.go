package core

import (
	"strings"
	"testing"
)

func TestReportRequiresEvidenceAndExecutedTests(t *testing.T) {
	r := Report{Verdict: "passed", Summary: "Tudo certo"}
	if ValidateReport("", Testing, r) == nil {
		t.Fatal("approved without evidence")
	}
	r.Evidence = []Evidence{{Criterion: "C1", Action: "executar", Result: "ok"}}
	r.Tests = []TestEvidence{{Name: "teste", Command: "go test ./...", Status: "not_run"}}
	if ValidateReport("", Testing, r) == nil {
		t.Fatal("approved skipped test")
	}
	r.Tests[0].Status = "passed"
	if err := ValidateReport("", Testing, r); err != nil {
		t.Fatal(err)
	}
}
func TestAnalysisMayListPlannedTests(t *testing.T) {
	r := Report{Verdict: "passed", Summary: "Viável", Plan: []string{"implementar"}, Tests: []TestEvidence{{Name: "build", Command: "make", Status: "not_run"}}}
	if err := ValidateReport("", Analysis, r); err != nil {
		t.Fatal(err)
	}
	if ValidateReport("", Development, r) == nil {
		t.Fatal("development approved a test that was not run")
	}
}

// The approved analysis of an improvement carries the whole proposal; a bug and a demand
// without kind do not need one, and no other stage asks for it.
func TestImprovementAnalysisRequiresCompleteProposal(t *testing.T) {
	r := Report{Verdict: "passed", Summary: "Viável", Plan: []string{"Fase 1 - Tudo"}}
	if err := ValidateReport("", Analysis, r); err != nil {
		t.Fatal(err)
	}
	bug := r
	bug.BusinessRule = &BusinessRule{Changes: RuleNo, CurrentRule: "r", Source: "s", Change: "c"}
	if err := ValidateReport(Bug, Analysis, bug); err != nil {
		t.Fatal(err)
	}
	if ValidateReport(Improvement, Analysis, r) == nil {
		t.Fatal("improvement approved without proposal")
	}
	full := Proposal{Understanding: "Entendi", Proposed: "Exportar", Impacts: []string{"novo botão"}, AffectedRoutines: []string{"Relatório de vendas (web/vendas.js)"}, AcceptanceCriteria: []string{"CSV com os filtros"},
		UserStory: &UserStory{Who: "financeiro", What: "exportar as vendas", Why: "conferir as comissões"}, Requirements: []string{"O arquivo respeita os filtros da tela"}}
	for name, broken := range map[string]func(*Proposal){
		"understanding": func(p *Proposal) { p.Understanding = " " },
		"proposal":      func(p *Proposal) { p.Proposed = "" },
		"impacts":       func(p *Proposal) { p.Impacts = nil },
		"routines":      func(p *Proposal) { p.AffectedRoutines = []string{""} },
		"criteria":      func(p *Proposal) { p.AcceptanceCriteria = []string{} },
		"story":         func(p *Proposal) { p.UserStory = nil },
		"story why":     func(p *Proposal) { p.UserStory = &UserStory{Who: "financeiro", What: "exportar", Why: " "} },
		"requirements":  func(p *Proposal) { p.Requirements = nil },
		"requirement":   func(p *Proposal) { p.Requirements = []string{"ok", ""} },
	} {
		p := full
		broken(&p)
		r.Proposal = &p
		if ValidateReport(Improvement, Analysis, r) == nil {
			t.Fatal("incomplete proposal accepted:", name)
		}
	}
	r.Proposal = &full
	if err := ValidateReport(Improvement, Analysis, r); err != nil {
		t.Fatal(err)
	}
	// The refinement is of the proposal of an improvement: a bug and the other stages do not need it.
	if err := ValidateReport(Bug, Analysis, bug); err != nil || bug.Proposal != nil {
		t.Fatal(err)
	}
	// A request for changes or a block does not need a proposal.
	if err := ValidateReport(Improvement, Analysis, Report{Verdict: "blocked", Summary: "Falta acesso"}); err != nil {
		t.Fatal(err)
	}
}

// The approved analysis and review of a bug declare whether the fix changes a business rule;
// its development may flag it (never required); improvements and demands without kind keep
// the reports they had.
func TestBugReportsDeclareTheBusinessRule(t *testing.T) {
	full := BusinessRule{Changes: RuleNo, CurrentRule: "O total soma os itens", Source: "Teste de vendas", Change: "Não muda: o código volta a cumprir a regra"}
	reports := map[Stage]Report{
		Analysis:    {Verdict: "passed", Summary: "Viável", Plan: []string{"Fase 1 - Tudo"}},
		Development: {Verdict: "passed", Summary: "Feito"},
		Testing:     {Verdict: "passed", Summary: "Ok", Evidence: []Evidence{{Criterion: "C", Action: "A", Result: "R"}}, Tests: []TestEvidence{{Name: "t", Command: "go test", Status: "passed"}}},
		Review:      {Verdict: "passed", Summary: "Ok", Evidence: []Evidence{{Criterion: "C", Action: "A", Result: "R"}}},
	}
	for stage, r := range reports {
		required := stage == Analysis || stage == Review
		if err := ValidateReport(Bug, stage, r); (err != nil) != required {
			t.Fatal(stage, "without declaration:", err)
		}
		for _, kind := range []string{"", Improvement} {
			if kind == Improvement && stage == Analysis {
				continue // needs the proposal, covered above
			}
			if err := ValidateReport(kind, stage, r); err != nil {
				t.Fatal(kind, stage, err)
			}
		}
		for name, broken := range map[string]func(*BusinessRule){
			"answer":  func(b *BusinessRule) { b.Changes = "maybe" },
			"empty":   func(b *BusinessRule) { b.Changes = "" },
			"current": func(b *BusinessRule) { b.CurrentRule = " " },
			"source":  func(b *BusinessRule) { b.Source = "" },
			"change":  func(b *BusinessRule) { b.Change = "" },
		} {
			b := full
			broken(&b)
			r.BusinessRule = &b
			if err := ValidateReport(Bug, stage, r); (err != nil) != required {
				t.Fatal(stage, "incomplete declaration:", name, err)
			}
		}
		for _, answer := range []string{RuleNo, RuleYes, RuleUncertain} {
			b := full
			b.Changes = answer
			r.BusinessRule = &b
			if err := ValidateReport(Bug, stage, r); err != nil {
				t.Fatal(stage, answer, err)
			}
		}
		// Asking for changes or blocking needs no declaration.
		if err := ValidateReport(Bug, stage, Report{Verdict: "changes_requested", Summary: "Defeito"}); err != nil {
			t.Fatal(stage, err)
		}
	}
	if (&BusinessRule{Changes: RuleNo}).Blocks() || !(&BusinessRule{Changes: RuleYes}).Blocks() || !(&BusinessRule{Changes: RuleUncertain}).Blocks() || (*BusinessRule)(nil).Blocks() {
		t.Fatal("Blocks: only yes and uncertain hold a bug")
	}
}

func TestKindIsRequiredAndVisualProposalOnlyForImprovements(t *testing.T) {
	for _, kind := range []string{"", "feature", "Bug"} {
		if ValidateKind(kind, false) == nil {
			t.Fatal("accepted kind", kind)
		}
	}
	if ValidateKind(Bug, true) == nil {
		t.Fatal("visual proposal accepted on a bug")
	}
	for _, c := range []struct {
		kind   string
		visual bool
	}{{Bug, false}, {Improvement, false}, {Improvement, true}} {
		if err := ValidateKind(c.kind, c.visual); err != nil {
			t.Fatal(c, err)
		}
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

// The refusal of an approval names the test and its status: the person who resumes the demand
// sees which item the stage declared failed, not a generic "missing" test.
func TestRefusedApprovalNamesTheTest(t *testing.T) {
	r := Report{Verdict: "passed", Summary: "ok", Evidence: []Evidence{{Criterion: "C1", Action: "executar", Result: "ok"}}}
	r.Tests = []TestEvidence{{Name: "Build", Command: "make", Status: "passed"}, {Name: "Integração na DESENV50", Command: "mvn verify", Status: "failed"}}
	err := ValidateReport(Improvement, Testing, r)
	if err == nil || !strings.Contains(err.Error(), `"Integração na DESENV50" está como failed`) {
		t.Fatal(err)
	}
	r.Tests = []TestEvidence{{Command: "npm test", Status: "not_run"}}
	if err = ValidateReport(Improvement, Development, r); err == nil || !strings.Contains(err.Error(), `"npm test" está como not_run`) {
		t.Fatal(err)
	}
	r.Tests = []TestEvidence{{Name: "unit", Status: "passed"}}
	if err = ValidateReport(Improvement, Review, r); err == nil || !strings.Contains(err.Error(), `"unit" está sem comando`) {
		t.Fatal(err)
	}
}
