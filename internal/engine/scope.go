package engine

import (
	"context"
	"errors"

	"github.com/marcos14/praxis/internal/core"
)

var ErrScopeDecision = errors.New("a entrega aguarda o aceite humano do escopo concreto; retomar ou orientar não substitui essa decisão")

// AcceptScope has a dedicated typed entry point. It is deliberately absent from
// the coordinator action catalog: a model or a standing policy cannot supply
// human authority for a wider delivery.
func (e *Engine) AcceptScope(ctx context.Context, id, fingerprint, candidate, target, text string, a Actor) (core.Demand, error) {
	if a.Kind != ActorHuman || a.Conversation || !core.Contains(a.Permissions, core.PermDemandsDecide) {
		return core.Demand{}, ErrForbidden
	}
	var d core.Demand
	err := e.Decide(id, a, core.Decision("accept_scope", id, 0, text, nil), func() error {
		var err error
		d, err = e.acceptScope(ctx, id, fingerprint, candidate, target, text, a)
		return err
	})
	return d, err
}

func (e *Engine) acceptScope(ctx context.Context, id, fingerprint, candidate, target, text string, a Actor) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, true)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err = e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, running := e.active[id]; running {
		return d, errors.New("aguarde a etapa terminar antes de decidir o escopo")
	}
	if core.Finished(d) || core.TestOnly(d) || core.Manual(d) || d.Stage != core.Publish {
		return d, errors.New("a demanda não aguarda decisão sobre o escopo do PR")
	}
	scope, err := e.Git.Scope(ctx, d)
	if err != nil {
		return d, err
	}
	if fingerprint == "" || fingerprint != scope.Fingerprint || candidate != d.CandidateSHA || target != d.TargetSHA {
		return d, errors.New("o escopo ou os commits mudaram; abra a demanda novamente e confira a entrega atual")
	}
	d.ChangeScope = scope
	if core.ScopeAccepted(d) {
		return d, nil
	}
	if !d.ScopeHold || d.Status != "failed" {
		return d, errors.New("a demanda não está parada para esta decisão")
	}
	d.ScopeDecisions = append(d.ScopeDecisions, core.ScopeDecision{Fingerprint: fingerprint, CandidateSHA: candidate, TargetSHA: target, Text: text, By: a.By(), At: core.Now()})
	d.ScopeHold, d.Status, d.Error = false, "queued", ""
	d.UpdatedAt = core.Now()
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	e.Store.Event(id, "scope_accepted", a.By()+" confirmou o escopo concreto do PR no candidato "+candidate+" e destino "+target+": "+text)
	return d, nil
}
