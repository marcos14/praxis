package forge

import (
	"fmt"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestPRExactDecisionsKeepObservedFailureAndSurviveProviderLimit(t *testing.T) {
	effective := true
	d := core.Demand{ID: "demand", CandidateSHA: "candidate", Description: strings.Repeat("Descrição extensa com acentos.\n", 500)}
	c := core.CheckResult{Name: "Navegação", Passed: false, EffectivePassed: &effective, DecisionApplications: []core.DecisionApplication{
		{DecisionID: "decision-A", Revision: 2, Action: core.PreexistingIgnore, CaseID: "case-A", Signature: "signature-A", By: "Ana", ExpiresAt: "2026-12-20T15:00:00Z", Scope: "product", Reason: "Correção do caso acompanhada no trabalho externo."},
	}}
	runs := []core.Run{{ID: "evidence-run", Stage: core.Testing, Status: "passed", OutputSHA: d.CandidateSHA, Checks: []core.CheckResult{c}}}
	full := Body(d, runs)
	for _, want := range []string{"falhas observadas (1)", "Navegação: FALHOU, com decisão humana exata", "case-A, assinatura signature-A", "decision-A v2, por Ana", "até 2026-12-20T15:00:00Z", "alcance: produto e tipo autorizados", "execução evidence-run", "Correção do caso acompanhada"} {
		if !strings.Contains(full, want) {
			t.Fatalf("missing %q in %s", want, full)
		}
	}
	if strings.Contains(full, "Navegação: PASSOU") || c.Passed {
		t.Fatal("effective acceptance hid or mutated the observed failure")
	}
	short := body(d, runs, azureDescription)
	if len([]rune(short)) > azureDescription || !strings.HasSuffix(short, footer) || !strings.Contains(short, "Decisões humanas sobre falhas observadas") || !strings.Contains(short, "decision-A v2") {
		t.Fatal("provider truncation hid the exception or exceeded its budget", short)
	}
	effective = false
	if text := Body(d, runs); !strings.Contains(text, "ainda bloqueante") {
		t.Fatal("unaccepted exception was described as accepted", text)
	}
}

func TestPRExactDecisionsBoundSummaryAndExcludeOtherCommits(t *testing.T) {
	d := core.Demand{ID: "demand", CandidateSHA: "candidate"}
	c := core.CheckResult{Name: "Integração"}
	for i := 0; i < 6; i++ {
		c.DecisionApplications = append(c.DecisionApplications, core.DecisionApplication{DecisionID: fmt.Sprint("decision-", i), Revision: 1, WholeCheck: true, By: "Ana", Reason: strings.Repeat("motivo ", 300)})
	}
	r := core.Run{ID: "run", Stage: core.Testing, Status: "passed", OutputSHA: "candidate", Checks: []core.CheckResult{c}}
	duplicate := r
	duplicate.ID, duplicate.Stage = "review", core.Review
	text := decisionApplicationsSection(d, []core.Run{r, duplicate})
	if !strings.Contains(text, "falhas observadas (6)") || !strings.Contains(text, "Mais 3 aplicações") || !strings.Contains(text, "sem granularidade") || len([]rune(text)) > 1800 {
		t.Fatal("summary is unbounded or invents case granularity", text)
	}
	r.OutputSHA = "old"
	if got := decisionApplicationsSection(d, []core.Run{r}); got != "" {
		t.Fatal("other candidate was included", got)
	}
}

func TestPRResolveIntentNeedsRecordedEvidence(t *testing.T) {
	d := core.Demand{Preexisting: &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "Falha anterior"}, Decision: core.PreexistingResolve, DecisionIDs: []string{"decision"}}}}}
	if text := preexistingSection(d); !strings.Contains(text, "ainda sem comprovação") || strings.Contains(text, "comprovação na execução") {
		t.Fatal(text)
	}
	d.Preexisting.Items[0].Resolution = &core.PreexistingResolution{DecisionID: "decision", Evidence: core.IncidentEvidence{RunID: "run", CommitSHA: "sha"}}
	if text := preexistingSection(d); !strings.Contains(text, "comprovação na execução run, commit sha") || strings.Contains(text, "ainda sem comprovação") {
		t.Fatal(text)
	}
}
