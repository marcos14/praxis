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

// The contract of the analysis (decision 99) with real containers, the adapter of this tree and the
// fake CLIs of the test image: the analysis of a fix declares a rule change, a criterion the platform
// cannot verify and a question; the demand stops once; one answer (one question changed, the rest by
// the recommended answers) sends it on; nothing stops it after; the premise of development reaches
// testing, review and the PR/MR.
func TestDockerContract(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, pub := fixture(t)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	d.Kind = core.Bug
	d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
	d.Acceptance = "- A soma aceita negativos.\n- A soma de 2 e 3 é 5."
	d.Description += ". A soma de dois números aceita negativos. [contrato]"
	qa, rv := a, a
	qa.ID, qa.Harness, qa.AuthMode = "independent-tester", "codex", "api_key"
	rv.ID = "independent-reviewer"
	for _, x := range []core.Agent{a, qa, rv} {
		e.Store.Put("agent", x.ID, x)
	}
	steps := func() error {
		var err error
		for i := 0; i < 12 && d.Status != "pr_open" && d.Status != core.AwaitingApproval && d.Status != "failed" && !strings.HasSuffix(d.Status, "_pending") && d.Status != core.RuleBlocked && err == nil; i++ {
			agent := map[core.Stage]core.Agent{core.Analysis: a, core.Development: a, core.Testing: qa, core.Review: rv, core.Publish: a}[d.Stage]
			if d.Status == "queued" {
				d.Status = "running"
			}
			err = e.Step(context.Background(), d, agent)
			e.Store.Put("demand", d.ID, d)
		}
		return err
	}
	dump := func() string {
		b := ""
		for _, r := range stageRuns(t, e, d) {
			b += string(r.Stage) + " " + r.Status + " " + r.Error + "\n"
		}
		return b
	}
	if err := steps(); err != nil || !core.ContractWaiting(*d) {
		t.Fatalf("%v %s %s\n%s", err, d.Status, d.Error, dump())
	}
	kinds := []string{}
	for _, q := range d.Contract.Questions {
		kinds = append(kinds, q.Kind)
	}
	if strings.Join(kinds, ",") != "rule,unverifiable,question" {
		t.Fatalf("%v %+v", kinds, d.Contract)
	}
	got, err := e.AnswerContract(d.ID, []core.ContractAnswer{{ID: "Q3", Option: "parenteses", Text: "O financeiro prefere parênteses."}}, true, "Pessoa de teste")
	if err != nil || got.Stage != core.Development {
		t.Fatalf("%v %+v", err, got.Contract)
	}
	*d = got
	if err := steps(); err != nil || d.Status != "pr_open" || pub.calls != 1 {
		t.Fatalf("%v %s %s\n%s", err, d.Status, d.Error, dump())
	}
	if stops := stopEvents(t, e, d.ID); len(stops) != 1 {
		t.Fatalf("stops: %v\n%s", stops, dump())
	}
	body := forge.Body(*d, stageRuns(t, e, d))
	for _, want := range []string{"## Premissas e respostas da análise", "Q3 · Dúvida da análise", "Pessoa de teste, trocou a recomendada", "Assumido depois da análise", "PD1 (ciclo 1): O zero sai sem sinal", "mudança de regra já aceita no contrato da análise"} {
		if !strings.Contains(body, want) {
			t.Fatalf("%q missing:\n%s", want, body)
		}
	}
	if !d.HumanCheck || len(core.AcceptedUnverifiable(*d)) != 1 {
		t.Fatalf("human check: %+v", d.Unverifiable)
	}
}
