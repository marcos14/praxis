package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

var ErrExecutionBudget = errors.New("limite de tentativas atingido; oriente com uma condição nova para autorizar uma tentativa adicional")

func budgetGuard(d core.Demand) error {
	if d.ExecutionBudget.Exhausted() {
		return ErrExecutionBudget
	}
	return nil
}

// Reserve before any paid or product work. Recovery reads this same durable counter even
// when the controller died before it could finish the run record.
func (e *Engine) reserveAttempt(d *core.Demand) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := budgetGuard(*d); err != nil {
		return err
	}
	d.ExecutionBudget.Init()
	if d.ExecutionBudget.Attempts >= d.ExecutionBudget.AttemptLimit {
		d.ExecutionBudget.Blocked = "attempts"
		return ErrExecutionBudget
	}
	d.ExecutionBudget.Attempts++
	var saved core.Demand
	if err := e.Store.Get("demand", d.ID, &saved); err != nil {
		return err
	}
	saved.ExecutionBudget = d.ExecutionBudget
	return e.Store.Put("demand", d.ID, saved)
}

// The scope is the failing phase/check and its administered time allowance. A changed
// allowance is a new condition, while a resume, new candidate or new cycle is not.
func operationalKey(d core.Demand, reason, check string) string {
	limit := d.Product.StageTimeoutMinutes
	for _, c := range d.Product.Checks {
		if c.Name == check {
			limit = c.TimeoutSeconds
			break
		}
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", d.Stage, reason, check, limit)))
	return fmt.Sprintf("%x", sum[:12])
}

func budgetConditionChanged(before, after core.Demand) bool {
	key := before.ExecutionBudget.Blocked
	if key == "" || key == "attempts" || key == "integration" {
		return false
	}
	checks := []string{""}
	for _, c := range before.Product.Checks {
		checks = append(checks, c.Name)
	}
	for _, check := range checks {
		if operationalKey(before, "timeout", check) == key && operationalKey(after, "timeout", check) != key {
			return true
		}
	}
	return false
}

func recordOperational(d *core.Demand, reason, check string) bool {
	b := &d.ExecutionBudget
	b.Init()
	key := operationalKey(*d, reason, check)
	if b.OperationalLimits[key] == 0 {
		b.OperationalLimits[key] = 3
	}
	b.Operational[key]++
	if b.Operational[key] >= b.OperationalLimits[key] {
		b.Blocked = key
	}
	return b.Exhausted()
}

func operationalError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, runner.ErrVMHung) || errors.Is(err, runner.ErrGateSessionLost) {
		return "infrastructure"
	}
	if fromAgent(err) && infraRun(err.Error()) {
		return "infrastructure"
	}
	var infrastructure *runner.InfrastructureError
	if errors.As(err, &infrastructure) {
		return "infrastructure"
	}
	return ""
}

func (e *Engine) stopOperational(d *core.Demand, failures []core.CheckFailure) {
	d.GateFeedback = failures
	d.TestedSHA, d.ReviewedSHA = "", ""
	d.Status = "failed"
	d.Feedback = nil
	for _, f := range failures {
		d.Feedback = append(d.Feedback, f.Check+": "+f.Message+". Consulte a execução e suas evidências.")
	}
	if d.AutoRetry && e.recoverChecks(d, failures) {
		// Back in the queue as a person's retry would put it, or stopped as a failure of the Praxis
		// (decision 100, recovery.go).
		return
	}
	for _, f := range failures {
		if f.Reason == "timeout" || f.Reason == "infrastructure" {
			recordOperational(d, f.Reason, f.Check)
		}
	}
	d.Error = "Verificação interrompida; não comprova defeito funcional. " + strings.Join(d.Feedback, " ")
	if d.ExecutionBudget.Exhausted() {
		d.Error += " " + ErrExecutionBudget.Error() + "."
	}
	e.waitHuman(*d, "error", d.Error)
}

// integrate accounts for reviewing/resolving the target independently of functional rework.
func (e *Engine) integrate(d *core.Demand, feedback []string, reserved ...bool) {
	if core.Manual(*d) || core.TestOnly(*d) {
		e.rework(d, feedback)
		return
	}
	d.ExecutionBudget.Init()
	d.Feedback = feedback
	d.TestedSHA, d.ReviewedSHA = "", ""
	already := len(reserved) > 0 && reserved[0]
	if !already && d.ExecutionBudget.Integrations >= d.ExecutionBudget.IntegrationLimit {
		d.Stage = core.Development
		d.ExecutionBudget.Blocked = "integration"
		d.Status, d.Error = "failed", "Limite de tentativas de integração atingido. "+strings.Join(feedback, " ")
		if d.AutoRetry {
			// Cost, with what conflicts and with which commit (decision 100).
			d.Error = core.IntegrationStopText(*d, "")
		}
		e.waitHuman(*d, "error", d.Error)
		return
	}
	if !already {
		d.ExecutionBudget.Integrations++
	}
	d.Stage, d.Status, d.Error = core.Development, "queued", ""
	e.Store.Event(d.ID, "integration", fmt.Sprintf("Tentativa de integração %d de %d, sem gastar ciclo funcional: %s", d.ExecutionBudget.Integrations, d.ExecutionBudget.IntegrationLimit, strings.Join(feedback, "; ")))
}

func (e *Engine) reserveTargetIntegration(d *core.Demand) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	d.ExecutionBudget.Init()
	if d.ExecutionBudget.Integrations >= d.ExecutionBudget.IntegrationLimit {
		d.ExecutionBudget.Blocked = "integration"
		return ErrExecutionBudget
	}
	d.ExecutionBudget.Integrations++
	var saved core.Demand
	if err := e.Store.Get("demand", d.ID, &saved); err != nil {
		return err
	}
	saved.ExecutionBudget = d.ExecutionBudget
	return e.Store.Put("demand", d.ID, saved)
}

// grantAttempt is only reached by explicit human guidance. The counters are never erased.
func grantAttempt(d *core.Demand) bool {
	b := &d.ExecutionBudget
	if !b.Exhausted() {
		return false
	}
	b.Init()
	switch b.Blocked {
	case "attempts":
		b.AttemptLimit = b.Attempts + 1
	case "integration":
		b.IntegrationLimit = b.Integrations + 1
		if d.Stage == core.Development {
			b.Integrations++
		}
	default:
		b.OperationalLimits[b.Blocked] = b.Operational[b.Blocked] + 1
	}
	b.Blocked = ""
	return true
}

func checkFailure(r core.CheckResult, err error, runID string) *core.CheckFailure {
	if r.Passed && err == nil {
		return nil
	}
	reason, message := "functional", "O comando oficial reprovou"
	if r.TimedOut {
		reason, message = "timeout", "Limite de tempo da verificação esgotado"
	} else if errors.Is(err, context.DeadlineExceeded) {
		reason, message = "timeout", "Execução interrompida pelo limite de tempo; duração completa desconhecida"
	} else if operationalError(err) == "infrastructure" {
		reason, message = "infrastructure", "Ambiente de execução indisponível"
		// The command ran to the end and the controller refused what the tool reported: it
		// stays operational (no rework, no waiver), but it is not an unavailable environment.
		// The rule is controller text (runner.CaseReportError), safe outside the output.
		var refused *runner.CaseReportError
		if errors.As(err, &refused) {
			message = "O controlador recusou o relatório por caso da ferramenta (" + refused.Rule + "); o comando da verificação terminou e o resultado dele está na saída"
		}
	}
	// Raw diagnostics belong only in the separately redacted output. They may contain
	// arbitrary guest text and values of the test environment, not just credential patterns.
	if errors.Is(err, runner.ErrVMHung) {
		message += ": VM travada"
	}
	summary := r.CaseResults.Summary()
	evidence, cut := caseEvidenceSummary(r)
	return &core.CheckFailure{Reason: reason, Check: r.Name, Message: message, RunID: runID, Evidence: evidence, EvidenceTruncated: cut, Cases: summary.FailedIDs(), CaseResults: summary}
}
