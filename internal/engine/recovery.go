package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The re-entry of a stage after a failure of the platform (decision 100; core/recovery.go). What phase 1
// already does stays as it is: the report corrected in the session (decision 84), the partial report
// at the time limit (85), the wait for the environment of the product (86), an account without use
// left or with a refused credential (accounts.go), a server without room for a VM. This closes what
// still ended in an error waiting for a person: a failure with a known class goes back to the queue by
// itself, up to three times per class in the same stage and cycle, after a wait that holds no slot and
// no VM; a time limit once, right away, from where the stage stopped. When they run out, the demand
// stops as a failure of the Praxis, for whoever administers, and comes back by itself when the cause
// can be checked and passed. An error without a class stops as before, and is counted with its text.

// recoveryDelays are the waits before the first, second and third re-entry. Tests shorten them.
var recoveryDelays = []time.Duration{2 * time.Minute, 10 * time.Minute, 30 * time.Minute}

// recoveryWatchUnit is the unit of the watch of a cause after the stop (core.RecoveryWatchMinutes).
var recoveryWatchUnit = time.Minute

// maxRecoveryLines bounds the lines a demand keeps: the oldest leave first.
const maxRecoveryLines = 120

// The "never" reasons: errors with a known cause that a re-entry would not fix.
const (
	neverPublication   = "publication"   // a publication may have pushed or opened something already
	neverBudget        = "budget"        // the execution budget ran out
	neverReport        = "report"        // the report was refused after the corrections in the session
	neverConfiguration = "configuration" // the tool of a check reported its cases in a form the controller refuses
	neverAccess        = "access"        // a credential refused or no use left
)

// recoveryClass is the class of the error a stage of d ended with, or why it never re-enters by itself;
// both empty: an error without a class.
func recoveryClass(d core.Demand, err error) (class, never string) {
	text := security.Redact(err.Error())
	var refusal *runner.ReportRefusal
	var cases *runner.CaseReportError
	var down *runner.EnvironmentError
	var infra *runner.InfrastructureError
	switch {
	case d.Stage == core.Publish:
		return "", neverPublication
	case errors.Is(err, ErrExecutionBudget):
		return "", neverBudget
	case errors.As(err, &refusal):
		return "", neverReport
	case errors.As(err, &cases):
		return "", neverConfiguration
	}
	// The environment of the demand cannot be created as registered (decision 101): for whoever
	// administers, without a re-entry.
	var envConfig *envConfigError
	if errors.As(err, &envConfig) {
		return core.RecoverEnvConfig, ""
	}
	if sit := core.Classify(core.Demand{Status: "failed"}, text, nil); sit == core.SitCredential || sit == core.SitUsageLimit {
		return "", neverAccess
	}
	switch {
	case errors.As(err, &down):
		return core.RecoverEnvironment, ""
	case errors.Is(err, runner.ErrVMHung), errors.Is(err, runner.ErrGateSessionLost):
		return core.RecoverVM, ""
	case errors.Is(err, context.DeadlineExceeded):
		return core.RecoverTimeout, ""
	case fromAgent(err) && infraRun(text):
		return core.RecoverHarness, ""
	case errors.As(err, &infra):
		return core.RecoverContainer, ""
	}
	return "", ""
}

// lastStageRun is the last run of the stage of d: the one that just ended, recorded by Step.
func (e *Engine) lastStageRun(d core.Demand) core.Run {
	runs, _ := e.Store.Runs(d.ID)
	var last core.Run
	for _, r := range runs {
		if r.Stage == d.Stage && (last.ID == "" || earlier(last.StartedAt, r.StartedAt)) {
			last = r
		}
	}
	return last
}

// refusedAfterRepairs says that the run ended with its report still refused after the corrections in
// the session.
func refusedAfterRepairs(r core.Run) bool {
	n := len(r.Repairs)
	return n >= runner.MaxRepairs && r.Repairs[n-1].Result == "refused"
}

// partialEnd says that the run ended after the time of its agent ran out and its session was reopened
// for the partial report (decision 85, Run.Partial), whatever the verdict of that report: the cause of
// the end is the time limit. A cause that a re-entry would not fix still never re-enters.
func partialEnd(r core.Run, never string) bool {
	return r.Partial != nil && never != neverBudget && never != neverPublication && never != neverAccess && never != neverConfiguration
}

// recoveryText is the error of a failure as the records keep it: masked and cut.
func recoveryText(err error) string { return lineClip(security.Redact(err.Error()), 400) }

func recoveryOf(d *core.Demand) *core.Recovery {
	if d.Recovery == nil {
		d.Recovery = &core.Recovery{}
	}
	if d.Recovery.Tries == nil {
		d.Recovery.Tries = map[string]int{}
	}
	return d.Recovery
}

func addRecoveryLine(r *core.Recovery, l core.RecoveryLine) {
	r.Lines = append(r.Lines, l)
	if n := len(r.Lines); n > maxRecoveryLines {
		r.Lines = append([]core.RecoveryLine(nil), r.Lines[n-maxRecoveryLines:]...)
	}
}

// streak is the start of the failures in a row of key (now when this one is the first) and the waits
// of their re-entries, in minutes.
func streak(r *core.Recovery, key string, now string) (string, []int) {
	since, waits := now, []int{}
	for i := len(r.Lines) - 1; i >= 0; i-- {
		l := r.Lines[i]
		if core.RecoveryKey(l.Class, l.Stage, l.Iteration) != key {
			continue
		}
		if l.Result != core.RecoveryRetried {
			break
		}
		since = l.Since
		waits = append([]int{l.WaitMinutes}, waits...)
	}
	return since, waits
}

// reenter queues the stage of d again after a failure of class (text: its error), when the class still
// has a re-entry in this stage and cycle: true. The caller checked the execution budget. Otherwise it records
// the end of the re-entries (cost for a time limit; the stop of a failure of the Praxis, in d.Recovery.Stop,
// for the others) and returns false. The caller holds the demand and saves it.
func (e *Engine) reenter(d *core.Demand, class, text string) bool {
	r := recoveryOf(d)
	now := time.Now()
	at := now.UTC().Format(time.RFC3339Nano)
	key := core.RecoveryKey(class, d.Stage, d.Iteration)
	of, tries := core.RecoveryTries(class), r.Tries[key]
	since, waits := streak(r, key, at)
	line := core.RecoveryLine{Class: class, Stage: d.Stage, Iteration: d.Iteration, Of: of, Error: text, At: at, Since: since}
	if tries >= of {
		line.Result, line.EndedAt = core.RecoveryExhausted, at
		if core.TimeLimitClass(class) {
			line.Result = core.RecoveryCost
		}
		addRecoveryLine(r, line)
		r.Pending = nil
		if !core.TimeLimitClass(class) {
			r.Stop = &core.RecoveryStop{Class: class, Stage: d.Stage, Iteration: d.Iteration, Attempts: tries, Waits: waits, Error: text, At: at, Watch: core.RecoveryWatchMinutes(class)}
			if r.Stop.Watch > 0 {
				r.Stop.NextCheck = now.Add(time.Duration(r.Stop.Watch) * recoveryWatchUnit).UTC().Format(time.RFC3339Nano)
			}
		}
		return false
	}
	delay := time.Duration(0)
	if !core.TimeLimitClass(class) {
		delay = recoveryDelays[min(tries, len(recoveryDelays)-1)]
	}
	until := now.Add(delay)
	r.Tries[key] = tries + 1
	line.Attempt, line.WaitMinutes, line.Result = tries+1, int(delay/time.Minute), core.RecoveryRetried
	addRecoveryLine(r, line)
	r.Pending = &core.RecoveryWait{Class: class, Stage: d.Stage, Iteration: d.Iteration, Attempt: tries + 1, Of: of, At: at, Until: until.UTC().Format(time.RFC3339Nano)}
	d.Status, d.Error = "queued", ""
	when := "agora"
	if delay > 0 {
		when = fmt.Sprintf("em %s, às %s", waitText(delay), core.ClockText(until, now))
	}
	message := fmt.Sprintf("%s, ciclo %d: %s (%s). Nova tentativa automática %s (%d de %d), do mesmo commit, sem contar ciclo.", capitalStage(d.Stage), d.Iteration, core.RecoveryNames[class], text, when, tries+1, of)
	if class == core.RecoverTimeout {
		message += " A etapa continua de onde parou, com o parecer parcial e as notas de andamento."
	}
	e.Store.Event(d.ID, "auto_retry", message)
	core.AddAutoDecision(d, core.AutoDecision{Kind: core.AutoRetried, Stage: d.Stage, Iteration: d.Iteration, At: core.Now(), Text: message})
	return true
}

// budgetSnapshot is a copy of b that the stage cannot change.
func budgetSnapshot(b core.ExecutionBudget) core.ExecutionBudget {
	c := b
	c.Operational, c.OperationalLimits = map[string]int{}, map[string]int{}
	for k, v := range b.Operational {
		c.Operational[k] = v
	}
	for k, v := range b.OperationalLimits {
		c.OperationalLimits[k] = v
	}
	return c
}

// recoverStage handles a stage of d that ended with err under decision 100 (the run loop, after the waits
// of phase 1): true when the demand went back to the queue or stopped as a failure of the Praxis; false
// for the stop of before (an error without a class, a cause that never re-enters, a time limit again).
// before is the execution budget before the stage: a re-entry is not a stop a person retried, so its
// operational count stays as it was; the attempt it spent stays spent. The caller holds mu and saves.
func (e *Engine) recoverStage(d *core.Demand, err error, before core.ExecutionBudget) bool {
	class, never := recoveryClass(*d, err)
	last := e.lastStageRun(*d)
	partial := partialEnd(last, never)
	switch {
	case partial:
		// The partial report of decision 85 ended the stage without an approval: its verdict is what the
		// agent proved before its time ran out, so the class is the time limit, by the record of the run
		// and not by the text of the error.
		class, never = core.RecoverTimeout, ""
	case refusedAfterRepairs(last):
		// The controller refused the report after the corrections in the session (decision 84): what it
		// refused is in the work, which a re-entry would not change.
		class, never = "", neverReport
	case class == "" && never == "" && (last.Lost == core.LostUnfinished || last.Lost == core.LostRefused):
		// The verdict of the agent itself (it declared it could not finish) or a report the controller
		// refused is no failure of the platform: the stop of before, outside the errors without a class.
		return false
	}
	if class == "" {
		if never == "" {
			// The list of classes grows from these (decision 100): the measure counts them by text.
			e.Store.Event(d.ID, "auto_retry_unclassified", capitalStage(d.Stage)+": "+unclassifiedMark+recoveryText(err))
		}
		return false
	}
	text := recoveryText(err)
	if class == core.RecoverEnvironment {
		// The waits of decision 86 are over.
		e.environmentExhausted(d, text)
		e.platformStop(d)
		return true
	}
	after := budgetSnapshot(d.ExecutionBudget)
	d.ExecutionBudget.Operational, d.ExecutionBudget.Blocked = budgetSnapshot(before).Operational, before.Blocked
	if d.ExecutionBudget.Exhausted() {
		// The budget ran out before this failure: the stop of before.
		d.ExecutionBudget = after
		return false
	}
	if e.reenter(d, class, text) {
		return true
	}
	// The stop counts this failure in the budget, as before.
	d.ExecutionBudget = after
	if core.TimeLimitClass(class) {
		if partial && !errors.Is(err, context.DeadlineExceeded) {
			// A time limit again whose partial report ended the stage: the stop says it is the time
			// limit, cost, and not the verdict of the agent.
			d.Status = "failed"
			d.Error = fmt.Sprintf("Limite de tempo da etapa esgotado de novo depois da nova tentativa automática (%s, ciclo %d). O agente entregou o parecer parcial: %s. É teto de custo: uma pessoa amplia o limite da etapa ou orienta a demanda.", capitalStage(d.Stage), d.Iteration, text)
			e.waitHuman(*d, "error", d.Error)
			return true
		}
		// A time limit again: cost, the stop of before (a person extends the limit).
		return false
	}
	e.platformStop(d)
	return true
}

// recoverChecks is stopOperational under decision 100: official checks interrupted by the
// infrastructure, or by their own time limit, go back to the queue as a person's retry would, without
// the operational count; true when the demand went back to the queue or stopped as a failure of the
// Praxis. The caller already wrote what a person would read (Feedback, GateFeedback).
func (e *Engine) recoverChecks(d *core.Demand, failures []core.CheckFailure) bool {
	class := core.RecoverCheckTimeout
	for _, f := range failures {
		if f.Reason == "infrastructure" {
			class = core.RecoverChecks
		}
	}
	if d.ExecutionBudget.Exhausted() {
		return false
	}
	if e.reenter(d, class, lineClip(strings.Join(d.Feedback, " "), 400)) {
		return true
	}
	if core.TimeLimitClass(class) {
		return false
	}
	for _, f := range failures {
		if f.Reason == "timeout" || f.Reason == "infrastructure" {
			recordOperational(d, f.Reason, f.Check)
		}
	}
	e.platformStop(d)
	return true
}

// environmentExhausted records the stop of an environment that did not come back after the waits of
// decision 86: the controller checks it again by itself.
func (e *Engine) environmentExhausted(d *core.Demand, text string) {
	r := recoveryOf(d)
	now := time.Now()
	at := now.UTC().Format(time.RFC3339Nano)
	waits := []int{}
	for _, w := range environmentDelays {
		waits = append(waits, int(w/time.Minute))
	}
	since := at
	if d.EnvironmentWait != nil && d.EnvironmentWait.Since != "" {
		since = d.EnvironmentWait.Since
	}
	addRecoveryLine(r, core.RecoveryLine{Class: core.RecoverEnvironment, Stage: d.Stage, Iteration: d.Iteration, Error: text, At: at, Since: since, Result: core.RecoveryExhausted, EndedAt: at})
	r.Pending = nil
	watch := core.RecoveryWatchMinutes(core.RecoverEnvironment)
	r.Stop = &core.RecoveryStop{Class: core.RecoverEnvironment, Stage: d.Stage, Iteration: d.Iteration, Attempts: len(environmentDelays) + 1, Waits: waits, Error: text, At: at,
		Watch: watch, NextCheck: now.Add(time.Duration(watch) * recoveryWatchUnit).UTC().Format(time.RFC3339Nano)}
	d.EnvironmentWait = nil
}

// platformStop stops d as a failure of the Praxis (d.Recovery.Stop): for whoever administers, not for
// the owner of the demand nor for the coordinator, whose actions would only try again what the
// controller already tried. The stop is in the ledger and in the recurring causes like any other.
func (e *Engine) platformStop(d *core.Demand) {
	d.Status = "failed"
	d.Error = core.PlatformStopText(*d.Recovery.Stop)
	id, _ := e.Store.EventID(d.ID, "error", d.Error)
	e.recordStop(*d, "error", d.Error, id)
	e.recurringStop(*d, id)
	e.Store.Event(d.ID, core.NoticePraxisFailure, d.Error)
	if e.NotifyDefault == "" {
		// Without the webhook of the installation, the news of who administers is the way.
		return
	}
	label := core.NoticeNames[core.NoticePraxisFailure]
	secrets := []string{e.NotifyDefault}
	if env, err := e.testEnv(d); err == nil {
		secrets = append(secrets, env.Values()...)
	}
	text := noticeTextAsking(*d, e.currentProduct(*d).Name, core.NoticePraxisFailure, d.Error, "Para quem administra o Praxis: o dono da demanda não foi chamado.", "", e.PublicURL)
	e.deliver([]string{d.ID}, label, notify.GoogleChat{URL: e.NotifyDefault, Client: e.NotifyClient}, security.Redact(text, secrets...), secrets)
}

// probing says that the stage of d was queued to check whether the cause of its failure of the Praxis
// passed (watchRecovery).
func probing(d core.Demand) bool {
	return d.Recovery != nil && d.Recovery.Stop != nil && d.Recovery.Stop.Probing
}

// probeFailed puts d back at its stop, quietly, when the check of its cause failed again by the same
// class: no event, no notice, no attempt spent. The caller holds mu and saves.
func (e *Engine) probeFailed(d *core.Demand, err error, before core.ExecutionBudget) bool {
	s := d.Recovery.Stop
	if class, _ := recoveryClass(*d, err); class != s.Class {
		return false
	}
	d.ExecutionBudget = before
	s.Probing = false
	s.NextCheck = time.Now().Add(time.Duration(s.Watch) * recoveryWatchUnit).UTC().Format(time.RFC3339Nano)
	d.EnvironmentWait = nil
	d.Status, d.Error = "failed", core.PlatformStopText(*s)
	return true
}

// watchRecovery queues, under mu in Tick, the stage of each demand stopped by a failure of the Praxis
// whose cause can be checked and whose time to check came: the stage starts and its first step is
// the check (the environment of the product, the container of the stage). Without the rule, nothing.
func (e *Engine) watchRecovery(ds []core.Demand, now time.Time) {
	if !e.settings().AutoRetryOn() {
		return
	}
	for i := range ds {
		d := &ds[i]
		if d.Status != "failed" || d.Recovery == nil || d.Recovery.Stop == nil || d.Recovery.Stop.Watch == 0 || d.Recovery.Stop.Probing {
			continue
		}
		if _, running := e.active[d.ID]; running {
			continue
		}
		if next, err := time.Parse(time.RFC3339Nano, d.Recovery.Stop.NextCheck); err == nil && now.Before(next) {
			continue
		}
		d.Recovery.Stop.Probing = true
		d.Status, d.Error, d.UpdatedAt = "queued", "", core.Now()
		e.Store.Put("demand", d.ID, *d)
	}
}

// settleRecovery closes, after a stage ran, what the recovery of d waited for: the re-entry it queued
// (pending, as it was before the stage) passed when the stage ended without an error; the check of the
// cause of a failure of the Praxis passed when the stage did not fail by it again (probed). The caller
// holds mu and saves.
func (e *Engine) settleRecovery(d *core.Demand, err error, pending *core.RecoveryWait, probed bool) {
	r := d.Recovery
	if r == nil {
		return
	}
	if probed && r.Stop != nil && r.Stop.Probing {
		e.Store.Event(d.ID, "auto_retry_resumed", fmt.Sprintf("%s: a causa da falha do Praxis passou (%s); a demanda seguiu sozinha.", capitalStage(r.Stop.Stage), core.RecoveryNames[r.Stop.Class]))
		r.Stop = nil
	}
	if pending == nil || r.Pending == nil || r.Pending.At != pending.At {
		return
	}
	switch {
	case err == nil && d.Status != "failed":
		at := core.Now()
		key := core.RecoveryKey(pending.Class, pending.Stage, pending.Iteration)
		for i := len(r.Lines) - 1; i >= 0; i-- {
			l := &r.Lines[i]
			if core.RecoveryKey(l.Class, l.Stage, l.Iteration) == key && l.Result == core.RecoveryRetried {
				l.Result, l.EndedAt = core.RecoveryResolved, at
				break
			}
		}
		r.Pending = nil
		e.Store.Event(d.ID, "auto_retry_resolved", fmt.Sprintf("%s: a nova tentativa automática passou (%s, tentativa %d de %d).", capitalStage(pending.Stage), core.RecoveryNames[pending.Class], pending.Attempt, pending.Of))
	case d.Status == "failed":
		r.Pending = nil
	}
}

// recoveryWaiting says that d waits for a re-entry queued for later (the scheduler leaves it).
func recoveryWaiting(d core.Demand, now time.Time) bool {
	_, _, ok := core.RecoveryWaiting(d, now)
	return ok
}

// retryNow is the retry of a person under decision 100: the stop of a failure of the Praxis ends and its
// class starts its re-entries again; a re-entry waiting runs now.
func retryNow(d *core.Demand) {
	r := d.Recovery
	if r == nil {
		return
	}
	if s := r.Stop; s != nil {
		delete(r.Tries, core.RecoveryKey(s.Class, s.Stage, s.Iteration))
		r.Stop = nil
	}
	if r.Pending != nil {
		r.Pending.Until = core.Now()
	}
}

// recordConflict keeps, under the rule, the last conflict with the target branch for the stop at the
// limit of integrations.
func recordConflict(d *core.Demand, target string, files []string) {
	if !d.AutoRetry {
		return
	}
	recoveryOf(d).Conflict = &core.TargetConflict{Target: target, Files: append([]string(nil), files...), At: core.Now()}
}

// retrySection is the note of a re-entry after the time limit of the stage (decision 100): it continues
// from where the stage stopped. Empty for any other entry.
func retrySection(d core.Demand) string {
	if !d.AutoRetry || d.Recovery == nil || d.Recovery.Pending == nil {
		return ""
	}
	p := d.Recovery.Pending
	if p.Class != core.RecoverTimeout || p.Stage != d.Stage || p.Iteration != d.Iteration {
		return ""
	}
	return runner.TimeoutResumeSection()
}
