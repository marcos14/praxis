package core

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// The official check that fails also without the demand (decision 96, phase 4a2). When a check of the
// product fails on the candidate of a demand, the controller compares the failure with the same check
// on the commit of the target, the code without the demand, in the same run, with the same executor
// and the same environment: a case that fails there too, with the same signature, is older than the
// demand and does not return it, nor stop it. It is "observed precedence", a weaker standard than the
// proof of decisions 64 to 67: it only says that this demand did not cause that failure, it is
// written so in the PR/MR, it holds only for the round that observed it and it never waives the case
// for the product. A whole check without cases that fails on both sides goes on with a reservation
// (draft PR/MR), because it showed nothing about the demand.

// BaselineContract versions the key of a result of the base: a change of it makes every older one
// unusable. "baseline/2": the signature of a failure stopped reading how many times the tool repeated
// a step (decision 107), and a result kept with the signatures of before would not match the new ones.
const BaselineContract = "baseline/2"

// Bounds of a result of the base.
const (
	// BaselineMaxAge is how long a result of the base answers later rounds: the database of the test
	// environment changes, and an old observation of the base says less about the current one.
	BaselineMaxAge = 24 * time.Hour
	// MaxBaselineCases is how many failed cases of a check a result keeps; a case beyond it is not
	// covered.
	MaxBaselineCases = 100
	// MaxDemandBaselines is how many results the demand keeps (the newest).
	MaxDemandBaselines = 2
)

// Results of the comparison of a failed check with the base.
const (
	BaseCovered    = "covered"     // every failed case fails at the base with the same signature
	BaseWhole      = "whole"       // a check without cases failed whole on both sides: a reservation
	BaseNotCovered = "not_covered" // some failure is of the demand: it returns it, as before
	BaseUnknown    = "unavailable" // the base could not be observed: as before
	// BaseStalled: the base did not cover the failure, and the same code failed the same way twice
	// with development in between changing nothing: a reservation, never a cover (decision 106).
	BaseStalled = "stalled"
)

// BaselineResult is what the checks did on the commit of the target, under its key: the tree of the
// target and what the result depends on, without what is of one demand (decision 93 without the
// changed files, the decisions and the waivers). Stored by key for the product and copied in the
// demand.
type BaselineResult struct {
	Key       string          `json:"key"`
	ProductID string          `json:"product_id"`
	TargetSHA string          `json:"target_sha"`
	Tree      string          `json:"tree"`
	Checks    []BaselineCheck `json:"checks"`
	At        string          `json:"at"`
}

// BaselineCheck is one check on the base: whether it passed, whether it ended (Complete: a result
// that says something about the code), whether the tool gave cases, the cases that failed and why the
// result says nothing, when it does not.
type BaselineCheck struct {
	Name      string         `json:"name"`
	Command   string         `json:"command"`
	Passed    bool           `json:"passed"`
	Complete  bool           `json:"complete"`
	Granular  bool           `json:"granular"`
	Failed    []BaselineCase `json:"failed,omitempty"`
	Truncated bool           `json:"truncated,omitempty"`
	Reason    string         `json:"reason,omitempty"`
	// Output and Artifacts are, for a check without cases that failed on the base, the end of its
	// output (cut and masked as the one of the candidate) and the names of its evidence under the
	// output of the run of the base: what the stages compare with the candidate when the check fails
	// whole on both sides (adjustment of 4a2). Empty in a result from before.
	Output     string   `json:"output_tail,omitempty"`
	Artifacts  []string `json:"artifacts,omitempty"`
	RunID      string   `json:"run_id"`
	DemandID   string   `json:"demand_id"`
	DurationMS int64    `json:"duration_ms"`
	At         string   `json:"at"`
}

// BaselineCase is a case that failed on the base, with its signature (the type and the masked message
// of its last attempt, runner/cases.go).
type BaselineCase struct {
	CaseID      string `json:"case_id"`
	Name        string `json:"name"`
	Signature   string `json:"signature"`
	FailureType string `json:"failure_type"`
}

// BaselineApplication records, in the result of a check, a failure of the candidate the base covers:
// the case (or the whole check) and the observation of the base that covers it. It is of the
// controller and of this demand only, never of the product, and never authority for another round.
type BaselineApplication struct {
	CaseID      string `json:"case_id,omitempty"`
	Name        string `json:"name,omitempty"`
	Signature   string `json:"signature,omitempty"`
	FailureType string `json:"failure_type,omitempty"`
	WholeCheck  bool   `json:"whole_check,omitempty"`
	Problem     string `json:"problem,omitempty"` // P<n> of the demand
	FollowUp    string `json:"follow_up,omitempty"`
	FollowRef   string `json:"follow_up_ref,omitempty"`
}

// CheckBaseline is the comparison of a failed check with the base.
type CheckBaseline struct {
	Result      string `json:"result"`
	Detail      string `json:"detail"`
	TargetSHA   string `json:"target_sha"`
	Key         string `json:"key"`
	BaseRunID   string `json:"base_run_id,omitempty"`
	BaseDemand  string `json:"base_demand_id,omitempty"`
	Reused      bool   `json:"reused,omitempty"`
	ObservedAt  string `json:"observed_at,omitempty"`
	CoveredCase int    `json:"covered_cases,omitempty"`
	// BaseOutput and BaseArtifacts are, for a check that failed whole on both sides, the output and the
	// evidence of the base (BaselineCheck.Output, Artifacts): the stages after it compare them with
	// the ones of the candidate.
	BaseOutput    string   `json:"base_output_tail,omitempty"`
	BaseArtifacts []string `json:"base_artifacts,omitempty"`
}

// BaseCovered says that the failure of c does not return the demand: the base covers it, or it goes on
// with a reservation (a whole check that fails on both sides, or the same failures of the same code
// twice: decision 106).
func (c CheckResult) BaseCovered() bool {
	return c.Baseline != nil && (c.Baseline.Result == BaseCovered || c.Baseline.Result == BaseWhole || c.Baseline.Result == BaseStalled)
}

// BaseStalled says that c failed and went on with the reservation of decision 106.
func (c CheckResult) BaseStalled() bool {
	return c.Baseline != nil && c.Baseline.Result == BaseStalled
}

// RunBaseline is what the comparison with the base did in one run: each round that compared.
type RunBaseline struct {
	Rounds []BaselineRound `json:"rounds"`
}

// BaselineRound is one comparison: the checks run on the base (Executed, with the time) and answered by
// a result already observed (Reused), the checks the base covered by cases and whole, the ones it did
// not, how many cases it covered, and why it could not compare, when it could not.
type BaselineRound struct {
	Trigger     string   `json:"trigger,omitempty"`
	SHA         string   `json:"sha"`
	TargetSHA   string   `json:"target_sha"`
	Key         string   `json:"key,omitempty"`
	Executed    []string `json:"executed,omitempty"`
	Reused      []string `json:"reused,omitempty"`
	DurationMS  int64    `json:"duration_ms"`
	Covered     []string `json:"covered,omitempty"`
	Whole       []string `json:"whole,omitempty"`
	NotCovered  []string `json:"not_covered,omitempty"`
	Cases       int      `json:"cases,omitempty"`
	Unavailable string   `json:"unavailable,omitempty"`
	At          string   `json:"at"`
}

// WholeCoverage is a check that failed on the candidate SHA and goes on with a reservation: the demand
// goes on, and a person checks by hand what the check would have checked. Without Stalled, a check
// without cases that failed whole on the candidate and on the base (decision 96). With Stalled, a check
// the base did not cover whose failures (Cases, by name; Keys, their identities: the check and the case,
// without the signature, decision 107) the same code repeated after development changed nothing
// (decision 106).
type WholeCoverage struct {
	Check     string   `json:"check"`
	SHA       string   `json:"sha"`
	TargetSHA string   `json:"target_sha"`
	RunID     string   `json:"run_id"`
	Problem   string   `json:"problem,omitempty"`
	FollowRef string   `json:"follow_up_ref,omitempty"`
	Iteration int      `json:"iteration"`
	Stalled   bool     `json:"stalled,omitempty"`
	Cases     []string `json:"cases,omitempty"`
	Keys      []string `json:"keys,omitempty"`
}

// GateProblem is, in a problem the controller separated, the check and the cases the base covered.
type GateProblem struct {
	Check     string         `json:"check"`
	Command   string         `json:"command,omitempty"`
	Whole     bool           `json:"whole,omitempty"`
	Cases     []BaselineCase `json:"cases,omitempty"`
	TargetSHA string         `json:"target_sha"`
	BaseRunID string         `json:"base_run_id,omitempty"`
}

// Keys are the identities of the failures of a gate problem: check, case and signature (the whole
// check: check only), the rule of duplicates of the follow-up cards of this path.
func (g GateProblem) Keys() []string {
	if g.Whole || len(g.Cases) == 0 {
		return []string{GateKey(g.Check, "", "")}
	}
	out := []string{}
	for _, c := range g.Cases {
		out = append(out, GateKey(g.Check, c.CaseID, c.Signature))
	}
	sort.Strings(out)
	return out
}

// GateKey is the identity of a failure for the duplicates.
func GateKey(check, caseID, signature string) string {
	return "gate|" + strings.ToLower(strings.TrimSpace(check)) + "|" + caseID + "|" + signature
}

// SameGate says whether two lists of keys share a failure.
func SameGate(a, b []string) bool {
	for _, x := range a {
		if Contains(b, x) {
			return true
		}
	}
	return false
}

// WholeCovered are the checks that go on with a reservation on the current candidate of d: the whole
// ones covered by the base and the ones of decision 106 (Stalled).
func WholeCovered(d Demand) []WholeCoverage {
	out := []WholeCoverage{}
	if d.Autonomy == nil || d.CandidateSHA == "" {
		return out
	}
	for _, w := range d.Autonomy.Whole {
		if w.SHA == d.CandidateSHA {
			out = append(out, w)
		}
	}
	return out
}

// BaselineRoundCapability says why the comparison with the base cannot run for a product; "" when it can.
func BaselineRoundCapability(p Product) string {
	if len(p.Checks) == 0 {
		return "produto sem verificações administradas"
	}
	return ""
}

// BaseObservation is a check of the base as the result keeps it, from its raw result: complete when it
// ended (no time limit, no infrastructure, a report of cases the controller accepted), granular when
// the tool gave cases.
func BaseObservation(c CheckResult, runID, demandID string) BaselineCheck {
	b := BaselineCheck{Name: c.Name, Command: c.Command, Passed: c.Passed, Complete: true, RunID: runID, DemandID: demandID, DurationMS: c.DurationMS, At: Now()}
	switch {
	case c.HitLimit() || c.Failure != nil && c.Failure.Reason == "timeout":
		b.Complete, b.Reason = false, "a verificação esgotou o limite de tempo na base"
	case c.Failure != nil && c.Failure.Reason == "infrastructure":
		b.Complete, b.Reason = false, "a verificação não terminou na base (infraestrutura ou relatório de casos recusado)"
	case c.DurationComplete != nil && !*c.DurationComplete:
		b.Complete, b.Reason = false, "a observação da base ficou incompleta"
	}
	if r := c.CaseResults; r != nil && r.ReportState == "valid" {
		b.Granular = true
		if r.State != "complete" {
			b.Complete, b.Reason = false, "a suíte não terminou na base: "+r.Reason
		}
		for _, x := range r.Cases {
			if x.Status != "failed" || x.ExpectedFailure {
				continue
			}
			if len(b.Failed) >= MaxBaselineCases {
				b.Truncated = true
				break
			}
			b.Failed = append(b.Failed, BaselineCase{CaseID: x.CaseID, Name: x.Name, Signature: x.Signature, FailureType: x.FailureType})
		}
	}
	return b
}

// CompareWithBase compares the failed check c of the candidate with the same check on the base. handled
// says a case a decision of a person already accepts (decision 67): it needs no base. It returns the
// result, why, and the failures the base covers (also when others are of the demand: those cases are
// older than it all the same).
//
// The rule of the same signature: the case has the same identity on both sides (product, check, tool,
// file, project, suite, name and variant: core.StableCaseID), it failed on the base, and its failure
// type and its signature (the type and the masked message of its last attempt) are equal. A case that
// passed on the base, that failed there with another signature, that is not among the failures of the
// base or that is flaky or has no signature on the candidate is of the demand. The base is never run
// again to confirm: a failure that comes and goes and passed on the base once is of the demand.
//
// A case that did not end on the candidate (its own time limit) is compared as the others since
// decision 106: it ended the same way on the base, with the same type and the same signature (the step
// it waited for), and then it is older than the demand as any other. Before it such a case was never
// covered, and a suite of the product with one test that always times out returned every demand.
func CompareWithBase(c CheckResult, base BaselineCheck, handled func(string) bool) (string, string, []BaselineApplication) {
	if !base.Complete {
		return BaseUnknown, base.Reason, nil
	}
	granular := c.CaseResults != nil && c.CaseResults.ReportState == "valid"
	if !granular {
		switch {
		case base.Granular:
			return BaseNotCovered, "a verificação deu casos na base e não no candidato", nil
		case base.Passed:
			return BaseNotCovered, "a verificação passou na base, sem a demanda", nil
		}
		return BaseWhole, "a verificação falha inteira também na base, sem a demanda; ela não separa casos", []BaselineApplication{{WholeCheck: true}}
	}
	if !base.Granular {
		return BaseNotCovered, "a base não deu casos para comparar", nil
	}
	r := c.CaseResults
	if r.State != "complete" || r.Truncated {
		return BaseNotCovered, "a suíte do candidato não terminou ou passou do limite de casos: não dá para dizer que só esses casos falharam", nil
	}
	failed := map[string]BaselineCase{}
	for _, x := range base.Failed {
		failed[x.CaseID] = x
	}
	apps := []BaselineApplication{}
	why := ""
	for _, x := range r.Cases {
		if x.Status != "failed" || x.ExpectedFailure || handled != nil && handled(x.CaseID) {
			continue
		}
		b, ok := failed[x.CaseID]
		reason := ""
		switch {
		case x.Flaky || x.Signature == "":
			reason = fmt.Sprintf("o caso %q é instável ou não tem assinatura no candidato", x.Name)
		case !ok && base.Truncated:
			reason = fmt.Sprintf("o caso %q não está entre as falhas guardadas da base (limite de %d)", x.Name, MaxBaselineCases)
		case !ok:
			reason = fmt.Sprintf("o caso %q passou ou não falhou na base, sem a demanda", x.Name)
		case b.Signature != x.Signature || b.FailureType != x.FailureType:
			reason = fmt.Sprintf("o caso %q falha na base com outra assinatura", x.Name)
		}
		if reason != "" {
			if why == "" {
				why = reason
			}
			continue
		}
		apps = append(apps, BaselineApplication{CaseID: x.CaseID, Name: x.Name, Signature: x.Signature, FailureType: x.FailureType})
	}
	switch {
	case why != "":
		// The cases the base covers are still older than the demand; the others return it.
		return BaseNotCovered, why, apps
	case len(apps) == 0:
		return BaseNotCovered, "nenhum caso falho para comparar", nil
	}
	return BaseCovered, fmt.Sprintf("%d caso(s) falham também na base, com a mesma assinatura", len(apps)), apps
}

// UncoveredCases are the failed cases of c the base did not cover, by name, and the covered ones.
func UncoveredCases(c CheckResult) (covered, rest []string) {
	if c.CaseResults == nil {
		return nil, nil
	}
	in := map[string]bool{}
	for _, a := range c.BaselineApplications {
		in[a.CaseID] = true
	}
	for _, x := range c.CaseResults.Cases {
		if x.Status != "failed" || x.ExpectedFailure {
			continue
		}
		if in[x.CaseID] {
			covered = append(covered, x.Name)
		} else {
			rest = append(rest, x.Name)
		}
	}
	return covered, rest
}

// BaseWholeLine says a check without cases that failed whole on both sides: it never says the failure
// is not of the demand, only that the check cannot tell.
const BaseWholeLine = "falhou inteira com e sem a demanda (também no commit de destino, sem ela); por isso não separa o que é desta demanda"

// BaseStalledLine says a check that goes on with the reservation of decision 106: it never says the
// failure is not of the demand, only that another return to development would change nothing.
const BaseStalledLine = "reprovou de novo as mesmas falhas no mesmo código, que o desenvolvimento devolveu sem mudar; segue com ressalva, e a conferência dessas falhas fica com os testes e a homologação"

// BaselineLine is how the panel, the prompts and the PR/MR say a covered check.
func BaselineLine(c CheckResult) string {
	if !c.BaseCovered() {
		return ""
	}
	ref := ""
	for _, a := range c.BaselineApplications {
		if a.FollowRef != "" {
			ref = a.FollowRef
			break
		}
	}
	text := "falhou também na base (mesmo caso e assinatura)"
	switch c.Baseline.Result {
	case BaseWhole:
		text = BaseWholeLine
	case BaseStalled:
		return BaseStalledLine
	}
	if ref != "" {
		text += "; separado em " + ref
	}
	return text
}
