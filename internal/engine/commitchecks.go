package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The official checks once per commit (decision 93). Development delivers a commit and the
// controller runs the checks of the product on it in the same run: a failure of the code goes back
// to development with what failed, without starting a tester. Testing receives the result and does
// not repeat it; at its end the checks run again only when the tester changed files, otherwise the
// result of the commit is copied, marked as reused. A commit that reaches testing without a result
// gets one before the tester. A result is the result of the commit only when it passed or failed for
// the code with the environment of the product checked after the failure; it is reused only when
// it passed, and only under the same key.

// commitKeyContract versions what the key covers: a change of it makes every older result unusable.
const commitKeyContract = "commit-checks/1"

// commitKey is what the result of the checks of the candidate depends on: the tree of the commit (not
// the commit: a merge or a rebase that ends in the same files is the same code), the checks as frozen
// in the demand and the ones that apply to the files it changed, the environment they run in (image,
// platform, preparation, revision of the test environment and of the database selected, sources of
// compilation, material sent to the demand) and the decisions on failures (waived checks and cases,
// the decisions of the demand and of the product, the problems to resolve). Any of these changing
// makes the checks run again.
func (e *Engine) commitKey(ctx context.Context, d core.Demand, decisions []core.PreexistingDecision) (string, string, error) {
	out, err := gitops.Run(ctx, d.Workspace, "", "", nil, "rev-parse", d.CandidateSHA+"^{tree}")
	if err != nil {
		return "", "", err
	}
	tree := strings.TrimSpace(string(out))
	_, applicable, err := e.applicable(ctx, d)
	if err != nil {
		return "", "", err
	}
	type frozen struct {
		Name, Kind, Command string
		Paths               []string
	}
	type decision struct {
		ID, Action, Scope, ExpiresAt, RevokedAt, Check, Case string
		Revision                                             int
		WholeCheck                                           bool
	}
	type item struct {
		Decision                   string
		Checks, Cases, DecisionIDs []string
	}
	identity := struct {
		Contract, Tree                        string
		Checks                                []frozen
		Applicable                            []string
		Platform, RunnerImage, VMImage, Setup string
		Binding                               *core.InputBinding
		Database                              *core.DatabaseSelection
		Sources                               []core.DemandSource
		Supplements                           []string
		WaivedChecks, WaivedCases             map[string][]string
		Decisions                             []decision
		Preexisting                           []item
		// The revision of the reference of the environment of the demand (decision 101); empty without one.
		Environment string `json:",omitempty"`
	}{Environment: envRevision(ctx), Contract: commitKeyContract, Tree: tree, Platform: d.Product.Platform, RunnerImage: d.Product.RunnerImage, VMImage: d.Product.VMImage, Setup: d.Product.SetupCommand, Database: d.DatabaseSelection, WaivedChecks: core.WaivedChecks(d), WaivedCases: core.WaivedCases(d)}
	for _, c := range d.Product.Checks {
		identity.Checks = append(identity.Checks, frozen{c.Name, c.Kind, c.Command, c.Paths})
	}
	for _, c := range applicable {
		identity.Applicable = append(identity.Applicable, c.Name)
	}
	if reserved, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment); ok {
		b := reserved.binding
		identity.Binding = &b
	}
	for _, s := range runner.BuildSourcesFrom(ctx) {
		identity.Sources = append(identity.Sources, s.DemandSource)
	}
	for _, s := range d.Supplements {
		identity.Supplements = append(identity.Supplements, s.Attachment.ID)
	}
	for _, x := range decisions {
		identity.Decisions = append(identity.Decisions, decision{x.ID, x.Action, x.Scope, x.ExpiresAt, x.RevokedAt, x.Component.Check, x.Component.CaseID, x.Revision, x.WholeCheck})
	}
	if d.Preexisting != nil {
		for _, it := range d.Preexisting.Items {
			identity.Preexisting = append(identity.Preexisting, item{it.Decision, it.Checks, it.Cases, it.DecisionIDs})
		}
	}
	b, err := json.Marshal(identity)
	if err != nil {
		return "", "", err
	}
	return reuseHash(b), tree, nil
}

// commitRound gives the candidate of d the result of its checks for trigger. At the start of testing
// it runs only when the commit has no passed result under the key (outcome "": nothing ran). At the
// end of testing it keeps the round this run already made on the same commit, or reuses the passed
// result of the key from the run that has it, before running a new round. A functional failure is
// followed by the check of the environment of the product, when it has one: down is the error of an
// environment that failed it, and the failure is then not the result of the commit.
func (e *Engine) commitRound(ctx context.Context, d *core.Demand, r *core.Run, env runner.TestEnv, decisions []core.PreexistingDecision, trigger string, gateReuse **gateRoundReuse) (rr roundResult, outcome string, down error, err error) {
	key, tree, err := e.commitKey(ctx, *d, decisions)
	if err != nil {
		return rr, "", nil, err
	}
	switch trigger {
	case core.TriggerTestingStart:
		if core.PassedResult(*d, key) != nil {
			return rr, "", nil, nil
		}
	case core.TriggerTestingEnd:
		if keptRound(*r, key, d.CandidateSHA) {
			e.Store.Event(d.ID, "commit_checks", fmt.Sprintf("Verificações oficiais do commit %.12s: o testador não mudou arquivos; vale o resultado que esta rodada obteve no começo dos testes.", d.CandidateSHA))
			return rr, core.RoundPassed, nil, nil
		}
		if res := core.PassedResult(*d, key); res != nil && e.reuseCommit(d, r, *res, key) {
			return rr, core.RoundPassed, nil, nil
		}
	}
	revision := envRevision(ctx)
	if rr, err = e.officialRound(ctx, d, r, env, decisions, gateReuse); err != nil {
		return rr, "", nil, err
	}
	if envRevision(ctx) != revision {
		// The round restored the environment of the demand from a new reference (decision 102): its
		// result is the one of the new revision.
		if key, tree, err = e.commitKey(ctx, *d, decisions); err != nil {
			return rr, "", nil, err
		}
	}
	outcome = core.RoundPassed
	switch {
	case rr.passed():
	case rr.functional:
		outcome = core.RoundFunctional
		if down = e.environmentAfterFailure(ctx, *d, r, env); down != nil {
			outcome = core.RoundEnvironment
		}
	default:
		outcome = core.RoundOperational
	}
	if outcome == core.RoundFunctional && !rr.operational && len(rr.failures) == len(rr.structured) {
		// The same failures of the same code again, with development in between changing nothing
		// (decision 106, stalled.go): another return changes nothing, and the checks go on with a
		// reservation. A failure of the round that is not of a check (files the checks changed) and a
		// check that did not end are never released this way.
		if list, ok := e.stalledRound(*d, *r, tree); ok && len(list) == len(rr.structured) {
			e.reserveStalled(d, r, list)
			rr.failures, rr.structured, rr.functional = nil, nil, false
			outcome = core.RoundPassed
		}
	}
	round := core.CommitRound{Trigger: trigger, SHA: d.CandidateSHA, Key: key, Outcome: outcome, DurationMS: rr.durationMS, At: core.Now()}
	if r.CommitChecks == nil {
		r.CommitChecks = &core.RunCommitChecks{}
	}
	r.CommitChecks.Rounds = append(r.CommitChecks.Rounds, round)
	r.CommitChecks.Key = key
	failed, covered, whole, stalled := []string{}, []string{}, []string{}, []string{}
	for _, c := range r.Checks {
		switch {
		case c.Passed:
		case c.BaseStalled():
			stalled = append(stalled, c.Name)
		case c.Baseline != nil && c.Baseline.Result == core.BaseWhole:
			whole = append(whole, c.Name)
		case c.BaseCovered():
			covered = append(covered, c.Name)
		case !c.Waived && (c.EffectivePassed == nil || !*c.EffectivePassed):
			failed = append(failed, c.Name)
		}
	}
	if outcome == core.RoundPassed || outcome == core.RoundFunctional {
		core.RecordResult(d, core.CommitResult{Key: key, SHA: d.CandidateSHA, Tree: tree, RunID: r.ID, Trigger: trigger, Passed: outcome == core.RoundPassed, Failed: failed, Covered: covered, Whole: whole, Stalled: stalled, DurationMS: rr.durationMS, At: round.At})
	}
	e.Store.Event(d.ID, "commit_checks", roundText(round, failed, covered, whole, stalled))
	if r.Baseline != nil && len(r.Baseline.Rounds) > 0 && r.Baseline.Rounds[len(r.Baseline.Rounds)-1].Trigger == "" {
		r.Baseline.Rounds[len(r.Baseline.Rounds)-1].Trigger = trigger
	}
	return rr, outcome, down, nil
}

// roundText is the event of a round: a round that passed with checks that failed and did not return the
// demand, covered by the base (decision 96) or under the reservation of decision 106, says so instead
// of "passaram".
func roundText(round core.CommitRound, failed, covered, whole, stalled []string) string {
	head := fmt.Sprintf("Verificações oficiais do commit %.12s (%s)", round.SHA, core.TriggerNames[round.Trigger])
	switch round.Outcome {
	case core.RoundPassed:
		if notReturned := core.NotReturnedText(covered, whole, stalled); notReturned != "" {
			return head + ": não devolveram a demanda: " + notReturned + "; o resultado vale para as próximas etapas deste commit."
		}
		return head + ": passaram; o resultado vale para as próximas etapas deste commit."
	case core.RoundFunctional:
		return head + ": reprovaram (" + strings.Join(failed, ", ") + "); a reprovação é o resultado do commit."
	case core.RoundEnvironment:
		return head + ": reprovaram e a conferência do ambiente do produto falhou logo depois; a reprovação não vale como resultado do commit."
	}
	return head + ": interrompidas (tempo esgotado ou infraestrutura); não comprovam nada sobre o código e não viram resultado do commit."
}

// keptRound says that the last round of r ran on sha under key and passed: the round at the start of
// testing, when the tester changed nothing.
func keptRound(r core.Run, key, sha string) bool {
	if r.CommitChecks == nil || len(r.CommitChecks.Rounds) == 0 || r.CommitChecks.Key != key {
		return false
	}
	last := r.CommitChecks.Rounds[len(r.CommitChecks.Rounds)-1]
	return last.Key == key && last.SHA == sha && last.Outcome == core.RoundPassed && len(r.Checks) > 0
}

// reuseCommit copies into r the checks of the passed result res, from the run that holds them, marked
// as reused, and links their evidence into the output of r so the paths they name stay valid. A run
// that does not hold the checks of that key any more is not reused.
func (e *Engine) reuseCommit(d *core.Demand, r *core.Run, res core.CommitResult, key string) bool {
	if res.RunID == r.ID {
		return false
	}
	var origin core.Run
	if e.Store.Get("run", res.RunID, &origin) != nil || origin.DemandID != d.ID || origin.CommitChecks == nil || origin.CommitChecks.Key != key || len(origin.Checks) != len(d.Product.Checks) {
		return false
	}
	for i, c := range origin.Checks {
		if c.Name != d.Product.Checks[i].Name || c.Command != d.Product.Checks[i].Command {
			return false
		}
	}
	output := filepath.Join(e.Root, "runs", r.ID, "output")
	setAsideGates(output)
	if err := linkTree(filepath.Join(e.Root, "runs", origin.ID, "output", "gates"), filepath.Join(output, "gates")); err != nil {
		os.RemoveAll(filepath.Join(output, "gates"))
		return false
	}
	r.Checks = []core.CheckResult{}
	for _, c := range origin.Checks {
		if !c.Skipped {
			c.Reused = &core.ReusedCheck{RunID: origin.ID, CandidateSHA: res.SHA, FinishedAt: res.At, DurationMS: c.DurationMS, Trigger: res.Trigger}
			c.DurationMS = 0
		}
		r.Checks = append(r.Checks, c)
	}
	if r.CommitChecks == nil {
		r.CommitChecks = &core.RunCommitChecks{}
	}
	r.CommitChecks.Rounds = append(r.CommitChecks.Rounds, core.CommitRound{Trigger: core.TriggerTestingEnd, SHA: d.CandidateSHA, Key: key, Outcome: core.RoundPassed, Reused: true, OriginRunID: origin.ID, SavedMS: res.DurationMS, At: core.Now()})
	r.CommitChecks.Key = key
	e.Store.Event(d.ID, "commit_checks", fmt.Sprintf("Verificações oficiais do commit %.12s reaproveitadas da rodada %s (%s): o testador não mudou arquivos e nada de que o resultado depende mudou.", d.CandidateSHA, origin.ID, core.TriggerNames[res.Trigger]))
	return true
}

// linkTree makes dst a copy of the regular files of src, by hard links when the file system allows
// (the evidence of a reused result is never written again). A src that does not exist is no evidence.
func linkTree(src, dst string) error {
	if _, err := os.Lstat(src); os.IsNotExist(err) {
		return nil
	}
	return filepath.WalkDir(src, func(path string, ent fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if ent.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		if !ent.Type().IsRegular() {
			return nil
		}
		if os.Link(path, target) == nil {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0600)
	})
}

// environmentCheckName names the check of the environment when the controller runs it after a check.
const environmentCheckName = "conferência do ambiente"

// environmentAfterFailure runs the check of the environment of the product (decision 86), as
// registered now, by the executor of the checks, after a check failed for the code: a failure of it
// says the failure may be of the environment, and it is not the result of the commit. nil when the
// product has no check, or the check passed.
func (e *Engine) environmentAfterFailure(ctx context.Context, d core.Demand, r *core.Run, env runner.TestEnv) error {
	reserved, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment)
	if !ok || strings.TrimSpace(reserved.check) == "" || ctx.Err() != nil {
		return nil
	}
	seconds := reserved.checkSeconds
	if seconds <= 0 {
		seconds = core.DefaultEnvironmentCheckSeconds
	}
	check := core.Check{Name: environmentCheckName, Kind: "environment", Command: reserved.check, TimeoutSeconds: seconds}
	gated := d
	gated.Product.Checks = []core.Check{check}
	cr, err := e.Runner.Check(runner.WithTestEnv(ctx, env), gated, filepath.Join(e.Root, "runs", r.ID, "gates"), check, io.Discard)
	if err == nil && cr.Passed {
		e.Store.Event(d.ID, "commit_checks", "A conferência do ambiente do produto passou depois da verificação reprovada: a reprovação é do código.")
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	var limit *runner.LimitError
	return &runner.EnvironmentError{Exit: -1, TimedOut: cr.TimedOut || errors.As(err, &limit), Seconds: seconds, Output: security.Redact(core.OutputTail(cr.Output, 1500), env.Values()...), AfterChecks: true}
}

// developmentChecks runs the checks of the commit development has just delivered (d.Stage is already
// testing). done: the demand went back to development on a failure of the code, and the run of
// development says it (changes_requested). A round that did not end or an environment that is down
// leaves the demand to testing, which runs them again before its agent.
func (e *Engine) developmentChecks(ctx context.Context, d *core.Demand, r *core.Run, env runner.TestEnv, decisions []core.PreexistingDecision) (bool, error) {
	rr, outcome, down, err := e.commitRound(ctx, d, r, env, decisions, core.TriggerDevelopment, nil)
	if err != nil {
		return true, err
	}
	d.GateFeedback = nil
	switch outcome {
	case core.RoundFunctional:
		d.GateFeedback = rr.structured
		r.Status = "changes_requested"
		e.Store.Put("run", r.ID, *r)
		e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": entrega reprovada pelas verificações oficiais; volta ao desenvolvimento sem passar pelos testes.")
		d.Stage = core.Development
		e.rework(d, rr.failures)
		return true, nil
	case core.RoundEnvironment:
		if !e.environmentDown(d, down) {
			e.Store.Event(d.ID, "commit_checks", "O ambiente do produto não voltou: os testes rodam as verificações de novo antes do agente.")
		}
	}
	return false, nil
}

// testingStartChecks gives the candidate a result before the tester, when it has none (decision 93).
// done: the run ended without the agent (ChecksOnly), back to development on a failure of the code or
// stopped on a round that did not end; an environment that is down is the error of the run, and the
// demand waits for it (environment.go).
func (e *Engine) testingStartChecks(ctx context.Context, d *core.Demand, r *core.Run, env runner.TestEnv, decisions []core.PreexistingDecision) (bool, error) {
	rr, outcome, down, err := e.commitRound(ctx, d, r, env, decisions, core.TriggerTestingStart, nil)
	if err != nil {
		return true, err
	}
	if outcome == "" || outcome == core.RoundPassed {
		return false, nil
	}
	r.ChecksOnly = true
	switch outcome {
	case core.RoundFunctional:
		d.GateFeedback = rr.structured
		r.Status = "changes_requested"
		e.Store.Put("run", r.ID, *r)
		e.rework(d, rr.failures)
	case core.RoundOperational:
		d.GateFeedback = rr.structured
		r.Status, r.Lost = "failed", core.LostGates
		e.Store.Put("run", r.ID, *r)
		e.stopOperational(d, rr.structured)
	case core.RoundEnvironment:
		return true, down
	}
	return true, nil
}

// checksEnvironmentStop is the end of testing whose checks failed with the environment down after
// them: the tests of the tester stay in the commit, and testing starts again from it after the wait.
func (e *Engine) checksEnvironmentStop(d *core.Demand, r *core.Run, down error) {
	d.TestedSHA, d.ReviewedSHA = "", ""
	r.Status, r.Lost, r.Error = "failed", core.LostEnvironment, security.Redact(down.Error())
	e.Store.Put("run", r.ID, *r)
	if !e.environmentDown(d, down) {
		d.Status, d.Error = "failed", security.Redact(down.Error())
		if d.AutoRetry {
			// A failure of the Praxis, which the controller checks again by itself (decision 100, recovery.go).
			e.environmentExhausted(d, lineClip(d.Error, 400))
			e.platformStop(d)
			return
		}
		e.waitHuman(*d, "error", d.Error)
	}
}

// commitChecksInput is the result of the checks of the candidate that testing and review receive: the
// latest of the commit when it passed (of r itself when this run made it), or, for a demand that
// reached review before decision 93, the checks of the testing that approved the commit. The output
// of each check is cut to its end and masked again.
//
// Development receives it only back from testing or review on a candidate whose check failed whole on
// both sides (decision 96, adjustment of 4a2): the two outputs the finding that returned it compares.
func (e *Engine) commitChecksInput(d core.Demand, r *core.Run, env runner.TestEnv, history []core.Run) *runner.CommitChecksInput {
	back := d.Stage == core.Development && len(d.Feedback) > 0 && d.CandidateSHA != "" && returnedByReview(history, r.ID)
	if !d.CommitChecks || (d.Stage != core.Testing && d.Stage != core.Review && !back) {
		return nil
	}
	in := &runner.CommitChecksInput{SHA: d.CandidateSHA}
	res := core.LatestResult(d, d.CandidateSHA)
	if back {
		// The commit the stages that returned it worked on: the newest that passed. Testing may have
		// recorded its tests on a commit after it, with no round of its own.
		res = nil
		for i := len(d.CommitResults) - 1; i >= 0; i-- {
			if d.CommitResults[i].Passed {
				res = &d.CommitResults[i]
				in.SHA = res.SHA
				break
			}
		}
	}
	if res != nil && res.Passed {
		in.RunID, in.Trigger, in.At = res.RunID, res.Trigger, res.At
		if res.RunID == r.ID {
			in.Checks = r.Checks
		} else {
			var origin core.Run
			if e.Store.Get("run", res.RunID, &origin) == nil {
				in.Checks = origin.Checks
			}
		}
	} else if d.Stage == core.Review {
		for i := len(history) - 1; i >= 0; i-- {
			h := history[i]
			if h.Stage == core.Testing && h.Status == "passed" && h.OutputSHA == d.CandidateSHA && len(h.Checks) > 0 {
				in.RunID, in.Trigger, in.At, in.Checks = h.ID, core.TriggerTestingEnd, h.FinishedAt, h.Checks
				break
			}
		}
	}
	if len(in.Checks) == 0 {
		return nil
	}
	checks := make([]core.CheckResult, 0, len(in.Checks))
	for _, c := range in.Checks {
		c.Output = security.Redact(core.OutputTail(c.Output, failureTailBytes), env.Values()...)
		if c.Baseline != nil && c.Baseline.BaseOutput != "" {
			b := *c.Baseline
			b.BaseOutput = security.Redact(core.OutputTail(b.BaseOutput, failureTailBytes), env.Values()...)
			c.Baseline = &b
		}
		checks = append(checks, c)
	}
	in.Checks = checks
	if back && !runner.HasWholeCheck(in) {
		return nil
	}
	return in
}

// returnedByReview says whether the last run before current was testing or review asking for
// corrections: only then the result of the commit they worked on is the one development compares.
func returnedByReview(history []core.Run, current string) bool {
	var last *core.Run
	for i := range history {
		h := &history[i]
		if h.ID == current || h.StartedAt == "" {
			continue
		}
		if last == nil || earlier(last.StartedAt, h.StartedAt) {
			last = h
		}
	}
	return last != nil && (last.Stage == core.Testing || last.Stage == core.Review) && last.Status == "changes_requested"
}
