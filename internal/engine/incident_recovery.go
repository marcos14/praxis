package engine

import (
	"github.com/marcos14/praxis/internal/core"
)

// observeIncidentRun receives the persisted canonical run directly. Proof and
// health owners are checked by document, never mixed into demand testing history.
// Caller holds mu, so the registration cannot rotate during the decision.
func (e *Engine) observeIncidentRun(d core.Demand, r core.Run) {
	if r.ID == "" || r.FinishedAt == "" {
		return
	}
	sequence, err := e.Store.IncidentRunSequence(r.ID)
	if err != nil {
		return
	}
	var p core.Product
	if e.Store.Get("product", d.ProductID, &p) != nil {
		return
	}
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	items, err := e.Store.RecurringCauses(d.ProductID)
	if err != nil {
		return
	}
	for _, it := range items {
		if it.Version != core.IncidentContract || !core.Contains([]string{core.RecurringRecovering, core.RecurringResolved}, it.Status) || it.Component == nil || it.Recovery == nil || it.Recovery.Target == nil {
			continue
		}
		target := it.Recovery.Target
		if sequence <= target.RunBoundary || sequence <= it.Recovery.LastRunSequence || !parseStamp(r.StartedAt).After(parseStamp(target.At)) {
			continue
		}
		if healthConfiguration(p) != target.Configuration || p.TestEnvironmentRevision != target.EnvironmentRevision {
			continue
		}
		var selected core.Demand
		if e.Store.Get("demand", target.DemandID, &selected) != nil || selected.ProductID != p.ID || selected.Product.RepoURL != p.RepoURL {
			continue
		}
		sha := ""
		switch target.Role {
		case "candidate":
			sha = selected.CandidateSHA
		case "origin":
			sha = selected.BaseSHA
		case "target":
			sha = selected.TargetSHA
		}
		if sha != target.CommitSHA || !e.incidentRunOwnsTarget(d, r, *target) {
			continue
		}
		checks := []core.CheckResult{}
		for _, c := range r.Checks {
			if c.Name == it.Component.Check {
				checks = append(checks, c)
			}
		}
		if it.Status == core.RecurringResolved {
			// Step may already have recorded the relapse stop and opened a linked
			// episode before its deferred run observer executes. Keep one active cause.
			successor := false
			for _, other := range items {
				if other.ID != it.ID && other.Active() && other.Component != nil && sameIncidentFailure(*it.Component, *other.Component) && (other.Component.ID == it.Component.ID || core.EquivalentEnvironment(it.Recovery.Environment, other.Component.Environment)) {
					successor = true
					break
				}
			}
			if successor {
				continue
			}
			it.Recovery.LastRunSequence, it.Recovery.LastRunID = sequence, r.ID
			returned := false
			for _, check := range checks {
				if componentReturned(*it.Component, it.Recovery.Environment, check) {
					ref := incidentEvidence(d, r, check)
					e.incidentTransition(&it, core.RecurringOpen, "falha observada novamente após a recuperação comprovada", "")
					it.ResolvedAt, it.Resolution = "", ""
					it.LastAt = r.FinishedAt
					it.History[len(it.History)-1].Evidence = &ref
					e.saveRecurring(it)
					returned = true
					_ = e.Store.Event("", "recurring_cause", "Incidente reaberto por nova ocorrência observada na execução "+r.ID+"; evidência anterior permanece no histórico")
					break
				}
			}
			if !returned {
				e.saveRecurring(it)
			}
			continue
		}
		it.Recovery.LastRunSequence, it.Recovery.LastRunID = sequence, r.ID
		it.Recovery.Reason = "execução não comprovou recuperação: resultado ausente, incompleto, obsoleto ou ainda falho"
		valid := len(checks) > 0 && !r.Times.Interrupted && r.Error == "" && r.Status != "interrupted" && r.Status != "running"
		for _, c := range checks {
			valid = valid && it.Component.GateIdentity == componentGateIdentity(p, c) && recoveredComponent(*it.Component, *target, c)
		}
		if valid {
			c := checks[len(checks)-1]
			e.incidentResolution(&it, incidentEvidence(d, r, c), c.Environment)
		} else {
			ref := core.IncidentEvidence{RunID: r.ID, DemandID: d.ID, Stage: r.Stage, CommitSHA: target.CommitSHA, At: r.FinishedAt}
			if r.Stage == core.HealthStage || r.Stage == core.ProofStage {
				ref.DocumentID = r.DemandID
			}
			it.History = append(it.History, core.IncidentTransition{Status: it.Status, At: core.Now(), Reason: it.Recovery.Reason, Target: target, Evidence: &ref})
			e.saveRecurring(it)
		}
	}
}

func sameIncidentFailure(a, b core.CauseComponent) bool {
	return a.Class == b.Class && a.GateIdentity == b.GateIdentity && a.CaseID == b.CaseID && a.Signature == b.Signature && a.FailureType == b.FailureType && a.SourceDigest == b.SourceDigest && a.CaseConfiguration == b.CaseConfiguration && a.CaseAdapter == b.CaseAdapter && a.CaseToolVersion == b.CaseToolVersion
}

func (e *Engine) incidentRunOwnsTarget(d core.Demand, r core.Run, t core.RecoveryTarget) bool {
	switch r.Stage {
	case core.HealthStage:
		var job core.HealthJob
		return e.Store.Get(core.HealthKind, r.DemandID, &job) == nil && core.Contains([]string{"complete", "incomplete"}, job.Status) && job.ID == r.ID && job.RunID == r.ID && job.ProductID == d.ProductID && job.DemandID == t.DemandID && job.CommitSHA == t.CommitSHA && job.Role == t.Role && job.Configuration == t.Configuration && job.MeasurementProposalID == ""
	case core.ProofStage:
		var doc core.ProofDoc
		return e.Store.Get(core.ProofKind, r.DemandID, &doc) == nil && doc.Status == core.ProofDone && doc.ID == r.ID && doc.DemandID == t.DemandID && doc.TargetSHA == t.CommitSHA && t.Role == "target" && doc.Product != nil && healthConfiguration(*doc.Product) == t.Configuration
	default:
		return core.IsStage(r.Stage) && r.DemandID == t.DemandID && d.ID == t.DemandID && t.Role == "candidate" && (r.InputSHA == t.CommitSHA || r.OutputSHA == t.CommitSHA)
	}
}

// A complete gate may prove case A recovered while B still fails. An expired
// timeout is recovered by completion, not by pretending the new functional failure
// passed. No skipped, waived, reused, expected or flaky observation can prove it.
func recoveredComponent(c core.CauseComponent, t core.RecoveryTarget, r core.CheckResult) bool {
	if r.Skipped || r.Waived || r.Reused != nil || r.TimedOut || r.DurationComplete == nil || !*r.DurationComplete {
		return false
	}
	for _, use := range r.DecisionApplications {
		if use.WholeCheck || c.CaseID != "" && use.CaseID == c.CaseID {
			return false
		}
	}
	if r.Failure != nil && r.Failure.Reason != "functional" {
		return false
	}
	o := r.Environment
	if o == nil || o.Version != core.ObservationContract || !o.Comparable || o.Identity == "" || o.Configuration != t.Configuration || o.CommitSHA != t.CommitSHA || o.EnvironmentRevision != t.EnvironmentRevision {
		return false
	}
	cases := r.CaseResults
	if cases != nil && cases.ReportState != "absent" {
		if cases.Version != core.CaseContract || cases.ReportState != "valid" || cases.Truncated || !cases.Comparable || cases.State != "complete" || cases.Counts.NotRun > 0 || len(cases.Selection) > 0 || len(cases.Cases) != cases.Total {
			return false
		}
		for _, item := range cases.Cases {
			if !item.DurationComplete || item.Status == "not_run" || item.Flaky || item.ExpectedFailure {
				return false
			}
		}
	}
	if c.Class == "timeout" {
		return r.Passed || cases != nil && cases.ReportState == "valid"
	}
	if c.Class != "case_failure" || cases == nil {
		return false
	}
	if cases.Adapter != c.CaseAdapter || cases.ToolVersion != c.CaseToolVersion || cases.Configuration != c.CaseConfiguration {
		return false
	}
	for _, item := range cases.Cases {
		if item.CaseID == c.CaseID {
			return item.Status == "passed" && item.SourceDigest != "" && item.SourceDigest == c.SourceDigest
		}
	}
	return false
}

func componentReturned(c core.CauseComponent, environment *core.ObservationEnvironment, r core.CheckResult) bool {
	if r.Passed || r.Skipped || r.Waived || r.Reused != nil || !core.EquivalentEnvironment(environment, r.Environment) {
		return false
	}
	if c.Class == "timeout" {
		return r.TimedOut
	}
	if c.Class != "case_failure" || r.CaseResults == nil {
		return false
	}
	cases := r.CaseResults
	if cases.Version != core.CaseContract || cases.ReportState != "valid" || cases.Truncated || cases.Adapter != c.CaseAdapter || cases.Configuration != c.CaseConfiguration || cases.ToolVersion != c.CaseToolVersion {
		return false
	}
	for _, item := range cases.Cases {
		if item.CaseID == c.CaseID && item.Signature == c.Signature && item.FailureType == c.FailureType && item.SourceDigest == c.SourceDigest && item.Status == "failed" && !item.ExpectedFailure {
			return true
		}
	}
	return false
}
