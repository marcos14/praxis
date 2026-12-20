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
	repair := time.Duration(MaxRepairs*RepairMinutes+10) * time.Minute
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
