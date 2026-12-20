package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The cost ceiling of a demand (decision 97), with the fake executor.

func withSettings(t *testing.T, e *Engine, change func(*core.Settings)) {
	t.Helper()
	set := LoadSettings(e.Store, core.DefaultSettings)
	change(&set)
	if err := e.Store.Put(core.SettingsKind, core.SettingsID, set); err != nil {
		t.Fatal(err)
	}
}

// The limit of cycles of the product stops the demand no more: it goes on to the ceiling of cycles,
// stops there with the cause cost and one line per cycle, the coordinator cannot extend it, and a
// person extends it and the demand goes on.
func TestCostCeilingGoesPastTheLimitOfCycles(t *testing.T) {
	e, d, a, r := arbFixture(t, "holds")
	withSettings(t, e, func(s *core.Settings) { s.Arbitration = "off" })
	d.Product.MaxIterations, d.Product.CostCycles = 1, 4
	e.Store.Put("demand", d.ID, d)
	toStage(t, e, d, a, core.Testing)
	for i := 0; i < 20 && d.Status != "failed"; i++ {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if r.returns != 4 || d.Iteration != 4 || !core.CostStopped(*d) || d.Cost.Reached != core.CostReachedCycles || d.Cost.Resume != core.CostResumeDevelopment || !core.CycleLimitReached(*d) {
		t.Fatalf("%d %d %+v", r.returns, d.Iteration, d.Cost)
	}
	if !strings.HasPrefix(d.Error, "Teto de custo atingido: a demanda chegou a o teto de ciclos (ciclo 4 de 4 · ") || !strings.Contains(d.Error, "Pendente: ") {
		t.Fatal(d.Error)
	}
	if len(d.Cost.CycleLines) != 4 || !strings.Contains(d.Cost.CycleLines[0], "Ciclo 1 (") || !strings.Contains(d.Cost.CycleLines[3], "Testes (independent-tester, claude) devolveu pelo(s) critério(s) CA1: QA-04 “Mensagem de erro em inglês”") {
		t.Fatalf("%q", d.Cost.CycleLines)
	}
	stops := eventsOf(t, e, d.ID, "cycle_limit")
	if len(stops) != 1 || core.StopCause(stops[0].Kind, stops[0].Message, true) != core.CauseCost || d.Cost.StopEventID != stops[0].ID {
		t.Fatalf("%+v", stops)
	}
	// The coordinator, whatever its trust, does not extend it nor end the demand.
	for _, kind := range []string{core.ActMoreCycles, core.ActGiveUp, core.ActGuide} {
		var out core.Demand
		if err := e.run(context.Background(), Action{Kind: kind, Demand: d.ID, N: 2, Text: "mais"}, Actor{Kind: ActorCoordinator, Name: CoordinatorName}, &out); !errors.Is(err, errNotAuthorized) || !strings.Contains(err.Error(), "só uma pessoa amplia o teto") {
			t.Fatal(kind, err)
		}
	}
	// Hours alone at the ceiling of cycles are refused; cycles are what it needs.
	if _, err := e.ExtendCost(d.ID, 0, 4, "", "Ana"); err == nil || !strings.Contains(err.Error(), "mais ciclos") {
		t.Fatal(err)
	}
	got, err := e.ExtendCost(d.ID, 2, 0, "Siga o critério ao pé da letra.", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "queued" || got.Stage != core.Development || got.Iteration != 5 || got.Product.CostCycles != 6 || got.CycleLimit || got.Cost.Reached != "" || len(got.Cost.ExtendedBy) != 1 || len(got.HumanNotes) != 1 {
		t.Fatalf("%+v %+v", got, got.Cost)
	}
	if ev := eventsOf(t, e, d.ID, "cycles"); len(ev) != 1 || !strings.Contains(ev[0].Message, "Ana ampliou o teto de custo: mais 2 ciclo(s); teto desta demanda: 6 ciclos e 24 h de execução. Orientação: Siga o critério") {
		t.Fatalf("%+v", ev)
	}
	// The flow measures the stop and the extension.
	runs, _ := e.Store.Runs(d.ID)
	events, _ := e.Store.Events(d.ID, 0)
	stored := load(t, e, d.ID)
	m := Flow(FlowInput{Demands: []core.Demand{stored}, Runs: runs, Events: events, From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour)})
	if m.Cost.Stops.Count != 1 || m.Cost.Stops.Open != 0 || m.Cost.Extensions != 1 || m.Autonomy.After.ByKind[core.CauseCost].Count != 1 {
		t.Fatalf("%+v %+v", m.Cost, m.Autonomy.After)
	}
}

// The hours of execution: a stage that would start past the ceiling stops before it; an extension of
// hours takes the demand back to that stage, without spending a cycle.
func TestCostCeilingOfHoursStopsBeforeTheStage(t *testing.T) {
	e, d, a, _ := arbFixture(t, "holds")
	toStage(t, e, d, a, core.Testing)
	d.Product.CostHours = 2
	past := core.Run{ID: core.ID(), DemandID: d.ID, Stage: core.Development, Iteration: 1, Status: "passed", StartedAt: "2026-12-20T08:00:00Z", FinishedAt: "2026-12-20T12:00:00Z",
		Times: core.PhaseTimes{PreparationMS: 3_600_000, AgentMS: 5_400_000, GatesMS: 1_800_000, CollectionMS: 600_000}}
	e.Store.Put("run", past.ID, past)
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	// 1,5 h of agent and 0,5 h of checks: the preparation and the collection do not count.
	if !core.CostStopped(*d) || d.Cost.Reached != core.CostReachedHours || d.Cost.Resume != core.CostResumeStage || d.Stage != core.Testing || d.Cost.Hours < 2 || d.Cost.Hours > 2.1 {
		t.Fatalf("%+v %s", d.Cost, d.Stage)
	}
	e.Store.Put("demand", d.ID, d)
	got, err := e.ExtendCost(d.ID, 0, 3, "", "Ana")
	if err != nil || got.Status != "queued" || got.Stage != core.Testing || got.Iteration != d.Iteration || got.Product.CostHours != 6 {
		t.Fatalf("%v %+v", err, got)
	}
}

// With the ceiling off, the limit of cycles of the product stops the demand as before.
func TestCostCeilingOffKeepsTheLimitOfCycles(t *testing.T) {
	e, d, a, _ := arbFixture(t, "holds")
	withSettings(t, e, func(s *core.Settings) { s.CostCeiling, s.Arbitration = "off", "off" })
	d.Product.MaxIterations = 2
	toStage(t, e, d, a, core.Testing)
	for i := 0; i < 10 && d.Status != "failed"; i++ {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Iteration != 2 || !strings.HasPrefix(d.Error, "Limite de ciclos atingido.") || d.Cost != nil || core.CostStopped(*d) {
		t.Fatalf("%d %s %+v", d.Iteration, d.Error, d.Cost)
	}
	if _, err := e.MoreCycles(d.ID, 1, "", "Ana"); err != nil {
		t.Fatal(err)
	}
}

// A coordinator in full trust, and one with an authorization, recommend more cycles at the cost
// ceiling: neither applies it, and the stop waits for a person with why.
func TestCostCeilingTheCoordinatorNeverExtends(t *testing.T) {
	for _, way := range []string{"full", "policy"} {
		t.Run(way, func(t *testing.T) {
			var s coordSetup
			if way == "full" {
				s = fullFixture(t)
				setTrust(t, s, core.TrustFull, &core.TrustCeilings{Cycles: 12, Actions: 8, Hours: 48, RoutesPerDay: 5, ActionsPerDay: 50})
			} else {
				s = coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
				if _, err := s.e.SavePolicy(core.Policy{Situation: core.SitCycleLimit, Action: core.ActMoreCycles, Mode: core.PolicyAlways, Scope: core.PolicyScope{ProductIDs: []string{s.d.ProductID}}}, "Ana", "ana", ""); err != nil {
					t.Fatal(err)
				}
			}
			s.run.answer = recommendWith(core.SitCycleLimit, core.CoordAction{Action: core.ActMoreCycles, N: 1, Text: "Corrija só o arredondamento.", Strategy: core.StrategyNarrowScope}, "high")
			// A ceiling of 4 cycles, below the ceilings of the full trust and of the authorization: only
			// the rule refuses it.
			d := load(t, s.e, s.d.ID)
			d.Status, d.CycleLimit, d.Iteration, d.Product.CostCycles = "failed", true, 4, 4
			d.Cost = &core.CostState{Cycle: 4, CycleLimit: 4, HourLimit: 24, Hours: 3, Reached: core.CostReachedCycles, Resume: core.CostResumeDevelopment}
			d.Error = core.CostStopText(*d.Cost)
			s.e.Store.Put("demand", d.ID, d)
			s.e.waitHuman(d, "cycle_limit", d.Error)
			tick(s.e)
			got := load(t, s.e, d.ID)
			if got.Status != "failed" || !core.CostStopped(got) || got.Iteration != 4 {
				t.Fatalf("%+v", got.Status)
			}
			if skipped := eventsOf(t, s.e, d.ID, "autonomy_skipped"); len(skipped) != 1 || !strings.Contains(skipped[0].Message, "só uma pessoa amplia o teto ou encerra a demanda") {
				t.Fatalf("%+v", skipped)
			}
		})
	}
}
