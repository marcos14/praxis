package forge

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestBodyDistinguishesExecutedAndReusedChecks(t *testing.T) {
	d := core.Demand{CandidateSHA: "candidate"}
	r := core.Run{Stage: core.Testing, Status: "passed", OutputSHA: "candidate", GateReuse: &core.GateReuseResult{Status: "reused", Reason: "same hermetic round"}, Checks: []core.CheckResult{
		{Name: "build", Passed: true, Reused: &core.ReusedCheck{RunID: "origin", CandidateSHA: "candidate", FinishedAt: "2026-12-13T00:00:00Z"}},
		{Name: "unit", Passed: true},
	}}
	b := Body(d, []core.Run{r})
	for _, s := range []string{"por reuso da rodada completa", "origem origin, commit candidate", "PASSOU, executada nesta rodada", "same hermetic round"} {
		if !strings.Contains(b, s) {
			t.Fatal("missing provenance", s, b)
		}
	}
}
