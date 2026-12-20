package engine

import (
	"errors"
	"github.com/marcos14/praxis/internal/core"
)

// Options are a bounded read-only snapshot. A concurrent change may make this
// form stale; creation rechecks its fingerprint and canonical observations under
// the mutation lock. Building a form never holds the scheduling lock.
func (e *Engine) PreexistingDecisionOptions(id string) (core.PreexistingDecisionOptions, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return core.PreexistingDecisionOptions{}, err
	}
	out := core.PreexistingDecisionOptions{Fingerprint: core.PreexistingDecisionFingerprint(d), Options: []core.PreexistingDecisionOption{}}
	var current core.Product
	if d.Preexisting == nil || !core.Stopped(d) || e.Store.Get("product", d.ProductID, &current) != nil || healthConfiguration(current) != healthConfiguration(d.Product) {
		return out, nil
	}
	runs, cut, err := e.Store.DecisionObservationRuns(d.ID, d.CandidateSHA)
	if err != nil {
		return out, err
	}
	out.Truncated = cut
	previous, err := e.Store.PreexistingDecisions(d.ProductID)
	if err != nil {
		return out, err
	}
	for _, old := range previous {
		if old.Version != core.PreexistingDecisionContract || old.DemandID != id || old.Action != core.PreexistingResolve || old.RevokedAt == "" || old.Item < 0 || old.Item >= len(d.Preexisting.Items) || old.ItemFingerprint != core.PreexistingItemFingerprint(d, old.Item) || !core.Contains(d.Preexisting.Items[old.Item].DecisionIDs, old.ID) {
			continue
		}
		if len(out.Options) >= 128 {
			out.Truncated = true
			break
		}
		for _, run := range runs {
			r, c, err := decisionSourceFromRun(d, run, old.Component.Check, true)
			if err != nil {
				continue
			}
			component, err := resolutionComponent(d, r, c, old.Component.CaseID, old.WholeCheck)
			if err != nil {
				continue
			}
			name := "Redelimitar obrigação de correção: " + old.Problem
			if component.Signature != "" || old.WholeCheck && !c.Passed {
				name = "Renovar obrigação ainda pendente: " + old.Problem
			}
			out.Options = append(out.Options, core.PreexistingDecisionOption{RunID: r.ID, Check: c.Name, CaseID: component.CaseID, WholeCheck: old.WholeCheck, Name: name, CommitSHA: decisionRunSHA(r), Component: component, Evidence: incidentEvidence(d, r, c), ResolutionOnly: true, Replaces: old.ID})
			break
		}
	}
	baselines, cut, err := e.Store.DecisionBaselineIDs(d)
	if err != nil {
		return out, err
	}
	out.Truncated = out.Truncated || cut
	type indexedCheck struct {
		check core.CheckResult
		cases map[string]core.CaseResult
	}
	type baselineCheck struct {
		run      core.Run
		checks   []indexedCheck
		valid    bool
		evidence core.IncidentEvidence
	}
	baselineRuns := map[string]core.Run{}
	baselineMemo := map[string]baselineCheck{}
	baselineBudget := 64 << 20
	baselineFor := func(id, name string) (baselineCheck, error) {
		key := id + "\x00" + name
		if cached, ok := baselineMemo[key]; ok {
			return cached, nil
		}
		r, ok := baselineRuns[id]
		if !ok {
			var bytes int
			r, bytes, err = e.Store.DecisionObservationRun(id, baselineBudget)
			if err != nil {
				return baselineCheck{}, err
			}
			baselineBudget -= bytes
			baselineRuns[id] = r
			if r.ID == "" {
				out.Truncated = true
			}
		}
		if r.ID == "" {
			baselineMemo[key] = baselineCheck{}
			return baselineCheck{}, nil
		}
		r, checks, validationErr := e.baselineChecksFromRun(d, r, name)
		cached := baselineCheck{run: r, valid: validationErr == nil}
		if cached.valid {
			for _, check := range checks {
				indexed := indexedCheck{check: check, cases: map[string]core.CaseResult{}}
				if check.CaseResults != nil {
					for _, v := range check.CaseResults.Cases {
						indexed.cases[v.CaseID] = v
					}
				}
				cached.checks = append(cached.checks, indexed)
			}
			cached.evidence = incidentEvidence(d, r, checks[len(checks)-1])
		}
		baselineMemo[key] = cached
		return cached, nil
	}
	allowed := map[string]bool{}
	for _, item := range d.Preexisting.Items {
		for _, name := range item.Checks {
			allowed[name] = true
		}
	}
	seen := map[string]bool{}
	for _, run := range runs {
		for _, check := range run.Checks {
			if !allowed[check.Name] {
				continue
			}
			r, c, err := decisionSourceFromRun(d, run, check.Name)
			if err != nil {
				continue
			}
			// Build raw components once per gate; otherwise each case selector
			// rescans and hashes the entire normalized suite.
			raw := c
			raw.Waived = false
			raw.DecisionApplications = nil
			raw.EffectivePassed = nil
			rawRun := r
			rawRun.Checks = []core.CheckResult{raw}
			components := componentsForRun(d, rawRun)
			candidateCases := map[string]core.CaseResult{}
			if c.CaseResults != nil {
				for _, v := range c.CaseResults.Cases {
					candidateCases[v.CaseID] = v
				}
			}
			for _, component := range components {
				whole := component.Class == "unidentified_gate_failure" && (c.CaseResults == nil || c.CaseResults.ReportState == "absent")
				if !whole && (component.Class != "case_failure" || component.SourceDigest == "" || component.Signature == "") {
					continue
				}
				if !whole && !DecisionEnvironmentObserved(c.Environment) {
					continue
				}
				key := component.ID
				if whole {
					key = c.Name + "\x00whole"
				}
				if seen[key] {
					continue
				}
				seen[key] = true
				if len(out.Options) >= 128 {
					out.Truncated = true
					return out, nil
				}
				o := core.PreexistingDecisionOption{RunID: r.ID, Check: c.Name, CaseID: component.CaseID, WholeCheck: whole, Name: component.Text, CommitSHA: decisionRunSHA(r), Component: component, Evidence: component.Evidence}
				if !whole {
					for _, base := range baselines {
						cached, err := baselineFor(base, c.Name)
						if err != nil {
							return out, err
						}
						if !cached.valid {
							continue
						}
						matched := true
						for _, indexed := range cached.checks {
							b := indexed.check
							observed, ok := indexed.cases[o.CaseID]
							if !ok || b.Command != c.Command || !core.ComparableCases(b.CaseResults, c.CaseResults) {
								matched = false
								break
							}
							// Full reports were validated above. Compare their unchanged
							// headers with only the selected case to avoid quadratic scans.
							left, right := *b.CaseResults, *c.CaseResults
							left.Cases = []core.CaseResult{observed}
							right.Cases = []core.CaseResult{candidateCases[o.CaseID]}
							if result, _ := core.CompareCaseFailure(o.CaseID, &left, &right, b.Environment, c.Environment); result != core.ProofSame {
								matched = false
								break
							}
						}
						if matched {
							o.BaselineRunIDs = append(o.BaselineRunIDs, base)
							o.Baselines = append(o.Baselines, cached.evidence)
							if len(o.Baselines) == 2 {
								break
							}
						}
					}
				}
				o.Reusable = len(o.Baselines) > 0
				out.Options = append(out.Options, o)
			}
		}
	}
	return out, nil
}
func decisionSourceFromRun(d core.Demand, r core.Run, check string, allowPassed ...bool) (core.Run, core.CheckResult, error) {
	// The checks after development (decision 93) are an observation of the candidate as the ones of
	// testing are: a person may decide on a failure the demand returned with.
	official := r.Stage == core.Testing || r.Stage == core.Development && r.CommitChecks != nil
	if r.DemandID != d.ID || !official || decisionRunSHA(r) != d.CandidateSHA || r.FinishedAt == "" || r.Times.Interrupted || r.Error != "" || r.Status == "running" || r.Status == "interrupted" {
		return r, core.CheckResult{}, errors.New("escolha uma observação canônica completa de testes do candidato atual")
	}
	var found *core.CheckResult
	for i := range r.Checks {
		if r.Checks[i].Name == check {
			if found != nil {
				return r, core.CheckResult{}, errors.New("verificação ambígua na execução")
			}
			found = &r.Checks[i]
		}
	}
	if found == nil || !decisionCheckComplete(*found) || found.Passed && (len(allowPassed) == 0 || !allowPassed[0]) || found.Waived {
		return r, core.CheckResult{}, errors.New("a verificação não contém uma falha completa elegível")
	}
	configured, ok := core.FindCheck(d.Product, check)
	if !ok || found.Command != configured.Command {
		return r, *found, errors.New("comando observado não corresponde à verificação congelada")
	}
	return r, *found, nil
}

func (e *Engine) baselineChecksFromRun(d core.Demand, r core.Run, check string) (core.Run, []core.CheckResult, error) {
	if r.FinishedAt == "" || r.Times.Interrupted || r.Error != "" {
		return r, nil, errors.New("baseline sem execução completa")
	}
	valid := false
	switch r.Stage {
	case core.HealthStage:
		var job core.HealthJob
		valid = e.Store.Get(core.HealthKind, r.DemandID, &job) == nil && job.Status == "complete" && job.ID == r.ID && job.RunID == r.ID && job.ProductID == d.ProductID && job.DemandID == d.ID && core.Contains([]string{"origin", "target"}, job.Role) && job.MeasurementProposalID == "" && (job.CommitSHA == d.BaseSHA && job.Role == "origin" || job.CommitSHA == d.TargetSHA && job.Role == "target") && job.Configuration == healthConfiguration(d.Product)
	case core.ProofStage:
		var doc core.ProofDoc
		valid = e.Store.Get(core.ProofKind, r.DemandID, &doc) == nil && doc.Status == core.ProofDone && doc.ID == r.ID && doc.DemandID == d.ID && doc.TargetSHA == d.TargetSHA && doc.Product != nil && healthConfiguration(*doc.Product) == healthConfiguration(d.Product)
	}
	if !valid {
		return r, nil, errors.New("baseline não pertence ao produto, demanda, commit e contexto selecionados")
	}
	checks := []core.CheckResult{}
	for _, c := range r.Checks {
		if c.Name == check {
			if !decisionCheckComplete(c) || c.Waived || len(c.DecisionApplications) > 0 {
				return r, nil, errors.New("baseline incompleto ou dispensado")
			}
			checks = append(checks, c)
		}
	}
	if len(checks) == 0 || r.Stage == core.ProofStage && len(checks) != core.ProofAttempts {
		return r, nil, errors.New("baseline sem todas as tentativas da verificação")
	}
	return r, checks, nil
}
