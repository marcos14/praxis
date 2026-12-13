package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// No stored application is an authorization. Every use reads the current
// decision and registration; publication holds mu until the side effect finishes.
func (e *Engine) decisionCurrent(d core.Demand, x core.PreexistingDecision, now time.Time) bool {
	if !x.Covers(d, now) || x.Configuration == "" || x.Configuration != healthConfiguration(d.Product) {
		return false
	}
	var p core.Product
	if e.Store.Get("product", d.ProductID, &p) != nil || healthConfiguration(p) != x.Configuration {
		return false
	}
	if x.DemandID == d.ID {
		item := d.Preexisting.Items[x.Item]
		if item.Decision != x.Action || !core.Contains(item.DecisionIDs, x.ID) {
			return false
		}
	} else {
		// Product scope was explicitly granted on this immutable domain record.
		// Changing the origin card does not silently revoke that grant; revocation
		// uses the dedicated, serialized action. Adoption here is still mandatory.
		adopted := false
		if d.Preexisting != nil {
			for _, it := range d.Preexisting.Items {
				adopted = adopted || it.Decision == core.PreexistingIgnore && core.Contains(it.DecisionIDs, x.ID) && core.Contains(it.Checks, x.Component.Check) && core.Contains(it.Cases, x.Component.CaseID)
			}
		}
		if !adopted {
			return false
		}
	}
	return true
}

func localDecisionEnvironment(a, b *core.ObservationEnvironment) bool {
	if !DecisionEnvironmentObserved(a) || !DecisionEnvironmentObserved(b) {
		return false
	}
	if a.Comparable {
		return core.EquivalentEnvironment(a, b)
	}
	// A human can judge one demand in an observed but mutable environment. This
	// is context-bound judgment, never baseline proof or cross-demand authority.
	return !b.Comparable && a.Runtime == b.Runtime && a.Image == b.Image && a.Configuration == b.Configuration && a.Sources == b.Sources && a.EnvironmentRevision == b.EnvironmentRevision && a.EnvironmentVersion == b.EnvironmentVersion
}

// DecisionEnvironmentObserved is the minimum public identity for a human's
// contextual case decision. Automatic reuse additionally requires equivalence.
func DecisionEnvironmentObserved(o *core.ObservationEnvironment) bool {
	return o != nil && o.Version == core.ObservationContract && o.Runtime != "" && o.Image != "" && o.Configuration != "" && (!o.Comparable || o.Identity != "")
}

func decisionMatches(d core.Demand, x core.PreexistingDecision, c core.CheckResult, item *core.CaseResult) bool {
	return decisionMatchesPrepared(d, x, c, item, componentGateIdentity(d.Product, c))
}

// Callers validate the complete gate once, not once per failed case.
func decisionMatchesPrepared(d core.Demand, x core.PreexistingDecision, c core.CheckResult, item *core.CaseResult, gateIdentity string) bool {
	if x.Component.Check != c.Name || x.Component.GateIdentity != gateIdentity {
		return false
	}
	if x.WholeCheck {
		return x.DemandID == d.ID && x.Scope == "demand" && x.Evidence.CommitSHA == d.CandidateSHA && item == nil && (c.CaseResults == nil || c.CaseResults.ReportState == "absent")
	}
	if x.DemandID == d.ID {
		if !localDecisionEnvironment(x.Component.Environment, c.Environment) {
			return false
		}
	} else if x.Baseline == nil || !core.EquivalentEnvironment(x.Component.Environment, c.Environment) {
		return false
	}
	if item == nil || c.CaseResults == nil {
		return false
	}
	r := c.CaseResults
	return item.CaseID == x.Component.CaseID && item.Signature == x.Component.Signature && item.FailureType == x.Component.FailureType && item.SourceDigest != "" && item.SourceDigest == x.Component.SourceDigest && r.Configuration == x.Component.CaseConfiguration && r.Adapter == x.Component.CaseAdapter && r.ToolVersion == x.Component.CaseToolVersion && item.Status == "failed" && !item.Flaky && !item.ExpectedFailure && item.DurationComplete
}

func application(x core.PreexistingDecision) core.DecisionApplication {
	return core.DecisionApplication{DecisionID: x.ID, Revision: x.Revision, Action: x.Action, CaseID: x.Component.CaseID, Signature: x.Component.Signature, WholeCheck: x.WholeCheck, At: core.Now(), By: x.By, ExpiresAt: x.ExpiresAt, Reason: x.Reason, Scope: x.Scope}
}

// applyExactDecisions always starts from raw facts. It records partial coverage
// as well, so a newly failing case remains visible and blocks the whole gate.
func (e *Engine) applyExactDecisions(d core.Demand, c *core.CheckResult) error {
	c.EffectivePassed = nil
	c.DecisionApplications = nil
	if c.Passed || !decisionCheckComplete(*c) || c.Waived {
		return nil
	}
	list, err := e.Store.PreexistingDecisions(d.ProductID)
	if err != nil {
		return err
	}
	now := time.Now()
	gateIdentity := componentGateIdentity(d.Product, *c)
	byID := map[string]core.PreexistingDecision{}
	for _, x := range list {
		byID[x.ID] = x
	}
	resolveTargets := map[string]bool{}
	if d.Preexisting != nil {
		for _, it := range d.Preexisting.Items {
			if it.Decision == core.PreexistingResolve && core.Contains(it.Checks, c.Name) {
				if len(it.DecisionIDs) == 0 {
					resolveTargets[""] = true
				}
				for _, id := range it.DecisionIDs {
					x, ok := byID[id]
					if !ok || x.WholeCheck {
						resolveTargets[""] = true
					} else {
						resolveTargets[x.Component.CaseID] = true
					}
				}
			}
		}
	}
	// Resolve current authority once per decision, then index targets. A large
	// suite must not multiply database reads by case count and decision history.
	byCase := map[string][]core.PreexistingDecision{}
	for _, x := range list {
		if x.Action == core.PreexistingIgnore && x.Component.Check == c.Name && e.decisionCurrent(d, x, now) {
			byCase[x.Component.CaseID] = append(byCase[x.Component.CaseID], x)
		}
	}
	find := func(item *core.CaseResult) bool {
		caseID := ""
		if item != nil {
			caseID = item.CaseID
		}
		if resolveTargets[""] || resolveTargets[caseID] {
			return false
		}
		for _, x := range byCase[caseID] {
			if decisionMatchesPrepared(d, x, *c, item, gateIdentity) {
				c.DecisionApplications = append(c.DecisionApplications, application(x))
				return true
			}
		}
		return false
	}
	accepted := false
	if c.CaseResults == nil || c.CaseResults.ReportState == "absent" {
		accepted = find(nil)
	} else {
		accepted = true
		failed := 0
		for i := range c.CaseResults.Cases {
			item := &c.CaseResults.Cases[i]
			if item.Status == "failed" {
				failed++
				if !find(item) {
					accepted = false
				}
			}
		}
		// A non-zero command with no failing cases is not explained by a case decision.
		accepted = accepted && failed > 0
	}
	if len(c.DecisionApplications) > 0 {
		c.EffectivePassed = &accepted
	}
	return nil
}

// A resolution is an observed pass in this candidate, never the human verb
// "resolve". Legacy labels have no exact identity and require delimitation.
func (e *Engine) validateResolutions(d *core.Demand, r core.Run) error {
	if d.Preexisting == nil {
		return nil
	}
	list, err := e.Store.PreexistingDecisions(d.ProductID)
	if err != nil {
		return err
	}
	for i := range d.Preexisting.Items {
		it := &d.Preexisting.Items[i]
		if it.Decision != core.PreexistingResolve {
			continue
		}
		it.Resolution = nil
		if len(it.DecisionIDs) == 0 {
			// Normal independent verification also covers problems declared before
			// any canonical failure existed. Never invent case identity for them.
			for _, name := range it.Checks {
				passed := false
				for _, c := range r.Checks {
					passed = passed || c.Name == name && c.Passed && !c.Waived && len(c.DecisionApplications) == 0 && decisionCheckComplete(c)
				}
				if !passed {
					return fmt.Errorf("o problema %d exige a verificação %s completa e aprovada", i+1, name)
				}
			}
			continue
		}
		matched := 0
		for _, id := range it.DecisionIDs {
			var x *core.PreexistingDecision
			for n := range list {
				if list[n].ID == id && list[n].Action == core.PreexistingResolve && e.decisionCurrent(*d, list[n], time.Now()) {
					x = &list[n]
					break
				}
			}
			if x == nil {
				return fmt.Errorf("a obrigação de resolver o problema %d permanece, mas sua delimitação expirou ou foi revogada", i+1)
			}
			var evidence *core.IncidentEvidence
			sequence, err := e.Store.IncidentRunSequence(r.ID)
			if err != nil || sequence <= x.RunBoundary || !parseStamp(r.StartedAt).After(parseStamp(x.At)) {
				return errors.New("resolução exige uma execução completa iniciada após a decisão humana")
			}
			for _, c := range r.Checks {
				if c.Name != x.Component.Check || c.Command == "" || componentGateIdentity(d.Product, c) != x.Component.GateIdentity || !decisionCheckComplete(c) || c.Waived || !x.WholeCheck && !core.EquivalentEnvironment(x.Component.Environment, c.Environment) {
					continue
				}
				acceptedTarget := false
				for _, use := range c.DecisionApplications {
					acceptedTarget = acceptedTarget || use.WholeCheck || use.CaseID == x.Component.CaseID
				}
				if acceptedTarget {
					continue
				}
				passed := x.WholeCheck && c.Passed && (c.CaseResults == nil || c.CaseResults.ReportState == "absent")
				if !x.WholeCheck && c.CaseResults != nil && c.CaseResults.Configuration == x.Component.CaseConfiguration && c.CaseResults.Adapter == x.Component.CaseAdapter && c.CaseResults.ToolVersion == x.Component.CaseToolVersion {
					for _, v := range c.CaseResults.Cases {
						if v.CaseID == x.Component.CaseID && v.Status == "passed" && v.SourceDigest == x.Component.SourceDigest && v.SourceDigest != "" {
							passed = true
						}
					}
				}
				if passed {
					ref := incidentEvidence(*d, r, c)
					ref.CommitSHA = d.CandidateSHA
					evidence = &ref
				}
			}
			if evidence == nil {
				return fmt.Errorf("o problema %d ainda não tem resolução comprovada no caso e contexto delimitados", i+1)
			}
			matched++
			it.Resolution = &core.PreexistingResolution{DecisionID: x.ID, ItemFingerprint: x.ItemFingerprint, Evidence: *evidence}
		}
		if matched == 0 {
			return fmt.Errorf("o problema %d deve ser resolvido: falta delimitação ativa e observação canônica aprovada", i+1)
		}
	}
	return nil
}

func (e *Engine) validateDecisionRound(d *core.Demand, r *core.Run) error {
	for i := range r.Checks {
		c := &r.Checks[i]
		if len(c.DecisionApplications) == 0 {
			continue
		}
		before := append([]core.DecisionApplication(nil), c.DecisionApplications...)
		if err := e.applyExactDecisions(*d, c); err != nil {
			return err
		}
		if c.EffectivePassed == nil || !*c.EffectivePassed {
			return errors.New("decisão exata expirada, revogada, alterada ou sem cobertura completa; verificações precisam de nova decisão")
		}
		for _, old := range before {
			found := false
			for _, now := range c.DecisionApplications {
				found = found || old.DecisionID == now.DecisionID && old.Revision == now.Revision
			}
			if !found {
				return errors.New("a decisão que sustentou o teste mudou; nova decisão exige outra validação")
			}
		}
	}
	return e.validateResolutions(d, *r)
}

// The product publication barrier protects mutations across the side effect;
// the scheduler mutex is never held during Git or network operations.
func (e *Engine) validateDecisionPublication(d *core.Demand) error {
	if d.DecisionValidationRunID == "" {
		if d.Preexisting != nil {
			for _, it := range d.Preexisting.Items {
				if it.Decision == core.PreexistingResolve || len(it.DecisionIDs) > 0 {
					return errors.New("decisão exata sem rodada canônica validada; execute os testes")
				}
			}
		}
		return nil
	}
	var r core.Run
	if e.Store.Get("run", d.DecisionValidationRunID, &r) != nil || r.DemandID != d.ID || r.Stage != core.Testing || decisionRunSHA(r) != d.CandidateSHA || r.FinishedAt == "" || r.Status != "passed" || r.Error != "" || r.Times.Interrupted || r.Report == nil {
		return errors.New("rodada de decisões não corresponde ao candidato aprovado")
	}
	if err := e.validateDecisionRound(d, &r); err != nil {
		return err
	}
	return e.validateReportDecisions(*d, core.Testing, *r.Report, &r, false)
}

func invalidateDecisionValidation(d *core.Demand) {
	d.TestedSHA, d.ReviewedSHA, d.DecisionValidationRunID = "", "", ""
	d.Stage = core.Testing
	// Resume starts fresh tests without spending a functional cycle or marking a
	// manual board move. The caller reports the missing human decision normally.
}

func pendingDecisionFailure(c core.CheckResult) core.CheckFailure {
	f := *c.Failure
	f.DecisionApplications = append([]core.DecisionApplication(nil), c.DecisionApplications...)
	f.Cases = nil
	for _, id := range c.Failure.Cases {
		accepted := false
		for _, use := range c.DecisionApplications {
			accepted = accepted || use.CaseID == id
		}
		if !accepted {
			f.Cases = append(f.Cases, id)
		}
	}
	if len(c.DecisionApplications) > 0 {
		f.Message += "; somente os casos em cases ainda bloqueiam; demais falhas observadas têm decisões exatas em decision_applications"
	}
	return f
}

func decisionRunSHA(r core.Run) string {
	if r.OutputSHA != "" {
		return r.OutputSHA
	}
	return r.InputSHA
}

func (e *Engine) validateReportDecisions(d core.Demand, stage core.Stage, report core.Report, round *core.Run, provisional bool) error {
	accepted := map[int]bool{}
	if report.Verdict != "passed" || stage == core.Analysis {
		return core.ValidateReport(d.Kind, stage, report)
	}
	for i, t := range report.Tests {
		if t.Status != "failed" || len(t.DecisionIDs) == 0 {
			continue
		}
		if len(t.DecisionIDs) > core.MaxPreexistingCases {
			return errors.New("teste cita decisões demais")
		}
		check, ok := core.FindCheck(d.Product, t.Name)
		if !ok || check.Command != t.Command {
			return errors.New("teste com dispensa deve citar nome e comando exatos da verificação obrigatória")
		}
		for _, id := range t.DecisionIDs {
			var x core.PreexistingDecision
			if e.Store.Get(core.PreexistingDecisionKind, id, &x) != nil || x.Action != core.PreexistingIgnore || !e.decisionCurrent(d, x, time.Now()) || x.Component.Check != t.Name {
				return errors.New("teste falho cita decisão inexistente, inválida ou de outra verificação")
			}
			if !provisional {
				found := false
				if round != nil {
					for _, c := range round.Checks {
						if c.Name == t.Name && c.Command == t.Command && c.EffectivePassed != nil && *c.EffectivePassed {
							for _, a := range c.DecisionApplications {
								found = found || a.DecisionID == id && a.Revision == x.Revision
							}
						}
					}
				}
				if !found {
					return errors.New("falha declarada não foi confirmada e aceita na verificação canônica deste candidato")
				}
			}
		}
		accepted[i] = true
	}
	return core.ValidateReportWithDecisionTests(d.Kind, stage, report, accepted)
}

// validatePreexistingChoices adds exact-domain constraints to the existing human
// action; proposal approval, rule acceptance and coordinator authorization remain
// their original independent gates. It never upgrades a legacy proof label.
func (e *Engine) validatePreexistingChoices(d *core.Demand, choices []string) error {
	if d.Preexisting == nil {
		return nil
	}
	k := 0
	for i, it := range d.Preexisting.Items {
		if it.Decision != "" {
			continue
		}
		if k >= len(choices) {
			break
		}
		choice := choices[k]
		k++
		if len(it.DecisionIDs) == 0 && choice == core.PreexistingIgnore {
			// Adopting a reusable decision is part of the existing, authorized
			// action, never an implicit lookup by the gate executor.
			for _, x := range e.exactDecisionsForItem(*d, it) {
				d.Preexisting.Items[i].DecisionIDs = core.Add(d.Preexisting.Items[i].DecisionIDs, x.ID)
			}
			it = d.Preexisting.Items[i]
		}
		if len(it.DecisionIDs) == 0 {
			continue
		}
		copy := *d
		block := *d.Preexisting
		block.Items = append([]core.PreexistingItem(nil), d.Preexisting.Items...)
		copy.Preexisting = &block
		copy.Preexisting.Items[i].Decision = choice
		found := false
		for _, id := range it.DecisionIDs {
			var x core.PreexistingDecision
			if e.Store.Get(core.PreexistingDecisionKind, id, &x) == nil && x.Action == choice && e.decisionCurrent(copy, x, time.Now()) {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("problema %d sem decisão exata ativa correspondente; atualize a delimitação", i+1)
		}
	}
	return nil
}

// Reusing a domain decision is evidence for the existing Policy/Trust checks,
// never a replacement for those checks. A broad proof cannot reach this branch.
func (e *Engine) exactPreexistingProven(d core.Demand, it core.PreexistingItem) bool {
	return len(e.exactDecisionsForItem(d, it)) > 0
}

// Reuse the existing deterministic coordinator path, with current canonical
// evidence and an explicit domain decision. Policy/Trust still authorizes the
// action in recordAnswer/Execute; this answer alone changes no demand.
func (e *Engine) exactDecisionAnswer(d core.Demand, sit core.Situation) (*core.CoordinationAnswer, bool) {
	if d.Preexisting == nil {
		return nil, false
	}
	choices := []string{}
	evidence := []string{}
	for _, it := range d.Preexisting.Items {
		if it.Decision != "" {
			continue
		}
		matches := e.exactDecisionsForItem(d, it)
		if len(matches) == 0 {
			return nil, false
		}
		choices = append(choices, core.PreexistingIgnore)
		for _, x := range matches {
			if len(evidence) < 20 {
				evidence = append(evidence, fmt.Sprintf("Decisão %s v%d, caso %s, assinatura %s; observação atual na prova %s confirma fonte, comando e ambiente comparáveis.", x.ID, x.Revision, x.Component.CaseID, x.Component.Signature, it.Proof.ID))
			}
		}
	}
	if len(choices) == 0 {
		return nil, false
	}
	return &core.CoordinationAnswer{Situation: sit, Diagnosis: "Os problemas pendentes têm decisões humanas exatas reutilizáveis e observações atuais comparáveis. Os gates continuarão executando todos os casos.", History: "Resposta por regra, sem modelo; o histórico amplo não concede dispensa.", RootCause: core.RootCause{Kind: "unknown", Explanation: "A observação comprova a falha já delimitada, sem afirmar sua origem técnica.", Evidence: evidence}, Recommendation: core.Recommendation{Action: core.CoordAction{Action: core.ActDecidePreexisting, DemandID: d.ID, Choices: choices}, Why: "A pessoa autorizou este alvo e a prova atual confirma a mesma falha no contexto delimitado.", Expected: "Adotar as decisões exatas nesta demanda; casos novos ou diferentes continuam bloqueando após execução completa.", Risk: "A decisão pode vencer ou ser revogada; o controlador confere novamente antes de aceitar e publicar."}, Alternatives: []core.Discarded{}, Confidence: "high"}, true
}

func (e *Engine) exactDecisionsForItem(d core.Demand, it core.PreexistingItem) []core.PreexistingDecision {
	if len(it.Cases) == 0 || it.Proof == nil || it.Proof.ID == "" {
		return nil
	}
	list, err := e.Store.PreexistingDecisions(d.ProductID)
	if err != nil {
		return nil
	}
	out := []core.PreexistingDecision{}
	for _, caseID := range it.Cases {
		found := false
		for _, x := range list {
			if x.Action != core.PreexistingIgnore || x.Baseline == nil || x.WholeCheck || x.Component.CaseID != caseID || !core.Contains(it.Checks, x.Component.Check) {
				continue
			}
			// The current item is still pending, so validate a copy as the proposed
			// human-authorized action would leave it, without changing stored intent.
			copy := d
			if d.Preexisting != nil {
				b := *d.Preexisting
				b.Items = append([]core.PreexistingItem(nil), b.Items...)
				copy.Preexisting = &b
				for i := range b.Items {
					if core.CaseDigest(b.Items[i].Preexisting) == core.CaseDigest(it.Preexisting) {
						b.Items[i].Decision = core.PreexistingIgnore
						b.Items[i].DecisionIDs = core.Add(b.Items[i].DecisionIDs, x.ID)
					}
				}
			}
			if !e.decisionCurrent(copy, x, time.Now()) {
				continue
			}
			_, checks, err := e.baselineChecks(d, it.Proof.ID, x.Component.Check)
			if err != nil {
				continue
			}
			matches := len(checks) > 0
			for _, c := range checks {
				seen := false
				if c.CaseResults != nil {
					for i := range c.CaseResults.Cases {
						v := &c.CaseResults.Cases[i]
						if v.CaseID == caseID && decisionMatches(copy, x, c, v) {
							seen = true
						}
					}
				}
				matches = matches && seen
			}
			if matches {
				found = true
				out = append(out, x)
				break
			}
		}
		if !found {
			return nil
		}
	}
	return out
}
