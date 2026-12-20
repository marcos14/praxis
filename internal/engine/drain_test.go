package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// releaseRunner keeps each stage running until release closes, and then does the work of the fake
// runner; a stage interrupted before that ends with the error of its context.
type releaseRunner struct {
	*fakeRunner
	release chan struct{}
}

func (r *releaseRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	select {
	case <-r.release:
	case <-ctx.Done():
		return runner.Result{}, ctx.Err()
	}
	return r.fakeRunner.Execute(ctx, req)
}

func isActive(e *Engine, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.active[id]
	return ok
}

// drainFixture has one stage running (running) and the runner that holds it.
func drainFixture(t *testing.T) (*Engine, core.Demand, string, *releaseRunner) {
	t.Helper()
	e, base, _ := boardFixture(t)
	e.MaxConcurrent = 10
	r := &releaseRunner{fakeRunner: &fakeRunner{}, release: make(chan struct{})}
	e.Runner = r
	t.Cleanup(func() {
		select {
		case <-r.release:
		default:
			close(r.release)
		}
		e.wg.Wait()
	})
	putDemand(t, e, base, "em-curso", func(*core.Demand) {})
	e.Tick(context.Background())
	if !isActive(e, "em-curso") {
		t.Fatal("the stage did not start")
	}
	return e, base, "em-curso", r
}

// While the controller drains, nothing new starts and what waits keeps its state; the stage that
// was running ends as usual, and the drain is done when nothing runs. Cancelled, the controller
// starts work again.
func TestDrainStartsNothingAndWaitsForWhatRuns(t *testing.T) {
	e, base, running, r := drainFixture(t)
	if _, err := e.Drain(0, false, "Ana"); err == nil {
		t.Fatal("a drain without a wait")
	}
	if _, err := e.Drain(DrainCeiling+time.Minute, false, "Ana"); err == nil {
		t.Fatal("a drain over the ceiling")
	}
	s, err := e.Drain(time.Hour, false, "Ana")
	if err != nil || !s.Active || s.Running != 1 || s.Stages != 1 || s.Done || s.By != "Ana" {
		t.Fatalf("%+v %v", s, err)
	}
	// A person queues work during the drain: accepted, and it waits.
	putDemand(t, e, base, "na-fila", func(*core.Demand) {})
	before := load(t, e, "na-fila")
	for range 2 {
		e.Tick(context.Background())
	}
	if isActive(e, "na-fila") || core.JSON(load(t, e, "na-fila")) != core.JSON(before) {
		t.Fatalf("the queue moved during the drain: %+v", load(t, e, "na-fila"))
	}
	if e.drainOver() || e.Draining().Done {
		t.Fatal("drain over with a stage running")
	}
	// The stage that was running ends as usual.
	close(r.release)
	e.wg.Wait()
	if isActive(e, running) || load(t, e, running).Status == "running" {
		t.Fatalf("%+v", load(t, e, running))
	}
	// Its next stage, queued now, does not start either.
	e.Tick(context.Background())
	if isActive(e, running) || isActive(e, "na-fila") {
		t.Fatal("work started during the drain")
	}
	if e.drainOver() {
		t.Fatal("a drain without exit ended the loop")
	}
	if s := e.Draining(); !s.Done || s.Running != 0 || s.Expired {
		t.Fatalf("%+v", s)
	}
	e.drainOver()
	if kinds := eventKinds(t, e, ""); strings.Count(kinds, "drain_done") != 1 || !strings.Contains(kinds, "drain_started") {
		t.Fatal(kinds)
	}
	// Cancelled, the queue goes on.
	if err := e.ResumeDrain("Ana"); err != nil {
		t.Fatal(err)
	}
	if err := e.ResumeDrain("Ana"); err != ErrNotDraining {
		t.Fatal(err)
	}
	e.Tick(context.Background())
	if !isActive(e, "na-fila") {
		t.Fatal("the queue did not go on after the drain")
	}
	if e.Draining().Active || !strings.Contains(eventKinds(t, e, ""), "drain_cancelled") {
		t.Fatal(e.Draining(), eventKinds(t, e, ""))
	}
}

// A drain asked to end the controller ends the loop when what runs ends: the stage finished its work
// and nothing was interrupted.
func TestDrainEndsTheLoopWhenEmpty(t *testing.T) {
	every := loopEvery
	t.Cleanup(func() { loopEvery = every })
	loopEvery = 10 * time.Millisecond
	e, _, running, r := drainFixture(t)
	if _, err := e.Drain(time.Hour, true, "Ana"); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { e.Loop(context.Background()); close(ended) }()
	select {
	case <-ended:
		t.Fatal("the loop ended with a stage running")
	case <-time.After(200 * time.Millisecond):
	}
	close(r.release)
	select {
	case <-ended:
	case <-time.After(30 * time.Second):
		t.Fatal("the loop did not end when the drain emptied")
	}
	if d := load(t, e, running); d.Status == "running" || strings.Contains(eventKinds(t, e, running), "recovery") {
		t.Fatalf("%+v", d)
	}
	if kinds := eventKinds(t, e, ""); !strings.Contains(kinds, "drain_done") || strings.Contains(kinds, "drain_expired") {
		t.Fatal(kinds)
	}
}

// When the wait passes, a drain asked to end the controller ends the loop and interrupts what still
// runs, which stays as running for the next start to queue it again (Recover), as after any stop. A
// drain without exit leaves the controller idle until it is stopped.
func TestDrainEndsTheLoopWhenTheWaitPasses(t *testing.T) {
	every := loopEvery
	t.Cleanup(func() { loopEvery = every })
	loopEvery = 10 * time.Millisecond
	e, _, running, _ := drainFixture(t)
	// The wait counts from the call of Drain: the start is taken before it, or a loaded machine
	// measures less than the wait that really passed.
	start := time.Now()
	if _, err := e.Drain(100*time.Millisecond, true, "Ana"); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { e.Loop(context.Background()); close(ended) }()
	select {
	case <-ended:
	case <-time.After(30 * time.Second):
		t.Fatal("the loop did not end when the wait passed")
	}
	if time.Since(start) < 100*time.Millisecond {
		t.Fatal("the loop ended before the wait", time.Since(start))
	}
	if isActive(e, running) || load(t, e, running).Status != "running" {
		t.Fatalf("%+v", load(t, e, running))
	}
	if kinds := eventKinds(t, e, ""); !strings.Contains(kinds, "drain_expired") || strings.Contains(kinds, "drain_done") {
		t.Fatal(kinds)
	}
	// The next start recovers it, as today.
	if err := e.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := load(t, e, running); d.Status != "queued" || !strings.Contains(eventKinds(t, e, running), "recovery") {
		t.Fatalf("%+v %s", d, eventKinds(t, e, running))
	}

	// Without exit: the wait passes, the controller says so and stays, starting nothing, until it is
	// stopped.
	e, _, running, _ = drainFixture(t)
	if _, err := e.Drain(50*time.Millisecond, false, "Ana"); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	ended = make(chan struct{})
	go func() { e.Loop(ctx); close(ended) }()
	deadline := time.Now().Add(30 * time.Second)
	for !e.Draining().Expired && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-ended:
		t.Fatal("a drain without exit ended the loop")
	case <-time.After(100 * time.Millisecond):
	}
	if s := e.Draining(); !s.Expired || s.Running != 1 || !isActive(e, running) {
		t.Fatalf("%+v", s)
	}
	stop()
	<-ended
	if load(t, e, running).Status != "running" {
		t.Fatal("the stop failed the stage", load(t, e, running).Status)
	}
}
