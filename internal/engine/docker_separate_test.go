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

// A problem older than the demand treated without a person (decision 95), with real containers, the
// adapter of this tree and the fake CLIs of the test image, the tester on each harness. The first
// demand ([anterior] [anterior-para]): the tester finds the screen of reports that does not open, writes
// the reproduction in a file of the output and stops for it; asked in its session, it goes on; the
// controller opens the follow-up card on hold, which no agent takes, and the PR/MR carries the section;
// its review ([anterior-homologa]) declares the same problem again, with the place in other words and
// the identifier P1, and it is a confirmation, not another card. The second demand of the product ([anterior-criterio]) finds the same problem, which keeps CA2 from
// being proved: its tester reads the open cards of the product (input/acompanhamento.json), writes the
// problem with other words and cites the card by its ref (20/12/2026), and its PR/MR is a draft with
// CA2 under a reservation.
func TestDockerSeparatePreexisting(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for name, harnesses := range map[string][2]string{"dev-claude-qa-codex": {"claude", "codex"}, "dev-codex-qa-claude": {"codex", "claude"}} {
		t.Run(name, func(t *testing.T) {
			e, d, a, _, pub := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			d.Acceptance = "- A soma de dois números positivos está certa.\n- A soma aceita negativos e zero."
			mode := map[string]string{"claude": "claude_oauth", "codex": "api_key"}
			dev, qa, rv := a, a, a
			dev.Harness, dev.AuthMode = harnesses[0], mode[harnesses[0]]
			qa.ID, qa.Harness, qa.AuthMode = "independent-tester", harnesses[1], mode[harnesses[1]]
			rv.ID = "independent-reviewer"
			for _, x := range []core.Agent{dev, qa, rv} {
				e.Store.Put("agent", x.ID, x)
			}
			second := *d
			d.Description += ". A soma de dois números. [anterior] [anterior-para] [anterior-homologa]"
			e.Store.Put("demand", d.ID, d)
			second.ID, second.Title, second.CreatedAt = core.ID(), "Outra demanda", core.Now()
			second.Description += ". A soma de dois números. [anterior] [anterior-criterio]"
			e.Store.Put("demand", second.ID, second)
			drive := func(d *core.Demand) []core.Run {
				var stepErr error
				for i := 0; i < 12 && d.Status != "pr_open" && stepErr == nil; i++ {
					agent := map[core.Stage]core.Agent{core.Analysis: dev, core.Development: dev, core.Testing: qa, core.Review: rv, core.Publish: dev}[d.Stage]
					stepErr = e.Step(context.Background(), d, agent)
					e.Store.Put("demand", d.ID, d)
				}
				runs := stageRuns(t, e, d)
				if stepErr != nil || d.Status != "pr_open" {
					b := ""
					for _, r := range runs {
						b += string(r.Stage) + " " + r.Status + " " + r.Error + " " + core.JSON(r.Repairs) + "\n"
					}
					t.Fatalf("%v %s %s\n%s", stepErr, d.Status, d.Error, b)
				}
				return runs
			}

			runs := drive(d)
			var testing core.Run
			for _, r := range runs {
				if r.Stage == core.Testing {
					testing = r
				}
			}
			if len(testing.Repairs) != 1 || testing.Repairs[0].Result != "corrected" || testing.Autonomy == nil || !testing.Autonomy.NotStopped || testing.Autonomy.Cards != 1 {
				t.Fatalf("%+v %+v", testing.Repairs, testing.Autonomy)
			}
			cards := followUps(t, e)
			if len(cards) != 1 || cards[0].Status != "paused" || !core.InBacklog(cards[0]) || cards[0].External != nil || d.HumanCheck {
				t.Fatalf("%+v", cards)
			}
			// The review of the same demand declares the problem again, with the place in other words
			// and its identifier (20/12/2026): a confirmation of P1, no second problem nor card.
			if p := d.Autonomy.Problems; len(p) != 1 || len(p[0].Confirmations) != 1 || p[0].Confirmations[0].Stage != core.Review || !p[0].Confirmations[0].Cited || d.Autonomy.Decisions[len(d.Autonomy.Decisions)-1].Kind != core.AutoConfirm {
				t.Fatalf("%+v", d.Autonomy)
			}
			card := cards[0]
			e.Store.Put("agent", a.ID, a)
			tickAndWait(e)
			if load(t, e, card.ID).Status != "paused" {
				t.Fatal("an agent took the follow-up card")
			}
			if body := forge.Body(*d, runs); !strings.HasPrefix(body, "## Decisões tomadas sem uma pessoa") || !strings.Contains(body, "Card de acompanhamento: "+card.Ref) {
				t.Fatal(body)
			}

			runs = drive(&second)
			// The tester of the second demand read input/acompanhamento.json and cited the card by its
			// ref, with the problem written with other words (20/12/2026).
			if p := second.Autonomy.Problems[0]; !p.Cited || !p.CardCited || p.OpenCard != card.Ref || p.FollowUp != card.ID || len(followUps(t, e)) != 1 || len(load(t, e, card.ID).FollowUp.Origins) != 2 {
				t.Fatalf("%+v", second.Autonomy)
			}
			if r := core.ReservedCriteria(second); len(r) != 1 || r[0].Criterion != "CA2" || !second.HumanCheck || pub.calls != 2 {
				t.Fatalf("%+v %v", second.Autonomy, second.HumanCheck)
			}
			body := forge.Body(second, runs)
			if !strings.HasPrefix(body, "## Não verificado pela plataforma") || !strings.Contains(body, "## Decisões tomadas sem uma pessoa") || !strings.Contains(body, "com ressalva: o problema anterior à demanda P1") {
				t.Fatal(body)
			}
		})
	}
}
