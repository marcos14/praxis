package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func TestPhaseBudgetKeepsWholeAgentAndGateLimits(t *testing.T) {
	p := core.Product{StageTimeoutMinutes: 2, Checks: []core.Check{{TimeoutSeconds: 60}, {TimeoutSeconds: 0}}}
	ctx, b, stop := WithPhaseBudget(context.Background(), p, time.Minute)
	defer stop()
	// The reopenings of the session (repair.go) have their own time, beside the stage's.
	repair := time.Duration(PartialMinutes+MaxRepairs*RepairMinutes+10) * time.Minute
	if b.global != 30*time.Minute+repair || b.limits["agent"] != 2*time.Minute || b.limits["gates"] != 24*time.Minute || b.limits["repair"] != repair {
		t.Fatal(b.global, b.limits)
	}
	SetPhase(ctx, "agent")
	EndAgent(ctx)
	SetPhase(ctx, "gates")
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
}

// A stage that used all the time of its agent can still correct a refused report: the
// reopening counts in its own phase, and its time is shown with the agent's.
func TestReopeningHasItsOwnTimeInTheBudget(t *testing.T) {
	ctx, b, stop := WithPhaseBudget(context.Background(), core.Product{StageTimeoutMinutes: 1}, 40*time.Millisecond)
	defer stop()
	SetPhase(ctx, agentPhase(ctx))
	time.Sleep(25 * time.Millisecond)
	EndAgent(ctx)
	SetPhase(ctx, "collection")
	reopening := context.WithValue(ctx, repairKey{}, true)
	if agentPhase(ctx) != "agent" || agentPhase(reopening) != "repair" {
		t.Fatal(agentPhase(ctx), agentPhase(reopening))
	}
	SetPhase(reopening, agentPhase(reopening))
	// More than what was left of the agent's time (40 ms in all).
	time.Sleep(60 * time.Millisecond)
	SetPhase(reopening, "collection")
	if ctx.Err() != nil {
		t.Fatal("the reopening was counted in the time of the agent:", context.Cause(ctx))
	}
	if times := b.Times(false); times.AgentMS < 80 {
		t.Fatal("the time of the reopening is not shown with the agent's:", times.AgentMS)
	}
}

func TestGuestMarkersCannotExtendProcessDeadline(t *testing.T) {
	ctx, _, stop := WithPhaseBudget(context.Background(), core.Product{StageTimeoutMinutes: 1}, 250*time.Millisecond)
	defer stop()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent.done"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	StartAgentDeadline(ctx)
	watch := watchAgent(ctx, dir)
	defer watch()
	select {
	case <-ctx.Done():
		if !errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			t.Fatal(context.Cause(ctx))
		}
	case <-time.After(time.Second):
		t.Fatal("guest marker postponed hard deadline")
	}
}

func TestPhaseAllowanceIsNotReplenishedAndCancellationIsNotTimeout(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	ctx, _, stop := WithPhaseBudget(parent, core.Product{StageTimeoutMinutes: 1}, time.Second)
	defer stop()
	cancel()
	<-ctx.Done()
	if err := BudgetError(ctx, ctx.Err()); !errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	ctx, b, stop2 := WithPhaseBudget(context.Background(), core.Product{StageTimeoutMinutes: 1}, time.Second)
	defer stop2()
	b.mu.Lock()
	b.used["collection"] = 2 * time.Second
	b.mu.Unlock()
	SetPhase(ctx, "collection")
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("expired allowance replenished")
	}
}

func TestEveryPhaseHasItsOwnDeadline(t *testing.T) {
	for phase, words := range map[string]string{"preparation": "preparação e transferência", "agent": "execução do agente", "gates": "verificações", "collection": "coleta"} {
		t.Run(phase, func(t *testing.T) {
			ctx, b, stop := WithPhaseBudget(context.Background(), core.Product{StageTimeoutMinutes: 1}, time.Minute)
			defer stop()
			if phase == "preparation" {
				SetPhase(ctx, "collection")
			}
			b.mu.Lock()
			b.used[phase] = b.limits[phase] + time.Second
			b.mu.Unlock()
			SetPhase(ctx, phase)
			select {
			case <-ctx.Done():
				if cause := context.Cause(ctx); !errors.Is(cause, context.DeadlineExceeded) || !strings.Contains(cause.Error(), words) {
					t.Fatal(cause)
				}
			case <-time.After(time.Second):
				t.Fatal("phase deadline not enforced")
			}
		})
	}
}

func TestBudgetErrorPreservesDiagnosticForParentAndPhaseDeadlines(t *testing.T) {
	parent, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	diagnostic := fmt.Errorf("%w (diagnóstico da VM por SSH na saída da execução)", context.DeadlineExceeded)
	if got := BudgetError(parent, diagnostic); got != diagnostic {
		t.Fatal("parent deadline discarded diagnostic", got)
	}
	ctx, stop := context.WithCancelCause(context.Background())
	stop(phaseTimeout{"execução do agente"})
	got := BudgetError(ctx, diagnostic)
	if !errors.Is(got, context.DeadlineExceeded) || !strings.Contains(got.Error(), "execução do agente") || !strings.Contains(got.Error(), "diagnóstico da VM") {
		t.Fatal(got)
	}
	if again := BudgetError(ctx, got); again != got {
		t.Fatal("diagnostic wrapped twice", again)
	}
}

// The time of the agent ended: the run gets a context alive again for the partial report
// (repair.go). Only the deadline of the agent is lifted: the limits of the phases after it,
// the limit of the whole run and the cancellation of the parent still end it.
func TestRunGoesOnAfterTheTimeOfItsAgent(t *testing.T) {
	parent, stopParent := context.WithCancel(context.Background())
	defer stopParent()
	ctx, b, stop := WithPhaseBudget(parent, core.Product{StageTimeoutMinutes: 1}, 60*time.Millisecond)
	defer stop()
	if _, _, ok := ExtendAfterAgent(ctx, parent); ok {
		t.Fatal("a run that did not end was extended")
	}
	SetPhase(ctx, "agent")
	<-ctx.Done()
	if cause := context.Cause(ctx); cause == nil || cause.Error() != "limite de tempo de execução do agente esgotado" {
		t.Fatal(cause)
	}
	next, stopNext, ok := ExtendAfterAgent(ctx, parent)
	if !ok || next.Err() != nil || next.Value(phaseKey{}) != b {
		t.Fatal("not extended:", ok)
	}
	defer stopNext()
	// The phases after the agent count in the new context, each with its own limit.
	SetPhase(next, "collection")
	select {
	case <-next.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the limit of the collection did not end the extended run")
	}
	if cause := context.Cause(next); cause == nil || cause.Error() != "limite de tempo de coleta esgotado" {
		t.Fatal(cause)
	}
	// A second end is not the agent's: nothing to extend.
	if _, _, ok := ExtendAfterAgent(next, parent); ok {
		t.Fatal("a run that ended in another phase was extended")
	}
}

func TestExtendedRunStillObeysItsParentAndASalvage(t *testing.T) {
	parent, stopParent := context.WithCancel(context.Background())
	ctx, _, stop := WithPhaseBudget(parent, core.Product{StageTimeoutMinutes: 1}, 40*time.Millisecond)
	defer stop()
	SetPhase(ctx, "agent")
	<-ctx.Done()
	next, stopNext, ok := ExtendAfterAgent(ctx, parent)
	if !ok {
		t.Fatal("not extended")
	}
	defer stopNext()
	stopParent()
	select {
	case <-next.Done():
	case <-time.After(time.Second):
		t.Fatal("the extended run outlived its parent")
	}
	if _, _, ok := ExtendAfterAgent(ctx, parent); ok {
		t.Fatal("a cancelled run was extended")
	}
	// A budget frozen by a salvage (the VM that did not deliver) is never extended.
	ctx, _, stop = WithPhaseBudget(context.Background(), core.Product{StageTimeoutMinutes: 1}, 40*time.Millisecond)
	defer stop()
	SetPhase(ctx, "agent")
	<-ctx.Done()
	BeginRecovery(ctx, ctx.Err())
	if _, _, ok := ExtendAfterAgent(ctx, context.Background()); ok {
		t.Fatal("a frozen budget was extended")
	}
}
