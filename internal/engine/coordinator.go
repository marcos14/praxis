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
// the installation; a deadline from the stop. A coordination that fails only writes an event: it
// never changes the demand, and the decision never waits for it. It runs as the triage does, in a
// Linux container, on an account with the role coordination, never taking one at work, and counts
// in the limit of demands at once. The notice of the stop waits for it, to carry the
// recommendation, for NoticeHold at most: the person is never kept waiting for the analysis.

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
	coordOpened = iota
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
	if !sit.Coordinated() {
		return coordNotForIt
	}
	if _, ok := e.coordinationAccounts(); !ok {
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
		CandidateSHA: d.CandidateSHA, Status: core.CoordQueued, CreatedAt: core.Now(), Waited: askedBy != "", AskedBy: askedBy}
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
// enabled and out of quarantine.
func (e *Engine) CoordinatorReady() bool {
	_, ok := e.coordinationAccounts()
	return ok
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
	list, err := e.Store.Coordinations(d.ID)
	if err != nil || len(list) == 0 {
		return core.CoordinationDoc{}, false
	}
	stop := e.currentStop(d.ID)
	for _, c := range list {
		if c.StopEventID == stop {
			return c, true
		}
	}
	return core.CoordinationDoc{}, false
}

// coordTick, under the engine lock, closes the coordinations whose stop is over or whose time ran
// out, cancels the ones superseded while running, and starts the oldest queued one when a place
// and an account are free.
func (e *Engine) coordTick(ctx context.Context, agents []core.Agent) {
	busy := map[string]bool{}
	running := 0
	for id, a := range e.active {
		busy[a.agent] = true
		if !a.coordination {
			continue
		}
		running++
		// Superseded (a new stop) or closed while the agent works: the result is not wanted.
		var c core.CoordinationDoc
		if e.Store.Get(core.CoordinationKind, id, &c) != nil || c.Status != core.CoordRunning {
			a.cancel()
		}
	}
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
		case c.Status == core.CoordQueued && coordDeadline(c, minutes).Before(now):
			e.releaseNotice(&c, d, "")
			e.failCoordination(&c, fmt.Sprintf("não começou dentro do prazo de %d min (nenhuma conta com o papel de coordenação ficou livre)", minutes))
		case c.Status == core.CoordQueued:
			queue = append(queue, c)
		}
		e.coordMu.Unlock()
	}
	// A stop that has just happened goes before the ones that already waited (waiting.go): its
	// time is counted from the stop.
	sort.SliceStable(queue, func(i, j int) bool {
		if queue[i].Waited != queue[j].Waited {
			return !queue[i].Waited
		}
		return queue[i].CreatedAt < queue[j].CreatedAt
	})
	for _, c := range queue {
		if len(e.active) >= e.MaxConcurrent {
			return
		}
		agent, ok := chooseCoordinator(agents, busy)
		if !ok {
			return
		}
		var d core.Demand
		if e.Store.Get("demand", c.DemandID, &d) != nil {
			continue
		}
		runCtx, cancel := context.WithDeadline(ctx, coordDeadline(c, minutes))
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

// coordDeadline is when the coordination of a stop gives up: minutes after the stop. The one of a
// stop that already waited (Waited) was asked together with others and waits its turn in the
// queue: its minutes count from the start of the run.
func coordDeadline(c core.CoordinationDoc, minutes int) time.Time {
	limit := time.Duration(minutes) * time.Minute
	if c.Waited {
		if t, err := time.Parse(time.RFC3339Nano, c.StartedAt); err == nil {
			return t.Add(limit)
		}
		return time.Now().Add(limit)
	}
	return coordSince(c).Add(limit)
}

// coordSince is when the stop of a coordination happened (its creation); a day ago when unreadable, so
// nothing waits on a broken date.
func coordSince(c core.CoordinationDoc) time.Time {
	t, err := time.Parse(time.RFC3339Nano, c.CreatedAt)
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
	prompt := runner.CoordinationPrompt(d, c.Situation, core.SituationActions(c.Situation), stopsSummary(dossier.Stops), copies)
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
	if err = core.ValidateCoordination(answer, c.Situation, d.ID, c.Pending); err != nil {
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
		c.Status, c.Answer, c.Findings, c.FinishedAt, c.Error = core.CoordDone, answer, answer.Findings, core.Now(), ""
		// Phase 2: the authorizations of mode never take the recommendation out, and one that
		// allows it makes the action pending (policy.go).
		act = e.autonomy(&c, d)
		// The sentence is kept as it was at the stop: applying the limits changes what it would say.
		c.Text = e.recommendation(c, d)
		line := noticeLine(c)
		if !act {
			e.releaseNotice(&c, d, line)
		}
		if err := e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
			slog.Error("persistência de coordenação", "id", c.ID, "erro", err)
			return false
		}
		e.Store.Event(c.DemandID, "coordination", e.coordinationMessage(c, c.Text))
		if c.Loop && e.repeats(c) == loopRepeats {
			e.Store.Event(c.DemandID, "coordination_loop", fmt.Sprintf("A mesma situação se repetiu %d vezes no mesmo commit da demanda. O coordenador não age mais sozinho nesta demanda até o código mudar; uma pessoa precisa olhar. Fica registrado como problema da plataforma.", loopRepeats))
		}
		if c.Autonomy != nil && c.Autonomy.Status == core.AutonomySkipped {
			e.Store.Event(c.DemandID, "autonomy_skipped", skippedMessage(c.Autonomy.Reason))
		}
		if !act {
			// The question of the stop, when there is one, gets the recommendation (questions.go).
			e.questionCoordinated(c, line)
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
		e.releaseNotice(&c, d, "")
		e.failCoordination(&c, strings.TrimSuffix(reason, "."))
	}
	return act
}

// recommendation is the recommendation of a coordination in one sentence; empty in a situation of
// a person only or when nothing is recommended.
func (e *Engine) recommendation(c core.CoordinationDoc, d core.Demand) string {
	if c.Text != "" {
		return c.Text
	}
	if c.Answer == nil || c.Situation.HumanOnly() || c.Suppressed != "" {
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

// coordinationMessage is the event of a coordination that answered.
func (e *Engine) coordinationMessage(c core.CoordinationDoc, rec string) string {
	a := c.Answer
	if c.Situation.HumanOnly() {
		return "Resumo do coordenador: " + a.Diagnosis
	}
	msg := "Coordenador: " + strings.TrimRight(a.Diagnosis, ".") + "."
	var never core.Policy
	switch {
	case rec != "":
		msg += " Recomendação: " + lowerFirst(rec) + "."
	case c.Suppressed != "" && e.Store.Get(core.PolicyKind, c.Suppressed, &never) == nil:
		msg += fmt.Sprintf(" Sem recomendação: a autorização de %s diz para não recomendar %s nesta situação. A decisão fica com quem decide.", never.AuthorizedBy, core.PlainAction(never.Action))
	default:
		msg += " Sem recomendação: a decisão fica com quem decide."
	}
	return msg + " " + core.ConfidenceNames[a.Confidence] + "."
}

// recoverCoordinations, at the start, leaves no coordination running: the ones the restart cut go
// back to the queue while their deadline lasts and fail after it.
func (e *Engine) recoverCoordinations() error {
	// An action an authorization allowed before the restart is not taken after it (policy.go).
	e.recoverAutonomy()
	list, err := e.Store.Coordinations("", core.CoordRunning)
	if err != nil {
		return err
	}
	_, _, minutes := LoadSettings(e.Store, core.DefaultSettings).CoordinatorCeilings()
	e.coordMu.Lock()
	defer e.coordMu.Unlock()
	for _, c := range list {
		if coordDeadline(c, minutes).After(time.Now()) {
			c.Status, c.AgentID, c.StartedAt, c.RunID = core.CoordQueued, "", "", ""
			if err = e.Store.Put(core.CoordinationKind, c.ID, c); err != nil {
				return err
			}
			continue
		}
		var d core.Demand
		e.Store.Get("demand", c.DemandID, &d)
		e.releaseNotice(&c, d, "")
		e.failCoordination(&c, "o controlador reiniciou durante a análise")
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
