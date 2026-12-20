package forge

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The PR/MR carries, per criterion, the proof that holds on the published commit, who produced it
// and on which commit, the official check a stage cited, or that it has none.
func TestBodyCarriesTheProofOfEachCriterion(t *testing.T) {
	d := core.Demand{ID: "d1", Title: "Recusar baixa", Acceptance: "- A baixa maior que o saldo é recusada.\n- O saldo não muda.\n- A mensagem | diz o saldo.", CandidateSHA: strings.Repeat("c", 40)}
	d.Book = &core.BookState{Gates: []string{"unit"}, Entries: []core.BookEntry{
		{ID: "E1", CriterionID: "CA1", Kind: core.EvidenceTest, Stage: core.Development, TestFile: "baixa.test.js", Ref: "npm test", Commit: strings.Repeat("a", 40), RunID: "r1", State: core.BookValid, Uses: []core.BookUse{{RunID: "r2"}}},
		{ID: "E2", CriterionID: "CA2", Kind: core.EvidenceRun, Stage: core.Testing, Ref: "npm test", Commit: strings.Repeat("b", 40), RunID: "r2", State: core.BookFallen},
	}}
	runs := []core.Run{{Stage: core.Review, Status: "passed", OutputSHA: d.CandidateSHA, Report: &core.Report{Evidence: []core.Evidence{{CriterionID: "CA2", Basis: core.EvidenceGate, Ref: "unit"}}}}}
	body := Body(d, runs)
	for _, want := range []string{
		"Provas por critério (livro de evidências)\n\n| Critério | Prova | Quem | Commit | Estado |",
		"| CA1: A baixa maior que o saldo é recusada. | E1 · teste automatizado (baixa.test.js): npm test | desenvolvimento, execução r1; citada 1 vez(es) | aaaaaaaaaaaa | válida |",
		"| CA2: O saldo não muda. | — | — | — | coberto pela verificação oficial unit, que passou neste commit |",
		"| CA3: A mensagem / diz o saldo. | — | — | — | sem prova válida no commit publicado |",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("without %q:\n%s", want, body)
		}
	}
	d.Book = nil
	if strings.Contains(Body(d, runs), "Provas por critério") {
		t.Fatal("a demand without the book has the table")
	}
}
