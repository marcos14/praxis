package engine

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

var ErrPreexistingDecisionConflict = errors.New("a declaração ou a decisão mudou; atualize antes de decidir")
var ErrNoPreexistingDecision = errors.New("decisão exata não encontrada")
var ErrDecisionPublicationBusy = errors.New("publicação deste produto em envio; tente novamente após sua conclusão")

func resolutionComponent(d core.Demand, r core.Run, c core.CheckResult, caseID string, whole bool) (core.CauseComponent, error) {
	base := core.CauseComponent{ProductID: d.ProductID, Check: c.Name, GateIdentity: componentGateIdentity(d.Product, c), Source: "gate", Environment: c.Environment, Evidence: incidentEvidence(d, r, c), IdentityState: "observed"}
	if whole && c.Passed && (c.CaseResults == nil || c.CaseResults.ReportState == "absent") {
		base.Class = "unidentified_gate_failure"
		base.ID = core.IncidentContract + ":" + core.CaseDigest([]any{d.ID, r.ID, c.Name, "resolution"})
		return base, nil
	}
	if !whole && c.CaseResults != nil {
		for _, v := range c.CaseResults.Cases {
			if v.CaseID == caseID && v.Status == "passed" && v.SourceDigest != "" {
				base.Class, base.CaseID, base.SourceDigest = "case_failure", caseID, v.SourceDigest
				base.CaseAdapter, base.CaseToolVersion, base.CaseConfiguration = c.CaseResults.Adapter, c.CaseResults.ToolVersion, c.CaseResults.Configuration
				base.ID = core.IncidentContract + ":" + core.CaseDigest([]any{d.ID, r.ID, c.Name, caseID, v.SourceDigest, "resolution"})
				return base, nil
			}
		}
	}
	// Renewing an unresolved obligation also requires explicit succession. A
	// current failed observation remains a failure and cannot declare resolution.
	if !c.Passed {
		return decisionComponent(d, r, c, caseID, whole)
	}
	return base, errors.New("redelimitação da correção exige caso canônico atual do mesmo alvo")
}

func (e *Engine) decisionBarrier(product string) *sync.RWMutex {
	x, _ := e.decisionBarriers.LoadOrStore(product, &sync.RWMutex{})
	return x.(*sync.RWMutex)
}

func (e *Engine) PreexistingDecisions(id string) ([]core.PreexistingDecision, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return nil, err
	}
	list, err := e.Store.PreexistingDecisions(d.ProductID)
	if err != nil {
		return nil, err
	}
	out := []core.PreexistingDecision{}
	for _, x := range list {
		if x.DemandID == id || x.Scope == "product" && x.Kind == d.Kind {
			out = append(out, x)
		}
	}
	return out, nil
}

// decisionSource accepts only a completed testing observation owned by this
// demand on its present candidate. Baselines have separate documentary owners.
func (e *Engine) decisionSource(d core.Demand, runID, check string, allowPassed ...bool) (core.Run, core.CheckResult, error) {
	var r core.Run
	if err := e.Store.Get("run", runID, &r); err != nil {
		return r, core.CheckResult{}, err
	}
	return decisionSourceFromRun(d, r, check, allowPassed...)
}
func decisionCheckComplete(c core.CheckResult) bool {
	if c.Skipped || c.Reused != nil || c.TimedOut || c.HitLimit() || c.DurationComplete == nil || !*c.DurationComplete || c.Failure != nil && c.Failure.Reason != "functional" {
		return false
	}
	r := c.CaseResults
	if r == nil || r.ReportState == "absent" {
		return true
	}
	if r.Version != core.CaseContract || r.ReportState != "valid" || r.State != "complete" || r.Truncated || !r.Comparable || len(r.Selection) > 0 || r.Total != len(r.Cases) || r.Total == 0 || r.Counts.NotRun > 0 {
		return false
	}
	seen := map[string]bool{}
	for _, v := range r.Cases {
		if v.CaseID == "" || seen[v.CaseID] || !v.DurationComplete || v.Flaky || v.ExpectedFailure || v.Status != "passed" && v.Status != "failed" {
			return false
		}
		seen[v.CaseID] = true
	}
	return true
}

func decisionComponent(d core.Demand, r core.Run, c core.CheckResult, caseID string, whole bool) (core.CauseComponent, error) {
	// Components retain the same identity contract as incidents. Reset acceptance
	// metadata only in this local copy, so the original observed failure is read.
	c.Waived = false
	c.DecisionApplications = nil
	c.EffectivePassed = nil
	r.Checks = []core.CheckResult{c}
	for _, component := range componentsForRun(d, r) {
		if whole && caseID == "" && component.Class == "unidentified_gate_failure" && (c.CaseResults == nil || c.CaseResults.ReportState == "absent") {
			return component, nil
		}
		if !whole && caseID != "" && component.CaseID == caseID && component.Class == "case_failure" && component.SourceDigest != "" && component.Signature != "" {
			return component, nil
		}
	}
	return core.CauseComponent{}, errors.New("selecione o caso falho observado ou confirme explicitamente a verificação sem granularidade")
}

func (e *Engine) baselineChecks(d core.Demand, runID, check string) (core.Run, []core.CheckResult, error) {
	var r core.Run
	if err := e.Store.Get("run", runID, &r); err != nil {
		return r, nil, err
	}
	return e.baselineChecksFromRun(d, r, check)
}
func (e *Engine) decisionBaseline(d core.Demand, runID string, c core.CheckResult, caseID string) (*core.IncidentEvidence, error) {
	r, checks, err := e.baselineChecks(d, runID, c.Name)
	if err != nil {
		return nil, err
	}
	for _, b := range checks {
		if b.Command != c.Command {
			return nil, errors.New("baseline executou outro comando")
		}
		if result, _ := core.CompareCaseFailure(caseID, b.CaseResults, c.CaseResults, b.Environment, c.Environment); result != core.ProofSame {
			return nil, errors.New("baseline não comprova o mesmo caso, assinatura, suíte e ambiente")
		}
	}
	ref := incidentEvidence(d, r, checks[len(checks)-1])
	return &ref, nil
}

func (e *Engine) CreatePreexistingDecision(id string, in core.PreexistingDecisionInput, actor core.DecisionActor) (core.PreexistingDecision, error) {
	return e.preexistingDecision(id, in, actor, false)
}

func (e *Engine) preexistingDecision(id string, in core.PreexistingDecisionInput, actor core.DecisionActor, preview bool) (core.PreexistingDecision, error) {
	x := core.PreexistingDecision{}
	var owner core.Demand
	if err := e.Store.Get("demand", id, &owner); err != nil {
		return x, err
	}
	barrier := e.decisionBarrier(owner.ProductID)
	if !barrier.TryLock() {
		return x, ErrDecisionPublicationBusy
	}
	defer barrier.Unlock()
	if actor.Permission != core.PermDemandsDecide || actor.ID == "" || strings.TrimSpace(actor.Name) == "" {
		return x, errors.New("decisão exige pessoa autenticada com demands.decide")
	}
	if in.RequestID == "" || len(in.RequestID) > 128 {
		return x, errors.New("informe request_id único em até 128 caracteres")
	}
	if !core.Contains([]string{core.PreexistingIgnore, core.PreexistingResolve}, in.Action) || !core.Contains([]string{"demand", "product"}, in.Scope) || in.Action == core.PreexistingResolve && in.Scope != "demand" || in.Scope == "product" && (!actor.ProductAuthority || in.WholeCheck) {
		return x, errors.New("alcance inválido: resolver e verificação inteira são exclusivos desta demanda; produto exige autoridade e caso exato")
	}
	for _, v := range []string{in.Reason, in.Reviewer} {
		if strings.TrimSpace(v) == "" || len([]rune(v)) > 1000 {
			return x, errors.New("informe motivo e responsável pela revisão em até 1000 caracteres")
		}
	}
	if len(in.Origin) > 1000 {
		return x, errors.New("origem acima de 1000 caracteres")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	x.ID = core.CaseDigest([]string{id, in.RequestID})
	digest := core.CaseDigest([]any{in, actor.ID})
	var old core.PreexistingDecision
	if e.Store.Get(core.PreexistingDecisionKind, x.ID, &old) == nil {
		if old.RequestDigest != digest {
			return old, ErrPreexistingDecisionConflict
		}
		return old, nil
	}
	now := time.Now()
	expires, err := time.Parse(time.RFC3339Nano, in.ExpiresAt)
	if err != nil || !expires.After(now) || expires.After(now.Add(90*24*time.Hour)) {
		return x, errors.New("validade deve ser futura e de no máximo 90 dias")
	}
	var d core.Demand
	if err = e.Store.Get("demand", id, &d); err != nil {
		return x, err
	}
	if in.Fingerprint != core.PreexistingDecisionFingerprint(d) {
		return x, ErrPreexistingDecisionConflict
	}
	if _, busy := e.active[id]; busy || !core.Stopped(d) {
		return x, errors.New("delimite a decisão com a demanda parada")
	}
	if in.Item == nil || core.PreexistingItemFingerprint(d, *in.Item) == "" {
		return x, errors.New("selecione o problema preexistente declarado")
	}
	item := &d.Preexisting.Items[*in.Item]
	if !core.Contains(item.Checks, in.Check) {
		return x, errors.New("verificação não pertence ao problema selecionado")
	}
	if item.Decision != "" && item.Decision != in.Action {
		return x, errors.New("a nova delimitação não pode contrariar a decisão já incorporada ao pedido")
	}
	var replaced core.PreexistingDecision
	if in.Replaces != "" {
		if e.Store.Get(core.PreexistingDecisionKind, in.Replaces, &replaced) != nil || replaced.DemandID != d.ID || replaced.Action != core.PreexistingResolve || in.Action != core.PreexistingResolve || replaced.RevokedAt == "" || replaced.ItemFingerprint != core.PreexistingItemFingerprint(d, *in.Item) || !core.Contains(item.DecisionIDs, replaced.ID) || replaced.Component.CaseID != in.CaseID || replaced.Component.Check != in.Check || replaced.WholeCheck != in.WholeCheck {
			return x, errors.New("substituição exige obrigação de resolver revogada do mesmo problema e alvo")
		}
	}
	r, c, err := e.decisionSource(d, in.RunID, in.Check, in.Replaces != "")
	if err != nil {
		return x, err
	}
	component, err := decisionComponent(d, r, c, in.CaseID, in.WholeCheck)
	if !in.WholeCheck && !DecisionEnvironmentObserved(c.Environment) {
		return x, errors.New("caso exato exige identidade pública observada de execução e imagem; ambiente ausente precisa nova observação")
	}
	if in.Replaces != "" {
		component, err = resolutionComponent(d, r, c, in.CaseID, in.WholeCheck)
	}
	if err != nil {
		return x, err
	}
	var current core.Product
	configuration := healthConfiguration(d.Product)
	if configuration == "" || e.Store.Get("product", d.ProductID, &current) != nil || healthConfiguration(current) != configuration {
		return x, errors.New("cadastro atual diverge do contexto congelado; decisão exata indisponível nesse contexto")
	}
	x = core.PreexistingDecision{ID: x.ID, Version: core.PreexistingDecisionContract, Revision: 1, RequestID: in.RequestID, RequestDigest: digest, ProductID: d.ProductID, Kind: d.Kind, DemandID: d.ID, Item: *in.Item, ItemFingerprint: core.PreexistingItemFingerprint(d, *in.Item), Problem: item.Problem, Action: in.Action, Scope: in.Scope, WholeCheck: in.WholeCheck, Configuration: configuration, Component: component, Evidence: incidentEvidence(d, r, c), By: actor.Name, ByID: actor.ID, Permission: actor.Permission, ProductAuthority: actor.ProductAuthority, At: now.UTC().Format(time.RFC3339Nano), ExpiresAt: expires.UTC().Format(time.RFC3339Nano), Reason: security.Redact(strings.TrimSpace(in.Reason)), Origin: security.Redact(in.Origin), Reviewer: security.Redact(strings.TrimSpace(in.Reviewer))}
	if in.BaselineRunID != "" {
		x.Baseline, err = e.decisionBaseline(d, in.BaselineRunID, c, in.CaseID)
		if err != nil {
			return x, err
		}
	}
	if in.Scope == "product" && x.Baseline == nil {
		return x, errors.New("reuso entre demandas exige baseline comparável da falha exata")
	}
	x.Replaces = in.Replaces
	x.RunBoundary, err = e.Store.IncidentRunBoundary()
	if err != nil {
		return x, err
	}
	list, err := e.Store.PreexistingDecisions(d.ProductID)
	if err != nil {
		return x, err
	}
	for _, existing := range list {
		if x.Action == core.PreexistingResolve && existing.Action == core.PreexistingResolve && existing.ID != x.Replaces && core.Contains(item.DecisionIDs, existing.ID) && existing.Component.Check == x.Component.Check && (existing.Component.CaseID == x.Component.CaseID || existing.WholeCheck || x.WholeCheck) {
			return existing, ErrPreexistingDecisionConflict
		}
		if existing.Active(now) && existing.DemandID == id && existing.ItemFingerprint == x.ItemFingerprint && existing.Component.Check == x.Component.Check && (existing.Component.CaseID == x.Component.CaseID || existing.WholeCheck || x.WholeCheck) {
			return existing, ErrPreexistingDecisionConflict
		}
	}
	if preview {
		return x, nil
	}
	if x.Replaces != "" {
		kept := []string{}
		for _, id := range item.DecisionIDs {
			if id != x.Replaces {
				kept = append(kept, id)
			}
		}
		item.DecisionIDs = kept
	}
	item.DecisionIDs = core.Add(item.DecisionIDs, x.ID)
	d.UpdatedAt = core.Now()
	err = e.Store.SavePreexistingDecision(x, &d, fmt.Sprintf("%s delimitou a decisão %s: %s, alcance %s, válida até %s. A decisão ainda depende das ações humanas da demanda; não comprova resolução.", actor.Name, x.ID, x.Action, x.Scope, x.ExpiresAt))
	return x, err
}

func (e *Engine) RevokePreexistingDecision(id string, revision int, reason string, actor core.DecisionActor) (core.PreexistingDecision, error) {
	var owner core.PreexistingDecision
	if e.Store.Get(core.PreexistingDecisionKind, id, &owner) != nil {
		return owner, ErrNoPreexistingDecision
	}
	barrier := e.decisionBarrier(owner.ProductID)
	if !barrier.TryLock() {
		return owner, ErrDecisionPublicationBusy
	}
	defer barrier.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	var x core.PreexistingDecision
	if e.Store.Get(core.PreexistingDecisionKind, id, &x) != nil {
		return x, ErrNoPreexistingDecision
	}
	if actor.Permission != core.PermDemandsDecide || actor.ID == "" || x.Scope == "product" && !actor.ProductAuthority {
		return x, errors.New("sem autoridade para revogar a decisão")
	}
	if x.Revision != revision || x.RevokedAt != "" {
		return x, ErrPreexistingDecisionConflict
	}
	if strings.TrimSpace(reason) == "" || len([]rune(reason)) > 1000 {
		return x, errors.New("informe motivo da revogação em até 1000 caracteres")
	}
	x.Revision++
	x.RevokedAt = core.Now()
	x.RevokedBy = actor.Name
	x.RevokedByID = actor.ID
	x.RevocationReason = security.Redact(reason)
	return x, e.Store.SavePreexistingDecision(x, nil, fmt.Sprintf("%s revogou a decisão %s: %s. Evidências anteriores permanecem; aplicações serão conferidas antes de continuar ou publicar.", actor.Name, id, x.RevocationReason))
}
