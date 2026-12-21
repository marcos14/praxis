package engine

import (
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

// The official check that reproves the same failures of the same code again (decision 106). A round
// that fails for the code returns the demand to development with what failed. When development delivers
// the same code (the same tree) and the round finds nothing new, every failure being of a case that
// already failed in a result of that code, another return changes nothing: development has said twice
// it has nothing to correct, and the demand would go round until its ceiling. The round then does not
// return it. A failure is the case that failed, whatever its message (decision 107): on the same code,
// a message that differs is the timing of the run, and a suite whose failing cases change from one
// round to another would never repeat a round whole. The
// checks go on with a reservation, as the whole check of decision 96 does: testing and review receive
// the failures to judge whether they are of the demand, the PR/MR leaves as a draft with them in the
// human check, and nothing says the failures are not of the demand.
//
// The same failures stay under the reservation in the rounds after it (the end of testing on the commit
// with the tests the tester wrote): they were already handed to the stages that judge them. A failure
// that is new returns the demand, as before. A build that fails only with the demand, a round that did
// not end and a suite cut short are never released by this rule.

// stalledKey is the identity of a failure for this rule: the case of a check, or the check itself when
// it has no cases. Never the signature: see above.
func stalledKey(check, caseID string) string { return core.GateKey(check, caseID, "") }

// unresolvedCheck is a check of a round that would return the demand: its place in the checks of the
// run, the identities of its failures the base did not cover (stalledKey) and the names of the cases.
type unresolvedCheck struct {
	index int
	keys  []string
	cases []string
}

// unresolved are the checks of a round that failed for the code and that neither a decision nor the
// base took out of the demand, each with the failures that return it: the failed cases the base and
// the decisions did not cover or, for a check without cases, the check itself. ok is false when the
// round cannot be compared with another one: a failure that is not of the code (a time limit, the
// infrastructure), a suite that did not end or was cut, a build.
func unresolved(checks []core.CheckResult) ([]unresolvedCheck, bool) {
	out := []unresolvedCheck{}
	for i, c := range checks {
		if c.Passed || c.Skipped || c.Waived || c.EffectivePassed != nil && *c.EffectivePassed || c.BaseCovered() {
			continue
		}
		if c.Failure == nil || c.Failure.Reason != "functional" || c.Kind == "build" {
			return nil, false
		}
		u := unresolvedCheck{index: i}
		if r := c.CaseResults; r != nil && r.ReportState == "valid" {
			if r.State != "complete" || r.Truncated {
				return nil, false
			}
			handled := map[string]bool{}
			for _, a := range c.BaselineApplications {
				handled[a.CaseID] = true
			}
			for _, a := range c.DecisionApplications {
				handled[a.CaseID] = true
			}
			for _, x := range r.Cases {
				if x.Status != "failed" || x.ExpectedFailure || handled[x.CaseID] {
					continue
				}
				u.keys = append(u.keys, stalledKey(c.Name, x.CaseID))
				u.cases = append(u.cases, x.Name)
			}
		}
		if len(u.keys) == 0 {
			u.keys = []string{stalledKey(c.Name, "")}
		}
		out = append(out, u)
	}
	return out, true
}

// stalledRound says whether the round r has just run under key (the code and what it is checked with)
// found nothing new: every failure that would return the demand is of a case that already failed in a
// round of that key that returned it (covered by the base then or not), or is already under the
// reservation in this demand. It gives the checks to reserve. The rounds before are read from the runs
// of the demand: the demand keeps one result for each key, the last.
func (e *Engine) stalledRound(d core.Demand, r core.Run, key string) ([]unresolvedCheck, bool) {
	now, ok := unresolved(r.Checks)
	if !ok || len(now) == 0 {
		return nil, false
	}
	known := map[string]bool{}
	if d.Autonomy != nil {
		for _, w := range d.Autonomy.Whole {
			if w.Stalled {
				for _, k := range w.Keys {
					known[k] = true
				}
			}
		}
	}
	runs, err := e.Store.Runs(d.ID)
	if err != nil {
		return nil, false
	}
	for _, origin := range runs {
		// A run whose last round was of this key and returned the demand for the code: its checks are
		// the ones of that round.
		if origin.ID == r.ID || origin.CommitChecks == nil || origin.CommitChecks.Key != key || len(origin.CommitChecks.Rounds) == 0 {
			continue
		}
		if last := origin.CommitChecks.Rounds[len(origin.CommitChecks.Rounds)-1]; last.Key != key || last.Outcome != core.RoundFunctional || last.Reused {
			continue
		}
		if old, ok := unresolved(origin.Checks); ok {
			for _, u := range old {
				for _, k := range u.keys {
					known[k] = true
				}
			}
		}
		// And every case that failed in it, the ones the base covered then too: with another message
		// in this round the base no longer covers the case, and it is still the same failure of the
		// same code.
		for _, c := range origin.Checks {
			if c.CaseResults == nil || c.CaseResults.ReportState != "valid" {
				continue
			}
			for _, x := range c.CaseResults.Cases {
				if x.Status == "failed" && !x.ExpectedFailure {
					known[stalledKey(c.Name, x.CaseID)] = true
				}
			}
		}
	}
	for _, u := range now {
		for _, k := range u.keys {
			if !known[k] {
				return nil, false
			}
		}
	}
	return now, true
}

// reserveStalled makes the checks of list go on with the reservation: the result of each says so, the
// current candidate becomes a human check and the decision is recorded for the PR/MR.
func (e *Engine) reserveStalled(d *core.Demand, r *core.Run, list []unresolvedCheck) {
	if d.Autonomy == nil {
		d.Autonomy = &core.AutoDecisions{}
	}
	now, target := core.Now(), targetOf(*d)
	// The failures the demand already carries under the reservation: a round that only repeats them (the
	// end of testing on the commit with the tests of the tester) records no decision of its own.
	carried := map[string]bool{}
	for _, w := range d.Autonomy.Whole {
		if w.Stalled {
			for _, k := range w.Keys {
				carried[k] = true
			}
		}
	}
	for _, u := range list {
		c := &r.Checks[u.index]
		b := core.CheckBaseline{TargetSHA: target}
		why := "a comparação com o commit de destino não foi feita"
		if c.Baseline != nil {
			b = *c.Baseline
			if b.Detail != "" {
				why = b.Detail
			}
		}
		b.Result = core.BaseStalled
		b.Detail = "o mesmo código reprovou de novo as mesmas falhas, sem mudança do desenvolvimento; o commit de destino, sem a demanda, não as explicou (" + why + ")"
		c.Baseline = &b
		known := false
		for _, w := range d.Autonomy.Whole {
			known = known || w.Stalled && w.Check == c.Name && w.SHA == d.CandidateSHA
		}
		if !known {
			d.Autonomy.Whole = append(d.Autonomy.Whole, core.WholeCoverage{Check: c.Name, SHA: d.CandidateSHA, TargetSHA: target, RunID: r.ID, Iteration: d.Iteration, Stalled: true, Cases: u.cases, Keys: u.keys})
		}
		what := "a verificação inteira, que não separa casos"
		if len(u.cases) > 0 {
			what = "os casos " + strings.Join(clipList(u.cases, 10), "; ")
		}
		text := fmt.Sprintf("A verificação %s reprovou no commit %.12s as mesmas falhas que este código já tinha dado (%s), e o desenvolvimento devolveu o código sem mudar. Outra volta ao desenvolvimento não mudaria o resultado: a demanda segue com ressalva, a conferência dessas falhas fica pedida aos testes e à homologação, e o PR/MR sai em rascunho para uma pessoa conferir. Nada aqui diz que a falha não é desta demanda.", c.Name, d.CandidateSHA, what)
		again := true
		for _, k := range u.keys {
			again = again && carried[k]
		}
		if again {
			e.Store.Event(d.ID, "check", c.Name+": reprovou as mesmas falhas que já seguem com ressalva nesta demanda (decisão 106); continuam com ela neste commit.")
			continue
		}
		core.AddAutoDecision(d, core.AutoDecision{Kind: core.AutoStalled, Stage: r.Stage, Iteration: d.Iteration, RunID: r.ID, At: now, Text: security.Redact(text)})
		e.Store.Event(d.ID, "check", c.Name+": "+core.BaseStalledLine)
	}
}
