package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// The official checks once per commit (decision 93), with real containers, the adapter of this tree
// and the fake CLIs of the test image. A check that fails after development returns the demand
// without starting a tester, and the development that comes back (in its conversation) receives the
// end of the output; a tester that changes nothing reuses the result of the commit, which the PR says;
// a tester that writes a test makes the checks run again.
func TestDockerCommitChecks(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for _, c := range []struct{ name, marker string }{
		{"falha-apos-desenvolvimento", "[verificacao-falha-primeiro]"},
		{"testador-sem-teste", "[testador-sem-teste]"},
		{"testador-grava-teste", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, d, a, _, pub := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			d.Description += ". A soma de dois números. " + c.marker
			qa, rv := a, a
			qa.ID, rv.ID = "independent-tester", "independent-reviewer"
			for _, x := range []core.Agent{a, qa, rv} {
				e.Store.Put("agent", x.ID, x)
			}
			var stepErr error
			for i := 0; i < 10 && d.Status != "pr_open" && stepErr == nil; i++ {
				agent := map[core.Stage]core.Agent{core.Analysis: a, core.Development: a, core.Testing: qa, core.Review: rv, core.Publish: a}[d.Stage]
				stepErr = e.Step(context.Background(), d, agent)
				e.Store.Put("demand", d.ID, d)
			}
			runs := stageRuns(t, e, d)
			dump := func() string {
				b := ""
				for _, r := range runs {
					b += string(r.Stage) + " " + r.Status + " " + r.Error + " " + core.JSON(r.CommitChecks) + "\n"
				}
				return b + core.JSON(d.CommitResults)
			}
			if stepErr != nil || d.Status != "pr_open" || pub.calls != 1 {
				t.Fatalf("%v %s %s\n%s", stepErr, d.Status, d.Error, dump())
			}
			order := []string{}
			var testing core.Run
			for _, r := range runs {
				if r.Stage == core.Analysis || r.Stage == core.Development || r.Stage == core.Testing || r.Stage == core.Review {
					order = append(order, string(r.Stage)+":"+r.Status)
				}
				if r.Stage == core.Testing {
					testing = r
				}
			}
			body := forge.Body(*d, runs)
			switch c.name {
			case "falha-apos-desenvolvimento":
				want := "analysis:passed development:changes_requested development:passed testing:passed review:passed"
				if strings.Join(order, " ") != want || d.Iteration != 2 {
					t.Fatalf("%s\n%s", strings.Join(order, " "), dump())
				}
				var first, second core.Run
				for _, r := range runs {
					if r.Stage == core.Development && first.ID == "" {
						first = r
					} else if r.Stage == core.Development {
						second = r
					}
				}
				if first.CommitChecks == nil || first.CommitChecks.Rounds[0].Outcome != core.RoundFunctional || second.CommitChecks.Rounds[0].Outcome != core.RoundPassed || second.Session == nil || second.Session.Mode != core.SessionResumed {
					t.Fatal(dump())
				}
				prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", second.ID, "input", "prompt.txt"))
				if p := string(prompt); !strings.HasPrefix(p, "VOLTA À DEMANDA") || !strings.Contains(p, "RESULTADOS ESTRUTURADOS DAS VERIFICAÇÕES") || !strings.Contains(p, `"output_tail":"`) {
					t.Fatal(p)
				}
			case "testador-sem-teste":
				if len(testing.Checks) != 1 || testing.Checks[0].Reused == nil || testing.Checks[0].Reused.Trigger != core.TriggerDevelopment || !testing.CommitChecks.Rounds[0].Reused || !strings.Contains(body, "Unit: PASSOU por reuso do resultado do commit; origem ") {
					t.Fatalf("%s\n%s", dump(), body)
				}
				if activity := activityText(t, e, testing.ID); !strings.Contains(activity, "cat /input/verificacoes.json") {
					t.Fatal(activity)
				}
			case "testador-grava-teste":
				if len(testing.Checks) != 1 || testing.Checks[0].Reused != nil || testing.CommitChecks.Rounds[0].Trigger != core.TriggerTestingEnd || testing.CommitChecks.Rounds[0].Outcome != core.RoundPassed || !strings.Contains(body, "Unit: PASSOU, executada nesta rodada") || len(d.CommitResults) != 2 {
					t.Fatalf("%s\n%s", dump(), body)
				}
			}
		})
	}
}
