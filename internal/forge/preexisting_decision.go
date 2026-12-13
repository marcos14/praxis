package forge

import (
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// Keep the exception notice before the request: provider truncation must not
// present a passing delivery while hiding the human decisions it depends on.
func decisionApplicationsSection(d core.Demand, runs []core.Run) string {
	var entries []string
	seen := map[string]bool{}
	total := 0
	for _, r := range runs {
		if r.Status != "passed" || r.OutputSHA != d.CandidateSHA || (r.Stage != core.Testing && r.Stage != core.Review) {
			continue
		}
		for _, c := range r.Checks {
			for _, a := range c.DecisionApplications {
				key := fmt.Sprintf("%s/%d/%s/%s", a.DecisionID, a.Revision, c.Name, a.CaseID)
				if seen[key] {
					continue
				}
				seen[key] = true
				total++
				if len(entries) == 3 {
					continue
				}
				target := "caso " + a.CaseID + ", assinatura " + a.Signature
				if a.WholeCheck {
					target = "verificação inteira sem granularidade; não há identificação de casos individuais"
				}
				scope := "somente esta demanda"
				if a.Scope == "product" {
					scope = "produto e tipo autorizados"
				}
				line := fmt.Sprintf("- %s: %s. Decisão %s v%d, por %s, até %s; alcance: %s. Evidência: execução %s. Motivo: %s", c.Name, target, a.DecisionID, a.Revision, a.By, a.ExpiresAt, scope, r.ID, a.Reason)
				entries = append(entries, cut(strings.Join(strings.Fields(line), " "), 430))
			}
		}
	}
	if total == 0 {
		return ""
	}
	b := fmt.Sprintf("Decisões humanas sobre falhas observadas (%d)\n\nOs testes executaram; as falhas originais permanecem nas evidências. A aceitação depende das decisões delimitadas, não representa aprovação desses casos. Detalhes e validade atual na demanda %s.\n", total, d.ID)
	b += strings.Join(entries, "\n")
	if total > len(entries) {
		b += fmt.Sprintf("\nMais %d aplicações registradas na demanda.", total-len(entries))
	}
	return b + "\n\n"
}
