package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// One round of the official checks of the product on the candidate of a demand: what testing ran
// after its agent until decision 93, which also runs it after development (commitchecks.go).

// roundResult is what one round found. failures are the texts development receives, structured the
// failures as the prompt shows them; reused says the hermetic reuse of a whole round (decision 63)
// answered it.
type roundResult struct {
	failures                []string
	structured              []core.CheckFailure
	operational, functional bool
	reused                  bool
	durationMS              int64
}

func (rr roundResult) passed() bool { return len(rr.failures) == 0 }

// applicable are the files the demand changed and the checks that run for them: a check with paths
// runs only when the demand changed a file that matches them (core.Check.Applies).
func (e *Engine) applicable(ctx context.Context, d core.Demand) ([]string, []core.Check, error) {
	from := d.TargetSHA
	if from == "" {
		from = d.BaseSHA
	}
	changedFiles, err := gitops.Run(ctx, d.Workspace, "", "", nil, "-c", "core.quotepath=false", "diff", "--name-only", from, d.CandidateSHA)
	if err != nil {
		return nil, nil, err
	}
	touched := []string{}
	for _, name := range strings.Split(string(changedFiles), "\n") {
		if name = strings.TrimSpace(name); name != "" {
			touched = append(touched, name)
		}
	}
	applicable := []core.Check{}
	for _, check := range d.Product.Checks {
		if check.TimeoutSeconds <= 0 {
			check.TimeoutSeconds = 600
		}
		if check.Applies(touched) {
			applicable = append(applicable, check)
		}
	}
	return touched, applicable, nil
}

// officialRound runs the checks of the product on d.CandidateSHA and leaves their results in
// r.Checks (replacing the ones of an earlier round of the same run, whose evidence is set aside).
// gateReuse, when not nil, receives the hermetic reuse of a whole round (decision 63), which only
// the end of testing uses.
func (e *Engine) officialRound(ctx context.Context, d *core.Demand, r *core.Run, env runner.TestEnv, decisions []core.PreexistingDecision, gateReuse **gateRoundReuse) (roundResult, error) {
	var out roundResult
	runner.SetPhase(ctx, "gates")
	gateDir := filepath.Join(e.Root, "runs", r.ID, "gates")
	output := filepath.Join(e.Root, "runs", r.ID, "output")
	if len(r.Checks) > 0 {
		// A second round of the same run: the copy is made again and the evidence of the first one
		// stays beside, out of the paths the new results name.
		os.RemoveAll(gateDir)
		setAsideGates(output)
		r.Checks = []core.CheckResult{}
	}
	gateBase, err := e.snapshot(ctx, d, gateDir)
	if err != nil {
		return out, err
	}
	// The environment of the demand back to the reference first, when the product asks (decision 102).
	if err := e.envBeforeChecks(ctx, *d, r); err != nil {
		return out, err
	}
	touched, applicable, err := e.applicable(ctx, *d)
	if err != nil {
		return out, err
	}
	// The executor sees only the gates that run: a shared VM follows them in order.
	gated := *d
	gated.Product.Checks = applicable
	// The gates receive the cases a human waived (PRAXIS_WAIVED_CASES): the tools of the
	// platform leave them out of the run.
	// Legacy names cannot select a stable failure signature. Observe every case;
	// exact selection under incident decisions is a separate contract (phase 2C).
	ctx = runner.WithWaivedCases(ctx, nil)
	caseSources := caseSourceDigest(ctx, d.Workspace, d.CandidateSHA)
	var reuse *gateRoundReuse
	if gateReuse != nil {
		ctx, reuse = e.prepareGateReuse(ctx, *d, r)
		*gateReuse = reuse
	}
	var observation *core.ObservationEnvironment
	if d.Product.Health != nil || len(decisions) > 0 {
		ctx, observation = e.observeEnvironment(ctx, *d, d.CandidateSHA, d.Workspace)
	}
	reused := e.loadGateReuse(*d, r, reuse)
	out.reused = reused
	if gateReuse != nil && d.Product.GateReuse != nil && d.Product.GateReuse.Hermetic && !reused {
		// Once this round must run again, an older success cannot hide its failure.
		_ = e.Store.Delete("gate_reuse", d.ID)
	}
	if gateReuse != nil && r.GateReuse != nil {
		e.Store.Event(d.ID, "gate_reuse", r.GateReuse.Reason)
	}
	// The gates of the round share one VM when the executor can (runner.GateOpener): a VM
	// for each costs a boot and the repository again. A session that is lost (hung VM,
	// gate over its limit) is dropped and the gates left get a VM each.
	var session runner.GateSession
	if opener, ok := e.Runner.(runner.GateOpener); ok && len(applicable) > 1 && !reused {
		if session, err = opener.OpenGates(ctx, gated, gateDir); err != nil {
			return out, err
		}
	}
	defer func() {
		if session != nil {
			session.Close()
		}
	}()
	run := func(check core.Check, live io.Writer) (core.CheckResult, error) {
		if session != nil {
			cr, err := session.Check(ctx, check, live)
			if !errors.Is(err, runner.ErrGateSessionLost) {
				return cr, err
			}
			session.Close()
			session = nil
			e.Store.Event(d.ID, "vm_retry", fmt.Sprintf("%s: a VM compartilhada das verificações não está mais disponível; esta e as próximas usam uma VM cada. %s", check.Name, security.Redact(err.Error())))
		}
		return e.Runner.Check(ctx, gated, gateDir, check, live)
	}
	// The checks that failed, by their place in r.Checks: their failures are counted after the
	// comparison with the base (decision 96, baseline.go), which may take some out of the demand.
	failing, functional := []int{}, []int{}
	checksToRun := d.Product.Checks
	if reused {
		checksToRun = nil // whole round only: no remaining gate can need skipped build outputs
	}
	for i, check := range checksToRun {
		if check.TimeoutSeconds <= 0 {
			check.TimeoutSeconds = 600
		}
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		if !check.Applies(touched) {
			note := "Não se aplica a esta demanda: nenhum arquivo alterado casa com " + strings.Join(check.Paths, ", ") + ". A verificação não foi executada."
			r.Checks = append(r.Checks, core.CheckResult{Name: check.Name, Kind: check.Kind, Command: check.Command, Passed: true, Skipped: true, Output: note})
			e.Store.Event(d.ID, "check", check.Name+": não se aplica (nenhum arquivo alterado casa com os caminhos da verificação)")
			continue
		}
		g := &gate{runID: r.ID, name: check.Name, kind: check.Kind, started: time.Now(), output: &runner.Recent{}}
		e.setGate(d.ID, g)
		cr, checkErr := run(check, g.output)
		if errors.Is(checkErr, runner.ErrVMHung) && ctx.Err() == nil {
			// Once, as for stages (retryHungVM): a second freeze fails the gate.
			reason, _, _ := strings.Cut(checkErr.Error(), " (")
			e.Store.Event(d.ID, "vm_retry", fmt.Sprintf("%s: %s. Nova tentativa automática da verificação numa VM nova.", check.Name, reason))
			cr, checkErr = run(check, g.output)
			cr.Output = "[primeira tentativa: " + reason + "; verificação repetida numa VM nova]\n" + cr.Output
		}
		e.setGate(d.ID, nil)
		if checkErr != nil && stageStopped(ctx) {
			// The stage was stopped while the check ran: what the executor returned is the stop, not a
			// result of the check. Nothing is recorded as reproved, compared with the base or decided
			// from it; the round ends here and the next entry of the stage runs it again (decision 105).
			e.Store.Event(d.ID, "check", check.Name+": "+e.stoppedText()+"; não é um resultado da verificação.")
			return out, ctx.Err()
		}
		cr.TimedOut = gateTimedOut(ctx, checkErr)
		complete := checkErr == nil || waivable(ctx, checkErr)
		cr.DurationComplete, cr.Environment = &complete, observation
		if reuse != nil && (checkErr != nil || !cr.Passed || checkReuseEvidence(filepath.Join(gateDir, core.EvidenceDir)) != nil) {
			reuse.valid = false
		}
		collectErr := keepEvidence(&cr, gateDir, output, i+1)
		caseErr := runner.NormalizeCases(&cr, d.ProductID, output, env.Values(), checkErr != nil && !waivable(ctx, checkErr), caseSources)
		maskErr := redactGate(&cr, output, env)
		checkErr = caseCheckError(checkErr, caseErr, collectErr, maskErr)
		complete = complete && (checkErr == nil || waivable(ctx, checkErr))
		e.validateObservation(d.Product, observation)
		if checkErr != nil {
			cr.Passed = false
		}
		if collectErr != nil || maskErr != nil {
			cr.Passed = false
			cr.CaseResults.State, cr.CaseResults.Comparable, cr.CaseResults.Reason = "indeterminate", false, "coleta ou mascaramento de evidências incompleto"
			cr.CaseResults.ReportState = "invalid"
		}
		if reuse != nil && (checkErr != nil || !cr.Passed) {
			reuse.valid = false
		}
		if reuse != nil && cr.CaseResults.ReportState != "absent" && (!cr.CaseResults.Comparable || cr.CaseResults.Counts.NotRun > 0) {
			reuse.valid = false
		}
		if reuse != nil {
			cr.Output = security.Redact(cr.Output)
			_, _, reuseErr := reusableEvidence(e.Root, r.ID, []core.CheckResult{cr}, true)
			if collectErr != nil || maskErr != nil || reuseErr != nil {
				reuse.valid = false
			}
		}
		cr.Failure = checkFailure(cr, checkErr, r.ID)
		if cr.Failure != nil && d.CommitChecks {
			// What development needs to correct it without running everything again (decision 93):
			// the end of the output, masked by redactGate and again here, and the evidence files.
			cr.Failure.OutputTail = core.OutputTail(security.Redact(cr.Output, env.Values()...), failureTailBytes)
			cr.Failure.Artifacts = clipList(cr.Artifacts, 20)
		}
		if err := e.applyExactDecisions(*d, &cr); err != nil {
			return out, err
		}
		out.durationMS += cr.DurationMS
		r.Checks = append(r.Checks, cr)
		e.Store.Event(d.ID, "check", check.Name+": "+fmt.Sprint(cr.Passed))
		if cr.EffectivePassed != nil && *cr.EffectivePassed {
			e.Store.Event(d.ID, "check", check.Name+": falhou; aceite efetivo por decisão exata: "+core.DecisionApplicationsText(cr))
			continue
		}
		if (checkErr != nil || !cr.Passed) && cr.Failure != nil {
			failing = append(failing, len(r.Checks)-1)
			if cr.Failure.Reason == "functional" {
				functional = append(functional, len(r.Checks)-1)
			}
		}
	}
	if len(functional) > 0 {
		// The VM of the demand serves the base next: the session of the round lets it go.
		if session != nil {
			session.Close()
			session = nil
		}
		e.compareWithBase(ctx, d, r, env, functional)
		if stageStopped(ctx) {
			// Stopped during the round on the base: the failures are not counted without their
			// comparison, which the next entry makes (decision 105).
			return out, ctx.Err()
		}
	}
	for _, i := range failing {
		cr := r.Checks[i]
		if cr.BaseCovered() {
			e.Store.Event(d.ID, "check", cr.Name+": "+core.BaselineLine(cr))
			continue
		}
		f, note := baseFailure(pendingDecisionFailure(cr), cr)
		out.structured = append(out.structured, f)
		out.operational = out.operational || cr.Failure.Reason == "timeout" || cr.Failure.Reason == "infrastructure"
		out.functional = out.functional || cr.Failure.Reason == "functional"
		out.failures = append(out.failures, cr.Name+": "+cr.Failure.Message+note+". Consulte os resultados e as evidências da execução.")
	}
	_, changed, err := gitops.Changes(ctx, gateDir, gateBase)
	if err != nil {
		return out, err
	}
	// A versioned file that the product's ignore rules also cover (build output committed by
	// mistake) is rebuilt by a gate without that being code the gate wrote.
	if changed, err = gitops.Versionable(ctx, gateDir, changed); err != nil {
		return out, err
	}
	if len(changed) > 0 {
		if reuse != nil {
			reuse.valid = false
		}
		out.functional = true
		out.failures = append(out.failures, "Verificações alteraram arquivos versionáveis: "+strings.Join(changed, ", "))
	}
	return out, nil
}

// stageStopped says that the stage itself was stopped while it ran (the controller is shutting down, a
// pause or a cancellation of the demand). A time limit of the stage also ends its context, with a cause
// that says so (runner.WithPhaseBudget): that is a limit, with a result of its own, and not a stop.
func stageStopped(ctx context.Context) bool {
	return ctx.Err() != nil && !errors.Is(context.Cause(ctx), context.DeadlineExceeded)
}

// stoppedText says, for the event of a check the stop of the stage interrupted, what stopped it.
func (e *Engine) stoppedText() string {
	e.mu.Lock()
	closing := e.envClosing
	e.mu.Unlock()
	if closing {
		return "interrompida pela parada do controlador, antes de terminar"
	}
	return "interrompida pela pausa ou pelo cancelamento da demanda, antes de terminar"
}

// failureTailBytes is how much of the end of the output of a failed check development receives.
const failureTailBytes = 4000

// setAsideGates moves the evidence of an earlier round of the run (output/gates) to
// output/gates-anterior-N, so that the paths of the new results never name an old file.
func setAsideGates(output string) {
	from := filepath.Join(output, "gates")
	if _, err := os.Lstat(from); err != nil {
		return
	}
	for n := 1; n < 100; n++ {
		to := filepath.Join(output, fmt.Sprintf("gates-anterior-%d", n))
		if _, err := os.Lstat(to); os.IsNotExist(err) {
			if os.Rename(from, to) == nil {
				return
			}
		}
	}
	os.RemoveAll(from)
}

func clipList(list []string, max int) []string {
	if len(list) <= max {
		return list
	}
	return append(append([]string{}, list[:max]...), fmt.Sprintf("… mais %d arquivo(s)", len(list)-max))
}
