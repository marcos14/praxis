package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func bookDemand() core.Demand {
	d := core.Demand{ID: "d1", Title: "Recusar baixa", Acceptance: "- A baixa maior que o saldo é recusada.\n- O saldo não muda.\n- A mensagem diz o saldo.", CandidateSHA: strings.Repeat("c", 40), EvidenceBook: true}
	d.Book = &core.BookState{Gates: []string{"unit"}, Entries: []core.BookEntry{
		{ID: "E1", CriterionID: "CA1", Kind: core.EvidenceTest, Stage: core.Development, TestFile: "baixa.test.js", Ref: "npm test", Commit: strings.Repeat("a", 40), RunID: "r1", State: core.BookValid, At: "2026-12-20T10:00:00Z"},
		{ID: "E2", CriterionID: "CA2", Kind: core.EvidenceRun, Stage: core.Development, Ref: "npm test", Commit: strings.Repeat("a", 40), RunID: "r1", State: core.BookValid, At: "2026-12-20T10:00:00Z"},
		{ID: "E3", CriterionID: "CA3", Kind: core.EvidenceRun, Stage: core.Testing, Ref: "npm test", Commit: strings.Repeat("a", 40), RunID: "r2", State: core.BookFallen, FallenReason: core.FellProduction, FallenFiles: []string{"src/estoque.js"}, FallenAt: "2026-12-20T12:00:00Z", At: "2026-12-20T11:00:00Z"},
		{ID: "E4", CriterionID: "CA1", Kind: core.EvidenceRun, Stage: core.Testing, Ref: "npm test", Commit: strings.Repeat("b", 40), RunID: "r3", State: core.BookContested, FindingID: "QA-01", FallenAt: "2026-12-20T09:00:00Z", At: "2026-12-20T08:00:00Z"},
	}}
	return d
}

// Testing reads, per criterion, what it may cite, why the rest has no proof, the checks of the commit,
// and what to do with them; development, what to register.
func TestBookSection(t *testing.T) {
	d := bookDemand()
	p := BookSection(d, core.Testing)
	for _, want := range []string{
		"LIVRO DE EVIDÊNCIAS",
		"- CA1: válida: E1 (teste automatizado do desenvolvimento, baixa.test.js, npm test, commit aaaaaaaaaaaa)",
		"- CA2: sem prova válida que você possa citar (E2: execução do desenvolvimento)",
		"- CA3: sem prova válida que você possa citar; a última, E3, caiu: o código do produto mudou desde a prova: src/estoque.js",
		"(basis=gate): unit.",
		"o que tem prova válida você cita e não refaz",
		"Uma prova válida não impede um achado",
		"/input/livro.json",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("without %q:\n%s", want, p)
		}
	}
	if dev := BookSection(d, core.Development); !strings.Contains(dev, "Registre uma prova por critério") || !strings.Contains(dev, "Critérios sem prova válida no commit atual: CA3.") || strings.Contains(dev, "basis=proof") {
		t.Fatal(dev)
	}
	d.Product.Platform = "windows"
	if p := BookSection(d, core.Review); !strings.Contains(p, `C:\w\input\livro.json`) {
		t.Fatal(p)
	}
	d.EvidenceBook, d.Book = false, nil
	if BookSection(d, core.Testing) != "" || BookFile(d, core.Testing) != nil || BookReturn(d, core.Testing, time.Time{}) != "" {
		t.Fatal("a demand without the book has a section")
	}
}

// The prompt of return gives only what changed in the book since the last entry of the role.
func TestBookReturnGivesOnlyTheDifference(t *testing.T) {
	d := bookDemand()
	since, _ := time.Parse(time.RFC3339, "2026-12-20T09:30:00Z")
	p := BookReturn(d, core.Testing, since)
	if !strings.Contains(p, "- E3 (CA3) caiu: o código do produto mudou desde a prova: src/estoque.js") || strings.Contains(p, "E4") || !strings.Contains(p, "- CA1: E1") || !strings.Contains(p, "Critérios sem prova válida: CA2, CA3.") {
		t.Fatal(p)
	}
	since, _ = time.Parse(time.RFC3339, "2026-12-20T13:00:00Z")
	if p = BookReturn(d, core.Testing, since); !strings.Contains(p, "Nenhuma prova caiu desde a sua última entrada.") || strings.Contains(p, "E1") {
		t.Fatal(p)
	}
	in := ReturnInput{Demand: d, Stage: core.Testing, Entry: 2, Last: core.Run{Stage: core.Testing, Iteration: 1, StartedAt: "2026-12-20T09:30:00Z", Book: &core.RunBook{}}, Changed: []Section{{Name: BookSectionName, Text: BookSection(d, core.Testing)}}}
	p = ReturnPrompt(in)
	if strings.Contains(p, "o que tem prova válida você cita e não refaz") || !strings.Contains(p, "LIVRO DE EVIDÊNCIAS: O QUE MUDOU") || !strings.Contains(p, "criterion_id e basis") {
		t.Fatal(p)
	}
	// A role whose last entry was before the book receives the whole section.
	in.Last.Book = nil
	if p = ReturnPrompt(in); !strings.Contains(p, "o que tem prova válida você cita e não refaz") || strings.Contains(p, "LIVRO DE EVIDÊNCIAS: O QUE MUDOU") {
		t.Fatal(p)
	}
}

func TestBookFile(t *testing.T) {
	var file struct {
		Commit   string
		Gates    []string
		Criteria []struct {
			ID     string
			Proofs []struct {
				ID      string
				Citable bool
				Why     string
			}
		}
	}
	if err := json.Unmarshal(BookFile(bookDemand(), core.Review), &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Criteria) != 3 || len(file.Criteria[0].Proofs) != 2 || !file.Criteria[0].Proofs[0].Citable || file.Criteria[1].Proofs[0].Citable || file.Criteria[0].Proofs[1].Why != "contestada pelo achado QA-01" || file.Gates[0] != "unit" {
		t.Fatalf("%+v", file)
	}
}

// The items of evidence carry the proof, every property required (strict structured output), and a
// stage with the book takes the schema with it.
func TestBookReportSchema(t *testing.T) {
	for _, schema := range []string{BookReportSchema, ConvergenceBookReportSchema} {
		var s map[string]any
		if err := json.Unmarshal([]byte(schema), &s); err != nil {
			t.Fatal(err)
		}
		items := s["properties"].(map[string]any)["evidence"].(map[string]any)["items"].(map[string]any)
		keys, required := []string{}, []string{}
		for k := range items["properties"].(map[string]any) {
			keys = append(keys, k)
		}
		for _, r := range items["required"].([]any) {
			required = append(required, r.(string))
		}
		slices.Sort(keys)
		slices.Sort(required)
		if !slices.Equal(keys, required) || !slices.Contains(keys, "basis") || !slices.Contains(keys, "test_file") {
			t.Fatal(keys, required)
		}
	}
	if !strings.Contains(ConvergenceBookReportSchema, `"basis"`) || !strings.Contains(ConvergenceBookReportSchema, `"criterion_id"`) {
		t.Fatal("convergence lost")
	}
	r := Request{Demand: bookDemand(), Run: core.Run{Stage: core.Testing}}
	if r.schema() != BookReportSchema {
		t.Fatal("testing without the schema of the book")
	}
	r.Demand.Convergence = true
	if r.schema() != ConvergenceBookReportSchema {
		t.Fatal("convergence and the book")
	}
	r.Demand.Book = nil
	if r.schema() != ConvergenceReportSchema {
		t.Fatal("without the book")
	}
}

// On a product in a Windows VM the book goes to the job like any input: it lives with the controller
// and reaches whichever VM runs the stage.
func TestKeptVMReceivesTheBook(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	d.EvidenceBook, d.Book = true, &core.BookState{}
	report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[{"criterion":"c","action":"a","result":"r","artifact":""}],"tests":[{"name":"t","command":"c","status":"passed"}]}`
	var got []byte
	k.act = func(_, job, _ string) int {
		got, _ = os.ReadFile(filepath.Join(job, "input", BookFileName))
		os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(report), 0644)
		return 0
	}
	req := Request{Demand: d, Run: core.Run{ID: "t1", Stage: core.Testing}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Prompt: "p", Book: BookFile(d, core.Testing)}
	req.Workspace, req.Progress = k.snapshot(d), filepath.Join(k.Root, "progress", "t1")
	os.MkdirAll(req.Progress, 0700)
	if res, err := k.Execute(context.Background(), req); err != nil || res.Report.Verdict != "passed" {
		t.Fatal(res, err)
	}
	if !strings.Contains(string(got), `"criteria"`) {
		t.Fatalf("%q", got)
	}
}
