package engine

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// Ledger of the causes of the stops and of what was tried for each one (docs/COORDENADOR-ATIVO.md
// 3.3; core/attempts.go, core/stopprint.go). Every stop records the print of its cause in the ledger
// of its demand, whatever the mode of the coordinator and whether a coordination opens or not
// (recordStop, from stopped). Every action applied to a stopped demand records an attempt against
// the stop it answers (recordAttempt, from Decide: a person on the screen, the chat, a notification,
// an authorization). A later stop with the same print marks the attempts for it: the cause came back.
// The repetition of a cause is counted over the whole demand, on any commit (policy.go, repeats).
//
// The ledger is one document per demand (core.LedgerKind): it is read whole at each stop, at each
// decision and for the input of each coordination, and it is small (a demand stops a few times). A
// demand whose ledger does not exist yet, because it stopped before the ledger existed, gets it
// rebuilt from its events the first time it is needed (rebuildLedger): the stops always, and the
// attempts from the events of the actions that followed each stop.

const (
	// ledgerMax bounds the stops and the attempts a ledger keeps: the oldest leave first.
	ledgerMax = 300
	// causeHistoryMax bounds the attempts the input of a coordination lists.
	causeHistoryMax = 8
)

// recordStop records the print of the stop just recorded of d (event id, of kind kind, with message)
// and marks the attempts for the same print on the stops before it. A stop the coordinator is not
// called for (an account without use left, a refused credential) is no cause and is not recorded. It
// may run under any lock: it only touches the store, under ledgerMu.
func (e *Engine) recordStop(d core.Demand, kind, message string, id int64) {
	if id == 0 || !core.Contains(core.StopKinds, kind) {
		return
	}
	fallback := d.Stage
	if kind == core.PreexistingPending && core.PreexistingLater(d) {
		// Development that stopped for a preexisting problem already moved the demand to testing.
		fallback = d.Preexisting.Stage
	}
	runs, _ := e.Store.Runs(d.ID)
	ev := core.Event{ID: id, DemandID: d.ID, Kind: kind, Message: message, CreatedAt: core.Now()}
	stage, since := fallback, ""
	if started, ok, _ := e.Store.LastEventBefore(d.ID, "stage_started", id); ok {
		if s := startedStage(started.Message); s != "" {
			stage, since = s, started.CreatedAt
		}
	}
	f := stopFacts(ev, stage, since, runs)
	if pending := pendingChecks(d); len(pending) > 0 {
		f.Preexisting = pending
	}
	if kind == core.UnverifiablePending {
		// The cause is what the undecided criteria need, never their text.
		f.Needs = core.UnverifiableNeedsOf(core.PendingUnverifiable(d))
	}
	p := core.PrintStop(f)
	if !p.Situation.Coordinated() {
		return
	}
	stop := core.LedgerStop{EventID: id, Kind: kind, At: ev.CreatedAt, Print: p, CandidateSHA: d.CandidateSHA, Iteration: d.Iteration}
	// What the stop is for (decision 95): after the analysis, only scope, access and cost are kept.
	stop.Cause = core.StopCause(kind, message, stage != "" && stage != core.Analysis)
	stop.Components, stop.ComponentsTotal = stopComponents(d, stage, since, ev.CreatedAt, runs)
	if stop.ComponentsTotal > 0 {
		stop.ComponentVersion = core.IncidentContract
		stop.ComponentsTruncated = stop.ComponentsTotal > len(stop.Components)
	}
	e.ledgerMu.Lock()
	defer e.ledgerMu.Unlock()
	l, ok := e.loadLedger(d.ID)
	if !ok {
		return
	}
	replaced := false
	for i := range l.Stops {
		// The rebuild that this stop may have caused already has it, from the event: the live one
		// knows more.
		if l.Stops[i].EventID == id {
			l.Stops[i], replaced = stop, true
		}
	}
	if !replaced {
		l.Stops = append(l.Stops, stop)
		sort.SliceStable(l.Stops, func(i, j int) bool { return l.Stops[i].EventID < l.Stops[j].EventID })
	}
	l.Recount()
	if s, ok := l.StopOf(id); ok {
		l.MarkReturned(s)
	}
	e.saveLedger(&l)
}

// recordAttempt records action act of actor on the stop of event stop of the demand id, once it ran.
// A stop out of the ledger (not a cause) gets none.
func (e *Engine) recordAttempt(id string, stop int64, actor Actor, act core.CoordAction) {
	e.ledgerMu.Lock()
	defer e.ledgerMu.Unlock()
	l, ok := e.loadLedger(id)
	if !ok {
		return
	}
	s, ok := l.StopOf(stop)
	if !ok {
		return
	}
	strategy := strategyOf(act)
	if act.Action == core.ActNextRoute {
		// The rung the stage went to: the same harness and model are not tried again for this cause.
		var d core.Demand
		if e.Store.Get("demand", id, &d) == nil {
			stage := routeStage(d)
			strategy.Harness, strategy.Model = d.StageHarness[stage], d.StageModel[stage]
		}
	}
	if act.Action == core.ActApplyLimits {
		// The limits of the registration it applied: after the registration raises them, applying them
		// again is another path (core.RepeatKey).
		var d core.Demand
		if e.Store.Get("demand", id, &d) == nil {
			strategy.Limits = core.LimitsKey(e.currentProduct(d))
		}
	}
	l.Attempts = append(l.Attempts, core.Attempt{ID: core.ID(), StopEventID: stop, Print: s.Print.Hash, Strategy: strategy, By: actor.By(),
		Actor: actor.Name, ActorKind: actor.Kind, Via: actor.Via, Policy: actor.Policy, At: core.Now()})
	e.saveLedger(&l)
}

// ensureLedger makes sure the ledger of the demand id exists before an action runs: rebuilt after it,
// it would take the events of the action for an old attempt.
func (e *Engine) ensureLedger(id string) {
	e.ledgerMu.Lock()
	defer e.ledgerMu.Unlock()
	e.loadLedger(id)
}

// Ledger is the ledger of the demand id, rebuilt from its events the first time (GET
// /demands/{id}/attempts).
func (e *Engine) Ledger(id string) (core.CauseLedger, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return core.CauseLedger{}, err
	}
	e.ledgerMu.Lock()
	defer e.ledgerMu.Unlock()
	l, ok := e.loadLedger(id)
	if !ok {
		return l, errors.New("o registro de tentativas não pôde ser lido")
	}
	return l, nil
}

// CauseOf is the stop of event stop of the demand id in its ledger, with the attempts for the same
// print on the stops up to it; false when the stop is not in the ledger (not a cause).
func (e *Engine) CauseOf(id string, stop int64) (core.LedgerStop, []core.Attempt, bool) {
	if stop == 0 {
		return core.LedgerStop{}, nil, false
	}
	e.ledgerMu.Lock()
	defer e.ledgerMu.Unlock()
	l, ok := e.loadLedger(id)
	if !ok {
		return core.LedgerStop{}, nil, false
	}
	s, ok := l.StopOf(stop)
	if !ok {
		return s, nil, false
	}
	return s, l.AttemptsFor(s.Print.Hash, stop), true
}

// loadLedger reads the ledger of the demand id, rebuilding it from the events when it does not
// exist. False when the store failed: nothing is written over a ledger that could not be read.
// Under ledgerMu.
func (e *Engine) loadLedger(id string) (core.CauseLedger, bool) {
	var l core.CauseLedger
	err := e.Store.Get(core.LedgerKind, id, &l)
	switch {
	case err == nil:
		return l, true
	case !errors.Is(err, sql.ErrNoRows):
		slog.Error("registro de tentativas não lido", "demanda", id, "erro", err)
		return l, false
	}
	l = e.rebuildLedger(id)
	if len(l.Stops) > 0 || len(l.Attempts) > 0 {
		// A demand that never stopped gets its ledger at its first stop: reading it writes nothing.
		e.saveLedger(&l)
	}
	return l, true
}

// saveLedger keeps the newest ledgerMax stops and attempts and saves the ledger. Under ledgerMu.
func (e *Engine) saveLedger(l *core.CauseLedger) {
	if n := len(l.Stops); n > ledgerMax {
		l.Stops = l.Stops[n-ledgerMax:]
	}
	if n := len(l.Attempts); n > ledgerMax {
		l.Attempts = l.Attempts[n-ledgerMax:]
	}
	l.UpdatedAt = core.Now()
	if err := e.Store.Put(core.LedgerKind, l.DemandID, *l); err != nil {
		slog.Error("registro de tentativas não gravado", "demanda", l.DemandID, "erro", err)
	}
}

// rebuildLedger rebuilds the ledger of the demand id from its events: each stop with the stage that
// started before it (event stage_started) and the checks of the run of that stage, and each action
// that followed it, until the next stage started, as an attempt for it. Best effort: an event that
// says too little leaves its part out. Idempotent: it reads only, and its caller saves it once.
func (e *Engine) rebuildLedger(id string) core.CauseLedger {
	l := core.CauseLedger{DemandID: id, Stops: []core.LedgerStop{}, Attempts: []core.Attempt{}, Rebuilt: core.Now()}
	runs, _ := e.Store.Runs(id)
	stage, since := core.Stage(""), ""
	current := -1
	var after int64
	for {
		page, err := e.Store.Events(id, after)
		if err != nil {
			slog.Warn("registro de tentativas: eventos não lidos", "demanda", id, "erro", err)
			break
		}
		for _, ev := range page {
			after = ev.ID
			switch {
			case ev.Kind == "stage_started":
				// The demand moved on: the stop before is over, and what follows answers no stop of it.
				stage, since, current = startedStage(ev.Message), ev.CreatedAt, -1
			case core.Contains(core.StopKinds, ev.Kind):
				st, from := stage, since
				if st == "" {
					st, from = runStageBefore(runs, ev.CreatedAt), ""
				}
				p := core.PrintStop(stopFacts(ev, st, from, runs))
				if !p.Situation.Coordinated() {
					current = -1
					continue
				}
				l.Stops = append(l.Stops, core.LedgerStop{EventID: ev.ID, Kind: ev.Kind, At: ev.CreatedAt, Print: p, Rebuilt: true})
				current = len(l.Stops) - 1
			case current >= 0:
				s := l.Stops[current]
				if a, ok := rebuiltAttempt(ev, s.Kind); ok {
					a.StopEventID, a.Print = s.EventID, s.Print.Hash
					l.Attempts = append(l.Attempts, a)
				}
			}
		}
		if len(page) < 1000 {
			break
		}
	}
	l.Recount()
	for _, s := range l.Stops {
		l.MarkReturned(s)
	}
	return l
}

// stopFacts are the facts of the stop event ev that came from stage, started at since (empty:
// unknown): the checks that failed in the latest run of that stage between since and the stop. A run
// of an earlier start of the stage says nothing of this stop (a conflict stops it before its run).
func stopFacts(ev core.Event, stage core.Stage, since string, runs []core.Run) core.StopFacts {
	f := core.StopFacts{Kind: ev.Kind, Message: ev.Message, Stage: stage}
	var last *core.Run
	for i := range runs {
		r := &runs[i]
		if r.Stage != stage || (ev.CreatedAt != "" && earlier(ev.CreatedAt, r.StartedAt)) || (since != "" && earlier(r.StartedAt, since)) {
			continue
		}
		if last == nil || earlier(last.StartedAt, r.StartedAt) {
			last = r
		}
	}
	if last == nil {
		return f
	}
	for _, c := range last.Checks {
		if c.Passed || c.Waived || c.Skipped || c.EffectivePassed != nil && *c.EffectivePassed || c.BaseCovered() {
			continue
		}
		f.Failed = append(f.Failed, c.Name)
		if c.HitLimit() {
			f.TimedOut = append(f.TimedOut, c.Name)
		}
	}
	return f
}

// runStageBefore is the stage of the latest run of the demand started before at ("" without one):
// the stage of a stop whose start was not recorded.
func runStageBefore(runs []core.Run, at string) core.Stage {
	var last *core.Run
	for i := range runs {
		r := &runs[i]
		if at != "" && earlier(at, r.StartedAt) {
			continue
		}
		if last == nil || earlier(last.StartedAt, r.StartedAt) {
			last = r
		}
	}
	if last == nil {
		return ""
	}
	return last.Stage
}

// startedStage is the stage of an event stage_started ("<stage> · <account>").
func startedStage(message string) core.Stage {
	s, _, _ := strings.Cut(message, " · ")
	st := core.Stage(strings.TrimSpace(s))
	if core.IsStage(st) || st == core.Publish {
		return st
	}
	return ""
}

// pendingChecks are the checks the undecided preexisting problems of d make fail.
func pendingChecks(d core.Demand) []string {
	out := []string{}
	if d.Preexisting == nil {
		return out
	}
	for _, it := range d.Preexisting.Items {
		if it.Decision == "" {
			out = append(out, it.Checks...)
		}
	}
	return out
}

// strategyOf is the strategy of an action as Decide receives it (core.StrategyOf).
func strategyOf(act core.CoordAction) core.Strategy { return core.StrategyOf(act) }

// rebuiltActions are the actions of the events an action of the catalog writes (actionEvents), for
// the rebuild; control, priority and the decisions of the preexisting problems are read apart.
var rebuiltActions = map[string]string{
	"limits": core.ActApplyLimits, "cycles": core.ActMoreCycles, "guided": core.ActGuide, "sources": core.ActRefreshSources,
	"source_included": core.ActIncludeSource, "proof_requested": core.ActProvePreexisting, "moved": core.ActMove,
	"proposal_approved": core.ActApproveProposal, "proposal_returned": core.ActReturnProposal, "rule_accepted": core.ActAcceptRule,
	"converted": core.ActConvertRule, "link_created": core.ActCreateLink, "link_skipped": core.ActSkipLink,
	"unverifiable_decided": core.ActDecideUnverifiable, "given_up": core.ActGiveUp, "reopened": core.ActReopen, "person_asked": core.ActAskPerson,
	"route_changed": core.ActNextRoute,
}

var moreCyclesN = regexp.MustCompile(`permitiu mais (\d+) ciclo`)

// rebuiltAttempt is the attempt an old event records, when it is the event of an action on a stop of
// kind stopKind. Who acted is the one the event marks (Actor and Via); an event older than the mark
// leaves it unknown.
func rebuiltAttempt(ev core.Event, stopKind string) (core.Attempt, bool) {
	action := rebuiltActions[ev.Kind]
	switch ev.Kind {
	case "control":
		for prefix, act := range map[string]string{"Retomada por ": core.ActResume, "Liberada por ": core.ActResume, "Cancelada por ": core.ActCancel, "Pausada por ": core.ActPause} {
			if strings.HasPrefix(ev.Message, prefix) {
				action = act
			}
		}
	case "preexisting_decided":
		// A proposal approved or a rule accepted decides the problems with it: one action, recorded by
		// its own event.
		if stopKind != core.AwaitingApproval && stopKind != core.RuleBlocked {
			action = core.ActDecidePreexisting
		}
	}
	if action == "" {
		return core.Attempt{}, false
	}
	s := core.Strategy{Action: action, Guided: action == core.ActGuide || (action == core.ActMoreCycles && strings.Contains(ev.Message, " Orientação: "))}
	if m := moreCyclesN.FindStringSubmatch(ev.Message); m != nil && action == core.ActMoreCycles {
		s.N, _ = strconv.Atoi(m[1])
	}
	a := core.Attempt{ID: fmt.Sprintf("evento-%d", ev.ID), Strategy: s, Actor: ev.Actor, Via: ev.Via, At: ev.CreatedAt, Rebuilt: true}
	if ev.Actor != "" {
		a.By = Actor{Name: ev.Actor, Via: ev.Via, AuthorizedBy: "uma pessoa"}.By()
		if ev.Actor == CoordinatorName {
			a.ActorKind = ActorCoordinator
		} else {
			a.ActorKind = ActorHuman
		}
	}
	return a, true
}

// causeHistory is the history of the cause of the stop of coordination c in its demand, for the input
// of the coordination: which occurrence this is and each earlier attempt for it, with whether the
// cause came back after it. Bounded: the newest causeHistoryMax attempts.
func (e *Engine) causeHistory(c core.CoordinationDoc) string {
	s, attempts, ok := e.CauseOf(c.DemandID, c.StopEventID)
	if !ok {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Causa desta parada: %s (impressão %s, calculada pelo controlador).\n", s.Print.Text, s.Print.Hash)
	if s.Occurrence <= 1 {
		b.WriteString("É a primeira parada por esta causa nesta demanda.\n")
	} else {
		fmt.Fprintf(&b, "É a %s, em qualquer commit.\n", core.RepeatText(s.Occurrence))
	}
	if len(attempts) == 0 {
		if s.Occurrence > 1 {
			b.WriteString("Nenhuma ação foi registrada nas paradas anteriores por esta causa.\n")
		}
		return b.String()
	}
	b.WriteString("Tentativas anteriores para esta causa, da mais antiga para a mais recente:\n")
	if n := len(attempts); n > causeHistoryMax {
		fmt.Fprintf(&b, "- (%d tentativas mais antigas omitidas)\n", n-causeHistoryMax)
		attempts = attempts[n-causeHistoryMax:]
	}
	for _, a := range attempts {
		line := core.AttemptText(a)
		if a.StopEventID == c.StopEventID {
			// A proof or the sources refreshed leave the demand at this same stop.
			line += " · nesta parada"
		}
		b.WriteString("- " + line + "\n")
	}
	return b.String()
}
