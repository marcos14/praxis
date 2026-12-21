package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Coordinator in shadow mode (decision 41, phase 1; docs/COORDENADOR.md 7). Every stop that calls
// a person (waitHuman and the impasse) gets, when the mode is shadow, one coordination: a
// read-only agent reads the dossier of the demand and answers, in the schema of runner.
// CoordinationSchema, a diagnosis and a recommendation. Nothing is applied: the person decides as
// before, and the controller records whether the decision matched (recordOutcome).
//
// The rules: at most one coordination open per demand (a new stop supersedes the one before, and
// the end of the stop supersedes the one still open); ceilings per demand per day and per hour of
// the installation. A coordination that fails only writes an event: it never changes the demand,
// and the decision never waits for it. It runs as the triage does, in a Linux container, on an
// account with the role coordination, never taking one at work, and counts in the limit of demands
// at once. The notice of the stop waits for it, to carry the recommendation, for NoticeHold at most:
// the person is never kept waiting for the analysis.
//
// The queue is durable (docs/COORDENADOR-ATIVO.md 3.8): a queued coordination never gives up because
// no account was free. It waits as long as its stop is the current stop of the demand and the
// coordinator is on, and starts when an account frees up; the limit of a run counts from its start.
// A run that failed for a reason that may pass goes back to the queue after a growing wait
// (coordRetryWaits), coordMaxRuns runs at most per stop, each failure kept with its reason; only then
// it ends as failed. A restart keeps the tries and the waits. A stop whose coordination got lost, or
// was refused by the ceiling of the hour, is found again by the reconciler (reconcile.go); a stop
// whose evidence is a proof is answered by rule, without a model (ruleanswer in proof.go).

// Retries of a run that failed for a reason that may pass: the wait before each new run, and the runs
// a stop gets at most. Tests shorten coordMinute, the minute of the limit of a run.
var (
	coordRetryWaits = []time.Duration{2 * time.Minute, 10 * time.Minute}
	coordMinute     = time.Minute
)

const coordMaxRuns = 3

// NoticeHold is how long, from the stop, the notice of a stop waits for the coordination (plan,
// 8.7). Past it the notice goes as it always went, without the recommendation, and the
// coordination goes on: its answer reaches the screen and the history, not a second notice.
const NoticeHold = 2 * time.Minute

// coordinate opens the coordination of a stop just recorded (event id, of kind eventKind) and
// says whether it holds the notice of the stop (noticeKind, reason), which it then sends when it
// ends. It may run under the engine lock or not: it only touches the store.
func (e *Engine) coordinate(d core.Demand, eventKind, noticeKind, reason string, eventID int64) bool {
	return e.openCoordination(d, eventKind, noticeKind, reason, eventID, "") == coordOpened
}

// Why a stop got no coordination (openCoordination).
const (
	coordOpened   = iota
	coordNotForIt // not a stop the coordinator analyses
	coordOff
	coordNoAccount
	coordDemandCeiling
	coordHourCeiling
	coordStoreError
)

// openCoordination is coordinate saying why not. askedBy is the person who asked for the analysis
// of a stop that already waited (waiting.go); empty for a stop just recorded.
func (e *Engine) openCoordination(d core.Demand, eventKind, noticeKind, reason string, eventID int64, askedBy string) int {
	if eventKind == "pr_open" || eventID == 0 {
		return coordNotForIt
	}
	set := LoadSettings(e.Store, core.DefaultSettings)
	if !set.Shadow() {
		return coordOff
	}
	sit := core.Classify(d, "", nil)
	if !sit.Coordinated() || core.PlatformStopped(d) {
		// A failure of the Praxis (decision 100) is for whoever administers, not for the coordinator.
		return coordNotForIt
	}
	// The model answers without an account (coordmodel.go); while it rests or reached its ceiling of
	// spend the stop waits for it, or for an account.
	if _, ok := e.coordinationAccounts(); !ok && !e.modelConfigured(set) {
		return coordNoAccount
	}
	perDemand, perHour, _ := set.CoordinatorCeilings()
	now := time.Now()
	day := core.InZone(now)
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location()).UTC().Format(time.RFC3339Nano)
	if n, err := e.Store.CoordinationsSince(dayStart, d.ID); err != nil || n >= perDemand {
		slog.Info("coordenação não aberta: teto por demanda", "demanda", d.ID, "teto", perDemand)
		return coordDemandCeiling
	}
	if n, err := e.Store.CoordinationsSince(now.Add(-time.Hour).UTC().Format(time.RFC3339Nano), ""); err != nil || n >= perHour {
		slog.Info("coordenação não aberta: teto por hora", "demanda", d.ID, "teto", perHour)
		return coordHourCeiling
	}
	pending := 0
	if d.Preexisting != nil {
		for _, it := range d.Preexisting.Items {
			if it.Decision == "" {
				pending++
			}
		}
	}
	if sit == core.SitUnverifiable {
		// The choices of decide_unverifiable are one per undecided criterion.
		pending = len(core.PendingUnverifiable(d))
	}
	// The cause of the stop and which occurrence of it in the demand this is (attempts.go).
	var cause *core.StopPrint
	occurrence := 0
	if s, _, ok := e.CauseOf(d.ID, eventID); ok {
		cause, occurrence = &s.Print, s.Occurrence
	}
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	open, err := e.Store.Coordinations(d.ID, core.CoordQueued, core.CoordRunning)
	if err != nil {
		return coordStoreError
	}
	for _, c := range open {
		// The stop before is over: its notice is not sent any more (this one is).
		e.closeCoordination(&c, core.CoordSuperseded, "")
	}
	c := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: eventID, StopKind: eventKind, Situation: sit, Pending: pending,
		CandidateSHA: d.CandidateSHA, Print: cause, Occurrence: occurrence, Status: core.CoordQueued, CreatedAt: core.Now(), Waited: askedBy != "", AskedBy: askedBy}
	// Without a notice kind the stop is a question (questions.go): its ladder sends the notice.
	if noticeKind != "" {
		c.Notice = &core.HeldNotice{Kind: noticeKind, Reason: reason}
	}
	if err = e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
		return coordStoreError
	}
	return coordOpened
}

// closeCoordination ends an open coordination (superseded or failed) under coordMu, saving it.
func (e *Engine) closeCoordination(c *core.CoordinationDoc, status, reason string) {
	c.Status, c.Error, c.FinishedAt, c.Notice = status, reason, core.Now(), nil
	if err := e.Store.Put(core.CoordinationKind, c.ID, *c); err != nil {
		slog.Error("persistência de coordenação", "id", c.ID, "erro", err)
	}
}

// coordinationAccounts are the accounts that may coordinate: enabled, with a credential, with the
// role, out of quarantine. ok is false without one: no coordination is opened.
func (e *Engine) coordinationAccounts() ([]core.Agent, bool) {
	agents, err := store.List[core.Agent](e.Store, "agent")
	if err != nil {
		return nil, false
	}
	out := []core.Agent{}
	for _, a := range agents {
		if a.Enabled && a.CredentialID != "" && a.Quarantine == nil && core.Contains(stagesOf(a.Roles), string(core.Coordination)) {
			out = append(out, a)
		}
	}
	return out, len(out) > 0
}

func stagesOf(roles []core.Stage) []string {
	out := make([]string, len(roles))
	for i, r := range roles {
		out[i] = string(r)
	}
	return out
}

// CoordinatorReady says whether a coordination can run: some account has the role coordination,
// enabled and out of quarantine, or the model answers the stops (coordmodel.go).
func (e *Engine) CoordinatorReady() bool {
	_, ok := e.coordinationAccounts()
	return ok || e.modelConfigured(LoadSettings(e.Store, core.DefaultSettings))
}

// currentStop is the id of the latest stop event of the demand (0 without one).
func (e *Engine) currentStop(id string) int64 {
	n, _ := e.Store.LastEventID(id, core.StopKinds...)
	return n
}

// CurrentCoordination is the coordination of the stop the demand is in now, whatever its status;
// false when the demand is not stopped or its stop has none.
func (e *Engine) CurrentCoordination(d core.Demand) (core.CoordinationDoc, bool) {
	if !core.Stopped(d) {
		return core.CoordinationDoc{}, false
	}
	c, err := e.Store.CurrentStopCoordination(d.ID, e.currentStop(d.ID))
	return c, err == nil
}

// coordTick, under the engine lock, closes the coordinations whose stop is over, cancels the ones
// superseded while running, and starts the oldest queued one whose wait is over when a place and an
// account are free. A queued one never gives up by time: it waits for an account while its stop
// lasts.
func (e *Engine) coordTick(ctx context.Context, agents []core.Agent) {
	busy := map[string]bool{}
	running := 0
	for id, a := range e.active {
		busy[a.agent] = true
		if !a.coordination {
			continue
		}
		running++
		// Superseded (a new stop) or closed while the agent works: the result is not wanted. An analysis
		// of code the model commissioned (codeask.go) follows its coordination the same way.
		of := id
		if a.code != "" {
			of = a.code
		}
		var c core.CoordinationDoc
		if e.Store.Get(core.CoordinationKind, of, &c) != nil || c.Status != core.CoordRunning {
			a.cancel()
		}
	}
	// The same for the analyses by the model (coordmodel.go).
	for id, cancel := range e.modelRuns {
		running++
		var c core.CoordinationDoc
		if e.Store.Get(core.CoordinationKind, id, &c) != nil || c.Status != core.CoordRunning {
			cancel()
		}
	}
	// The analyses of code the model waits for go first: an analysis is already at work on them.
	e.codeTick(ctx, agents, busy)
	open, err := e.Store.Coordinations("", core.CoordQueued, core.CoordRunning)
	if err != nil || (len(open) == 0 && running == 0) {
		return
	}
	set := LoadSettings(e.Store, core.DefaultSettings)
	_, _, minutes := set.CoordinatorCeilings()
	now := time.Now()
	queue := []core.CoordinationDoc{}
	for _, c := range open {
		if _, ok := e.active[c.DemandID]; ok {
			// The stage that stopped is still saving the demand: the next round looks at it.
			continue
		}
		var d core.Demand
		gone := e.Store.Get("demand", c.DemandID, &d) != nil
		e.coordMu.Lock()
		var fresh core.CoordinationDoc
		if e.Store.Get(core.CoordinationKind, c.ID, &fresh) != nil || (fresh.Status != core.CoordQueued && fresh.Status != core.CoordRunning) {
			e.coordMu.Unlock()
			continue
		}
		c = fresh
		if c.Notice != nil && !coordSince(c).Add(NoticeHold).After(now) {
			// The analysis is late: the notice goes now, without it (releaseNotice drops it when
			// the stop is over).
			e.releaseNotice(&c, d, "")
			if err := e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
				slog.Error("persistência de coordenação", "id", c.ID, "erro", err)
			}
		}
		switch {
		case !set.Shadow():
			// Turned off: the stop goes on with the person only, with its notice.
			e.releaseNotice(&c, d, "")
			e.closeCoordination(&c, core.CoordSuperseded, "")
		case gone || !core.Stopped(d) || e.currentStop(d.ID) != c.StopEventID:
			// The stop is over (a person decided) or another one came: nobody needs this one.
			e.closeCoordination(&c, core.CoordSuperseded, "")
		case c.Status == core.CoordQueued && coordWaits(c, now):
			// A run failed a moment ago: the next one waits (retryCoordination).
		case c.Status == core.CoordQueued:
			queue = append(queue, c)
		}
		e.coordMu.Unlock()
	}
	// A stop that has just happened goes before the ones that already waited (waiting.go).
	sort.SliceStable(queue, func(i, j int) bool {
		if queue[i].Waited != queue[j].Waited {
			return !queue[i].Waited
		}
		return queue[i].CreatedAt < queue[j].CreatedAt
	})
	// Whether an account has the role, asked once and only when the model needs to know it.
	known, accounts := false, false
	hasAccounts := func() bool {
		if !known {
			_, accounts = e.coordinationAccounts()
			known = true
		}
		return accounts
	}
	agentsFull := false
	for _, c := range queue {
		// A drain starts nothing (drain.go).
		if e.drain != nil {
			return
		}
		if e.answerFactRule(ctx, c) {
			continue
		}
		// The model answers without an account and without a place of MaxConcurrent (coordmodel.go).
		if e.modelFor(c, set, now, hasAccounts) {
			if len(e.modelRuns) >= modelMaxConcurrent {
				continue
			}
			var d core.Demand
			if e.Store.Get("demand", c.DemandID, &d) != nil {
				continue
			}
			if !e.admitFactAnalysis(&c, set) {
				continue
			}
			if !e.startModelCoordination(ctx, c, d) {
				return
			}
			continue
		}
		if agentsFull {
			continue
		}
		if len(e.active) >= e.MaxConcurrent {
			agentsFull = true
			continue
		}
		agent, ok := chooseCoordinator(agents, busy)
		if !ok {
			agentsFull = true
			continue
		}
		var d core.Demand
		if e.Store.Get("demand", c.DemandID, &d) != nil {
			continue
		}
		if !e.admitFactAnalysis(&c, set) {
			continue
		}
		// The limit of the run counts from its start, however long it waited in the queue.
		runCtx, cancel := context.WithTimeout(ctx, time.Duration(minutes)*coordMinute)
		e.coordMu.Lock()
		c.Status, c.AgentID, c.StartedAt = core.CoordRunning, agent.ID, core.Now()
		err := e.Store.Put(core.CoordinationKind, c.ID, c)
		e.coordMu.Unlock()
		if err != nil {
			cancel()
			return
		}
		busy[agent.ID] = true
		e.active[c.ID] = active{agent: agent.ID, coordination: true, cancel: cancel}
		e.wg.Add(1)
		go func(c core.CoordinationDoc, d core.Demand, a core.Agent) {
			defer e.wg.Done()
			defer cancel()
			answer, err := e.runCoordination(runCtx, c, d, a, minutes)
			if e.finishCoordination(ctx, runCtx, c.ID, a, answer, err, minutes) {
				// An authorization allows the recommendation: it runs now, out of the engine lock,
				// checked again inside the decision lock of the demand (policy.go).
				e.actByPolicy(ctx, c.ID)
			}
		}(c, d, agent)
	}
}

// coordWaits reports whether a queued coordination waits, at now, for the moment of its next run
// after a failure (NotBefore).
func coordWaits(c core.CoordinationDoc, now time.Time) bool {
	t, err := time.Parse(time.RFC3339Nano, c.NotBefore)
	return err == nil && t.After(now)
}

// retryCoordination records a run of c that failed for a reason that may pass and puts c back in the
// queue after the wait of its try, with an event; after coordMaxRuns runs it fails instead. The
// notice of the stop and its question no longer wait for it. Under coordMu.
func (e *Engine) retryCoordination(c *core.CoordinationDoc, d core.Demand, reason string) {
	now := time.Now()
	c.Tries++
	c.Failures = append(c.Failures, core.CoordFailure{At: core.Now(), Reason: reason})
	e.releaseNotice(c, d, "")
	if c.Tries >= coordMaxRuns {
		e.failCoordination(c, fmt.Sprintf("%s (%d tentativas)", reason, c.Tries))
		return
	}
	next := now.Add(coordRetryWaits[min(c.Tries, len(coordRetryWaits))-1])
	// The run of the failure stays named (RunID): the next run replaces it.
	c.Status, c.AgentID, c.StartedAt, c.NotBefore = core.CoordQueued, "", "", next.UTC().Format(time.RFC3339Nano)
	if err := e.Store.Put(core.CoordinationKind, c.ID, *c); err != nil {
		slog.Error("persistência de coordenação", "id", c.ID, "erro", err)
		return
	}
	e.Store.Event(c.DemandID, "coordination_retry", fmt.Sprintf("A análise do coordenador falhou (%s). Nova tentativa às %s, a %d de %d. A decisão não espera por ela.",
		reason, core.ClockText(next, now), c.Tries+1, coordMaxRuns))
	e.questionCoordinated(*c, "")
}

// coordSince preserves the start of a held notice across renewed analyses; a day
// ago when unreadable, so nothing waits on a broken date.
func coordSince(c core.CoordinationDoc) time.Time {
	since := c.CreatedAt
	if c.Notice != nil && c.Notice.Since != "" {
		since = c.Notice.Since
	}
	t, err := time.Parse(time.RFC3339Nano, since)
	if err != nil {
		return time.Now().Add(-24 * time.Hour)
	}
	return t
}

// failCoordination ends a coordination without an answer, with an event in the demand; the
// demand itself is not touched. Under coordMu.
func (e *Engine) failCoordination(c *core.CoordinationDoc, reason string) {
	e.closeCoordination(c, core.CoordFailed, reason)
	e.Store.Event(c.DemandID, "coordination_failed", "O coordenador não conseguiu analisar esta parada: "+reason+". A decisão segue com quem decide, como antes.")
	// The question of the stop no longer waits for it.
	e.questionCoordinated(*c, "")
}

// releaseNotice sends the notice the coordination held, with line under the reason (empty:
// none), when the demand is still at that stop. Under coordMu.
func (e *Engine) releaseNotice(c *core.CoordinationDoc, d core.Demand, line string) {
	n := c.Notice
	c.Notice = nil
	if n == nil || d.ID == "" || !core.Stopped(d) || e.currentStop(d.ID) != c.StopEventID {
		return
	}
	e.noticeWith(d, n.Kind, n.Reason, line)
}

// runCoordination runs one coordination: the dossier, the code of the product at the candidate
// commit (when it can be copied), the prompt, and the answer checked against the stop.
func (e *Engine) runCoordination(ctx context.Context, c core.CoordinationDoc, d core.Demand, a core.Agent, minutes int) (answer *core.CoordinationAnswer, err error) {
	credential, err := e.Vault.Get(a.CredentialID)
	if err != nil {
		return nil, err
	}
	dossier, err := e.Dossier(ctx, d.ID)
	if err != nil {
		return nil, fmt.Errorf("dossiê: %w", err)
	}
	copies := e.coordinationSources(ctx, d)
	r := core.Run{ID: core.ID(), DemandID: c.ID, Stage: core.Coordination, AgentID: a.ID, Harness: a.Harness, Iteration: 1, Status: "running", InputSHA: d.CandidateSHA, StartedAt: core.Now(), Checks: []core.CheckResult{}}
	if err = e.Store.Put("run", r.ID, r); err != nil {
		return nil, err
	}
	e.coordMu.Lock()
	var fresh core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, c.ID, &fresh) == nil && fresh.Status == core.CoordRunning {
		fresh.RunID = r.ID
		e.Store.Put(core.CoordinationKind, c.ID, fresh)
	}
	e.coordMu.Unlock()
	defer func() {
		r.FinishedAt = core.Now()
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = fmt.Errorf("passou do prazo de %d min", minutes)
			}
			r.Status, r.Error = "failed", security.Redact(err.Error())
		}
		if saveErr := e.Store.Put("run", r.ID, r); saveErr != nil && err == nil {
			answer, err = nil, saveErr
		}
	}()
	// An empty scratch folder: the code is in the sources, read-only, and nothing written here is kept.
	workspace := filepath.Join(e.Root, "runs", r.ID, "workspace")
	defer discardCopies(filepath.Join(e.Root, "runs", r.ID))
	if err = os.MkdirAll(workspace, 0777); err != nil {
		return nil, err
	}
	os.Chmod(workspace, 0777)
	// Always a Linux container, also for a Windows product: the coordination only reads. It gets
	// no test environment, no gate and no attachment; the approved screens of the proposal go, as
	// to a stage (the executor refuses to run without them).
	reader := d
	reader.Product.Platform, reader.Product.VMImage, reader.Product.SetupCommand, reader.Product.Checks = "linux", "", "", nil
	reader.Attachment, reader.Workspace = nil, ""
	// The history of the cause of this stop in the demand (attempts.go), masked as the dossier is: the
	// names and the words of the controller only, but it goes to the prompt.
	cause := security.Redact(e.coordinationContext(c, d), escapedToo(e.dossierSecrets(&d))...)
	prompt := runner.CoordinationPrompt(d, c.Situation, e.ladderActions(c, d), stopsSummary(dossier.Stops), cause, copies)
	req := runner.Request{Demand: reader, Run: r, Agent: a.ForRole(r.Stage), Credential: credential, Workspace: workspace, Prompt: prompt, Sources: copies, Patch: dossier.Patch, Dossier: dossier.Files, Screens: e.proposalScreens(d)}
	res, err := e.Runner.Execute(ctx, req)
	if res.RefreshedCredential != "" {
		if _, saveErr := e.Vault.Put(a.CredentialID, res.RefreshedCredential); saveErr != nil {
			return nil, saveErr
		}
	}
	if err != nil {
		// Only this error says something of the account (accounts.go).
		return nil, &agentError{err}
	}
	if err = core.ValidateReport(d.Kind, core.Coordination, res.Report); err != nil {
		return nil, rejectedAnswer{err}
	}
	r.Report, r.Status = &res.Report, res.Report.Verdict
	if res.Report.Verdict != "passed" {
		return nil, errors.New("o agente não analisou a parada: " + strings.TrimSpace(res.Report.Summary))
	}
	answer = res.Report.Coordination
	if err = core.ValidateCoordinationWith(answer, c.Situation, d.ID, c.Pending, e.giveUpCheck(d, c.StopEventID)); err != nil {
		return nil, rejectedAnswer{err}
	}
	// Masked again: the agent read masked files, but it writes whatever it wants.
	b, _ := json.Marshal(answer)
	var masked core.CoordinationAnswer
	if json.Unmarshal([]byte(security.Redact(string(b), escapedToo(e.dossierSecrets(&d))...)), &masked) == nil {
		answer = &masked
	}
	// The findings of the report go with the answer to the document (the points of attention of a
	// summary of a person only).
	secrets := e.dossierSecrets(&d)
	for _, f := range res.Report.Findings {
		if f = strings.TrimSpace(f); f != "" {
			answer.Findings = append(answer.Findings, security.Redact(f, secrets...))
		}
	}
	return answer, nil
}

// coordinationSources is the code of the product at the candidate commit of the demand, read-only
// (/fontes/<slug>); empty when it cannot be copied (the coordination goes on with the dossier).
func (e *Engine) coordinationSources(ctx context.Context, d core.Demand) []runner.SourceCopy {
	if e.Git == nil || d.CandidateSHA == "" || d.Product.RepoURL == "" {
		return nil
	}
	s := core.DemandSource{ProductID: d.Product.ID, Slug: d.Product.Slug, Name: d.Product.Name, RepoURL: d.Product.RepoURL, Branch: d.Product.TargetBranch, Commit: d.CandidateSHA, Purpose: "O produto da demanda, no commit candidato."}
	if s.Slug == "" {
		s.Slug = "produto"
	}
	token := ""
	var p core.Product
	if e.Store.Get("product", d.ProductID, &p) == nil && e.Vault != nil && p.CredentialID != "" {
		token, _ = e.Vault.Get(p.CredentialID)
	}
	dir, err := e.Git.SourceCopy(ctx, s, token)
	if err != nil {
		slog.Info("coordenação sem o código do produto", "demanda", d.ID, "erro", security.Redact(err.Error(), token))
		return nil
	}
	return []runner.SourceCopy{{DemandSource: s, Dir: dir}}
}

// proposalScreens is the folder the screens of the proposal of d are read from: they stay in the
// artifacts of the analysis that produced them (no copy in the data). Empty when it has none.
func (e *Engine) proposalScreens(d core.Demand) string {
	if d.Proposal == nil || len(d.Proposal.Screens) == 0 {
		return ""
	}
	return filepath.Join(e.Root, "runs", d.Proposal.RunID, "output")
}

// finishCoordination records the end of a coordination: its answer, or why there is none. A
// coordination superseded meanwhile leaves its result unused. parent is the context of the
// engine: when it is done the controller is stopping and recoverCoordinations takes over. It
// reports whether an authorization allows the coordinator to take the recommendation by itself
// (autonomy): the caller then runs it (actByPolicy) once the locks are released, and the notice and
// the push of the stop wait for it.
func (e *Engine) finishCoordination(parent, ctx context.Context, id string, a core.Agent, answer *core.CoordinationAnswer, err error, minutes int) (act bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer delete(e.active, id)

	if parent.Err() != nil {
		return false
	}
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	var c core.CoordinationDoc
	if e.Store.Get(core.CoordinationKind, id, &c) != nil || c.Status != core.CoordRunning {
		return false
	}
	var d core.Demand
	e.Store.Get("demand", c.DemandID, &d)
	switch {
	case err == nil:
		c.Status, c.Answer, c.Findings, c.FinishedAt, c.Error, c.NotBefore = core.CoordDone, answer, answer.Findings, core.Now(), "", ""
		c.Answerer = core.AnswererAgent
		act = e.recordAnswer(&c, d)
		// The proposal of a change of the registration the agent attached only waits for a person
		// (registry.go); a refused one is said on the demand.
		if answer.RegistryProposal != nil {
			if _, perr := e.ProposeRegistry(*answer.RegistryProposal, d.ID, c.ID, core.ProposedByAgent); perr != nil {
				e.Store.Event(d.ID, "registry_proposal", "A proposta de ajuste do cadastro do coordenador não foi registrada: "+perr.Error()+".")
			}
		}
	case credentialRefused(err) && ctx.Err() == nil:
		// The account leaves the draw until a person renews it; the coordination waits for another.
		reason, _ := credentialInvalid(security.Redact(err.Error()))
		e.quarantine(a.ID, reason, nil)
		c.Status, c.AgentID, c.StartedAt, c.RunID = core.CoordQueued, "", "", ""
		e.Store.Put(core.CoordinationKind, c.ID, c)
	case rateLimited(err) && ctx.Err() == nil:
		now := time.Now()
		_, until := usageLimit(security.Redact(err.Error()), now)
		e.pauseAccount(a.ID, until, now)
		c.Status, c.AgentID, c.StartedAt, c.RunID = core.CoordQueued, "", "", ""
		e.Store.Put(core.CoordinationKind, c.ID, c)
	default:
		reason := security.Redact(err.Error())
		var rejected rejectedAnswer
		if errors.As(err, &rejected) {
			// The rule it broke speaks of fields of the answer: it goes to the run and the log,
			// the screen gets the fact.
			slog.Warn("resposta do coordenador recusada", "coordenação", c.ID, "erro", reason)
			reason = "a resposta do agente não seguiu as regras do coordenador"
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = fmt.Sprintf("passou do prazo de %d min", minutes)
		}
		// The harness that ended with an error, the run out of time, the answer out of the rules: it
		// may pass. Another run, after a wait, while the tries last.
		e.retryCoordination(&c, d, strings.TrimSuffix(reason, "."))
	}
	return act
}

// recordAnswer records the answer of coordination c (done, its answer set) of d: an authorization of mode
// never takes the recommendation out and one that allows it makes the action pending (autonomy,
// policy.go); the document, the event of the answer and, when nothing is pending, the notice of the
// stop and its question with the recommendation. It reports whether an action is pending: the
// caller runs it (actByPolicy) once the locks are released. Under mu and coordMu.
func (e *Engine) recordAnswer(c *core.CoordinationDoc, d core.Demand) (act bool) {
	// The ladder of the cause (ladder.go): a path already tried, or one it does not allow at this stop,
	// is taken out; the diagnosis stays and the coordinator never acts on it.
	if c.Answer != nil {
		if reason := e.ladderRefusal(*c, d, c.Answer); reason != "" {
			c.Refused, c.RefusedAction = reason, c.Answer.Recommendation.Action.Action
		}
	}
	act = e.autonomy(c, d)
	if c.Autonomy != nil && c.Reevaluation != "" {
		c.Autonomy.Reevaluation = c.Reevaluation
	}
	// The sentence is kept as it was at the stop: applying the limits changes what it would say.
	c.Text = e.recommendation(*c, d)
	line := noticeLine(*c)
	if !act {
		e.releaseNotice(c, d, line)
	}
	if err := e.Store.Put(core.CoordinationKind, c.ID, *c); err != nil {
		slog.Error("persistência de coordenação", "id", c.ID, "erro", err)
		return false
	}
	e.Store.Event(c.DemandID, "coordination", e.coordinationMessage(*c, c.Text))
	// The recurring cause of the stop keeps the first diagnosis (recurring.go).
	e.recurringDiagnosis(*c, d.ProductID)
	if n := e.attemptsOf(d); c.Loop && e.repeats(*c) == n {
		e.Store.Event(c.DemandID, "coordination_loop", loopMessage(*c, n))
	}
	if c.Autonomy != nil && c.Autonomy.Status == core.AutonomySkipped {
		e.Store.Event(c.DemandID, "autonomy_skipped", skippedMessage(c.Autonomy.Reason))
	}
	if !act {
		// The question of the stop, when there is one, gets the recommendation (questions.go).
		e.questionCoordinated(*c, line)
	}
	return act
}

// recommendation is the recommendation of a coordination in one sentence; empty in a situation of
// a person only or when nothing is recommended.
func (e *Engine) recommendation(c core.CoordinationDoc, d core.Demand) string {
	if c.Text != "" {
		return c.Text
	}
	if c.Answer == nil || c.Situation.HumanOnly() || c.Suppressed != "" || c.Refused != "" {
		return ""
	}
	var limits []string
	if c.Answer.Recommendation.Action.Action == core.ActApplyLimits {
		var p core.Product
		if e.Store.Get("product", d.ProductID, &p) == nil {
			limits = core.LimitChanges(d.Product, p)
		}
	}
	return core.RecommendationText(c.Answer.Recommendation.Action, limits)
}

// RecommendationOf is the recommendation of a ready coordination in one sentence (see
// recommendation), for the board and the page of the demand.
func (e *Engine) RecommendationOf(c core.CoordinationDoc, d core.Demand) string {
	return e.recommendation(c, d)
}

// coordinationMessage is the event of a coordination that answered; an answer of the model says so in
// one short clause at the end.
func (e *Engine) coordinationMessage(c core.CoordinationDoc, rec string) string {
	if c.Answerer == core.AnswererModel {
		if by := core.ModelRunText(c.ModelRun); by != "" {
			return strings.TrimSpace(e.answerMessage(c, rec)) + " " + by + "."
		}
	}
	return e.answerMessage(c, rec)
}

// answerMessage is the event of a coordination that answered, whoever answered.
func (e *Engine) answerMessage(c core.CoordinationDoc, rec string) string {
	a := c.Answer
	if c.Situation.HumanOnly() {
		return "Resumo do coordenador: " + a.Diagnosis
	}
	msg := "Coordenador: " + strings.TrimRight(a.Diagnosis, ".") + "."
	if c.Rule != "" {
		// No model wrote it: the confidence is the one of the proof, and the cause stays unknown, so an
		// authorization acts only under the conditions it has for any answer (policy.go).
		msg = core.RuleNames[c.Rule] + ". " + msg
	}
	var never core.Policy
	switch {
	case rec != "":
		msg += " Recomendação: " + lowerFirst(rec) + "."
	case c.Refused != "":
		msg += " " + refusedLine(c.Refused)
	case c.Suppressed != "" && e.Store.Get(core.PolicyKind, c.Suppressed, &never) == nil:
		msg += fmt.Sprintf(" Sem recomendação: a autorização de %s diz para não recomendar %s nesta situação. A decisão fica com quem decide.", never.AuthorizedBy, core.PlainAction(never.Action))
	default:
		msg += " Sem recomendação: a decisão fica com quem decide."
	}
	msg += " " + core.ConfidenceNames[a.Confidence] + "."
	if c.Rule == core.RuleProof {
		msg += fmt.Sprintf(" A confiança é a da prova: a mesma falha nas %d execuções no commit de destino. A causa fica não identificada; uma autorização só age se cobrir esta situação e esta ação, sob todas as suas condições e tetos, como numa resposta do agente.", core.ProofAttempts)
	}
	return msg
}

// recoverCoordinations, at the start, leaves no coordination running: the ones the restart cut go
// back to the queue, the cut counted as a try (a run that brings the controller down never loops),
// at once, with no wait; the queued ones keep their tries and their waits as they are.
func (e *Engine) recoverCoordinations() error {
	// An action an authorization allowed before the restart is not taken after it (policy.go).
	e.recoverAutonomy()
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	// Nor an analysis of code the model commissioned (codeask.go): closed as failed, with its run.
	if err := e.recoverCode(); err != nil {
		return err
	}
	list, err := e.Store.Coordinations("", core.CoordRunning)
	if err != nil {
		return err
	}
	const reason = "o controlador reiniciou durante a análise"
	for _, c := range list {
		c.Tries++
		c.Failures = append(c.Failures, core.CoordFailure{At: core.Now(), Reason: reason})
		if c.Tries >= coordMaxRuns {
			var d core.Demand
			e.Store.Get("demand", c.DemandID, &d)
			e.releaseNotice(&c, d, "")
			e.failCoordination(&c, fmt.Sprintf("%s (%d tentativas)", reason, c.Tries))
			continue
		}
		c.Status, c.AgentID, c.StartedAt, c.NotBefore = core.CoordQueued, "", "", ""
		if err = e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
			return err
		}
	}
	return nil
}

// chooseCoordinator draws one free account with the role coordination (Eligible). Choose is not
// used: it also asks that the team of the stages of a demand stays possible, which a coordination
// is no part of.
func chooseCoordinator(agents []core.Agent, busy map[string]bool) (core.Agent, bool) {
	candidates := []core.Agent{}
	for _, a := range agents {
		if Eligible(a, core.Demand{Stage: core.Coordination}, busy) {
			candidates = append(candidates, a)
		}
	}
	if len(candidates) == 0 {
		return core.Agent{}, false
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(candidates))))
	return candidates[n.Int64()], true
}

// rejectedAnswer is an answer of the coordinator out of the rules (ValidateReport,
// ValidateCoordination). Its text names fields of the answer: the run keeps it, the screen does
// not.
type rejectedAnswer struct{ err error }

func (r rejectedAnswer) Error() string { return "resposta recusada: " + r.err.Error() }
