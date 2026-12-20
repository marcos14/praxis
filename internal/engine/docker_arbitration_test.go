package engine

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// The arbitration of a finding (decision 98) and the cost ceiling (decision 97), with real containers,
// the adapter of this tree and the fake CLIs of the test image. The tester returns the demand by CA1
// with a new finding per entry ([qa-volta-sempre]); at the third return an account of the role
// coordination arbitrates in a container that only reads, and the demand reaches its PR.
func TestDockerArbitration(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for _, c := range []struct{ name, marker, tester, choice string }{
		{"derruba-outro-harness", "[qa-volta-sempre] [arbitro-derruba]", "codex", "outro harness"},
		{"mantem-mesmo-harness", "[qa-volta-sempre]", "claude", "outra conta do mesmo harness"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, d, a, _, pub := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			d.Acceptance = "- A soma aceita negativos.\n- A soma de 2 e 3 é 5."
			d.Description += ". A soma de dois números aceita negativos. " + c.marker
			mode := map[string]string{"claude": "claude_oauth", "codex": "api_key"}
			qa, rv, arb := a, a, a
			qa.ID, qa.Harness, qa.AuthMode = "independent-tester", c.tester, mode[c.tester]
			rv.ID = "independent-reviewer"
			arb.ID, arb.Name, arb.Roles = "conta-arbitro", "Conta árbitro", []core.Stage{core.Coordination}
			for _, x := range []core.Agent{a, qa, rv, arb} {
				e.Store.Put("agent", x.ID, x)
			}
			var stepErr error
			for i := 0; i < 20 && d.Status != "pr_open" && stepErr == nil; i++ {
				agent := map[core.Stage]core.Agent{core.Analysis: a, core.Development: a, core.Testing: qa, core.Review: rv, core.Publish: a}[d.Stage]
				stepErr = e.Step(context.Background(), d, agent)
				e.Store.Put("demand", d.ID, d)
			}
			runs := stageRuns(t, e, d)
			dump := func() string {
				b := ""
				for _, r := range runs {
					b += string(r.Stage) + " " + r.Status + " " + r.Error + "\n"
				}
				return b + core.JSON(d.Arbitrations)
			}
			if stepErr != nil || d.Status != "pr_open" || pub.calls != 1 || len(d.Arbitrations) != 1 {
				t.Fatalf("%v %s %s\n%s", stepErr, d.Status, d.Error, dump())
			}
			x := d.Arbitrations[0]
			want := map[bool]string{true: core.ArbOverturned, false: core.ArbUpheld}[strings.Contains(c.marker, "derruba")]
			if x.Result != want || x.FindingID != "VS-03" || x.CriterionID != "CA1" || x.ArbiterAgent != arb.ID || x.Choice != c.choice || x.FinderHarness != c.tester || x.DurationMS <= 0 {
				t.Fatalf("%+v\n%s", x, dump())
			}
			var arbRun core.Run
			if e.Store.Get("run", x.ArbiterRun, &arbRun) != nil || arbRun.Status != "passed" || arbRun.Stage != core.Coordination || arbRun.Report == nil || arbRun.Report.Arbitration == nil {
				t.Fatalf("%+v", arbRun)
			}
			testing := 0
			for _, r := range runs {
				if r.Stage == core.Testing {
					testing++
				}
			}
			body := forge.Body(*d, runs)
			if !strings.Contains(body, "## Arbitragens de achados (decididas sem uma pessoa)") || !strings.Contains(body, "A1 (terceira devolução pelo mesmo critério, critério CA1, achado VS-03") {
				t.Fatal(body)
			}
			if want == core.ArbOverturned {
				// Three returns, then the testing again without a cycle: the finding an observation.
				if d.Iteration != 3 || testing != 4 || !strings.Contains(body, "achado derrubado por arbitragem") {
					t.Fatalf("%d %d\n%s", d.Iteration, testing, dump())
				}
				return
			}
			// Upheld: development received what is missing, one more cycle.
			if d.Iteration != 4 || testing != 4 || d.Autonomy != nil && len(d.Autonomy.Decisions) != 0 {
				t.Fatalf("%d %d %+v\n%s", d.Iteration, testing, d.Autonomy, dump())
			}
		})
	}
}

// The cost ceiling with real containers: the tester keeps returning the demand, which stops at the
// ceiling of cycles with the cause cost; a person extends it with a guidance and the demand reaches its
// PR.
func TestDockerCostCeiling(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, pub := fixture(t)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	withSettings(t, e, func(s *core.Settings) { s.Arbitration = "off" })
	d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
	d.Product.MaxIterations, d.Product.CostCycles = 1, 3
	d.Acceptance = "- A soma aceita negativos.\n- A soma de 2 e 3 é 5."
	d.Description += ". A soma de dois números aceita negativos. [qa-volta-sempre]"
	qa, rv := a, a
	qa.ID, qa.Harness, qa.AuthMode = "independent-tester", "codex", "api_key"
	rv.ID = "independent-reviewer"
	for _, x := range []core.Agent{a, qa, rv} {
		e.Store.Put("agent", x.ID, x)
	}
	steps := func() error {
		var err error
		for i := 0; i < 20 && d.Status != "pr_open" && d.Status != "failed" && err == nil; i++ {
			agent := map[core.Stage]core.Agent{core.Analysis: a, core.Development: a, core.Testing: qa, core.Review: rv, core.Publish: a}[d.Stage]
			err = e.Step(context.Background(), d, agent)
			e.Store.Put("demand", d.ID, d)
		}
		return err
	}
	if err := steps(); err != nil {
		t.Fatal(err)
	}
	if !core.CostStopped(*d) || d.Iteration != 3 || d.Cost.Reached != core.CostReachedCycles || len(d.Cost.CycleLines) != 3 || !strings.Contains(d.Cost.CycleLines[2], "Testes (Test agent, codex) devolveu pelo(s) critério(s) CA1: VS-03") {
		t.Fatalf("%s %d %+v", d.Status, d.Iteration, d.Cost)
	}
	stops := eventsOf(t, e, d.ID, "cycle_limit")
	if len(stops) != 1 || core.StopCause(stops[0].Kind, stops[0].Message, true) != core.CauseCost {
		t.Fatalf("%+v", stops)
	}
	got, err := e.ExtendCost(d.ID, 2, 0, "Aceite a leitura do critério como está escrita.", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	*d = got
	if err = steps(); err != nil || d.Status != "pr_open" || pub.calls != 1 || d.Iteration != 4 || d.Product.CostCycles != 5 {
		t.Fatalf("%v %s %s %d", err, d.Status, d.Error, d.Iteration)
	}
}
