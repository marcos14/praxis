package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

type phaseKey struct{}

func (*Docker) ManagesPhases() {}
func (*WinVM) ManagesPhases()  {}
func (*Router) ManagesPhases() {}

type phaseTimeout struct{ name string }

func (e phaseTimeout) Error() string { return "limite de tempo de " + e.name + " esgotado" }
func (e phaseTimeout) Unwrap() error { return context.DeadlineExceeded }

// PhaseBudget uses only the host clock. Switching phases does not replenish a phase's
// allowance. The existing stage limit remains whole for the agent, preparation and collection.
type PhaseBudget struct {
	mu           sync.Mutex
	cancel       context.CancelCauseFunc
	timer        *time.Timer
	agentTimer   *time.Timer
	agentStarted bool
	phase        string
	started      time.Time
	used         map[string]time.Duration
	limits       map[string]time.Duration
	global       time.Duration
	finished     bool
	finalError   error
	recoveryAt   time.Time
	stopOuter    context.CancelFunc
	created      time.Time
	// agentOver: the time of the agent ended and the run went on (ExtendAfterAgent). The two
	// timers of the agent fire together: the second one must not end the run again.
	agentOver bool
}

const agentDeadline = "execução do agente"

func WithPhaseBudget(parent context.Context, p core.Product, minute time.Duration) (context.Context, *PhaseBudget, func()) {
	stage := time.Duration(p.StageTimeoutMinutes) * minute
	if stage <= 0 {
		stage = 60 * minute
	}
	gates := stage // aggregate preparation allowance, not one stage allowance per gate
	for _, c := range p.Checks {
		seconds := c.TimeoutSeconds
		if seconds <= 0 {
			seconds = 600
		}
		gates += 2 * time.Duration(seconds) * minute / 60
	}
	// The reopenings of the session to correct a report (repair.go) have their own time: a stage
	// that used all of the agent's can still correct what the controller refused.
	repair := repairLimit(minute)
	limits := map[string]time.Duration{"preparation": stage, "agent": stage, "collection": stage, "gates": gates, "repair": repair}
	global := 3*stage + gates + repair
	outer, outerCancel := context.WithTimeoutCause(parent, global, phaseTimeout{"execução completa"})
	ctx, cancel := context.WithCancelCause(outer)
	b := &PhaseBudget{cancel: cancel, used: map[string]time.Duration{}, limits: limits, global: global, stopOuter: outerCancel, created: time.Now()}
	ctx = context.WithValue(ctx, phaseKey{}, b)
	b.set("preparation")
	return ctx, b, func() {
		b.mu.Lock()
		if b.timer != nil {
			b.timer.Stop()
		}
		if b.agentTimer != nil {
			b.agentTimer.Stop()
		}
		b.mu.Unlock()
		cancel(nil)
		outerCancel()
	}
}

func (b *PhaseBudget) set(phase string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished {
		return
	}
	if b.phase == phase {
		return
	}
	if b.timer != nil {
		b.timer.Stop()
	}
	if b.phase != "" {
		b.used[b.phase] += time.Since(b.started)
	}
	b.phase, b.started = phase, time.Now()
	if phase == "agent" && !b.agentStarted {
		b.agentStarted = true
		b.agentTimer = time.AfterFunc(b.limits["agent"], b.endAgent)
	}
	left := b.limits[phase] - b.used[phase]
	names := map[string]string{"preparation": "preparação e transferência", "agent": "execução do agente", "collection": "coleta", "gates": "verificações", "repair": "correção do parecer"}
	started := b.started
	b.timer = time.AfterFunc(left, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if !b.finished && b.phase == phase && b.started == started && !(phase == "agent" && b.agentOver) {
			b.cancel(phaseTimeout{names[phase]})
		}
	})
}

// endAgent ends the run when the time of its agent is over.
func (b *PhaseBudget) endAgent() {
	b.mu.Lock()
	cancel, over := b.cancel, b.agentOver
	b.mu.Unlock()
	if !over {
		cancel(phaseTimeout{agentDeadline})
	}
}

// ExtendAfterAgent gives a run whose agent ran out of time a context that is alive again, so
// that what the agent delivers when its session is reopened (the partial report, repair.go)
// can be collected, validated and applied instead of lost. Only the deadline of the agent is
// lifted: the cancellation of parent (a pause, a stop of the controller), the limit of the
// whole run and the limits of the phases after the agent go on counting. It returns false for
// any other end of the context, and for a budget a salvage already froze (BeginRecovery).
func ExtendAfterAgent(ctx, parent context.Context) (context.Context, context.CancelFunc, bool) {
	b, ok := ctx.Value(phaseKey{}).(*PhaseBudget)
	var cause phaseTimeout
	if !ok || ctx.Err() == nil || parent.Err() != nil || !errors.As(context.Cause(ctx), &cause) || cause.name != agentDeadline {
		return nil, nil, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	left := b.global - time.Since(b.created)
	if b.finished || left <= 0 {
		return nil, nil, false
	}
	outer, outerCancel := context.WithTimeoutCause(context.WithoutCancel(ctx), left, phaseTimeout{"execução completa"})
	next, cancel := context.WithCancelCause(outer)
	stopParent := context.AfterFunc(parent, func() { cancel(context.Cause(parent)) })
	// The timers of the phases end the run through the budget: from here on, this context.
	b.cancel, b.agentOver = cancel, true
	if b.agentTimer != nil {
		b.agentTimer.Stop()
	}
	if b.phase == "agent" {
		// The agent is no longer running, whoever sets the next phase.
		b.used["agent"] += time.Since(b.started)
		b.phase = ""
		if b.timer != nil {
			b.timer.Stop()
		}
	}
	return next, func() { stopParent(); cancel(nil); outerCancel() }, true
}

func SetPhase(ctx context.Context, phase string) {
	if b, ok := ctx.Value(phaseKey{}).(*PhaseBudget); ok {
		b.set(phase)
	}
}

// EndAgent is called only when the host observed the process exit. A guest marker cannot
// cancel the hard execution deadline, even if it claims collection has already started.
func EndAgent(ctx context.Context) {
	if b, ok := ctx.Value(phaseKey{}).(*PhaseBudget); ok {
		b.mu.Lock()
		if b.agentTimer != nil {
			b.agentTimer.Stop()
		}
		b.mu.Unlock()
	}
}

// StartAgentDeadline is authoritative: the host starts it before asking the VM to run
// the stage script. Guest preparation still counts here, as it did before phase budgets.
// Markers only refine measurements; they cannot postpone this deadline.
func StartAgentDeadline(ctx context.Context) {
	if b, ok := ctx.Value(phaseKey{}).(*PhaseBudget); ok {
		b.mu.Lock()
		defer b.mu.Unlock()
		if !b.agentStarted {
			b.agentStarted = true
			b.agentTimer = time.AfterFunc(b.limits["agent"], b.endAgent)
		}
	}
}

func (b *PhaseBudget) Times(interrupted bool) core.PhaseTimes {
	b.mu.Lock()
	defer b.mu.Unlock()
	used := func(p string) int64 {
		d := b.used[p]
		if b.phase == p {
			d += time.Since(b.started)
		}
		return d.Milliseconds()
	}
	recovery := int64(0)
	if !b.recoveryAt.IsZero() {
		recovery = time.Since(b.recoveryAt).Milliseconds()
	}
	return core.PhaseTimes{PreparationMS: used("preparation"), AgentMS: used("agent") + used("repair"), GatesMS: used("gates"), CollectionMS: used("collection"), RecoveryMS: recovery, GlobalLimitMS: b.global.Milliseconds(), Interrupted: interrupted}
}

// BeginRecovery freezes an already observed failure before a VM salvage copy.
// Normal successful delivery still obeys the execution budget. Once frozen,
// later cleanup deadlines cannot rename the original failure or approve it.
func BeginRecovery(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	err = BudgetError(ctx, err)
	if b, ok := ctx.Value(phaseKey{}).(*PhaseBudget); ok {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.finished {
			return b.finalError
		}
		b.finished, b.finalError, b.recoveryAt = true, err, time.Now()
		if b.phase != "" {
			b.used[b.phase] += time.Since(b.started)
			b.phase = ""
		}
		if b.timer != nil {
			b.timer.Stop()
		}
		if b.agentTimer != nil {
			b.agentTimer.Stop()
		}
		b.stopOuter()
	}
	return err
}

// watchAgent marks the boundaries written by the stage script. It never runs for gates,
// nor trusts timestamps from the guest. Host collection starts after the job ended.
func watchAgent(ctx context.Context, dir string) func() {
	if _, ok := ctx.Value(phaseKey{}).(*PhaseBudget); !ok {
		return func() {}
	}
	done, closed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(closed)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := os.Stat(filepath.Join(dir, "agent.done")); err == nil {
					SetPhase(ctx, "collection")
					return
				}
				if _, err := os.Stat(filepath.Join(dir, "agent.started")); err == nil {
					SetPhase(ctx, agentPhase(ctx))
				}
			}
		}
	}()
	return func() { close(done); <-closed }
}

func BudgetError(ctx context.Context, err error) error {
	if b, ok := ctx.Value(phaseKey{}).(*PhaseBudget); ok {
		b.mu.Lock()
		finished, final := b.finished, b.finalError
		b.mu.Unlock()
		if finished {
			if errors.Is(err, final) {
				return err
			}
			return final
		}
	}
	if err != nil && ctx.Err() != nil {
		cause := context.Cause(ctx)
		var phase phaseTimeout
		// Only our own deadline changes the name of an error. A parent deadline may
		// already carry a VM diagnostic; replacing it with context.Cause loses that.
		if errors.As(cause, &phase) && !errors.Is(err, cause) {
			if err == ctx.Err() {
				return cause
			}
			return fmt.Errorf("%w (%v)", cause, err)
		}
	}
	return err
}
