package engine

import (
	"context"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"strings"
	"sync"
	"testing"
	"time"
)

func queued(id string, stage core.Stage, created string, priority bool) core.Demand {
	d := core.Demand{ID: id, Stage: stage, Status: "queued", CreatedAt: created, Priority: priority}
	if stage != core.Analysis {
		d.StartedAt = created
		d.Workspace = "ws"
	}
	return d
}

func ids(ds []core.Demand) string {
	out := []string{}
	for _, d := range ds {
		out = append(out, d.ID)
	}
	return strings.Join(out, ",")
}

func TestQueueOrdersPriorityThenRightToLeftThenOldest(t *testing.T) {
	startedAnalysis := queued("analysis", core.Analysis, "2026-01-02", false)
	startedAnalysis.StartedAt = "2026-01-02"
	paused := queued("paused-priority", core.Review, "2026-01-01", true)
	paused.Status = "paused"
	running := queued("running", core.Review, "2026-01-01", false)
	running.Status = "running"
	ds := []core.Demand{
		queued("backlog-new", core.Analysis, "2026-01-05", false),
		queued("backlog-old", core.Analysis, "2026-01-01", false),
		startedAnalysis,
		queued("dev", core.Development, "2026-01-01", false),
		queued("test", core.Testing, "2026-01-03", false),
		queued("review", core.Review, "2026-01-04", false),
		queued("publish", core.Publish, "2026-01-04", false),
		queued("backlog-priority", core.Analysis, "2026-01-06", true),
		queued("dev-priority", core.Development, "2026-01-06", true),
		paused, running,
	}
	ds[1].Status = "waiting_agent"
	got := ids(Queue(ds))
	want := "dev-priority,backlog-priority,publish,review,test,dev,analysis,backlog-old,backlog-new"
	if got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
}

// board builds a store with three all-role accounts and lets tests mark some busy.
func boardFixture(t *testing.T) (*Engine, core.Demand, []core.Agent) {
	t.Helper()
	e, d, a, _, _ := fixture(t)
	agents := []core.Agent{}
	for _, id := range []string{"X", "Y", "Z"} {
		x := a
		x.ID, x.Name = id, "Conta "+id
		agents = append(agents, x)
		e.Store.Put("agent", x.ID, x)
	}
	// The fixture demand stays "running" in the store and is never scheduled.
	base := *d
	base.Status = "queued"
	return e, base, agents
}

func putDemand(t *testing.T, e *Engine, base core.Demand, id string, mutate func(*core.Demand)) {
	t.Helper()
	d := base
	d.ID = id
	d.CreatedAt = core.Now()
	mutate(&d)
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond) // distinct creation times
}

func busy(e *Engine, agents ...string) {
	for _, a := range agents {
		e.active["busy-"+a] = active{agent: a, product: "other", cancel: func() {}}
	}
}

func tickAndWait(e *Engine, busyAgents ...string) {
	e.Tick(context.Background())
	e.mu.Lock()
	for _, a := range busyAgents {
		delete(e.active, "busy-"+a)
	}
	e.mu.Unlock()
	e.wg.Wait()
}

func load(t *testing.T, e *Engine, id string) core.Demand {
	t.Helper()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFreeAgentGoesToPriorityDemandFirst(t *testing.T) {
	e, base, _ := boardFixture(t)
	putDemand(t, e, base, "old-without-tag", func(d *core.Demand) {})
	putDemand(t, e, base, "new-with-tag", func(d *core.Demand) { d.Priority = true })
	busy(e, "Y", "Z")
	tickAndWait(e, "Y", "Z")
	if p := load(t, e, "new-with-tag"); p.StartedAt == "" {
		t.Fatal("priority demand did not take the free agent", p.Status, p.Error)
	}
	if o := load(t, e, "old-without-tag"); o.StartedAt != "" || o.Status != "waiting_agent" {
		t.Fatal("demand without priority took the agent", o.Status, o.StartedAt)
	}
}

func TestFreeAgentFinishesStartedWorkBeforeBacklog(t *testing.T) {
	e, base, _ := boardFixture(t)
	putDemand(t, e, base, "backlog-older", func(d *core.Demand) {})
	putDemand(t, e, base, "awaiting-testing", func(d *core.Demand) {
		d.Stage, d.StartedAt, d.Authors = core.Testing, core.Now(), []string{"Y"}
	})
	busy(e, "Y", "Z")
	tickAndWait(e, "Y", "Z")
	if d := load(t, e, "awaiting-testing"); !core.Contains(d.Testers, "X") {
		t.Fatal("started work was not taken first", d.Testers, d.Status)
	}
	if d := load(t, e, "backlog-older"); d.StartedAt != "" {
		t.Fatal("backlog started before work in progress")
	}
}

func TestPausedDemandIsNeverTaken(t *testing.T) {
	e, base, _ := boardFixture(t)
	putDemand(t, e, base, "paused", func(d *core.Demand) { d.Status, d.Priority = "paused", true })
	tickAndWait(e)
	if d := load(t, e, "paused"); d.Status != "paused" || d.StartedAt != "" {
		t.Fatal("paused demand taken", d.Status)
	}
}

func TestPriorityNeverBreaksIndependence(t *testing.T) {
	e, base, _ := boardFixture(t)
	// The only free account wrote the code of the priority demand: it may not test it.
	putDemand(t, e, base, "priority-testing", func(d *core.Demand) {
		d.Stage, d.StartedAt, d.Authors, d.Priority = core.Testing, core.Now(), []string{"X"}, true
	})
	putDemand(t, e, base, "backlog", func(d *core.Demand) {})
	busy(e, "Y", "Z")
	tickAndWait(e, "Y", "Z")
	if d := load(t, e, "priority-testing"); core.Contains(d.Testers, "X") || d.Status != "waiting_agent" {
		t.Fatal("author tested its own code", d.Testers, d.Status)
	}
	if d := load(t, e, "backlog"); d.StartedAt == "" {
		t.Fatal("free account idled although another demand could use it")
	}
}

// promptRunner records the request each stage receives and can act while it runs.
type promptRunner struct {
	*fakeRunner
	mu     sync.Mutex
	titles []string
	during func(core.Demand)
}

func (p *promptRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	p.mu.Lock()
	p.titles = append(p.titles, r.Demand.Title)
	p.mu.Unlock()
	if p.during != nil {
		p.during(r.Demand)
	}
	return p.fakeRunner.Execute(ctx, r)
}

func TestBacklogEditIsAtomicWithTheScheduler(t *testing.T) {
	for i := range 6 {
		e, base, _ := boardFixture(t)
		pr := &promptRunner{fakeRunner: &fakeRunner{}}
		e.Runner = pr
		putDemand(t, e, base, "race", func(d *core.Demand) { d.Title = "before" })
		var wg sync.WaitGroup
		var editErr error
		wg.Add(2)
		go func() { defer wg.Done(); e.Tick(context.Background()) }()
		go func() {
			defer wg.Done()
			// Staggered so some rounds edit before the reservation and others after it.
			time.Sleep(time.Duration(i*i) * time.Millisecond)
			_, editErr = e.EditBacklog("race", "requester", func(d *core.Demand) ([]string, error) {
				d.Title = "after"
				return []string{"título"}, nil
			})
		}()
		wg.Wait()
		e.wg.Wait()
		if len(pr.titles) != 1 {
			t.Fatal(i, "agent did not run once", pr.titles)
		}
		switch {
		case editErr == nil && pr.titles[0] != "after":
			t.Fatal(i, "edit accepted after the agent received the request")
		case errors.Is(editErr, ErrNotBacklog) && pr.titles[0] != "before":
			t.Fatal(i, "edit refused but the agent saw it")
		case editErr != nil && !errors.Is(editErr, ErrNotBacklog):
			t.Fatal(i, editErr)
		}
		t.Logf("round %d: edit error=%v, agent received %q", i, editErr, pr.titles[0])
		saved := load(t, e, "race")
		if saved.Title != pr.titles[0] {
			t.Fatal(i, "stored request differs from the one executed", saved.Title)
		}
		if _, err := e.EditBacklog("race", "requester", func(d *core.Demand) ([]string, error) { return []string{"x"}, nil }); !errors.Is(err, ErrNotBacklog) {
			t.Fatal(i, "edited after leaving the backlog", err)
		}
	}
}

func TestPriorityChangedDuringStageIsKept(t *testing.T) {
	e, base, _ := boardFixture(t)
	pr := &promptRunner{fakeRunner: &fakeRunner{}}
	pr.during = func(d core.Demand) {
		if err := e.Control(d.ID, "prioritize", "admin"); err != nil {
			t.Error(err)
		}
	}
	e.Runner = pr
	putDemand(t, e, base, "running", func(d *core.Demand) {})
	tickAndWait(e)
	d := load(t, e, "running")
	if !d.Priority || d.Stage != core.Development || d.Status != "queued" {
		t.Fatal("priority set while running was lost", d.Priority, d.Stage, d.Status, d.Error)
	}
	events, _ := e.Store.Events(d.ID, 0)
	found := false
	for _, ev := range events {
		found = found || (ev.Kind == "priority" && strings.Contains(ev.Message, "admin"))
	}
	if !found {
		t.Fatal("priority action not recorded with its author", events)
	}
}

func TestMoreCyclesResumesReworkWithPendingFindings(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	// The limit of cycles of the product, with the cost ceiling (decision 97) off.
	withSettings(t, e, func(s *core.Settings) { s.CostCeiling = "off" })
	d.Product.MaxIterations = 1
	for range 2 {
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(err)
		}
	}
	f.failCheck = true
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("demand", d.ID, d)
	if !d.CycleLimit || d.Status != "failed" || core.Column(*d) != "awaiting_development" {
		t.Fatal("cycle limit not flagged", d.Status, d.CycleLimit, core.Column(*d))
	}
	if err := e.Control(d.ID, "retry", "admin"); err == nil {
		t.Fatal("retry bypassed the cycle limit")
	}
	if _, err := e.MoreCycles(d.ID, 0, "", "admin"); err == nil {
		t.Fatal("zero cycles accepted")
	}
	got, err := e.MoreCycles(d.ID, 4, "", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if got.Stage != core.Development || got.Status != "queued" || got.Iteration != 2 || got.Product.MaxIterations != 5 || got.CycleLimit || !strings.Contains(strings.Join(got.Feedback, " "), "unit") || core.Column(got) != "awaiting_development" {
		t.Fatalf("%+v", got)
	}
	if len(got.GateFeedback) != 1 || got.GateFeedback[0].Reason != "functional" || got.GateFeedback[0].Check != "unit" || got.GateFeedback[0].RunID == "" {
		t.Fatalf("pending structured failure lost: %+v", got.GateFeedback)
	}
	var failedRun core.Run
	if err = e.Store.Get("run", got.GateFeedback[0].RunID, &failedRun); err != nil || len(failedRun.Checks) != 1 || !strings.Contains(failedRun.Checks[0].Output, "regression") {
		t.Fatalf("raw diagnostic is missing from the referenced execution: %+v %v", failedRun, err)
	}
	if _, err := e.MoreCycles(d.ID, 1, "", "admin"); err == nil {
		t.Fatal("more cycles granted twice")
	}
	var product core.Product
	e.Store.Get("product", d.ProductID, &product)
	if product.MaxIterations != 3 {
		t.Fatal("product configuration changed", product.MaxIterations)
	}
	events, _ := e.Store.Events(d.ID, 0)
	kinds := []string{}
	for _, ev := range events {
		kinds = append(kinds, ev.Kind)
	}
	if !strings.Contains(strings.Join(kinds, ","), "cycle_limit") || !strings.Contains(strings.Join(kinds, ","), "cycles,rework") {
		t.Fatal(kinds)
	}
}

func TestControlRecordsWhoActedAndPauseOnlyWhileWaiting(t *testing.T) {
	e, base, _ := boardFixture(t)
	putDemand(t, e, base, "d", func(d *core.Demand) {})
	for _, step := range []struct{ action, want string }{{"pause", "Pausada por Maria."}, {"retry", "Liberada por Maria."}, {"cancel", "Cancelada por Maria."}} {
		if err := e.Control("d", step.action, "Maria"); err != nil {
			t.Fatal(step.action, err)
		}
		events, _ := e.Store.Events("d", 0)
		if last := events[len(events)-1]; last.Message != step.want {
			t.Fatal(step.action, last.Message)
		}
	}
	for _, action := range []string{"pause", "retry", "prioritize", "cancel"} {
		if err := e.Control("d", action, "Maria"); err == nil {
			t.Fatal("cancelled demand accepted", action)
		}
	}
}
