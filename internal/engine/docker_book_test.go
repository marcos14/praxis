package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// The evidence book (decision 94), with real containers, the adapter of this tree and the fake CLIs
// of the test image ([livro]: development proves only CA1, with its test). The first testing cites
// nothing it contests, proves CA2 with its own test and asks for a correction of CA1, which contests
// the proof of CA1; the development that comes back changes sum.cjs and proves CA1 again; that change
// makes the proof of CA2 fall, and the second testing proves only CA2 again and cites the new proof
// of CA1; review cites both, and the PR carries the proof of each criterion.
func TestDockerEvidenceBook(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for name, harnesses := range map[string][2]string{"dev-claude-qa-codex": {"claude", "codex"}, "dev-codex-qa-claude": {"codex", "claude"}} {
		t.Run(name, func(t *testing.T) {
			e, d, a, _, pub := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			d.Description += ". A soma de dois números. [qa-pede-correcao] [livro]"
			d.Acceptance = "- A soma de dois números positivos está certa.\n- A soma aceita negativos e zero."
			mode := map[string]string{"claude": "claude_oauth", "codex": "api_key"}
			dev, qa, rv := a, a, a
			dev.Harness, dev.AuthMode = harnesses[0], mode[harnesses[0]]
			qa.ID, qa.Harness, qa.AuthMode = "independent-tester", harnesses[1], mode[harnesses[1]]
			rv.ID = "independent-reviewer"
			for _, x := range []core.Agent{dev, qa, rv} {
				e.Store.Put("agent", x.ID, x)
			}
			var stepErr error
			for i := 0; i < 12 && d.Status != "pr_open" && stepErr == nil; i++ {
				agent := map[core.Stage]core.Agent{core.Analysis: dev, core.Development: dev, core.Testing: qa, core.Review: rv, core.Publish: dev}[d.Stage]
				stepErr = e.Step(context.Background(), d, agent)
				e.Store.Put("demand", d.ID, d)
			}
			runs := stageRuns(t, e, d)
			book := bookOf(t, e, d)
			dump := func() string {
				b := ""
				for _, r := range runs {
					b += string(r.Stage) + " " + r.Status + " " + r.Error + " " + core.JSON(r.Book) + "\n"
				}
				return b + core.JSON(book)
			}
			if stepErr != nil || d.Status != "pr_open" || pub.calls != 1 {
				t.Fatalf("%v %s %s\n%s", stepErr, d.Status, d.Error, dump())
			}
			var entries []core.Run
			for _, r := range runs {
				if r.Stage == core.Development || r.Stage == core.Testing || r.Stage == core.Review {
					entries = append(entries, r)
				}
			}
			order := []string{}
			for _, r := range entries {
				order = append(order, string(r.Stage)+":"+r.Status)
			}
			if strings.Join(order, " ") != "development:passed testing:changes_requested development:passed testing:passed review:passed" {
				t.Fatalf("%s\n%s", strings.Join(order, " "), dump())
			}
			dev1, qa1, dev2, qa2, review := entries[0].Book, entries[1].Book, entries[2].Book, entries[3].Book, entries[4].Book
			if dev1 == nil || dev1.Created != 1 || qa1 == nil || qa1.Created != 1 || qa1.Contested != 1 || dev2 == nil || dev2.Created != 1 {
				t.Fatal(dump())
			}
			// The second testing: the proof of CA2 fell with sum.cjs; it proved only CA2 and cited CA1.
			if qa2 == nil || qa2.FellBy[core.FellProduction] != 1 || qa2.Created != 1 || qa2.Cited != 1 || review == nil || review.Cited != 2 || len(review.Uncovered) != 0 {
				t.Fatal(dump())
			}
			states := []string{}
			for _, p := range book.Entries {
				states = append(states, p.ID+":"+p.CriterionID+":"+string(p.Stage)+":"+p.State+":"+p.FallenReason)
			}
			if strings.Join(states, " ") != "E1:CA1:development:contested: E2:CA2:testing:fallen:production E3:CA1:development:valid: E4:CA2:testing:valid:" {
				t.Fatal(dump())
			}
			prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", entries[3].ID, "input", "prompt.txt"))
			if p := string(prompt); !strings.HasPrefix(p, "VOLTA À DEMANDA") || !strings.Contains(p, "LIVRO DE EVIDÊNCIAS: O QUE MUDOU") || !strings.Contains(p, "- E2 (CA2) caiu: o código do produto mudou desde a prova: sum.cjs") || !strings.Contains(p, "- CA1: E3") || strings.Contains(p, "o que tem prova válida você cita e não refaz") {
				t.Fatal(p)
			}
			if activity := activityText(t, e, entries[3].ID); !strings.Contains(activity, "cat /input/livro.json") {
				t.Fatal(activity)
			}
			body := forge.Body(*d, runs)
			for _, want := range []string{"Provas por critério (livro de evidências)", "| CA1: A soma de dois números positivos está certa. | E3 · teste automatizado (unit.test.cjs): node --test | desenvolvimento, execução " + entries[2].ID, "| CA2: A soma aceita negativos e zero. | E4 · teste automatizado (independent.test.cjs): node --test | testes, execução " + entries[3].ID} {
				if !strings.Contains(body, want) {
					t.Fatalf("without %q:\n%s", want, body)
				}
			}
		})
	}
}
