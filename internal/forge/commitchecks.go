package forge

import "github.com/marcos14/praxis/internal/core"

// commitReuse is the result of a check that testing took from the result of the commit (decision 93)
// instead of running it again: where it ran, when and on which commit. result is what the check
// says by itself (a failure accepted by a decision keeps saying so).
func commitReuse(ch core.CheckResult, result string) string {
	origin := "origem " + ch.Reused.RunID + " (" + core.TriggerNames[ch.Reused.Trigger] + "), commit " + ch.Reused.CandidateSHA + ", concluída em " + ch.Reused.FinishedAt
	if ch.Passed && !ch.Waived && len(ch.DecisionApplications) == 0 {
		return "PASSOU por reuso do resultado do commit; " + origin
	}
	return result + "; por reuso do resultado do commit, " + origin
}
