package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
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
	doc := core.ProofDoc{ID: core.ID(), DemandID: d.ID, Status: core.ProofQueued, By: by, TargetSHA: target, StopEventID: e.currentStop(d.ID), RequestedAt: core.Now()}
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
		case d.Product.Windows():
			p.Status, p.Reason = core.ProofUnavailable, "não é possível provar este tipo de verificação: as verificações em VM Windows ainda não são repetidas no commit de destino"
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
	queued, err := e.Store.Proofs("", core.ProofQueued)
	if err != nil || len(queued) == 0 {
		return
	}
	products, _ := store.List[core.Product](e.Store, "product")
	capacities := core.ResourceCapacities(products)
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
		count := 0
		for _, a := range e.active {
			if a.product == d.ProductID {
				count++
			}
		}
		if count >= p.MaxConcurrent {
			continue
		}
		uses := stageResources(p, core.Testing)
		full := false
		for _, key := range uses {
			r, ok := capacities[key]
			if !ok {
				continue
			}
			inUse := 0
			for _, a := range e.active {
				if core.Contains(a.resources, key) {
					inUse++
				}
			}
			full = full || inUse >= r.Capacity
		}
		if full {
			continue
		}
		doc.Status, doc.StartedAt = core.ProofRunning, core.Now()
		if err := e.Store.Put(core.ProofKind, doc.ID, doc); err != nil {
			continue
		}
		e.markProof(d, doc, core.ProofRunning)
		runCtx, cancel := context.WithCancel(ctx)
		e.active[doc.ID] = active{product: d.ProductID, resources: uses, proof: true, cancel: cancel}
		e.wg.Add(1)
		go func(doc core.ProofDoc, d core.Demand) {
			defer e.wg.Done()
			defer cancel()
			runs, reason := e.runProof(runCtx, doc, d)
			e.mu.Lock()
			delete(e.active, doc.ID)
			if ctx.Err() != nil {
				// The controller is stopping: recoverProofs queues it again.
				e.mu.Unlock()
				return
			}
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
	env, err := e.testEnv(&d)
	if err != nil {
		return nil, "o ambiente de teste do produto não está disponível"
	}
	sources, err := e.sourceCopies(ctx, &d)
	if err != nil {
		return nil, "as fontes de compilação não puderam ser copiadas"
	}
	ctx = runner.WithBuildSources(runner.WithTestEnv(ctx, env), sources)
	names := []string{}
	for _, i := range doc.Items {
		for _, c := range d.Preexisting.Items[i].Checks {
			names = core.Add(names, c)
		}
	}
	checks := []core.Check{}
	for _, c := range d.Product.Checks {
		if core.Contains(names, c.Name) {
			checks = append(checks, c)
		}
	}
	gated := d
	gated.Product.Checks = checks
	results := map[proofKey]proofResult{}
	observations := func() map[int][]core.ProofRun {
		out := map[int][]core.ProofRun{}
		for _, i := range doc.Items {
			it := d.Preexisting.Items[i]
			for attempt := 1; attempt <= core.ProofAttempts; attempt++ {
				for _, name := range it.Checks {
					if result, ok := results[proofKey{attempt, name}]; ok {
						observation := proofRun(ctx, attempt, name, it, result)
						observation.RunID = doc.ID
						out[i] = append(out[i], observation)
					}
				}
			}
		}
		return out
	}
	root := filepath.Join(e.Root, "runs", doc.ID)
	// A recovered proof uses the same document, but never the previous attempt's
	// files. Only terminal observations acquire a stable artifact set.
	if err := os.RemoveAll(filepath.Join(root, "output")); err != nil {
		return nil, "não foi possível preparar as evidências da prova"
	}
	if err := os.MkdirAll(filepath.Join(root, "output"), 0700); err != nil {
		return nil, "não foi possível preparar as evidências da prova"
	}
	// Run ownership is the proof document (as for coordinator/chat documents),
	// not a testing round of the demand. Generic Store.Runs(d.ID) consumers must
	// never treat these baseline observations as candidate approval.
	observed := core.Run{ID: doc.ID, DemandID: doc.ID, Stage: core.ProofStage, InputSHA: doc.TargetSHA, Status: core.ProofRunning, StartedAt: core.Now()}
	if err := e.Store.Put("run", observed.ID, observed); err != nil {
		return nil, "não foi possível registrar as evidências da prova"
	}
	completed := false
	defer func() {
		observed.FinishedAt, observed.Status = core.Now(), "failed"
		if completed {
			observed.Status = core.ProofDone
		}
		e.Store.Put("run", observed.ID, observed)
		os.RemoveAll(filepath.Join(root, "gates"))
	}()
	caseSources := caseSourceDigest(ctx, d.Workspace, doc.TargetSHA)
	logFile, err := os.OpenFile(filepath.Join(root, "run.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return nil, "não foi possível registrar a saída da prova"
	}
	defer logFile.Close()
	for attempt := 1; attempt <= core.ProofAttempts; attempt++ {
		dir := filepath.Join(root, "gates")
		if _, err := gitops.Snapshot(ctx, d.Workspace, doc.TargetSHA, doc.TargetSHA, dir, nil); err != nil {
			slog.Warn("prova sem o commit de destino", "demanda", d.ID, "erro", security.Redact(err.Error()))
			return observations(), "o commit de destino não pôde ser copiado"
		}
		for index, c := range checks {
			if ctx.Err() != nil {
				return observations(), "o controlador parou durante a prova"
			}
			cr, err := e.Runner.Check(ctx, gated, dir, c, nil)
			cr.TimedOut = gateTimedOut(ctx, err)
			collectErr := keepEvidence(&cr, dir, filepath.Join(root, "output"), (attempt-1)*len(checks)+index+1)
			caseErr := runner.NormalizeCases(&cr, d.ProductID, filepath.Join(root, "output"), env.Values(), err != nil && !waivable(ctx, err), caseSources)
			maskErr := redactGate(&cr, filepath.Join(root, "output"), env)
			err = caseCheckError(err, caseErr, collectErr, maskErr)
			if err != nil {
				cr.Passed = false
			}
			if collectErr != nil || maskErr != nil {
				cr.Passed = false
				cr.CaseResults.State, cr.CaseResults.Comparable, cr.CaseResults.Reason = "indeterminate", false, "coleta ou mascaramento de evidências incompleto"
				cr.CaseResults.ReportState = "invalid"
			}
			observed.Checks = append(observed.Checks, cr)
			fmt.Fprintf(logFile, "Tentativa %d — %s\n%s\n", attempt, c.Name, cr.Output)
			results[proofKey{attempt, c.Name}] = proofResult{cr, err}
		}
		os.RemoveAll(dir)
	}
	completed = true
	return observations(), ""
}

// A proof retains the observed cases, but text, a timeout and a legacy name do
// not establish the same failure or authorize an exception.
func proofRun(ctx context.Context, attempt int, name string, it core.PreexistingItem, r proofResult) core.ProofRun {
	evidence, cut := caseEvidenceSummary(r.cr)
	run := core.ProofRun{Attempt: attempt, Check: name, Seconds: int(r.cr.DurationMS / 1000), DurationMS: r.cr.DurationMS, DurationComplete: r.err == nil || waivable(ctx, r.err), TimedOut: gateTimedOut(ctx, r.err), CaseResults: r.cr.CaseResults.Summary(), Evidence: evidence, EvidenceTruncated: cut}
	switch {
	case gateTimedOut(ctx, r.err):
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
	if reason == "" && core.Stopped(d) && e.currentStop(d.ID) == doc.StopEventID && LoadSettings(e.Store, core.DefaultSettings).Shadow() {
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
	answer, ok := core.ProvenAnswer(d, sit)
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
		doc.Status, doc.StartedAt = core.ProofQueued, ""
		if err = e.Store.Put(core.ProofKind, doc.ID, doc); err != nil {
			return err
		}
	}
	return nil
}
