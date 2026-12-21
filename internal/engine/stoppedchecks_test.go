package engine

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// A check the stop of the stage interrupted is not a result of the check (decision 105).

// stageStopper stops the stage while the check runs, on the candidate or on the copy of the base, as the
// controller that shuts down does: the executor returns the error of the context it was given.
type stageStopper struct {
	check string
	base  bool
	stop  func()
}

func (s *stageStopper) hit(ctx context.Context, ws string, c core.Check) (core.CheckResult, error, bool) {
	if s.stop == nil || c.Name != s.check || baseCopy(ws) != s.base {
		return core.CheckResult{}, nil, false
	}
	stop := s.stop
	s.stop = nil
	stop()
	<-ctx.Done()
	return core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Output: "saída parcial"}, ctx.Err(), true
}

type stoppedCounting struct {
	*countingRunner
	stageStopper
}

func (s *stoppedCounting) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	if cr, err, ok := s.hit(ctx, ws, c); ok {
		return cr, err
	}
	return s.countingRunner.Check(ctx, d, ws, c, live)
}

type stoppedBase struct {
	*baseRunner
	stageStopper
}

func (s *stoppedBase) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	if cr, err, ok := s.hit(ctx, ws, c); ok {
		return cr, err
	}
	return s.baseRunner.Check(ctx, d, ws, c, live)
}

func eventMessages(t *testing.T, e *Engine, id string, kinds ...string) string {
	t.Helper()
	out := []string{}
	for _, ev := range eventsOf(t, e, id, kinds...) {
		out = append(out, ev.Message)
	}
	return strings.Join(out, "\n")
}

// The controller shuts down while the check of the commit runs at the end of development: the history
// says the check was interrupted, and not that it reproved; the run keeps no reproved check and no
// round, and the commit gets no result. The delivery of development stands (the demand is in testing,
// as after any round that did not end), and the next entry runs the check before the tester and goes
// on. A pause or a cancellation of the demand says so instead.
func TestCheckStoppedWithTheStageIsNotAResult(t *testing.T) {
	for _, tc := range []struct {
		name    string
		closing bool
		text    string
	}{
		{"controller", true, "unit: interrompida pela parada do controlador, antes de terminar; não é um resultado da verificação."},
		{"person", false, "unit: interrompida pela pausa ou pelo cancelamento da demanda, antes de terminar; não é um resultado da verificação."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, d, a, cr, _, step := commitFixture(t)
			cr.noTests = true
			step() // analysis
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := &stoppedCounting{countingRunner: cr, stageStopper: stageStopper{check: "unit", stop: func() {
				e.mu.Lock()
				e.envClosing = tc.closing
				e.mu.Unlock()
				cancel()
			}}}
			e.Runner = s
			err := e.Step(ctx, d, stageAgent(a, d.Stage))
			if !errors.Is(err, context.Canceled) || d.Stage != core.Testing || len(d.CommitResults) != 0 || len(d.GateFeedback) != 0 {
				t.Fatalf("%v %s %+v %+v", err, d.Stage, d.CommitResults, d.GateFeedback)
			}
			run := lastStage(t, e, d, core.Development)
			if run.Status != "failed" || run.Lost != core.LostCancelled || run.CommitChecks != nil || run.Baseline != nil {
				t.Fatalf("%s %q %+v %+v", run.Status, run.Lost, run.CommitChecks, run.Baseline)
			}
			for _, c := range run.Checks {
				if !c.Passed || c.Failure != nil {
					t.Fatalf("the run kept a reproved check: %+v", c)
				}
			}
			checks := eventMessages(t, e, d.ID, "check")
			if !strings.Contains(checks, tc.text) || strings.Contains(checks, "unit: false") || strings.Contains(checks, "unit: true") {
				t.Fatal(checks)
			}
			if other := eventMessages(t, e, d.ID, "baseline", "commit_checks", "follow_up_opened"); other != "" {
				t.Fatal(other)
			}
			if len(followUps(t, e)) != 0 {
				t.Fatal("a follow-up card came from a stopped check")
			}
			// The next entry: the check runs before the tester, passes, and is the result of the commit.
			e.mu.Lock()
			e.envClosing = false
			e.mu.Unlock()
			e.Store.Put("demand", d.ID, d)
			step()
			if d.Stage != core.Review || len(d.CommitResults) != 1 || !d.CommitResults[0].Passed || d.CommitResults[0].Trigger != core.TriggerTestingStart || cr.calls["unit"] != 1 {
				t.Fatalf("%s %+v %v", d.Stage, d.CommitResults, cr.calls)
			}
			if checks = eventMessages(t, e, d.ID, "check"); !strings.Contains(checks, "unit: true") {
				t.Fatal(checks)
			}
		})
	}
}

// A time limit of the stage that ends while a check runs is not a stop: it keeps the result it had.
func TestStageStoppedIsNotATimeLimit(t *testing.T) {
	alive := context.Background()
	if stageStopped(alive) {
		t.Fatal("a context that goes on")
	}
	stopped, stop := context.WithCancel(alive)
	child, end := context.WithCancelCause(stopped)
	defer end(nil)
	stop()
	if !stageStopped(stopped) || !stageStopped(child) {
		t.Fatal("a stop of the parent")
	}
	limited, cancel := context.WithCancelCause(alive)
	cancel(context.DeadlineExceeded)
	if stageStopped(limited) {
		t.Fatal("a limit that ended the context with its cause")
	}
	timed, done := context.WithTimeout(alive, 0)
	defer done()
	<-timed.Done()
	if stageStopped(timed) {
		t.Fatal("a deadline")
	}
}

// The controller shuts down during the round on the base (decision 96): the history says the round was
// interrupted, and not that the suite did not finish there; nothing is compared, no failure becomes "of
// the demand", no follow-up card is opened and the commit gets no result. The next entry observes the
// base again and the failure the base covers goes on as before.
func TestBaseRoundStoppedWithTheStageComparesNothing(t *testing.T) {
	e, d, a, g, _ := baselineFixture(t)
	g.cases = func(bool, string) map[string]string { return reportsFail(nil) }
	step(t, e, d, a) // analysis
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &stoppedBase{baseRunner: g, stageStopper: stageStopper{check: "unit", base: true, stop: func() {
		e.mu.Lock()
		e.envClosing = true
		e.mu.Unlock()
		cancel()
	}}}
	e.Runner = s
	err := e.Step(ctx, d, stageAgent(a, d.Stage))
	if !errors.Is(err, context.Canceled) || d.Stage != core.Testing || len(d.CommitResults) != 0 {
		t.Fatalf("%v %s %+v", err, d.Stage, d.CommitResults)
	}
	base := eventMessages(t, e, d.ID, "baseline")
	if !strings.Contains(base, "sem a demanda: interrompida pela parada do controlador, antes de terminar; não é uma observação da base.") ||
		strings.Contains(base, "não terminou") || strings.Contains(base, "são da demanda") || strings.Contains(base, "Verificações que falharam") {
		t.Fatal(base)
	}
	if other := eventMessages(t, e, d.ID, "commit_checks", "follow_up_opened"); other != "" || len(followUps(t, e)) != 0 {
		t.Fatalf("%q %d", other, len(followUps(t, e)))
	}
	run := lastStage(t, e, d, core.Development)
	if run.Status != "failed" || run.Lost != core.LostCancelled || run.CommitChecks != nil || run.Baseline == nil || len(run.Baseline.Rounds) != 1 ||
		!strings.Contains(run.Baseline.Rounds[0].Unavailable, "interrompida pela parada da etapa") {
		t.Fatalf("%s %q %+v %+v", run.Status, run.Lost, run.CommitChecks, run.Baseline)
	}
	for _, c := range run.Checks {
		if c.Baseline != nil || len(c.BaselineApplications) != 0 {
			t.Fatalf("a stopped round compared a check: %+v", c.Baseline)
		}
	}
	if len(g.baseRuns()) != 0 {
		t.Fatalf("%+v", g.baseRuns())
	}
	// The next entry: the base is observed to the end and covers the failure.
	e.mu.Lock()
	e.envClosing = false
	e.mu.Unlock()
	e.Store.Put("demand", d.ID, d)
	step(t, e, d, a)
	if d.Stage != core.Review || len(g.baseRuns()) != 1 || len(followUps(t, e)) != 1 {
		t.Fatalf("%s %s %+v %d", d.Stage, d.Error, g.baseRuns(), len(followUps(t, e)))
	}
	if base = eventMessages(t, e, d.ID, "baseline"); !strings.Contains(base, "falham também na base") {
		t.Fatal(base)
	}
}
