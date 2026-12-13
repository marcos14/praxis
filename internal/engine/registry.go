package engine

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// Proposals of a change of the registration of a product (docs/COORDENADOR.md 9.8; core/registry.go).
// The coordinator proposes (the tool propor_ajuste_cadastro of the model, the field registry_proposal of
// the answer of an agent) and the controller proposes by rule (ruleProposal); the proposal is checked
// against the closed list and the registration of now, gets the durations the controller has on record,
// and waits. Only the click of a person who may edit the product applies it (ApplyRegistryProposal), at
// any level of trust, with the validations of the form of the product; or dismisses it, with a reason.
// One proposal waits per product, kind and target: a new one for the same target updates it.

var (
	// ErrNoProposalDoc: the proposal does not exist or no longer waits.
	ErrNoProposalDoc = errors.New("a proposta de ajuste do cadastro não existe ou já foi decidida")
	// errProposalDismissed: the rule does not propose again what a person dismissed for the same item.
	errProposalDismissed = errors.New("uma pessoa já descartou esta proposta para esta causa recorrente")
)

// recordedWindow bounds how old a duration on record a proposal reads; recordedMax, how many.
const (
	recordedWindow = 30 * 24 * time.Hour
	recordedMax    = 50
)

// recordedDurations are the durations of the check name of product p the controller has on record: of
// the runs of the stages of its demands and of the runs of the proofs at the target commit, the most
// recent first.
func (e *Engine) recordedDurations(p core.Product, name string) []core.RecordedDuration {
	demands, err := e.Store.ProductDemands(p.ID)
	if err != nil {
		return nil
	}
	since := recurringClock().Add(-recordedWindow).UTC().Format(time.RFC3339Nano)
	same := func(n string) bool { return strings.EqualFold(strings.TrimSpace(n), strings.TrimSpace(name)) }
	out := []core.RecordedDuration{}
	seenProofs := map[string]bool{}
	proofs, _ := e.Store.ProofDurations(p.ID, name, since)
	for _, pr := range proofs {
		key := fmt.Sprintf("%s/%d/%s", pr.RunID, pr.Attempt, pr.Name)
		if seenProofs[key] {
			continue
		}
		seenProofs[key] = true
		if current, ok := core.FindCheck(p, pr.Name); ok && pr.Command != "" && pr.Command != current.Command {
			continue
		}
		if pr.DurationMS <= 0 {
			continue
		}
		complete := pr.DurationComplete != nil && *pr.DurationComplete && !pr.TimedOut
		out = append(out, core.RecordedDuration{DemandID: pr.DemandID, RunID: pr.RunID, At: pr.At, Seconds: int((pr.DurationMS + 999) / 1000), TimedOut: pr.TimedOut, DurationComplete: complete, Target: true})
	}
	for _, d := range demands {
		runs, _ := e.Store.Runs(d.ID)
		for _, r := range runs {
			if r.StartedAt < since {
				continue
			}
			for _, c := range r.Checks {
				if !same(c.Name) || c.Skipped || c.DurationMS <= 0 {
					continue
				}
				if c.Reused != nil {
					continue
				}
				if current, ok := core.FindCheck(p, c.Name); ok && c.Command != "" && c.Command != current.Command {
					continue
				}
				complete := c.Passed && !c.HitLimit()
				if c.DurationComplete != nil {
					complete = *c.DurationComplete && !c.HitLimit()
				}
				timed := c.HitLimit() || c.Failure != nil && c.Failure.Reason == "timeout"
				out = append(out, core.RecordedDuration{DemandID: d.ID, RunID: r.ID, At: r.StartedAt, Seconds: int((c.DurationMS + 999) / 1000), TimedOut: timed, DurationComplete: complete && !timed})
			}
		}
		if d.Preexisting == nil {
			continue
		}
		for _, it := range d.Preexisting.Items {
			if it.Proof == nil {
				continue
			}
			for _, pr := range it.Proof.Runs {
				if it.Proof.At < since {
					continue
				}
				if !same(pr.Check) || pr.Seconds <= 0 {
					continue
				}
				proofID := pr.RunID
				if proofID == "" {
					proofID = it.Proof.ID
				}
				if proofID != "" {
					if e.Store.HasRun(proofID) {
						continue
					}
					key := fmt.Sprintf("%s/%d/%s", proofID, pr.Attempt, pr.Check)
					if seenProofs[key] {
						continue
					}
					seenProofs[key] = true
				}
				out = append(out, core.RecordedDuration{DemandID: d.ID, RunID: pr.RunID, At: it.Proof.At, Seconds: pr.Seconds, Target: true, DurationComplete: pr.DurationComplete && !pr.TimedOut,
					TimedOut: pr.TimedOut || pr.RunID == "" && strings.Contains(strings.ToLower(pr.Detail), "limite de tempo")})
			}
		}
	}
	jobs, _ := e.Store.HealthJobs(p.ID, "", 1000)
	for _, j := range jobs {
		if j.StartedAt < since || j.RunID == "" {
			continue
		}
		var r core.Run
		if e.Store.Get("run", j.RunID, &r) != nil {
			continue
		}
		for _, c := range r.Checks {
			if !same(c.Name) || c.DurationMS <= 0 {
				continue
			}
			if current, ok := core.FindCheck(p, c.Name); ok && c.Command != current.Command {
				continue
			}
			complete := c.DurationComplete != nil && *c.DurationComplete && !c.HitLimit()
			timed := c.HitLimit() || c.Failure != nil && c.Failure.Reason == "timeout"
			out = append(out, core.RecordedDuration{DemandID: j.DemandID, RunID: r.ID, At: r.StartedAt, Seconds: int((c.DurationMS + 999) / 1000), TimedOut: timed, DurationComplete: complete && !timed, Target: j.Role == "target"})
		}
	}
	for i := range out {
		if !out[i].DurationComplete {
			out[i].IncompleteReason = "execução cortada ou conclusão não comprovada; duração total desconhecida"
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	if len(out) > recordedMax {
		out = out[:recordedMax]
	}
	return out
}

// proofOf reports whether a demand of the item has a proof at the target commit of check name.
func (e *Engine) proofOf(it core.RecurringCause, name string) bool {
	for _, id := range it.Demands {
		var d core.Demand
		if e.Store.Get("demand", id, &d) != nil || d.Preexisting == nil {
			continue
		}
		for _, i := range d.Preexisting.Items {
			if i.Proof == nil {
				continue
			}
			for _, r := range i.Proof.Runs {
				if strings.EqualFold(r.Check, name) {
					return true
				}
			}
		}
	}
	return false
}

// ruleProposal opens, by rule and without a model, the proposal of a longer time limit for a check of
// the item that ran out of time, when the durations on record justify it (core.RuleCheckLimit): at least
// three that reach the limit, one at the target commit when a proof exists. Under no lock of the
// registration.
func (e *Engine) ruleProposal(it core.RecurringCause) {
	if !it.Active() {
		return
	}
	var p core.Product
	if e.Store.Get("product", it.ProductID, &p) != nil {
		return
	}
	for _, c := range p.Checks {
		if it.Component != nil && (it.Component.Class != "timeout" || it.Component.Check != c.Name) {
			continue
		}
		name := c.Name
		c, ok := core.FindCheck(p, name)
		if !ok {
			continue
		}
		recorded := e.recordedDurations(p, c.Name)
		value, ok := core.RuleCheckLimit(core.CurrentLimit(c), recorded, e.proofOf(it, c.Name))
		if !ok {
			timed, longest, cut := 0, 0, 0
			for _, sample := range recorded {
				if sample.TimedOut {
					timed++
					cut = max(cut, sample.Seconds)
				}
				if sample.DurationComplete {
					longest = max(longest, sample.Seconds)
				}
			}
			if timed >= core.RecurringMinDemands && (longest == 0 || cut >= longest) {
				_, _ = e.proposeRegistry(core.RegistryProposalInput{Kind: core.ProposeCheckMeasurement, Check: c.Name, Evidence: "Todas as medições disponíveis foram interrompidas. O teto não é a duração completa: uma pessoa deve escolher e autorizar o orçamento de uma única medição no baseline."}, p.ID, core.ProposedByRule, "", "", it.ID)
			}
			continue
		}
		longest := 0
		for _, d := range recorded {
			if d.DurationComplete && !d.TimedOut {
				longest = max(longest, d.Seconds)
			}
		}
		evidence := fmt.Sprintf("A verificação %s tem observações acima do limite; a mais longa completa levou %d s, e o limite é %d s. Proposta: a mais longa completa mais 20%%, arredondada para o minuto; medições cortadas não estimam a duração total.", c.Name, longest, core.CurrentLimit(c))
		if _, err := e.proposeRegistry(core.RegistryProposalInput{Kind: core.ProposeCheckLimit, Check: c.Name, Seconds: value, Evidence: evidence}, it.ProductID, core.ProposedByRule, "", "", it.ID); err != nil && !errors.Is(err, errProposalDismissed) {
			slog.Info("proposta de cadastro por regra não aberta", "produto", it.ProductID, "erro", err)
		}
	}
}

// ProposeRegistry records the proposal of a change of the registration the coordinator attached to
// the analysis coordID of the demand demandID (origin model or agent): checked against the closed list
// and the registration of now. It never changes the registration.
func (e *Engine) ProposeRegistry(in core.RegistryProposalInput, demandID, coordID, origin string) (core.RegistryProposal, error) {
	if in.Kind == core.ProposeCheckMeasurement {
		return core.RegistryProposal{}, core.ErrProposalKind
	}
	var d core.Demand
	if err := e.Store.Get("demand", demandID, &d); err != nil {
		return core.RegistryProposal{}, err
	}
	return e.proposeRegistry(in, d.ProductID, origin, coordID, demandID, "")
}

// proposeRegistry checks the proposal in against the registration of product now and records it: new,
// or the update of the one that waits for the same kind and target (its evidence and durations
// replaced). recurringID names the item it answers; empty, the open item of the demand or of the check.
func (e *Engine) proposeRegistry(in core.RegistryProposalInput, productID, origin, coordID, demandID, recurringID string) (core.RegistryProposal, error) {
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	var p core.Product
	if err := e.Store.Get("product", productID, &p); err != nil {
		return core.RegistryProposal{}, ErrNoProduct
	}
	r, err := core.ValidateProposal(in, p)
	if err != nil {
		return r, err
	}
	if r.Kind == core.ProposeCheckLimit || r.Kind == core.ProposeCheckMeasurement {
		r.Recorded = e.recordedDurations(p, r.Check)
	}
	items, _ := e.Store.RecurringCauses(productID)
	var item *core.RecurringCause
	for i := range items {
		it := &items[i]
		switch {
		case recurringID != "" && it.ID == recurringID:
			item = it
		case recurringID == "" && it.Active() && (it.Version == "" && core.Contains(it.Demands, demandID) || (r.Kind == core.ProposeCheckLimit || r.Kind == core.ProposeCheckMeasurement) && containsFold(it.Checks, r.Check) && (it.Component == nil || it.Component.Class == "timeout")):
			item = it
		}
	}
	all, err := e.Store.RegistryProposals(productID, "")
	if err != nil {
		return r, err
	}
	now := core.Now()
	r.Origin, r.CoordinationID, r.DemandID, r.Status, r.UpdatedAt = origin, coordID, demandID, core.ProposalPending, now
	if item != nil {
		r.RecurringID = item.ID
	}
	verb := "propôs"
	for _, old := range all {
		if old.Kind != r.Kind || old.Target != r.Target {
			continue
		}
		switch {
		case old.Status == core.ProposalPending:
			r.ID, r.CreatedAt, verb = old.ID, old.CreatedAt, "atualizou a proposta de"
			if r.RecurringID == "" {
				r.RecurringID = old.RecurringID
			}
		case old.Status == core.ProposalDismissed && origin == core.ProposedByRule && r.RecurringID != "" && old.RecurringID == r.RecurringID:
			return r, errProposalDismissed
		case old.Status == core.ProposalDismissed && origin == core.ProposedByRule && r.Kind == core.ProposeCheckMeasurement && old.Current == r.Current:
			return r, errProposalDismissed
		}
	}
	if r.ID == "" {
		r.ID, r.CreatedAt = core.ID(), now
	}
	if err := e.Store.Put(core.RegistryProposalKind, r.ID, r); err != nil {
		return r, err
	}
	if item != nil && item.ProposalID != r.ID {
		item.ProposalID = r.ID
		if item.Status == core.RecurringOpen {
			item.Status = core.RecurringProposed
		}
		e.saveRecurring(*item)
	}
	msg := fmt.Sprintf("%s %s ajuste do cadastro do produto %s: %s.", proposerName(origin), verb, p.Name, core.ProposalText(r))
	if rec := core.RecordedText(r.Recorded); rec != "" {
		msg += " Durações registradas pelo controlador: " + rec + "."
	}
	msg += " Só uma pessoa aplica, na página do Coordenador ou do produto."
	e.Store.Event("", "registry_proposal", msg)
	if demandID != "" {
		e.Store.Event(demandID, "registry_proposal", msg)
	}
	return r, nil
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(s)) {
			return true
		}
	}
	return false
}

// proposerName says who proposed.
func proposerName(origin string) string {
	if origin == core.ProposedByRule {
		return "O controlador, por regra e sem modelo,"
	}
	return "O coordenador"
}

// RegistryProposals are the proposals of a product (empty: every product), the pending first and then
// the most recent.
func (e *Engine) RegistryProposals(productID string) []core.RegistryProposal {
	list, _ := e.Store.RegistryProposals(productID, "")
	sort.SliceStable(list, func(i, j int) bool {
		pi, pj := list[i].Status == core.ProposalPending, list[j].Status == core.ProposalPending
		if pi != pj {
			return pi
		}
		return list[i].UpdatedAt > list[j].UpdatedAt
	})
	return list
}

// ApplyRegistryProposal applies the pending proposal id by the click of a person (by, byID), who chose
// owner for a proposal of the responsible person: the registration of the product changes as it says,
// checked by validate (the validations of the form of the product, given by the caller, which holds the
// lock of the saves of the products), and the change becomes a derived event (RegistryChanged). The
// coordinator never calls it.
func (e *Engine) ApplyRegistryProposal(id, owner, by, byID string, validate func(*core.Product) error) (core.RegistryProposal, core.Product, error) {
	var pending core.RegistryProposal
	if e.Store.Get(core.RegistryProposalKind, id, &pending) != nil {
		return pending, core.Product{}, ErrNoProposalDoc
	}
	barrier := e.decisionBarrier(pending.ProductID)
	if !barrier.TryLock() {
		return pending, core.Product{}, ErrDecisionPublicationBusy
	}
	defer barrier.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.registryMu.Lock()
	var r core.RegistryProposal
	if e.Store.Get(core.RegistryProposalKind, id, &r) != nil || r.Status != core.ProposalPending {
		e.registryMu.Unlock()
		return r, core.Product{}, ErrNoProposalDoc
	}
	var old core.Product
	if err := e.Store.Get("product", r.ProductID, &old); err != nil {
		e.registryMu.Unlock()
		return r, old, ErrNoProduct
	}
	p := old
	p.Checks = append([]core.Check{}, old.Checks...)
	p.SharedResources = append([]core.SharedResource{}, old.SharedResources...)
	change, err := core.ApplyProposal(&p, r, owner)
	if err == nil && validate != nil {
		err = validate(&p)
	}
	if err != nil {
		e.registryMu.Unlock()
		return r, old, err
	}
	if err := e.Store.Put("product", p.ID, p); err != nil {
		e.registryMu.Unlock()
		return r, old, err
	}
	r.Status, r.AppliedBy, r.AppliedByID, r.AppliedAt, r.Change, r.UpdatedAt = core.ProposalApplied, by, byID, core.Now(), change, core.Now()
	e.Store.Put(core.RegistryProposalKind, r.ID, r)
	e.Store.Event("", "registry_proposal", fmt.Sprintf("%s aplicou a proposta de ajuste do cadastro do produto %s: %s.", by, p.Name, change))
	e.registryMu.Unlock()
	e.RegistryChanged(old, p, by, r.ID)
	return r, p, nil
}

// DismissRegistryProposal dismisses the pending proposal id by the decision of a person (by), with a
// reason.
func (e *Engine) DismissRegistryProposal(id, reason, by string) (core.RegistryProposal, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return core.RegistryProposal{}, errors.New("diga por que a proposta é descartada")
	}
	if len([]rune(reason)) > 500 {
		return core.RegistryProposal{}, errors.New("o motivo aceita até 500 caracteres")
	}
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	var r core.RegistryProposal
	if e.Store.Get(core.RegistryProposalKind, id, &r) != nil || r.Status != core.ProposalPending {
		return r, ErrNoProposalDoc
	}
	r.Status, r.DismissedBy, r.DismissedAt, r.Reason, r.UpdatedAt = core.ProposalDismissed, by, core.Now(), reason, core.Now()
	if err := e.Store.Put(core.RegistryProposalKind, r.ID, r); err != nil {
		return r, err
	}
	// The item it answered waits for another way out.
	var it core.RecurringCause
	if r.RecurringID != "" && e.Store.Get(core.RecurringKind, r.RecurringID, &it) == nil && it.Status == core.RecurringProposed && it.ProposalID == r.ID {
		it.Status = core.RecurringOpen
		e.saveRecurring(it)
	}
	var p core.Product
	e.Store.Get("product", r.ProductID, &p)
	e.Store.Event("", "registry_proposal", fmt.Sprintf("%s descartou a proposta de ajuste do cadastro do produto %s (%s): %s", by, p.Name, core.ProposalText(r), reason))
	return r, nil
}

// satisfied reports whether the registration p already does what the pending proposal r asks.
func satisfied(r core.RegistryProposal, p core.Product) bool {
	switch r.Kind {
	case core.ProposeCheckLimit:
		c, ok := core.FindCheck(p, r.Check)
		return ok && core.CurrentLimit(c) >= r.Seconds
	case core.ProposeSharedResource:
		for _, s := range p.SharedResources {
			if core.ResourceKey(s.Name) == r.Target && s.Capacity == r.Capacity {
				return true
			}
		}
	case core.ProposeOwner:
		return p.Owner != ""
	}
	return false
}

// RegistryChanged records that the registration of a product changed from old to p, by a person (by):
// through a proposal applied (proposalID) or the form. The pending proposals the change already does
// are marked applied by hand; the recurring causes it answers are resolved; and a time limit raised or a
// shared resource declared or changed becomes a derived event (reevaluate.go), which answers by rule the
// stops it affects. Under no lock of the engine.
func (e *Engine) RegistryChanged(old, p core.Product, by, proposalID string) {
	limits, resources := core.RegistryChanges(old, p)
	ownerSet := old.Owner == "" && p.Owner != ""
	if len(limits) == 0 && len(resources) == 0 && !ownerSet {
		return
	}
	parts := []string{}
	for _, l := range limits {
		parts = append(parts, core.LimitChangeText(l))
	}
	for _, r := range resources {
		parts = append(parts, core.ResourceChangeText(r))
	}
	if ownerSet {
		parts = append(parts, "o produto passou a ter responsável")
	}
	text := strings.Join(parts, "; ")
	e.registryMu.Lock()
	proposals, _ := e.Store.RegistryProposals(p.ID, core.ProposalPending)
	resolvedBy := map[string]string{}
	if proposalID != "" {
		var applied core.RegistryProposal
		if e.Store.Get(core.RegistryProposalKind, proposalID, &applied) == nil && applied.RecurringID != "" {
			resolvedBy[applied.RecurringID] = applied.Change
		}
	}
	for _, r := range proposals {
		if r.ID == proposalID || !satisfied(r, p) {
			continue
		}
		r.Status, r.AppliedBy, r.AppliedAt, r.UpdatedAt = core.ProposalApplied, by, core.Now(), core.Now()
		r.Change = "alterado à mão no cadastro: " + text
		e.Store.Put(core.RegistryProposalKind, r.ID, r)
		if r.RecurringID != "" {
			resolvedBy[r.RecurringID] = r.Change
		}
	}
	items, _ := e.Store.RecurringCauses(p.ID)
	for _, it := range items {
		if !it.Active() {
			continue
		}
		why, ok := resolvedBy[it.ID]
		if !ok {
			for _, l := range limits {
				if (l.Stage && it.Situation == core.SitStageTimeout) || (!l.Stage && containsFold(it.Checks, l.Check) && (it.Component == nil || it.Component.Class == "timeout")) {
					why, ok = core.LimitChangeText(l), true
				}
			}
		}
		if ok {
			e.resolveRecurring(it, fmt.Sprintf("%s, por %s", why, by))
		}
	}
	e.registryMu.Unlock()
	if len(limits) == 0 && len(resources) == 0 {
		return
	}
	e.enqueueReeval(core.Reevaluation{Event: core.ReevalRegistry, Text: fmt.Sprintf("%s alterou o cadastro do produto %s: %s.", by, p.Name, text), By: by, ProductID: p.ID,
		Limits: limits, Resources: resources, ProposalID: proposalID})
}
