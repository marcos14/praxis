package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The correction of a report in the session of its stage (decision 84).
//
// A stage that ran for hours used to be lost when the controller could not accept its report
// for a reason of form: a finding worded again, an evidence that names no file of the output,
// an approval that lists a failed test. The work was done; only the report was wrong. Now the
// controller reopens the session of the agent, on the machine that ran the stage, says what it
// refused, and validates the report delivered again as it validated the first one. The rules
// do not change: what is refused twice more fails the stage as before.

// reportRefusal says why the controller cannot accept what the stage delivered, when the
// reason is in the report or in the delivery itself: what the agent corrects without doing the
// stage again. It returns "" for an acceptable delivery and for a failure of another kind (the
// machine, the account, the time), which no reopening corrects.
//
// It decides nothing: Step validates the delivery again, with the same functions, and it is
// Step that refuses or accepts. So it only has to never refuse what Step would accept.
func (e *Engine) reportRefusal(ctx context.Context, d core.Demand, runID string, res runner.Result, runErr error, workspace, baseline string, credentials []string, env runner.TestEnv) string {
	if runErr != nil {
		var refusal *runner.ReportRefusal
		if errors.As(runErr, &refusal) {
			return refusal.Error()
		}
		return ""
	}
	report := res.Report
	if d.Stage == core.Analysis && report.Verdict == "blocked" && len(report.Preexisting) > 0 {
		// Step may take this stop as an approval (decision 35), by what the prerequisites say.
		return ""
	}
	var round *core.Run
	if d.Stage == core.Review && d.DecisionValidationRunID != "" {
		var observed core.Run
		if e.Store.Get("run", d.DecisionValidationRunID, &observed) != nil || e.validateDecisionRound(&d, &observed) != nil {
			return ""
		}
		round = &observed
	}
	if err := e.validateReportDecisions(d, d.Stage, report, round, d.Stage == core.Development || d.Stage == core.Testing); err != nil {
		return err.Error()
	}
	judged, _, err := e.judge(ctx, d, report, runID)
	if err != nil {
		return err.Error()
	}
	if _, err := core.ConsolidateFindingsKeep(d.FindingsLedger, judged, d.Stage, convergenceRule(d), keptConfirmations(d)); err != nil {
		return err.Error()
	}
	held := d.Stage != core.Analysis && report.Verdict == "blocked" && len(report.Preexisting) > 0
	if held || (d.Stage == core.Analysis && report.Verdict == "passed") {
		if err := core.ValidatePreexisting(report.Preexisting, d.Product.Checks); err != nil {
			return "parecer inválido: " + err.Error()
		}
	}
	if d.Stage == core.Analysis && report.Verdict == "changes_requested" && d.Kind == core.Improvement {
		return "a análise de uma melhoria não pede correções: entregue a proposta (passed) ou explique o impedimento (blocked)"
	}
	if d.Stage == core.Analysis && report.Verdict == "changes_requested" && d.Kind == core.Bug {
		return "a análise de uma correção não pede correções: entregue o parecer com a declaração de regra de negócio (passed) ou explique o impedimento (blocked)"
	}
	if d.Stage == core.Development && report.Verdict == "blocked" {
		// A development that stopped delivers no change: Step does not look at its files.
		return ""
	}
	patch, files, err := gitops.Changes(ctx, workspace, baseline)
	if err != nil {
		return ""
	}
	for _, value := range credentials {
		if len(value) > 12 && strings.Contains(string(patch), value) {
			return "a entrega contém uma credencial de execução; alteração recusada"
		}
	}
	if err = envInPatch(patch, env); err != nil {
		return err.Error()
	}
	if (d.Stage == core.Analysis || d.Stage == core.Review) && len(files) > 0 {
		return "etapa de leitura alterou o código; parecer recusado (arquivos alterados: " + listed(files) + ")"
	}
	if d.Stage == core.Testing {
		for _, f := range files {
			if !core.TestPath(d.Product.TestPatterns, f) {
				return fmt.Sprintf("testador alterou arquivo fora dos padrões de teste: %s (padrões de teste do produto: %s)", f, strings.Join(d.Product.TestPatterns, ", "))
			}
		}
	}
	return ""
}

func listed(files []string) string {
	if len(files) > 10 {
		return strings.Join(files[:10], ", ") + fmt.Sprintf(" e mais %d", len(files)-10)
	}
	return strings.Join(files, ", ")
}

// repairReport reopens the session of the stage while the controller cannot accept what it
// delivered, at most runner.MaxRepairs times. It returns the delivery Step goes on with: the
// corrected one, or the last one refused, with its error. A reopening that itself fails (no
// session, the machine, the account, its time) changes nothing: the refusal it was to correct
// stands. rotated are the credentials the harness renewed and then renewed again, which only
// have to be masked.
func (e *Engine) repairReport(ctx context.Context, d *core.Demand, r *core.Run, a core.Agent, req runner.Request, res runner.Result, runErr error, refusal func(runner.Result, error) string) (runner.Result, error, []string) {
	repairer, ok := e.Runner.(runner.Repairer)
	if !ok || !core.IsStage(r.Stage) {
		return res, runErr, nil
	}
	var rotated []string
	settle := func(result string) {
		if n := len(r.Repairs); n > 0 && r.Repairs[n-1].Result == "" {
			r.Repairs[n-1].Result = result
			_ = e.Store.Put("run", r.ID, *r)
		}
	}
	for attempt := 1; ctx.Err() == nil; attempt++ {
		why := refusal(res, runErr)
		if why == "" {
			if len(r.Repairs) > 0 {
				settle("corrected")
				e.Store.Event(d.ID, "report_repair", fmt.Sprintf("%s: o agente corrigiu o parecer na mesma sessão e o controlador o aceitou; a etapa não precisou ser refeita.", r.Stage))
			}
			break
		}
		settle("refused")
		if attempt > runner.MaxRepairs {
			break
		}
		if res.RefreshedCredential != "" {
			// The reopening signs in with the renewed credential; a failure of it must not lose it.
			if _, err := e.Vault.Put(a.CredentialID, res.RefreshedCredential); err != nil {
				return res, err, rotated
			}
			req.Credential = res.RefreshedCredential
		}
		why = security.Redact(why)
		r.Repairs = append(r.Repairs, core.ReportRepair{At: core.Now(), Refusal: why})
		_ = e.Store.Put("run", r.ID, *r)
		e.Store.Event(d.ID, "report_repair", fmt.Sprintf("%s: o controlador não pôde aceitar o parecer (%s). A sessão do agente foi reaberta para ele corrigir, sem refazer a etapa (correção %d de %d).", r.Stage, why, attempt, runner.MaxRepairs))
		reopening, cancel := context.WithTimeout(ctx, time.Duration(runner.RepairMinutes)*stageMinute)
		next, err := repairer.Repair(reopening, req, runner.RepairPrompt(why, attempt))
		cancel()
		runner.EndAgent(ctx)
		runner.SetPhase(ctx, "collection")
		if next.RefreshedCredential == "" {
			next.RefreshedCredential = res.RefreshedCredential
		} else if res.RefreshedCredential != "" {
			rotated = append(rotated, security.CredentialValues(res.RefreshedCredential)...)
		}
		var again *runner.ReportRefusal
		if err != nil && !errors.As(err, &again) {
			settle("failed")
			reason := security.Redact(err.Error())
			if len(reason) > 300 {
				reason = reason[:300] + "…"
			}
			e.Store.Event(d.ID, "report_repair", fmt.Sprintf("%s: a sessão do agente não pôde ser reaberta para corrigir o parecer (%s); vale a recusa original.", r.Stage, reason))
			res.RefreshedCredential = next.RefreshedCredential
			break
		}
		res, runErr = next, err
	}
	// The run was cancelled or ran out of time before the last answer was looked at.
	settle("interrupted")
	return res, runErr, rotated
}

// partialDelivery is what a stage does when the time of its agent ends (decision 85): instead
// of ending with nothing, the controller reopens the session of the agent, which the stop cut
// in the middle of the work, and asks for the report of what it had proved until then. With a
// report, it returns the context the stage goes on in (runner.ExtendAfterAgent) and ok; the
// caller stops that context. Without one (no session to reopen, another kind of failure, a
// reopening that delivered nothing) nothing changes: the stage ends by its time limit.
func (e *Engine) partialDelivery(ctx, parent context.Context, d *core.Demand, r *core.Run, req runner.Request, runErr error) (context.Context, context.CancelFunc, runner.Result, error, bool) {
	repairer, can := e.Runner.(runner.Repairer)
	if runErr == nil || !can || !core.IsStage(r.Stage) {
		return nil, nil, runner.Result{}, nil, false
	}
	extended, stop, ok := runner.ExtendAfterAgent(ctx, parent)
	if !ok {
		return nil, nil, runner.Result{}, nil, false
	}
	r.Partial = &core.PartialDelivery{At: core.Now()}
	_ = e.Store.Put("run", r.ID, *r)
	e.Store.Event(d.ID, "partial_delivery", fmt.Sprintf("%s: o tempo do agente acabou. A sessão dele foi reaberta para entregar o parecer do que já comprovou, em até %d min, em vez de a etapa terminar sem nada.", r.Stage, runner.PartialMinutes))
	reopening, cancel := context.WithTimeout(extended, time.Duration(runner.PartialMinutes)*stageMinute)
	res, err := repairer.Repair(reopening, req, runner.PartialPrompt(r.Stage))
	cancel()
	runner.EndAgent(extended)
	runner.SetPhase(extended, "collection")
	var refusal *runner.ReportRefusal
	if err != nil && !errors.As(err, &refusal) {
		stop()
		r.Partial.Result = "failed"
		_ = e.Store.Put("run", r.ID, *r)
		reason := security.Redact(err.Error())
		if len(reason) > 300 {
			reason = reason[:300] + "…"
		}
		e.Store.Event(d.ID, "partial_delivery", fmt.Sprintf("%s: o agente não entregou o parecer parcial (%s); a etapa termina pelo limite de tempo.", r.Stage, reason))
		return nil, nil, runner.Result{}, nil, false
	}
	r.Partial.Result = "delivered"
	_ = e.Store.Put("run", r.ID, *r)
	return extended, stop, res, err, true
}
