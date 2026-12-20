package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// downRunner fails the check of the environment of the next n stages: no agent starts.
type downRunner struct {
	*fakeRunner
	down     int
	requests []runner.Request
}

func (r *downRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	r.requests = append(r.requests, req)
	if r.down > 0 {
		r.down--
		return runner.Result{}, &runner.EnvironmentError{Exit: 1, Output: "Unable to complete network request to host"}
	}
	return r.fakeRunner.Execute(ctx, req)
}

func environmentFixture(t *testing.T, down int) (*Engine, *core.Demand, *downRunner, func() core.Demand) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	r := &downRunner{fakeRunner: f, down: down}
	e.Runner = r
	var p core.Product
	if err := e.Store.Get("product", d.ProductID, &p); err != nil {
		t.Fatal(err)
	}
	p.EnvironmentCheck, p.EnvironmentCheckSeconds = "conferir-base --rapido", 45
	e.Store.Put("product", p.ID, p)
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	for _, id := range []string{a.ID, "tester", "reviewer"} {
		a.ID = id
		e.Store.Put("agent", a.ID, a)
	}
	return e, d, r, func() core.Demand {
		e.Tick(context.Background())
		e.wg.Wait()
		var saved core.Demand
		e.Store.Get("demand", d.ID, &saved)
		return saved
	}
}

// The environment of the product is down when a stage starts: no agent runs, the demand waits
// and the stage starts again by itself, from the same commit, without a cycle, an attempt of
// the budget or a person. When the check passes, the wait is over.
func TestEnvironmentDownWaitsAndChecksAgain(t *testing.T) {
	defer func(old []time.Duration) { environmentDelays = old }(environmentDelays)
	environmentDelays = []time.Duration{150 * time.Millisecond, time.Hour}
	e, d, r, tick := environmentFixture(t, 1)
	saved := tick()
	if saved.Status != "queued" || saved.Error != "" || saved.Stage != core.Analysis || saved.Iteration != 1 || saved.EnvironmentWait == nil || saved.EnvironmentWait.Attempts != 1 ||
		!strings.Contains(saved.EnvironmentWait.Reason, "Unable to complete network request") || saved.ExecutionBudget.Attempts != 0 || len(saved.ExecutionBudget.Operational) != 0 {
		t.Fatalf("%+v %+v %+v", saved, saved.EnvironmentWait, saved.ExecutionBudget)
	}
	// The registered check reaches the executor, with its time.
	if len(r.requests) != 1 || r.requests[0].EnvironmentCheck != "conferir-base --rapido" || r.requests[0].EnvironmentCheckSeconds != 45 {
		t.Fatalf("%+v", r.requests)
	}
	run := lastRun(t, e, d)
	if run.Status != "failed" || !strings.HasPrefix(run.Error, "ambiente de teste do produto indisponível") {
		t.Fatal(run.Status, run.Error)
	}
	if kinds := eventKinds(t, e, d.ID); !strings.Contains(kinds, "environment_wait") || strings.Contains(kinds, "error") || strings.Contains(kinds, "infra_retry") {
		t.Fatal(kinds)
	}
	// Before the moment of the next check nothing starts.
	if saved = tick(); saved.Status != "queued" || len(r.requests) != 1 {
		t.Fatal("the stage started before the next check:", saved.Status, len(r.requests))
	}
	time.Sleep(200 * time.Millisecond)
	if saved = tick(); saved.Stage != core.Development || saved.EnvironmentWait != nil || saved.Iteration != 1 || len(r.requests) != 2 {
		t.Fatalf("the stage did not run after the wait: %+v %+v", saved, saved.EnvironmentWait)
	}
}

// After the last wait the demand stops with what the check said, for a person.
func TestEnvironmentDownStopsAfterTheLastWait(t *testing.T) {
	defer func(old []time.Duration) { environmentDelays = old }(environmentDelays)
	environmentDelays = []time.Duration{time.Millisecond, time.Millisecond}
	e, d, _, tick := environmentFixture(t, 100)
	// The rule of before (decision 100 off): proves the behavior with the switch off.
	setAutoRetry(e, "off")
	var saved core.Demand
	for i := 1; i <= 2; i++ {
		if saved = tick(); saved.Status != "queued" || saved.EnvironmentWait == nil || saved.EnvironmentWait.Attempts != i {
			t.Fatalf("wait %d: %+v %+v", i, saved, saved.EnvironmentWait)
		}
		time.Sleep(5 * time.Millisecond)
	}
	since := saved.EnvironmentWait.Since
	if saved = tick(); saved.Status != "failed" || !strings.HasPrefix(saved.Error, "ambiente de teste do produto indisponível") || saved.EnvironmentWait != nil || saved.Iteration != 1 || since == "" {
		t.Fatalf("%+v", saved)
	}
	if n := strings.Count(eventKinds(t, e, d.ID), "environment_wait"); n != 3 {
		t.Fatal("events of the wait:", n)
	}
	// A person who retries starts a new series of waits.
	if err := e.Control(d.ID, "retry", "Ana"); err != nil {
		t.Fatal(err)
	}
	if saved = tick(); saved.Status != "queued" || saved.EnvironmentWait == nil || saved.EnvironmentWait.Attempts != 1 {
		t.Fatalf("%+v %+v", saved, saved.EnvironmentWait)
	}
	// And a pause ends the wait: the release checks at once.
	if err := e.Control(d.ID, "pause", "Ana"); err != nil {
		t.Fatal(err)
	}
	var paused core.Demand
	e.Store.Get("demand", d.ID, &paused)
	if paused.Status != "paused" || paused.EnvironmentWait != nil {
		t.Fatal("a paused demand kept the wait for its environment")
	}
}

// A product without a check asks nothing of the executor, and a reopening never checks.
func TestProductWithoutEnvironmentCheckRunsAsBefore(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	r := &downRunner{fakeRunner: f}
	e.Runner = r
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if len(r.requests) != 1 || r.requests[0].EnvironmentCheck != "" || d.EnvironmentWait != nil {
		t.Fatalf("%+v", r.requests)
	}
}
