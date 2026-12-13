package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// Proof of a preexisting problem (decision 41, phase 2; docs/COORDENADOR.md 9.5). Before a problem
// a stage declared older than the demand is ignored under an authorization, the controller proves
// it: it runs the gates the problem cites at the target commit (the code without the demand), in the
// same environment, filter and limit as the testing stage, in an ordinary run of gates with no agent,
// twice (core.ClassifyProof). A person asks it with "Provar no destino" (Execute, prove_preexisting),
// or the coordinator under an authorization. It waits for a place as a stage does: the limit of the
// installation and of the product, and the shared resources the testing stage of the product holds.
//
// Only gates of a Linux product are repeated: a Windows product runs its gates in a VM kept for the
// demand, and repeating them at the target with what exists today is not proven; its problems say
// that the proof is not possible.

// ErrNothingToProve: the demand has no pending preexisting problem to prove.
var ErrNothingToProve = errors.New("a demanda não tem problema preexistente pendente para provar")

// RequestProof queues the proof of the pending problem n of the demand (1 based; 0: every pending
// problem without a proof in progress). A problem whose proof is not possible gets why at once.
func (e *Engine) RequestProof(id string, n int, by string) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, busy := e.active[id]; busy || !core.Stopped(d) || !core.PreexistingUndecided(d) {
		return d, ErrNothingToProve
	}
	target := d.TargetSHA
	if target == "" {
		target = d.BaseSHA
	}
	frozen := d.Product
	doc := core.ProofDoc{ID: core.ID(), DemandID: d.ID, ProductID: d.ProductID, Product: &frozen, Status: core.ProofQueued, By: by, TargetSHA: target, StopEventID: e.currentStop(d.ID), RequestedAt: core.Now()}
	parts := []string{}
	for i := range d.Preexisting.Items {
		it := &d.Preexisting.Items[i]
		if it.Decision != "" || it.ProofOpen() || (n > 0 && i != n-1) {
			continue
		}
		p := &core.Proof{ID: doc.ID, Status: core.ProofQueued, TargetSHA: target, By: by, RequestedAt: doc.RequestedAt}
		switch {
		case len(it.Checks) == 0:
			p.Status, p.Reason = core.ProofUnavailable, "o problema não cita uma verificação obrigatória do produto, e só uma verificação pode ser repetida no commit de destino"
		case core.BaselineCapability(d.Product) != "":
			p.Status, p.Reason = core.ProofUnavailable, core.BaselineCapability(d.Product)
		case d.Workspace == "" || target == "":
			p.Status, p.Reason = core.ProofUnavailable, "a cópia de trabalho da demanda não tem o commit de destino"
		default:
			doc.Items = append(doc.Items, i)
		}
		if p.Status == core.ProofUnavailable {
			p.At = core.Now()
		}
		it.Proof = p
		parts = append(parts, "“"+firstWords(it.Problem)+"”")
	}
	if len(parts) == 0 {
		return d, ErrNothingToProve
	}
	if len(doc.Items) > 0 {
		if err := e.Store.Put(core.ProofKind, doc.ID, doc); err != nil {
			return d, err
		}
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		return d, err
	}
	msg := fmt.Sprintf("%s pediu a prova no commit de destino (%s) de %s: a verificação roda duas vezes sem a demanda.", by, short(target), core.Names(parts))
	if len(doc.Items) == 0 {
		msg = fmt.Sprintf("%s pediu a prova no commit de destino de %s, que não é possível: veja o motivo em cada problema.", by, core.Names(parts))
	}
	e.Store.Event(d.ID, "proof_requested", msg)
	return d, nil
}

// firstWords shortens a problem for an event.
func firstWords(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return s
}

// proofTick, under the engine lock, ends the proofs whose stop is over and starts the oldest queued
// ones while there is a place: the limit of the installation and of the product, the VMs, and the
// shared resources the testing stage of the product holds.
func (e *Engine) proofTick(ctx context.Context) {
	for id, a := range e.active {
		if !a.proof {
			continue
		}
		var doc core.ProofDoc
		var d core.Demand
		if e.Store.Get(core.ProofKind, id, &doc) != nil || e.Store.Get("demand", doc.DemandID, &d) != nil || !core.Stopped(d) || e.currentStop(d.ID) != doc.StopEventID {
			a.cancel()
		}
	}
	queued, err := e.Store.Proofs("", core.ProofQueued)
	if err != nil || len(queued) == 0 {
		return
	}
	for _, doc := range queued {
		var d core.Demand
		if e.Store.Get("demand", doc.DemandID, &d) != nil || !core.Stopped(d) || e.currentStop(d.ID) != doc.StopEventID {
			e.endProof(doc, nil, "a demanda saiu da parada antes da prova")
			continue
		}
		if _, busy := e.active[d.ID]; busy || len(e.active) >= e.MaxConcurrent {
			continue
		}
		var p core.Product
		if e.Store.Get("product", d.ProductID, &p) != nil {
			continue
		}
		if doc.Product != nil {
			d.Product = *doc.Product
		}
		limits, room := e.productRoom(d.Product, p, core.ProofStage)
		if !room {
			continue
		}
		if why := e.HealthCapability(d.Product); why != "" {
			e.endProof(doc, nil, why)
			continue
		}
		charge := 120
		for _, c := range d.Product.Checks {
			charge += core.ProofAttempts * core.CurrentLimit(c)
		}
		charge = min(charge, 4*60*60)
		runs, cost := e.HealthUsage("")
		if runs >= healthMaxDailyRuns || cost+charge > healthMaxDailySeconds {
			continue
		}
		if p.Health != nil {
			policy := *p.Health
			policy.Enabled = true
			if core.ValidateHealth(&policy) == nil {
				pr, pc := e.HealthUsage(p.ID)
				if pr >= policy.MaxRunsPerDay || pc+charge > policy.MaxSecondsPerDay {
					continue
				}
			}
		}
		doc.ProductID, doc.ChargeSeconds = d.ProductID, charge
		doc.Status, doc.StartedAt = core.ProofRunning, core.Now()
		if err := e.Store.Put(core.ProofKind, doc.ID, doc); err != nil {
			continue
		}
		e.markProof(d, doc, core.ProofRunning)
		runCtx, cancel := context.WithTimeout(e.captureEnvironment(ctx, p), time.Duration(charge)*time.Second)
		e.active[doc.ID] = active{product: d.ProductID, resources: resourceKeys(limits), resourceLimits: limits, proof: true, cancel: cancel}
		e.wg.Add(1)
		go func(doc core.ProofDoc, d core.Demand) {
			defer e.wg.Done()
			defer cancel()
			started := time.Now()
			runs, reason := e.runProof(runCtx, doc, d)
			doc.ActualMS = time.Since(started).Milliseconds()
			e.mu.Lock()
			delete(e.active, doc.ID)
			act := e.endProof(doc, runs, reason)
			e.mu.Unlock()
			if act != "" {
				// The proof answered the stop by rule and an authorization allows ignoring the problems:
				// it runs now, out of the engine lock, checked again inside the decision lock (policy.go).
				e.actByPolicy(ctx, act)
			}
		}(doc, d)
	}
}

// markProof sets the status of the items of doc in the demand d. Under mu.
func (e *Engine) markProof(d core.Demand, doc core.ProofDoc, status string) {
	if d.Preexisting == nil {
		return
	}
	for _, i := range doc.Items {
		if i < len(d.Preexisting.Items) && d.Preexisting.Items[i].Proof != nil && d.Preexisting.Items[i].Proof.ID == doc.ID {
			d.Preexisting.Items[i].Proof.Status = status
		}
	}
	e.Store.Put("demand", d.ID, d)
}

// proofKey is one gate in one attempt.
type proofKey struct {
	attempt int
	check   string
}

// proofResult is how one gate ended in one attempt.
type proofResult struct {
	cr  core.CheckResult
	err error
}

// runProof runs the gates the problems of doc cite at the target commit, twice, each time on a copy
// of its own. It returns what each gate did in each attempt, by problem (ProofRun), or why the proof
// could not run.
func (e *Engine) runProof(ctx context.Context, doc core.ProofDoc, d core.Demand) (map[int][]core.ProofRun, string) {
	if doc.Product != nil {
		d.Product = *doc.Product
	}
	observed, reason := e.runBaseline(ctx, d, doc.ID, doc.TargetSHA, core.ProofStage, core.ProofAttempts)
	out := map[int][]core.ProofRun{}
	candidates, _ := e.Store.Runs(d.ID)
	for _, i := range doc.Items {
		if d.Preexisting == nil || i >= len(d.Preexisting.Items) {
			continue
		}
		item := d.Preexisting.Items[i]
		for _, cr := range observed.Checks {
			if !core.Contains(item.Checks, cr.Name) {
				continue
			}
			var checkErr error
			if cr.HitLimit() {
				checkErr = runner.GateLimit(1)
			} else if cr.DurationComplete == nil || !*cr.DurationComplete || cr.Failure != nil && cr.Failure.Reason == "infrastructure" {
				checkErr = &runner.InfrastructureError{Err: errors.New("observação incompleta")}
			}
			pr := proofRun(ctx, cr.Attempt, cr.Name, item, proofResult{cr, checkErr})
			pr.RunID = doc.ID
			if checkErr == nil {
				for _, candidate := range candidates {
					if candidate.InputSHA != d.CandidateSHA {
						continue
					}
					found := false
					for _, cc := range candidate.Checks {
						if cc.Name != cr.Name || cc.Skipped || cc.Reused != nil {
							continue
						}
						pr.Result, pr.Detail = compareProofCases(item, cr, cc)
						found = true
						break
					}
					if found || candidate.Stage == core.Testing {
						break
					}
				}
			}
			out[i] = append(out[i], pr)
		}
	}
	return out, reason
}

func compareProofCases(item core.PreexistingItem, baseline, candidate core.CheckResult) (string, string) {
	if len(item.Cases) == 0 {
		return core.ProofNone, "declaração sem identificadores de casos observados"
	}
	result, detail := "", ""
	for _, id := range item.Cases {
		r, why := core.CompareCaseFailure(id, baseline.CaseResults, candidate.CaseResults, baseline.Environment, candidate.Environment)
		if r == core.ProofNone || r == core.ProofOther {
			return r, why
		}
		if result != "" && result != r {
			return core.ProofNone, "resultados mistos: parte das falhas reproduziu e parte não; consulte cada caso"
		}
		result, detail = r, why
	}
	return result, detail
}

func baselinePrefix(checks []core.Check, names []string) []core.Check {
	last := -1
	for i, c := range checks {
		if core.Contains(names, c.Name) {
			last = i
		}
	}
	return append([]core.Check(nil), checks[:last+1]...)
}

// A proof retains the observed cases, but text, a timeout and a legacy name do
// not establish the same failure or authorize an exception.
func proofRun(ctx context.Context, attempt int, name string, it core.PreexistingItem, r proofResult) core.ProofRun {
	evidence, cut := caseEvidenceSummary(r.cr)
	run := core.ProofRun{Attempt: attempt, Check: name, Seconds: int(r.cr.DurationMS / 1000), DurationMS: r.cr.DurationMS, DurationComplete: r.err == nil || waivable(ctx, r.err), TimedOut: gateTimedOut(ctx, r.err), CaseResults: r.cr.CaseResults.Summary(), Evidence: evidence, EvidenceTruncated: cut}
	run.TimedOut = run.TimedOut || errors.Is(r.err, context.DeadlineExceeded) || r.cr.Failure != nil && r.cr.Failure.Reason == "timeout"
	if r.cr.DurationComplete != nil {
		run.DurationComplete = run.DurationComplete && *r.cr.DurationComplete
	}
	run.DurationComplete = run.DurationComplete && !run.TimedOut
	switch {
	case run.TimedOut:
		run.Result, run.Detail = core.ProofNone, "limite de tempo esgotado: medição incompleta, sem reprovação atribuída a todos os casos"
	case !waivable(ctx, r.err) && r.err != nil:
		run.Result, run.Detail = core.ProofNone, "não terminou (tempo ou infraestrutura)"
	default:
		run.Result, run.Detail = caseProof(it, r.cr.CaseResults, nil)
	}
	return run
}

// endProof records the result of a proof in its problems (or, with reason, why it did not run) and,
// when the demand is still at the stop of the proof, answers the stop again: by rule, without a model
// and without an account, when every undecided problem came out proven (ruleAnswer); otherwise with a
// new coordination of the stop, which reads the proof. It returns the coordination whose action an
// authorization allowed: the caller runs it (actByPolicy) once the engine lock is released. Under mu.
func (e *Engine) endProof(doc core.ProofDoc, runs map[int][]core.ProofRun, reason string) (act string) {
	doc.Status, doc.FinishedAt = core.ProofDone, core.Now()
	if err := e.Store.Put(core.ProofKind, doc.ID, doc); err != nil {
		slog.Error("persistência de prova", "id", doc.ID, "erro", err)
	}
	var d core.Demand
	if e.Store.Get("demand", doc.DemandID, &d) != nil || d.Preexisting == nil {
		return ""
	}
	{
		var observed core.Run
		if e.Store.Get("run", doc.ID, &observed) == nil {
			observationDemand := d
			if doc.Product != nil {
				observationDemand.Product = *doc.Product
			}
			e.observeIncidentRun(observationDemand, observed)
		}
	}
	parts := []string{}
	for _, i := range doc.Items {
		if i >= len(d.Preexisting.Items) {
			continue
		}
		it := &d.Preexisting.Items[i]
		if it.Proof == nil || it.Proof.ID != doc.ID {
			continue
		}
		p := it.Proof
		p.At, p.Runs = core.Now(), runs[i]
		if reason != "" {
			p.Status, p.Reason = core.ProofInconclusive, reason
		} else {
			p.Status, p.Reason = core.ClassifyProof(runs[i])
		}
		parts = append(parts, "“"+firstWords(it.Problem)+"”: "+core.ProofText(p))
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", d.ID, d); err != nil {
		slog.Error("persistência de demanda", "id", d.ID, "erro", err)
		return ""
	}
	if len(parts) == 0 {
		return ""
	}
	e.Store.Event(d.ID, "proof", "Prova no commit de destino. "+strings.Join(parts, " "))
	if (reason == "" || len(runs) > 0) && core.Stopped(d) && e.currentStop(d.ID) == doc.StopEventID && LoadSettings(e.Store, core.DefaultSettings).Shadow() {
		kind := d.Status
		if list, err := e.Store.Coordinations(d.ID); err == nil {
			for _, c := range list {
				if c.StopEventID == doc.StopEventID {
					kind = c.StopKind
					break
				}
			}
		}
		if id, acts, ok := e.ruleAnswer(d, kind, doc.StopEventID); ok {
			if acts {
				return id
			}
			return ""
		}
		// The coordinator reads the proof: a new diagnosis of the same stop, with no notice (the
		// person was already told of the stop).
		e.coordinate(d, kind, "", "", doc.StopEventID)
	}
	return ""
}

// ruleAnswer answers the stop stop (of kind kind) of d by rule when every undecided preexisting
// problem of it is proven at the target commit (core.ProvenAnswer): a coordination done with no run,
// no account and no model, marked core.RuleProof, which supersedes the open one of the demand and
// then follows the path of any answer (recordAnswer): the authorizations of mode never, the ceilings and
// the same cause repeated, and, in auto, the authorization that covers ignoring the problems, under
// every one of its conditions. id is the coordination; acts, whether an action is pending. False when
// the rule does not answer: a proof not proven in full, or an answer the rules of the coordinator
// would refuse. Under mu.
func (e *Engine) ruleAnswer(d core.Demand, kind string, stop int64) (id string, acts, ok bool) {
	sit := core.Classify(d, "", nil)
	if !sit.Coordinated() || sit.HumanOnly() {
		return "", false, false
	}
	answer, ok := e.exactDecisionAnswer(d, sit)
	if !ok {
		return "", false, false
	}
	pending := len(answer.Recommendation.Action.Choices)
	if err := core.ValidateCoordination(answer, sit, d.ID, pending); err != nil {
		slog.Warn("resposta por regra recusada", "demanda", d.ID, "erro", err)
		return "", false, false
	}
	var cause *core.StopPrint
	occurrence := 0
	if s, _, found := e.CauseOf(d.ID, stop); found {
		cause, occurrence = &s.Print, s.Occurrence
	}
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	open, err := e.Store.Coordinations(d.ID, core.CoordQueued, core.CoordRunning)
	if err != nil {
		return "", false, false
	}
	for _, c := range open {
		e.closeCoordination(&c, core.CoordSuperseded, "")
	}
	now := core.Now()
	c := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: stop, StopKind: kind, Situation: sit, Pending: pending, CandidateSHA: d.CandidateSHA,
		Print: cause, Occurrence: occurrence, Status: core.CoordDone, Answer: answer, Rule: core.RuleProof, CreatedAt: now, StartedAt: now, FinishedAt: now}
	acts = e.recordAnswer(&c, d)
	return c.ID, acts, true
}

// recoverProofs, at the start, queues again the proofs the restart cut.
func (e *Engine) recoverProofs() error {
	list, err := e.Store.Proofs("", core.ProofRunning)
	if err != nil {
		return err
	}
	for _, doc := range list {
		partial := map[int][]core.ProofRun{}
		var r core.Run
		var d core.Demand
		if e.Store.Get("run", doc.ID, &r) == nil && e.Store.Get("demand", doc.DemandID, &d) == nil && d.Preexisting != nil {
			for _, i := range doc.Items {
				if i >= len(d.Preexisting.Items) {
					continue
				}
				for _, c := range r.Checks {
					if core.Contains(d.Preexisting.Items[i].Checks, c.Name) {
						var interrupted error
						if c.DurationComplete == nil || !*c.DurationComplete {
							interrupted = &runner.InfrastructureError{Err: errors.New("reinício durante a prova")}
						}
						pr := proofRun(context.Background(), c.Attempt, c.Name, d.Preexisting.Items[i], proofResult{c, interrupted})
						pr.RunID = doc.ID
						partial[i] = append(partial[i], pr)
					}
				}
			}
			r.Status, r.FinishedAt, r.Times.Interrupted = "interrupted", core.Now(), true
			_ = e.Store.Put("run", r.ID, r)
		}
		e.endProof(doc, partial, "controlador reiniciado durante a prova; observações e orçamento preservados, sem repetição automática")
		for _, dir := range []string{"gates", "baseline-source"} {
			_ = os.RemoveAll(filepath.Join(e.Root, "runs", doc.ID, dir))
		}
	}
	return nil
}
