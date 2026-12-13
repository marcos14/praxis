package forge

import (
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// The PR carries observations, including incomplete runs and failed retry attempts.
// Identity metadata does not grant an exception to the acceptance policy.
func caseResultsSection(result *core.CaseResults, runID string) string {
	if result == nil {
		return ""
	}
	state := map[string]string{"complete": "completo", "incomplete": "incompleto", "indeterminate": "indeterminado"}[result.State]
	if state == "" {
		state = "indeterminado"
	}
	counts := map[string]int{}
	flaky, interrupted := 0, 0
	for _, c := range result.Cases {
		counts[c.Status]++
		if c.Flaky {
			flaky++
		}
		if !c.DurationComplete {
			interrupted++
		}
	}
	if result.Total > 0 {
		counts["passed"], counts["failed"], counts["not_run"] = result.Counts.Passed, result.Counts.Failed, result.Counts.NotRun
	}
	b := fmt.Sprintf("\n    Casos: %d passaram, %d falharam, %d não executados; resultado %s.", counts["passed"], counts["failed"], counts["not_run"], state)
	if len(result.Cases) == 0 && result.Total == 0 {
		b += " Nenhum caso individual identificado."
	}
	if result.Truncated {
		b += fmt.Sprintf(" Amostra de %d de %d casos; os totais abrangem todos os casos registrados.", len(result.Cases), result.Total)
	}
	scope := ""
	if result.Truncated {
		scope = " na amostra"
	}
	if flaky > 0 {
		b += fmt.Sprintf(" %d instáveis entre tentativas%s.", flaky, scope)
	}
	if interrupted > 0 {
		b += fmt.Sprintf(" %d com medição incompleta%s.", interrupted, scope)
	}
	if result.Reason != "" {
		b += " " + cut(strings.Join(strings.Fields(result.Reason), " "), 180)
	}
	if result.Adapter != "" {
		b += " Ferramenta: " + firstLine(result.Adapter+" "+result.ToolVersion) + "."
	}
	if !result.Comparable && !result.Truncated {
		b += " Identificação insuficiente para comparação automática."
	}
	// Keep the first relevant cases, prioritizing failures, without flooding the
	// provider's bounded description. The complete set remains in the recorded run.
	relevant := []core.CaseResult{}
	for _, status := range []string{"failed", "not_run", "passed"} {
		for _, c := range result.Cases {
			if c.Status == status && (status != "passed" || c.Flaky) {
				relevant = append(relevant, c)
			}
		}
	}
	for i, c := range relevant {
		if i == 3 {
			b += fmt.Sprintf("\n    Mais %d casos com falha, sem execução ou instáveis no painel.", len(relevant)-i)
			break
		}
		status := map[string]string{"passed": "passou", "failed": "falhou", "not_run": "não executado"}[c.Status]
		b += "\n    - " + cut(strings.Join(strings.Fields(c.Name), " "), 100) + ": " + status
		if c.ExpectedFailure {
			b += " (falha esperada pelo teste)"
		}
		if c.Flaky {
			b += "; instável entre tentativas"
		}
		if len(c.Attempts) > 0 {
			b += fmt.Sprintf("; %d tentativa(s)", len(c.Attempts))
		}
		b += fmt.Sprintf("; %.1f s", float64(c.DurationMS)/1000)
		if !c.DurationComplete {
			b += " (medição incompleta)"
		}
	}
	if runID != "" {
		b += "\n    Casos, identificação e evidências: execução " + firstLine(runID) + " no painel (acesso autenticado)."
	}
	return b
}
