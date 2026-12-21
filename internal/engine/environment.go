package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The wait for the environment of the product (decision 86). A stage whose check of the
// environment failed (runner.EnvironmentError) started no agent and proved nothing about the
// work: the demand goes back to the queue and the stage starts again from the same commit after
// a while, when the check runs again. No rework cycle is counted, no attempt of the execution
// budget is spent and no person is called while the environment may come back by itself.
// After the last wait the demand fails as any error does, saying what the check printed, and a
// person (or the coordinator) sees a problem of the environment, not of the demand.

// environmentDelays is how long the demand waits before each new check. Tests shorten it.
var environmentDelays = []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 30 * time.Minute}

// environmentDown requeues a stage that did not start because the environment of its product
// did not pass the check. It returns false for any other error, and when the waits are over:
// the demand then fails with the error. The caller holds mu and saves the demand.
func (e *Engine) environmentDown(d *core.Demand, err error) bool {
	// The controller repaired the environment of the demand (decision 102): again now, without a wait.
	var repaired *envRepairedError
	if errors.As(err, &repaired) {
		d.Status, d.Error = "queued", ""
		return true
	}
	var down *runner.EnvironmentError
	if !errors.As(err, &down) {
		return false
	}
	now := time.Now()
	wait := core.EnvironmentWait{Since: now.UTC().Format(time.RFC3339Nano)}
	if d.EnvironmentWait != nil {
		wait = *d.EnvironmentWait
	}
	wait.Attempts++
	if wait.Attempts > len(environmentDelays) {
		d.EnvironmentWait = nil
		e.Store.Event(d.ID, "environment_wait", fmt.Sprintf("%s: o ambiente de teste do produto não voltou depois de %d conferências; a demanda para e espera uma pessoa.", capitalStage(d.Stage), len(environmentDelays)+1))
		return false
	}
	delay := environmentDelays[wait.Attempts-1]
	wait.Until = now.Add(delay).UTC().Format(time.RFC3339Nano)
	wait.Reason = security.Redact(down.Error())
	d.EnvironmentWait = &wait
	d.Status, d.Error = "queued", ""
	e.Store.Event(d.ID, "environment_wait", fmt.Sprintf("%s: %s. Nova conferência em %s (espera %d de %d). A etapa recomeça do mesmo commit, sem contar ciclo.", capitalStage(d.Stage), wait.Reason, waitText(delay), wait.Attempts, len(environmentDelays)))
	return true
}

// environmentWaiting reports a demand that still waits for the next check of its environment.
func environmentWaiting(d core.Demand, now time.Time) bool {
	if d.EnvironmentWait == nil {
		return false
	}
	until, err := time.Parse(time.RFC3339Nano, d.EnvironmentWait.Until)
	return err == nil && now.Before(until)
}

func waitText(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}
