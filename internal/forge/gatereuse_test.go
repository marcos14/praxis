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

// A check testing took from the result of the commit (decision 93) says where it ran; one that
// failed and a decision accepted keeps saying so.
func TestBodyNamesTheResultOfTheCommitReused(t *testing.T) {
	d := core.Demand{CandidateSHA: "candidate"}
	accepted := true
	r := core.Run{Stage: core.Testing, Status: "passed", OutputSHA: "candidate", Checks: []core.CheckResult{
		{Name: "unit", Passed: true, Reused: &core.ReusedCheck{RunID: "dev1", CandidateSHA: "candidate", FinishedAt: "2026-12-20T10:00:00Z", Trigger: core.TriggerDevelopment}},
		{Name: "web", EffectivePassed: &accepted, DecisionApplications: []core.DecisionApplication{{DecisionID: "x"}}, Reused: &core.ReusedCheck{RunID: "dev1", CandidateSHA: "candidate", FinishedAt: "2026-12-20T10:00:00Z", Trigger: core.TriggerDevelopment}},
		{Name: "lint", Passed: true, Skipped: true},
	}}
	b := Body(d, []core.Run{r})
	for _, s := range []string{"unit: PASSOU por reuso do resultado do commit; origem dev1 (fim do desenvolvimento), commit candidate", "web: FALHOU, com decisão humana exata registrada; observação original preservada; aceita no alcance das decisões abaixo; por reuso do resultado do commit, origem dev1", "lint: não se aplica"} {
		if !strings.Contains(b, s) {
			t.Fatal("missing", s, b)
		}
	}
	if strings.Contains(b, "rodada completa") {
		t.Fatal(b)
	}
}
