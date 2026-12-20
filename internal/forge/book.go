package forge

import (
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// bookSection is the table of the proofs of each criterion on the published commit (decision 94):
// the proof that holds, who produced it and on which commit, or the official check a stage cited,
// or that the criterion has none. It goes beside the summaries of the stages, which stay as they were.
func bookSection(d core.Demand, runs []core.Run) string {
	if d.Book == nil {
		return ""
	}
	stages := map[core.Stage]string{core.Development: "desenvolvimento", core.Testing: "testes", core.Review: "homologação"}
	kinds := map[string]string{core.EvidenceTest: "teste automatizado", core.EvidenceRun: "execução"}
	b := "\n\nProvas por critério (livro de evidências)\n\n| Critério | Prova | Quem | Commit | Estado |\n|---|---|---|---|---|"
	for _, it := range core.AcceptanceItems(d) {
		proofs := core.ValidProofs(*d.Book, it.ID)
		criterion := cell(it.ID + ": " + it.Text)
		if len(proofs) == 0 {
			state := "sem prova válida no commit publicado"
			if gate := citedGate(d, runs, it.ID); gate != "" {
				state = "coberto pela verificação oficial " + cell(gate) + ", que passou neste commit"
			} else if r, ok := reservationOf(d, it.ID); ok {
				// Decision 95: not proved because of a problem older than the demand, for a person to check.
				state = "com ressalva: o problema anterior à demanda " + r.Problem + " impede prová-lo aqui; conferência humana"
			}
			b += fmt.Sprintf("\n| %s | — | — | — | %s |", criterion, state)
			continue
		}
		if len(proofs) > 2 {
			proofs = proofs[:2]
		}
		for _, p := range proofs {
			what := p.ID + " · " + kinds[p.Kind]
			if p.TestFile != "" {
				what += " (" + p.TestFile + ")"
			}
			if p.Ref != "" && p.Ref != p.TestFile {
				what += ": " + p.Ref
			}
			who := stages[p.Stage] + ", execução " + p.RunID
			if len(p.Uses) > 0 {
				who += fmt.Sprintf("; citada %d vez(es)", len(p.Uses))
			}
			b += fmt.Sprintf("\n| %s | %s | %s | %s | válida |", criterion, cell(what), cell(who), short(p.Commit))
		}
		if r, ok := reservationOf(d, it.ID); ok {
			// The stage that approved could not prove it (decision 95): a person checks it.
			b += fmt.Sprintf("\n| %s | — | — | — | com ressalva: o problema anterior à demanda %s impediu %s de prová-lo; conferência humana |", criterion, r.Problem, map[core.Stage]string{core.Testing: "os testes", core.Review: "a homologação"}[r.Stage])
		}
	}
	return b
}

// reservationOf is the reservation that holds for the criterion id of d (decision 95).
func reservationOf(d core.Demand, id string) (core.CriterionReservation, bool) {
	for _, r := range core.ReservedCriteria(d) {
		if strings.EqualFold(r.Criterion, id) {
			return r, true
		}
	}
	return core.CriterionReservation{}, false
}

// citedGate is the official check that passed on the published commit and that testing or review
// cited for the criterion.
func citedGate(d core.Demand, runs []core.Run, id string) string {
	for _, r := range runs {
		if r.Report == nil || r.Status != "passed" || r.OutputSHA != d.CandidateSHA || (r.Stage != core.Testing && r.Stage != core.Review) {
			continue
		}
		for _, e := range r.Report.Evidence {
			ref := strings.TrimSpace(e.Ref)
			if strings.TrimSpace(e.Basis) == core.EvidenceGate && strings.EqualFold(strings.TrimSpace(e.CriterionID), id) && core.Contains(d.Book.Gates, ref) {
				return ref
			}
		}
	}
	return ""
}

// cell is a value of a table of the body: one line, without the bar of the table, clipped.
func cell(s string) string {
	s = strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "|", "/")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
