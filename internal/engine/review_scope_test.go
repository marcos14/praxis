package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// Review can discover a material problem outside the request with no failing gate.
// Neither human choice approves the delivery: ignore repeats review, resolve adds
// the correction to development and requires another testing/gate/review round.
func TestReviewMaterialPreexistingWithoutGateWaitsForHuman(t *testing.T) {
	for _, choice := range []string{core.PreexistingIgnore, core.PreexistingResolve} {
		t.Run(choice, func(t *testing.T) {
			e, d, a, f, pub := fixture(t)
			// About the round at the end of testing: without the checks once per commit (decision 93).
			setCommitChecks(e, "off")
			// The stop for a person of decision 35: without the treatment of decision 95.
			setSeparate(e, "off")
			problem := core.Preexisting{
				Problem:   "A rotina adjacente de exportação perde o identificador do cliente",
				Where:     "Relatório de clientes, exportação",
				Reproduce: "Exportar cliente 7; reproduzido também na base sem as alterações da demanda",
				Impact:    "O arquivo não identifica o cliente; o pedido trata somente da tela de vendas",
			}
			reviews := 0
			r := &teamRunner{fakeRunner: f, report: func(stage core.Stage, report *core.Report) {
				if stage != core.Review {
					return
				}
				reviews++
				if reviews == 1 {
					report.Verdict, report.Summary = "blocked", "Pedido comprovado; problema material anterior em rotina adjacente precisa de decisão humana"
					report.Preexisting = []core.Preexisting{problem}
					report.Findings = []string{"[PREEXISTENTE] " + problem.Problem}
					report.FindingDetails = []core.Finding{{ID: "export-client", Title: problem.Problem, Criterion: "A exportação identifica o cliente", Reproduce: problem.Reproduce, Kind: "preexisting", State: "pending_decision", Discovery: "late_discovery"}}
				}
			}}
			e.Runner = r
			for d.Stage != core.Review {
				step(t, e, d, a)
			}
			candidate, iteration := d.CandidateSHA, d.Iteration
			step(t, e, d, a)
			if d.Status != core.PreexistingPending || d.Stage != core.Review || core.Column(*d) != "review" || d.Preexisting == nil || d.Preexisting.Stage != core.Review || len(d.Preexisting.Items) != 1 || len(d.Preexisting.Items[0].Checks) != 0 {
				t.Fatalf("review did not wait for a scoped human decision: %+v", d)
			}
			if d.TestedSHA != candidate || d.ReviewedSHA != "" || d.Iteration != iteration || pub.calls != 0 {
				t.Fatal("a material preexisting stop approved the delivery or spent a cycle")
			}
			runs, err := e.Store.Runs(d.ID)
			if err != nil {
				t.Fatal(err)
			}
			preserved := false
			for _, run := range runs {
				if run.Stage == core.Review && run.Report != nil && len(run.Report.Preexisting) == 1 && len(run.Report.FindingDetails) == 1 {
					preserved = run.Report.FindingDetails[0].State == "pending_decision" && run.InputSHA == candidate
				}
			}
			if !preserved {
				t.Fatal("stopped review lost the finding or its candidate")
			}
			decided, err := e.DecidePreexisting(d.ID, []string{choice}, "Decisão sobre a exportação adjacente", "Ana")
			if err != nil {
				t.Fatal(err)
			}
			*d = decided
			if d.Status != "queued" || d.CandidateSHA != candidate || d.ReviewedSHA != "" || pub.calls != 0 {
				t.Fatal("human choice approved or changed the delivery")
			}
			if choice == core.PreexistingIgnore {
				if d.Stage != core.Review || d.Iteration != iteration || d.TestedSHA != candidate {
					t.Fatalf("ignore did not resume review: %+v", d)
				}
			} else {
				if d.Stage != core.Development || d.Iteration != iteration+1 || d.TestedSHA != "" || len(d.Feedback) != 1 || !strings.Contains(d.Feedback[0], problem.Problem) {
					t.Fatalf("resolve did not require development and fresh tests: %+v", d)
				}
				step(t, e, d, a)
				if !strings.Contains(f.prompts[core.Development], "A RESOLVER NESTA DEMANDA") || !strings.Contains(f.prompts[core.Development], problem.Problem) {
					t.Fatal("resolved problem did not become part of the request")
				}
				step(t, e, d, a)
			}
			step(t, e, d, a)
			if d.Stage != core.Publish || d.TestedSHA != d.CandidateSHA || d.ReviewedSHA != d.CandidateSHA || reviews != 2 {
				t.Fatal("the decision bypassed independent approval")
			}
			wantGates := 1
			if choice == core.PreexistingResolve {
				wantGates = 2
			}
			if len(r.checked) != wantGates {
				t.Fatalf("official gates changed: got %d, want %d", len(r.checked), wantGates)
			}
			step(t, e, d, a)
			if pub.calls != 1 || d.Status != "pr_open" {
				t.Fatal("reviewed delivery did not publish")
			}
		})
	}
}

func TestReviewCannotSendKnownRegressionToPreexistingDecision(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	finding := core.Finding{ID: "regression", Title: "A mudança perdeu o cliente", Criterion: "Preservar o cliente", Reproduce: "Salvar venda e exportar", Kind: "defect", State: "open", Discovery: "regression"}
	e.Runner = &teamRunner{fakeRunner: f, report: func(stage core.Stage, report *core.Report) {
		if stage != core.Review {
			return
		}
		finding.Kind, finding.State, finding.Justification = "preexisting", "pending_decision", "O arquivo da exportação não foi alterado"
		report.Verdict = "blocked"
		report.FindingDetails = []core.Finding{finding}
		report.Preexisting = []core.Preexisting{{Problem: finding.Title, Where: "Exportação", Reproduce: finding.Reproduce, Impact: "A exportação perde o cliente"}}
	}}
	for d.Stage != core.Review {
		step(t, e, d, a)
	}
	d.FindingsLedger = []core.Finding{finding}
	if err := e.Step(context.Background(), d, stageAgent(a, core.Review)); err == nil || !strings.Contains(err.Error(), "é defeito conhecido") {
		t.Fatal("known regression accepted as preexisting", err)
	}
	if d.Status == core.PreexistingPending || d.Preexisting != nil || d.ReviewedSHA != "" || pub.calls != 0 || d.FindingsLedger[0].Kind != "defect" {
		t.Fatal("rejected reclassification changed the decision or approval")
	}
}
