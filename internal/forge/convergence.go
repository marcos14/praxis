package forge

import (
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

// convergenceSection is what the rule of what returns a demand (decision 92) leaves for whoever
// merges: the findings that returned the demand and were corrected, each with the criterion it
// violated (or the regression, or the line of the risk), and the observations, which did not return
// it and were not corrected in it; the possible regressions outside the known use of the product
// apart. The text comes from the agents: it is masked like the rest of what the controller writes.
func convergenceSection(d core.Demand) string {
	if !d.Convergence {
		return ""
	}
	items := core.AcceptanceItems(d)
	fixed := []string{}
	for _, f := range d.FindingsLedger {
		if f.Kind == "defect" && f.State == "confirmed" && f.Basis != "" {
			fixed = append(fixed, fmt.Sprintf("%s: %s. %s.", f.ID, clipText(f.Title, 300), core.GroundText(items, f)))
		}
	}
	observations, outside := core.Observations(d.FindingsLedger)
	if len(fixed)+len(observations)+len(outside) == 0 {
		return ""
	}
	b := ""
	write := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		b += "\n\n" + title + "\n"
		for i, l := range lines {
			if i == 30 {
				b += fmt.Sprintf("\n- (mais %d; a lista completa está no painel da demanda)", len(lines)-i)
				break
			}
			b += "\n- " + l
		}
	}
	write("Achados que devolveram a demanda e foram corrigidos", fixed)
	write("Observações registradas (não devolveram a demanda e não foram corrigidas nela)", observationLines(observations))
	write(core.OutsideUsageTitle+" (registradas, não devolveram a demanda)", observationLines(outside))
	return security.Redact(b)
}

func observationLines(list []core.Finding) []string {
	lines := []string{}
	for _, f := range list {
		line := f.ID + ": " + clipText(f.Title, 300)
		if r := clipText(f.Reproduce, 400); r != "" {
			line += ". Como reproduzir: " + r
		}
		if f.DemotedNote != "" {
			line += ". Registrada pelo controlador: " + clipText(f.DemotedNote, 300)
		} else if j := clipText(f.Justification, 300); j != "" {
			line += ". " + j
		}
		lines = append(lines, line)
	}
	return lines
}

func clipText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
