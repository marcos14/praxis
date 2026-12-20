package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// The rule of what returns a demand (decision 92), with real containers, the adapter of this tree
// and the fake CLIs of the test image, which deliver the fields of the ground as the strict schema
// asks them. A finding without a ground is corrected in the session of the tester; a mixed report
// returns the demand with only what violates a criterion, and the PR lists the observation; a
// regression returns it only in the known use of the product; a tester that insists loses the
// entry to the refusal.
func TestDockerConvergenceRule(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for _, c := range []struct{ name, marker, tester string }{
		{"sem-base", "[achado-sem-base]", "claude"},
		{"misto", "[achado-misto]", "codex"},
		{"regressao-fora-do-uso", "[regressao]", "codex"},
		{"regressao-no-uso", "[regressao-uso]", "claude"},
		{"insiste", "[achado-sem-base-insiste]", "codex"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, d, a, _, pub := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			d.Acceptance = "- A soma aceita negativos.\n- A soma de 2 e 3 é 5."
			d.Description += ". A soma de dois números aceita negativos. " + c.marker
			mode := map[string]string{"claude": "claude_oauth", "codex": "api_key"}
			qa, rv := a, a
			qa.ID, qa.Harness, qa.AuthMode = "independent-tester", c.tester, mode[c.tester]
			rv.ID = "independent-reviewer"
			for _, x := range []core.Agent{a, qa, rv} {
				e.Store.Put("agent", x.ID, x)
			}
			var stepErr error
			for i := 0; i < 12 && d.Status != "pr_open" && stepErr == nil; i++ {
				agent := map[core.Stage]core.Agent{core.Analysis: a, core.Development: a, core.Testing: qa, core.Review: rv, core.Publish: a}[d.Stage]
				stepErr = e.Step(context.Background(), d, agent)
				e.Store.Put("demand", d.ID, d)
			}
			runs := stageRuns(t, e, d)
			dump := func() string {
				b := ""
				for _, r := range runs {
					b += string(r.Stage) + " " + r.Status + " " + r.Error + " " + core.JSON(r.Convergence) + "\n"
				}
				return b + core.JSON(d.FindingsLedger)
			}
			if c.name == "insiste" {
				var refusal *runner.ReportRefusal
				last := runs[len(runs)-1]
				if !errors.As(stepErr, &refusal) || !strings.Contains(stepErr.Error(), "regra de convergência") || last.Lost != core.LostRefused || len(last.Repairs) != runner.MaxRepairs || last.Convergence == nil || last.Convergence.Refused == "" {
					t.Fatalf("%v\n%s", stepErr, dump())
				}
				return
			}
			if stepErr != nil || d.Status != "pr_open" || pub.calls != 1 {
				t.Fatalf("%v %s %s\n%s", stepErr, d.Status, d.Error, dump())
			}
			body := forge.Body(*d, runs)
			testing := []core.Run{}
			for _, r := range runs {
				if r.Stage == core.Testing {
					testing = append(testing, r)
				}
			}
			switch c.name {
			case "sem-base":
				// Corrected in the session: one testing entry, approved, the finding an observation.
				if len(testing) != 1 || len(testing[0].Repairs) != 1 || testing[0].Repairs[0].Result != "corrected" || !strings.Contains(testing[0].Repairs[0].Refusal, "“SB-01”") || !strings.Contains(body, "Observações registradas (não devolveram a demanda e não foram corrigidas nela)\n\n- SB-01") {
					t.Fatalf("%s\n%s", dump(), body)
				}
			case "misto":
				if len(testing) != 2 || testing[0].Convergence.Blocking[core.BasisCriterion] != 1 || testing[0].Convergence.Demoted[core.DemotedNoBasis] != 1 {
					t.Fatal(dump())
				}
				// The development of the second cycle received only MIX-01, with its criterion, and
				// MIX-02 as out of the scope of the demand.
				var dev core.Run
				for _, r := range runs {
					if r.Stage == core.Development && r.Iteration == 2 {
						dev = r
					}
				}
				prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", dev.ID, "input", "prompt.txt"))
				p := string(prompt)
				i, j := strings.Index(p, "CORREÇÕES SOLICITADAS"), strings.Index(p, "OBSERVAÇÕES REGISTRADAS (fora do escopo desta demanda: não corrija)")
				if i < 0 || j < 0 || !strings.Contains(p[i:], "viola o critério CA1: “A soma aceita negativos.”") || strings.Contains(p[i:j], "MIX-02") || !strings.Contains(p[j:], "MIX-02") {
					t.Fatalf("%s\n%s", dump(), p)
				}
				for _, want := range []string{"Achados que devolveram a demanda e foram corrigidos\n\n- MIX-01: Soma de negativos. viola o critério CA1", "Observações registradas (não devolveram a demanda e não foram corrigidas nela)\n\n- MIX-02: Soma com texto"} {
					if !strings.Contains(body, want) {
						t.Fatalf("without %q:\n%s", want, body)
					}
				}
			case "regressao-fora-do-uso":
				if len(testing) != 1 || !strings.Contains(body, core.OutsideUsageTitle+" (registradas, não devolveram a demanda)\n\n- REG-01") {
					t.Fatalf("%s\n%s", dump(), body)
				}
			case "regressao-no-uso":
				if len(testing) != 2 || testing[0].Status != "changes_requested" || testing[0].Convergence.Blocking[core.BasisRegression] != 1 || !strings.Contains(body, "- REG-01: Soma de negativos. regressão causada pela mudança") {
					t.Fatalf("%s\n%s", dump(), body)
				}
			}
		})
	}
}
