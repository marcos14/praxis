package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type active struct {
	agent, product string
	windows        bool
	// triage: the work is the triage of a card (triage.go), keyed by its intake, not a demand.
	triage bool
	// deep: the triage is a deep one (deeptriage.go), of the product triageOf. It is not in product: a
	// triage takes no place of the demands of its product. sources are the copies it reads, kept while
	// it runs; stopped is who stopped it.
	deep     bool
	triageOf string
	sources  []core.DemandSource
	stopped  string
	// coordination: the work is the coordination of a stop (coordinator.go), keyed by the id of
	// its document, not a demand: the demand stays free for a person to decide.
	coordination bool
	// code: the coordination is an analysis of code the model commissioned (codeask.go), keyed by
	// codeKey of the coordination named here; coordination is true too.
	code string
	// chat: the work is a turn of the chat (chat.go), keyed by the id of the message of the turn.
	chat bool
	// proof: the work is the proof of a preexisting problem at the target commit (proof.go), keyed by
	// the id of its document; no agent.
	proof  bool
	health bool
	// quota: the work is the check of the franchise of an account a person asked (quota.go), keyed by
	// quotaKey of the account; no demand.
	quota bool
	// arbitration: the work is the arbiter of a finding of the demand of its product (arbitration.go),
	// keyed by arbKey of the demand, inside the step of the stage that returned it.
	arbitration bool
	// resources are the shared resources the stage holds while it runs (core.ResourceKey).
	resources      []string
	resourceLimits []core.SharedResource
	cancel         context.CancelFunc
}
type Engine struct {
	// benchSwept is when the round of the queue last swept the benches (bench.go).
	benchSwept time.Time
	// benchRemoved, in tests only, runs after a sweep or a reset removed the folders of a bench and
	// before it records that on the demand.
	benchRemoved func(id string)
	// Product-scoped publication barriers. Take before mu; never hold mu for I/O.
	decisionBarriers sync.Map
	Store            *store.Store
	Vault            *security.Vault
	Git              *gitops.Git
	Runner           runner.Executor
	Publisher        forge.Publisher
	Root             string
	MaxConcurrent    int
	MaxVMs           int // simultaneous demands on Windows products; each one works in a VM
	mu               sync.Mutex
	active           map[string]active
	held             map[string]string // demands that wait for resources of the server, with the reason
	gates            map[string]*gate  // product check in progress, by demand
	following        map[string]bool   // demands whose source moves to the commit of their linked demand (link.go)
	// Demands that wait for a shared resource of their products (resource.go): the wait in words, of
	// the latest round, and the resource each one was recorded waiting for (one event per wait).
	waits      map[string]string
	waitingFor map[string]string
	// The checks of the franchise of the accounts (quota.go): the ones asked and not started yet (the
	// account, and who asked), and how the latest of each account ended.
	quotaAsked  map[string]string
	quotaLast   map[string]QuotaState
	staleLooked time.Time // latest look at the old stops (stale.go)
	wg          sync.WaitGroup
	// drain: the controller starts nothing new and waits for what runs (drain.go); nil: as usual.
	drain *drainState

	// Triage of the cards of the boards of the products (triage.go).
	Cards        CardSource    // reads the boards; nil: nothing is captured
	TriageEvery  time.Duration // between two captures of the boards; zero: triageEvery
	captureMu    sync.Mutex    // one capture at a time
	capturing    bool
	captured     time.Time
	queueChecked time.Time
	captures     map[string]CaptureState        // latest capture of each product
	triageStarts map[string][]time.Time         // triages started in the last 24 hours, by product
	triageLoaded bool                           // triageStarts holds the triages the store recorded before this run
	triageKept   map[string][]core.DemandSource // sources of the latest triage of each product: their copies stay
	triageWaits  map[string]string              // why the cards of each product with the deep triage wait (deeptriage.go)
	noticeLooked time.Time                      // latest look at the notices of the triage (triagenotice.go)

	// The automatic import of the cards of the boards as demands (decision 117, autoimport.go).
	ImportCard      CardDemander  // creates the demand of a card; nil: nothing is imported
	AutoImportEvery time.Duration // between two readings of the boards; zero: autoImportEvery
	autoImporting   bool
	autoImported    time.Time
	autoImports     map[string]AutoImportState // latest reading of each product

	// Write back to the boards: decisions, order of the backlog and links of PRs (writeback.go).
	Writer       CardWriter // writes in the cards; nil: nothing is written
	writing      bool
	writeChecked time.Time
	orderFields  map[string]string // field of the order of the backlog found, by product and filter

	// The state of the PRs/MRs of the demands that wait for their merge (decision 111, prwatch.go).
	PRs        PullRequestReader    // reads the state of a pull request; nil: nothing is asked
	prWatching bool                 // a pass of checks runs
	prLooked   time.Time            // latest look at the demands that wait for a merge
	prChecked  map[string]time.Time // latest check of each demand, in this run of the controller

	// Notices of demands that wait for a human (notify.go).
	PublicURL     string       // PRAXIS_PUBLIC_URL, for the link to the demand; empty: the notice carries the ID
	NotifyDefault string       // PRAXIS_NOTIFY_WEBHOOK: the webhook of products without their own
	NotifyClient  *http.Client // nil: notify's client; tests route it to a local server
	noticeMu      sync.Mutex
	noticeWG      sync.WaitGroup
	noticeStop    bool
	noticeCtx     context.Context
	noticeCancel  context.CancelFunc

	// Coordination of the stops (coordinator.go). coordMu guards the read-modify-write of the
	// documents of the coordinations; it is taken after mu, never before it.
	coordMu sync.Mutex
	// LLM is the model of the OpenRouter configured in the environment (PRAXIS_OPENROUTER_*, package
	// llm); nil: none, and the agent accounts answer the stops as before. Set before Loop starts and
	// never changed. With it, the model answers the stops in the controller (coordmodel.go), the
	// accounts as the reserve.
	LLM *llm.Client
	// modelRuns are the analyses by the model running (coordmodel.go), by the id of the coordination,
	// apart from active: they hold no account and no place of MaxConcurrent. Under mu.
	modelRuns map[string]context.CancelFunc
	// codeAsks are the analyses of code the model commissioned that wait or run (codeask.go), by the
	// id of the coordination. Under mu.
	codeAsks map[string]*codeAsk
	// modelMu guards the unavailability of the model and the ledger of its spend (coordmodel.go).
	// Only the store is touched while it is held, so it may be taken under any other lock.
	modelMu          sync.Mutex
	modelDownUntil   time.Time
	modelDownReason  string
	modelDownNoticed bool
	// The health of the coordinator (health.go): the latest look of the reconciler, the stops it found
	// the coordinator is not called for (it does not read them again while they stay), and the
	// latest look at the alert.
	reconciled    time.Time
	reconcileSkip map[int64]bool
	healthLooked  time.Time
	// policyMu guards the authorizations (policy.go): their saves and revocations, and the check of
	// one with the action it allows. It is taken inside the decision lock of a demand and before mu;
	// never while mu is held.
	policyMu sync.Mutex
	// ledgerMu guards the read-modify-write of the ledgers of the causes of the stops (attempts.go).
	// Nothing else is taken while it is held, so it may be taken under any other lock.
	ledgerMu sync.Mutex

	// Questions of the stops of the products with an owner (questions.go). Push delivers a question
	// to the devices of a person; nil, the panel is the only way. questionMu guards the documents of
	// the questions and the maps below; it is taken after mu and coordMu, never before them, and
	// only the store and the sends are touched while it is held. answerLocks serialize the
	// decisions of one demand, so the first answer is the one that counts; decidingNow marks the
	// demands whose decision is running, so the tick does not take the end of their stop for a stop
	// that ended without an answer.
	Push             Pusher
	questionMu       sync.Mutex
	answerLocks      map[string]*sync.Mutex
	decidingNow      map[string]int
	questionLooked   time.Time
	roomReviewCursor string    // bounded, rotating ladder scan; reset after the last page
	morningLooked    time.Time // latest look at the summary of the morning (morning.go)

	// Chat of the coordinator (chat.go). chatMu guards the read-modify-write of the conversations
	// and their messages; it is taken after mu, never before it. CanRead is the rule of reading of
	// the panel for the owner of a conversation (nil: every demand, decision 13): the chat includes
	// only what the person can already read.
	chatMu    sync.Mutex
	chatSwept time.Time
	CanRead   func(owner string, d core.Demand) bool
	// The turns of the chat answered by the model (chatmodel.go): the ones running, by the id of the
	// turn, apart from active (no account, no place of MaxConcurrent; under mu); and what each one
	// shows while it runs, with who watches (the stream of the conversation; under chatLiveMu, which
	// is taken under no other lock and holds none).
	chatModelRuns map[string]context.CancelFunc
	chatLiveMu    sync.Mutex
	chatLives     map[string]*chatLive
	chatWatchers  map[chan struct{}]struct{}

	// Recurring causes, proposals of a change of the registration (recurring.go, registry.go), the
	// queue of the derived events (reevaluate.go) and the deadlines of the waits for a person
	// (waitdeadline.go). registryMu guards the read-modify-write of the recurring causes, the proposals
	// and the deadlines; only the store is touched while it is held, so it may be taken under any other
	// lock but ledgerMu. reevalBusy (under mu): a derived event is being processed. accountsSeen (under
	// mu): whether an account with the role coordination was available at the latest look (0: not
	// looked yet), to tell when one comes back.
	registryMu      sync.Mutex
	reevalBusy      bool
	accountsSeen    int
	recurringLooked time.Time
	deadlineLooked  time.Time
	deadlineSwept   time.Time
	// deadlineSaved: a product changed its deadline of a wait; the next tick sweeps (waitdeadline.go).
	deadlineSaved atomic.Bool

	// The environments of data of the demands (decision 101, demandenv.go). Envs creates them (nil: the
	// executor, when it can); EnvPool is the range of their networks (PRAXIS_ENV_SUBNETS; empty: the
	// default). envMu guards the fields below it; it is taken under mu or under the lock of the
	// environment of one demand (envLocks), and nothing is taken while it is held. envSwept and
	// envWaits are under mu.
	Envs        runner.EnvService
	EnvPool     string
	envMu       sync.Mutex
	envLocks    map[string]*sync.Mutex
	envBusy     map[string]int
	envReserved map[string]bool
	envRefSize  map[string]int64
	// envRepairing is the operation of repair each environment is in now (decision 102), under envMu.
	envRepairing map[string]string
	// envOps cancel the operations a person asked on an environment and that run now (decision 102),
	// by the id of the demand; envClosing refuses new ones once the engine shuts down. Under mu.
	envOps      map[string]context.CancelFunc
	envClosing  bool
	envCopying  int64
	envCopyCh   chan struct{}
	envSweeping atomic.Bool
	envSwept    time.Time
	envWaits    map[string]string
}

type gate struct {
	runID, name, kind string
	started           time.Time
	output            *runner.Recent
}

// LiveGate is a product check in progress, for the read-only team view.
type LiveGate struct {
	DemandID  string   `json:"demand_id"`
	RunID     string   `json:"run_id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	StartedAt string   `json:"started_at"`
	Lines     []string `json:"lines"`
}

func New(s *store.Store, v *security.Vault, g *gitops.Git, r runner.Executor, p forge.Publisher, root string) *Engine {
	e := &Engine{Store: s, Vault: v, Git: g, Runner: r, Publisher: p, Root: root, MaxConcurrent: core.DefaultSettings.MaxConcurrent, MaxVMs: core.DefaultSettings.MaxVMs, active: map[string]active{}, gates: map[string]*gate{}, held: map[string]string{}, following: map[string]bool{}, waits: map[string]string{}, waitingFor: map[string]string{}, captures: map[string]CaptureState{}, autoImports: map[string]AutoImportState{}, triageStarts: map[string][]time.Time{}, triageKept: map[string][]core.DemandSource{}, orderFields: map[string]string{}}
	e.noticeCtx, e.noticeCancel = context.WithCancel(context.Background())
	e.answerLocks, e.decidingNow = map[string]*sync.Mutex{}, map[string]int{}
	e.modelRuns = map[string]context.CancelFunc{}
	e.codeAsks = map[string]*codeAsk{}
	e.chatModelRuns, e.chatLives, e.chatWatchers = map[string]context.CancelFunc{}, map[string]*chatLive{}, map[chan struct{}]struct{}{}
	// The first look of the reconciler and of the alert come a while after the start: the stops just
	// recovered get their own round first.
	e.reconciled, e.healthLooked, e.reconcileSkip = time.Now(), time.Now(), map[int64]bool{}
	e.envWaits = map[string]string{}
	return e
}

// SetLimits changes the limits of simultaneous demands and VMs while the controller runs;
// the queue follows them from the next round on. Work in progress is never interrupted.
func (e *Engine) SetLimits(concurrent, vms int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.MaxConcurrent, e.MaxVMs = concurrent, vms
}

// Limits returns the limits in force and why demands wait for resources of the server
// (demand ID -> reason; empty when none does).
func (e *Engine) Limits() (concurrent, vms int, held map[string]string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	held = map[string]string{}
	for id, reason := range e.held {
		held[id] = reason
	}
	return e.MaxConcurrent, e.MaxVMs, held
}

// hold records that a demand waits for resources of the server: one event when the wait
// starts, and the current reason for the resources page. The caller holds mu.
func (e *Engine) hold(d core.Demand, err error) {
	reason := security.Redact(err.Error())
	if _, waiting := e.held[d.ID]; !waiting {
		e.Store.Event(d.ID, "waiting_resources", "Aguardando recursos do servidor: "+reason+". A demanda segue sozinha quando houver folga.")
	}
	e.held[d.ID] = reason
}

// Live returns the demands in execution (demand ID -> agent ID; empty agent while
// publishing) and the product checks running now with their latest output lines.
func (e *Engine) Live() (map[string]string, []LiveGate) {
	e.mu.Lock()
	defer e.mu.Unlock()
	demands := map[string]string{}
	for id, a := range e.active {
		if !a.triage && !a.coordination && !a.chat && !a.proof && !a.health && !a.quota && !a.arbitration {
			demands[id] = a.agent
		}
	}
	gates := []LiveGate{}
	for id, g := range e.gates {
		gates = append(gates, LiveGate{DemandID: id, RunID: g.runID, Name: g.name, Kind: g.kind, StartedAt: g.started.UTC().Format(time.RFC3339Nano), Lines: g.output.Lines()})
	}
	return demands, gates
}

func (e *Engine) setGate(demandID string, g *gate) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if g == nil {
		delete(e.gates, demandID)
	} else {
		e.gates[demandID] = g
	}
}
func Eligible(a core.Agent, d core.Demand, busy map[string]bool) bool {
	// An account whose credential was refused never comes back by itself (accounts.go).
	if !a.Enabled || a.CredentialID == "" || busy[a.ID] || a.Quarantine != nil {
		return false
	}
	if t, err := time.Parse(time.RFC3339Nano, a.CooldownUntil); err == nil && t.After(time.Now()) {
		return false
	}
	role := false
	for _, s := range a.Roles {
		if s == d.Stage {
			role = true
		}
	}
	if !role {
		return false
	}
	h := d.StageHarness[d.Stage]
	if h != "" && h != "random" && h != a.Harness {
		return false
	}
	switch d.Stage {
	case core.Development:
		return !core.Contains(d.Testers, a.ID) && !core.Contains(d.Reviewers, a.ID)
	case core.Testing:
		return !core.Contains(d.Authors, a.ID) && !core.Contains(d.Reviewers, a.ID)
	case core.Review:
		return !core.Contains(d.Authors, a.ID) && !core.Contains(d.Testers, a.ID)
	}
	return true
}
func Choose(agents []core.Agent, d core.Demand, busy map[string]bool) (core.Agent, bool) {
	return choose(agents, d, busy, nil)
}

// choose is Choose; prefer, when not nil, narrows the draw to the candidates it accepts, if any.
func choose(agents []core.Agent, d core.Demand, busy map[string]bool, prefer func(core.Agent) bool) (core.Agent, bool) {
	candidates := []core.Agent{}
	prior := map[core.Stage][]string{core.Development: d.Authors, core.Testing: d.Testers, core.Review: d.Reviewers}[d.Stage]
	if d.Stage == core.Analysis && d.Proposal != nil {
		// A proposal sent back by a human returns, preferably, to the analyst who wrote it.
		prior = []string{d.Proposal.AgentID}
	}
	if stageIn(d.RouteFresh, d.Stage) {
		// The route of the stage changed (ladder.go): the account that worked on it is not preferred
		// until the stage runs once on the new rung.
		prior = nil
	}
	preferred := []core.Agent{}
	for _, a := range agents {
		if Eligible(a, d, busy) && teamPossible(agents, d, a) {
			candidates = append(candidates, a)
			if core.Contains(prior, a.ID) {
				preferred = append(preferred, a)
			}
		}
	}
	if len(preferred) > 0 {
		candidates = preferred
	}
	if prefer != nil {
		narrowed := []core.Agent{}
		for _, a := range candidates {
			if prefer(a) {
				narrowed = append(narrowed, a)
			}
		}
		if len(narrowed) > 0 {
			candidates = narrowed
		}
	}
	groups := map[string][]core.Agent{}
	harnesses := []string{}
	for _, a := range candidates {
		if len(groups[a.Harness]) == 0 {
			harnesses = append(harnesses, a.Harness)
		}
		groups[a.Harness] = append(groups[a.Harness], a)
	}
	if len(harnesses) == 0 {
		return core.Agent{}, false
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(harnesses))))
	group := groups[harnesses[n.Int64()]]
	n, _ = rand.Int(rand.Reader, big.NewInt(int64(len(group))))
	return group[n.Int64()], true
}

// Keep a feasible assignment for all three independent roles before consuming an identity.
// Busy accounts may become free later; a temporary reservation does not consume a role.
func teamPossible(agents []core.Agent, d core.Demand, selected core.Agent) bool {
	if d.Stage == core.Analysis {
		return true
	}
	current := d.Stage
	switch current {
	case core.Development:
		d.Authors = append(append([]string{}, d.Authors...), selected.ID)
	case core.Testing:
		d.Testers = append(append([]string{}, d.Testers...), selected.ID)
	case core.Review:
		d.Reviewers = append(append([]string{}, d.Reviewers...), selected.ID)
	}
	stages := []core.Stage{core.Development, core.Testing, core.Review}
	if current == core.Testing {
		stages = stages[1:]
	} else if current == core.Review {
		stages = stages[2:]
	}
	if core.TestOnly(d) {
		// A test has one stage: no developer or reviewer has to stay possible.
		stages = []core.Stage{current}
	}
	used := map[string]bool{}
	var assign func(int) bool
	assign = func(index int) bool {
		if index == len(stages) {
			return true
		}
		stage := stages[index]
		options := agents
		if stage == current {
			options = []core.Agent{selected}
		}
		for _, a := range options {
			// Cooldowns are transient; preserve the eventual team while another account runs.
			a.CooldownUntil = ""
			task := d
			task.Stage = stage
			if used[a.ID] || !Eligible(a, task, nil) {
				continue
			}
			used[a.ID] = true
			if assign(index + 1) {
				return true
			}
			delete(used, a.ID)
		}
		return false
	}
	return assign(0)
}
func (e *Engine) Recover(ctx context.Context) error {
	if err := e.Store.RecoverRoomDecisions(); err != nil {
		return err
	}
	if err := e.Runner.Recover(ctx); err != nil {
		return err
	}
	// No run survives a restart: repository copies left by interrupted runs (or by runs
	// from before copies were discarded) only hold disk.
	if runs, err := os.ReadDir(filepath.Join(e.Root, "runs")); err == nil {
		for _, run := range runs {
			if run.IsDir() {
				discardCopies(filepath.Join(e.Root, "runs", run.Name()))
			}
		}
	}
	demands, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		return err
	}
	for _, d := range demands {
		if d.Status != "running" {
			continue
		}
		if d.Stage == core.Development {
			// The machine is gone and original secrets may no longer be available:
			// never promote its raw patch after a crash. Keep only validated work.
			os.RemoveAll(runner.ProgressDir(e.Root, d))
			os.Remove(filepath.Join(runner.RoleDir(e.Root, d.ID, core.RoleDev), "notas", "parcial.patch"))
			d.CheckpointResult = &core.CheckpointResult{Status: "unavailable", At: core.Now(), Detail: "Execução interrompida pelo reinício. Somente o último rascunho já validado, se houver, pode ser recuperado; o trabalho posterior pode ter sido perdido."}
		}
		if e.Git.PreparationStarted(d) {
			before, beforeTarget := d.CandidateSHA, d.TargetSHA
			var prepareErr error
			if core.TestOnly(d) {
				prepareErr = e.Git.PrepareTest(ctx, &d, "")
			} else {
				prepareErr = e.Git.Prepare(ctx, &d, "")
			}
			if prepareErr != nil {
				d.Status = "failed"
				d.Error = prepareErr.Error()
			} else {
				if (before != d.CandidateSHA || beforeTarget != d.TargetSHA) && d.Stage == core.Publish && !core.Manual(d) {
					// The integration reservation was already durable before Git.
					d.Stage = core.Development
					if core.TestOnly(d) {
						d.Stage = core.Testing
					}
					d.Feedback = []string{"Integração recuperada após reinício; valide novamente o candidato integral."}
				}
				d.Status = "queued"
				d.Error = ""
			}
		} else {
			d.Status = "queued"
		}
		d.UpdatedAt = core.Now()
		if err = e.Store.Put("demand", d.ID, d); err != nil {
			return err
		}
		message := "Execução interrompida recuperada; sessão anterior não será reutilizada."
		if role := core.RoleOf(d.Stage); role != "" && d.Bench != nil && d.Bench.Roles[role] != nil {
			message = "Execução interrompida recuperada; a próxima entrada do papel retoma a conversa dele, avisada da interrupção."
		}
		if d.Status == "failed" {
			message = "Recuperação recusada sem alterar o código: " + d.Error
		}
		e.Store.Event(d.ID, "recovery", message)
	}
	runs, err := store.List[core.Run](e.Store, "run")
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.Status == "running" {
			r.Status = "interrupted"
			if core.StageRun(r) {
				r.Lost = core.LostRestart
			}
			r.FinishedAt = core.Now()
			if err = e.Store.Put("run", r.ID, r); err != nil {
				return err
			}
		}
	}
	if err = e.recoverTriage(); err != nil {
		return err
	}
	// No coordination stays running across a restart (coordinator.go).
	if err = e.recoverCoordinations(); err != nil {
		return err
	}
	// Nor a proof of a preexisting problem (proof.go).
	if err = e.recoverProofs(); err != nil {
		return err
	}
	if err = e.recoverHealth(); err != nil {
		return err
	}
	// No turn of the chat stays running either (chat.go).
	if err = e.recoverChats(); err != nil {
		return err
	}
	// A derived event the restart cut is taken again (reevaluate.go).
	if err = e.recoverReevaluations(); err != nil {
		return err
	}
	// Copies of sources of consultation that no unfinished demand uses, and copies left half
	// made by the interruption.
	e.cleanSources()
	// The benches of the demands that ended or stayed idle, and credentials a run cut short left in
	// a conversation (bench.go).
	e.mu.Lock()
	e.benchSwept = time.Now()
	e.sweepBenches(e.benchSwept)
	e.mu.Unlock()
	return nil
}

// loopEvery is the round of the queue.
var loopEvery = 2 * time.Second

// Loop runs the rounds of the queue until ctx ends, or until a drain asked to end the controller is
// over (drain.go): then what still runs is interrupted, as when the controller stops.
func (e *Engine) Loop(parent context.Context) {
	ctx, end := context.WithCancel(parent)
	defer end()
	ticker := time.NewTicker(loopEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			e.shutdown()
			return
		case <-ticker.C:
			e.Tick(ctx)
			if e.drainOver() {
				end()
				e.shutdown()
				return
			}
		}
	}
}

// shutdown interrupts what runs and waits for it to save its state.
func (e *Engine) shutdown() {
	e.mu.Lock()
	for _, a := range e.active {
		a.cancel()
	}
	for _, cancel := range e.modelRuns {
		cancel()
	}
	// A restore a person asked would hold the shutdown for as long as its copy lasts: it is cancelled
	// (the copy leaves the data as they were; a swap already started ends).
	e.envClosing = true
	for _, cancel := range e.envOps {
		cancel()
	}
	e.mu.Unlock()
	e.wg.Wait()
	// Stages that ended may have sent notices: wait for them, briefly.
	e.stopNotices()
}

// stageRank orders the board from right to left: work closer to delivery first,
// demands nobody has taken yet last.
func stageRank(d core.Demand) int {
	if core.InBacklog(d) {
		return 0
	}
	switch d.Stage {
	case core.Analysis:
		return 1
	case core.Development:
		return 2
	case core.Testing:
		return 3
	case core.Review:
		return 4
	}
	return 5 // publish
}

// Before is the scheduling order: priority demands first, in any column; then
// from right to left on the board (finish what started before starting new
// work); then the highest score of the triage (a demand without one counts as
// zero); then the oldest demand.
func Before(a, b core.Demand) bool {
	if a.Priority != b.Priority {
		return a.Priority
	}
	if ra, rb := stageRank(a), stageRank(b); ra != rb {
		return ra > rb
	}
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if a.CreatedAt != b.CreatedAt {
		return a.CreatedAt < b.CreatedAt
	}
	return a.ID < b.ID
}

// Queue returns the demands waiting for an agent, in scheduling order. Paused
// demands are never in the queue.
func Queue(ds []core.Demand) []core.Demand {
	out := []core.Demand{}
	for _, d := range ds {
		if d.Status == "queued" || d.Status == "waiting_agent" {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return Before(out[i], out[j]) })
	return out
}

// Staffable reports whether the registered team could take the current stage if
// every account were free and out of cooldown. False means waiting will not help.
func Staffable(agents []core.Agent, d core.Demand) bool {
	if d.Stage == core.Publish {
		return true
	}
	team := make([]core.Agent, len(agents))
	for i, a := range agents {
		a.CooldownUntil = ""
		team[i] = a
	}
	for _, a := range team {
		if Eligible(a, d, nil) && teamPossible(team, d, a) {
			return true
		}
	}
	return false
}

// keepHuman copies the fields humans may change while a stage runs into the
// executor's copy of the demand before it is saved.
func keepHuman(d *core.Demand, current core.Demand) {
	d.Priority = current.Priority
	// The responsible person for the demand changes in the panel at any moment (questions.go).
	d.Owner = current.Owner
	// A linked demand cancelled while the stage ran gave the decision back to a human
	// (unlinkCancelled); a stage only sets the link of a demand that had none.
	if current.Link != nil {
		d.Link = current.Link
	}
	// The link of the PR to the card is written by the engine after the PR opens (writeback.go).
	if current.CardLink != nil && (d.CardLink == nil || d.CardLink.PRURL == current.CardLink.PRURL) {
		d.CardLink = current.CardLink
	}
	// And the refinement of the card, recorded by a human approval and written afterwards: a stage
	// never changes it (refine.go).
	d.CardRefinement = current.CardRefinement
	// The move of the card is recorded when the stage starts and written while it runs (decision 112,
	// cardmove.go): the saved one is the one that knows what was written.
	d.CardMove = current.CardMove
	// The human check written to the card after the delivery (unverifiable.go) is the write loop's.
	if current.CardCheck != nil && d.CardCheck != nil {
		d.CardCheck = current.CardCheck
	}
	// So are the notes of a give-up and of its reopening (giveup.go), and the report: a stage never
	// changes them.
	d.CardNotes, d.GivenUp = current.CardNotes, current.GivenUp
	// The origins of a follow-up card are written by the demands that declare its problem (decision 95,
	// separate.go), never by a stage of the card itself.
	d.FollowUp = current.FollowUp
}

func (e *Engine) Tick(ctx context.Context) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ds, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		slog.Error("fila", "erro", err)
		return
	}
	agents, err := store.List[core.Agent](e.Store, "agent")
	if err != nil {
		return
	}
	// The checks of the franchise of the accounts a person asked since the last round (quota.go).
	e.quotaTick(ctx)
	// A drain boots no VM to wait for the next demand (drain.go).
	if e.drain == nil {
		e.warm()
	}
	// The benches of the demands that ended or stayed idle (bench.go).
	e.benchTick(time.Now())
	// The environments of the demands out of the queue, ended or orphan (decision 101, demandenv.go).
	e.envTick(time.Now())
	// The demands stopped by a failure of the Praxis whose cause the controller checks (recovery.go).
	e.watchRecovery(ds, time.Now())
	queue := Queue(ds)
	// A demand that left the queue no longer waits for resources.
	for id := range e.held {
		waiting := false
		for _, d := range queue {
			waiting = waiting || d.ID == id
		}
		if !waiting {
			delete(e.held, id)
		}
	}
	for id := range e.envWaits {
		waiting := false
		for _, d := range queue {
			waiting = waiting || d.ID == id
		}
		if !waiting {
			e.envWaitEnd(id)
		}
	}
	// The records of the environments of the demands, read once in the round when needed.
	var envRecs []core.DemandEnv
	envRead := false
	envRecords := func() []core.DemandEnv {
		if !envRead {
			envRecs, _ = store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
			envRead = true
		}
		return envRecs
	}
	tickSettings := e.settings()
	// The waits for a shared resource are those of this round (resource.go).
	capacities := e.resourceRound(queue)
	for _, d := range queue {
		if d.ScopeHold && !core.Manual(d) {
			continue
		}
		// While the controller drains nothing starts, and what waits keeps its state (drain.go).
		if e.drain != nil {
			break
		}
		if _, ok := e.active[d.ID]; ok || len(e.active) >= e.MaxConcurrent {
			continue
		}
		// A stage whose environment did not pass the check starts again only at the moment of
		// the next one (environment.go).
		if environmentWaiting(d, time.Now()) {
			continue
		}
		// A re-entry after a failure of the platform starts only at its moment (decision 100, recovery.go).
		if recoveryWaiting(d, time.Now()) {
			continue
		}
		// A demand of origin waits for the open PR of its linked demand, or for a human whose
		// decision on it was undone (link.go).
		if e.linkQueue(ctx, d) {
			continue
		}
		var p core.Product
		if e.Store.Get("product", d.ProductID, &p) != nil || !p.Enabled {
			continue
		}
		busy := map[string]bool{}
		count, vms := 0, 0
		for _, a := range e.active {
			busy[a.agent] = true
			if a.product == d.ProductID && !a.arbitration {
				count++
			}
			if a.windows {
				vms++
			}
		}
		// The limit is the one registered now, not the one frozen in the demand: raising it
		// lets the demands already queued start.
		if count >= p.MaxConcurrent || (d.Product.Windows() && vms >= e.MaxVMs) {
			continue
		}
		// A stage over the capacity of a shared resource of its product waits here, before an agent
		// is drawn, and goes on by itself when a stage that holds the resource ends.
		limits := reservedResources(d.Product, p, d.Stage)
		uses := resourceKeys(limits)
		if e.resourceFull(d, uses, capacities) {
			continue
		}
		// The server keeps its reserve: a demand whose VM would have to boot over it waits
		// here, before an agent is drawn, and goes on by itself when there is room.
		if r, ok := e.Runner.(runner.Roomer); ok && d.Product.Windows() && d.Stage != core.Publish {
			if err := r.Room(d.ID, d.Product.VMImage); err != nil {
				e.hold(d, err)
				continue
			}
		}
		// A new environment of the demand over the ceiling of disk waits here too (demandenv.go).
		if e.envDiskHold(d, p, tickSettings, envRecords) {
			continue
		}
		var agent core.Agent
		// A demand of a product with an escalation route starts each authoring stage at its first rung
		// with an account (ladder.go).
		routed := startRoute(&d, p, agents)
		if d.Stage != core.Publish {
			var ok bool
			var wait *core.RoleAccountWait
			// The account of the role of the stage, when it can go on (decision 89, roleaccount.go).
			agent, ok, wait = e.chooseFor(agents, d, busy, time.Now())
			if wait != nil {
				waited := d.RoleWait != nil && d.Status == "waiting_agent"
				text := core.RoleAccountWaitText(*wait, time.Now())
				// Written when the wait starts or changes, not at every tick.
				if !waited || *d.RoleWait != *wait || d.Error != text {
					d.RoleWait = wait
					d.Status = "waiting_agent"
					d.Error = text
					d.UpdatedAt = core.Now()
					e.Store.Put("demand", d.ID, d)
				}
				if !waited {
					e.Store.Event(d.ID, "waiting", d.Error)
				}
				continue
			}
			roleWaited := d.RoleWait != nil
			d.RoleWait = nil
			if !ok {
				if d.Status != "waiting_agent" || roleWaited {
					d.Status = "waiting_agent"
					d.Error = "Aguardando conta disponível e independente para esta etapa."
					d.UpdatedAt = core.Now()
					e.Store.Put("demand", d.ID, d)
					if routed {
						e.Store.Event(d.ID, "route_started", routeStartedMessage(d))
					}
					e.Store.Event(d.ID, "waiting", d.Error)
				}
				continue
			}
		}
		// The database a plain request names (or the product's default) is selected before
		// the environment is captured, so the first run already has its profile; the demand
		// is persisted below, before the event (preselectDatabase).
		selected := e.preselectDatabase(p, &d)
		runCtx, cancel := context.WithCancel(e.captureDemandEnvironment(ctx, p, d))
		e.active[d.ID] = active{agent: agent.ID, product: d.ProductID, windows: d.Product.Windows(), resources: uses, resourceLimits: limits, cancel: cancel}
		delete(e.held, d.ID)
		delete(e.waits, d.ID)
		delete(e.waitingFor, d.ID)
		d.Status = "running"
		d.Error = ""
		d.UpdatedAt = core.Now()
		// Leaving the backlog happens here, under the same lock as EditBacklog:
		// the request handed to the agent is the one persisted now.
		if d.StartedAt == "" {
			d.StartedAt = d.UpdatedAt
		}
		switch d.Stage {
		case core.Development:
			d.Authors = core.Add(d.Authors, agent.ID)
		case core.Testing:
			d.Testers = core.Add(d.Testers, agent.ID)
		case core.Review:
			d.Reviewers = core.Add(d.Reviewers, agent.ID)
		}
		// The stage runs on its rung now: from the next run on, its account may be preferred again.
		d.RouteFresh = dropStage(d.RouteFresh, d.Stage)
		// The card of the demand goes to the place of the stage that starts (decision 112, cardmove.go).
		if d.Stage != core.Publish {
			e.wantCardMove(&d, string(d.Stage))
		}
		if err = e.Store.Put("demand", d.ID, d); err != nil {
			cancel()
			delete(e.active, d.ID)
			continue
		}
		if routed {
			e.Store.Event(d.ID, "route_started", routeStartedMessage(d))
		}
		if selected != "" {
			e.Store.Event(d.ID, "database_selected", selected)
		}
		if !probing(d) {
			// The check of the cause of a failure of the Praxis is no start of the stage until it passes
			// (settleRecovery): the stop goes on meanwhile.
			e.Store.Event(d.ID, "stage_started", string(d.Stage)+" · "+agent.Name)
		}
		e.wg.Add(1)
		go func(d core.Demand, a core.Agent) {
			defer e.wg.Done()
			defer cancel()
			// A demand that ended (PR/MR, cancellation) may leave copies of sources nobody uses;
			// they are removed after the engine lock is released (cleanSources takes it).
			finished := false
			defer func() {
				if finished {
					e.cleanSources()
				}
			}()
			// What the recovery of the demand waited for before the stage (decision 100, recovery.go).
			var pending *core.RecoveryWait
			if d.Recovery != nil && d.Recovery.Pending != nil {
				p := *d.Recovery.Pending
				pending = &p
			}
			probed, before := probing(d), budgetSnapshot(d.ExecutionBudget)
			err := e.Step(runCtx, &d, a)
			e.mu.Lock()
			defer e.mu.Unlock()
			// The refusal of the analysis is the one report of a give-up a stage writes (refusal.go).
			refusal := stageRefusal(d)
			var current core.Demand
			found := e.Store.Get("demand", d.ID, &current) == nil
			if found {
				keepHuman(&d, current)
			}
			if d.PRURL != "" {
				d.Status = "pr_open"
				d.Error = ""
				// The card goes to the place of the open PR/MR (decision 112, cardmove.go).
				e.wantCardMove(&d, core.CardAtPROpen)
			} else if found && (current.Status == "cancelled" || (current.Status == "paused" && d.Status != core.AwaitingApproval && d.Status != core.RuleBlocked && d.Status != core.LinkPending && d.Status != core.PreexistingPending && d.Status != core.UnverifiablePending && d.Status != core.PrerequisitesPending && refusal == nil)) {
				// A proposal, a business rule block, a linked demand, a preexisting problem or a criterion the platform cannot verify that reached a human keeps
				// waiting for one: that already holds the demand, and pausing it would only repeat the stage.
				// So does a refusal of the analysis: the demand ended, and a pause would only ask for it again.
				d.Status = current.Status
				d.Error = current.Error
			} else if err != nil && runCtx.Err() != nil {
				// The controller is stopping (a pause or a cancellation was handled above): the
				// stage did not fail. The demand stays as running and the next start queues it
				// again (Recover), as after an abrupt stop; no human is called.
			} else if err != nil && e.envDiskWait(&d, err) {
				// The new environment of the demand did not fit under the ceiling of disk: back to the
				// queue, which waits for room while the sweep frees it (demandenv.go).
			} else if err != nil && errors.Is(err, runner.ErrNoResources) {
				// The VM did not boot because the server was at its reserve (another one took
				// the room first): nothing failed. Back to the queue, which waits for room.
				d.Status = "queued"
				d.Error = ""
				e.hold(d, err)
			} else if err != nil && probed && e.probeFailed(&d, err, before) {
				// The cause of the failure of the Praxis did not pass: the demand is back at its stop,
				// quietly, until the next check (recovery.go).
			} else if err != nil && e.environmentDown(&d, err) {
				// The environment of the product did not pass its check: back in the queue, to
				// be checked again after a while (environment.go); the failed run keeps the error.
			} else if err != nil && !d.AutoRetry && e.retryHungVM(&d, err) {
				// Back in the queue for a new VM; the failed run keeps the error.
			} else if err != nil && e.accountFailure(&d, a, err) {
				// The account has no use left, or its credential was refused: the stage goes to
				// another account (accounts.go); the failed run keeps the error.
			} else if err != nil && !d.AutoRetry && e.retryInfra(&d, err) {
				// The harness died on the network or on the provider: once more, same commit.
			} else if err != nil && d.AutoRetry && e.recoverStage(&d, err, before) {
				// A failure with a known class: back in the queue after a wait, or stopped as a failure
				// of the Praxis for whoever administers (decision 100, recovery.go).
			} else if err != nil {
				d.Status = "failed"
				d.Error = security.Redact(err.Error())
				e.waitHuman(d, "error", d.Error)
			}
			if refusal != nil && err == nil {
				// The note of the card, its move, the event and the notice of the refusal (refusal.go).
				e.settleRefusal(&d, *refusal)
			}
			e.settleRecovery(&d, err, pending, probed)
			d.UpdatedAt = core.Now()
			if err := e.Store.Put("demand", d.ID, d); err != nil {
				slog.Error("persistência de demanda", "id", d.ID, "erro", err)
			}
			if benchEnded(d) && e.removeBench(&d, "demanda encerrada") {
				// The demand ended: its conversations and workspaces go with it (decision 89). The
				// folders go after the demand is saved, and only the bench is written then
				// (saveBench), so the removal never sits between reading the demand and saving it.
				if e.benchRemoved != nil {
					e.benchRemoved(d.ID)
				}
				if err := e.saveBench(d.ID, d.Bench, false); err != nil {
					slog.Error("persistência da bancada", "id", d.ID, "erro", err)
				}
			}
			// The machine kept for the demand serves its next stage; a demand that stopped
			// (a human, a failure, the PR) or only has to publish gives it back.
			// A re-entry that waits (decision 100) holds no VM either.
			if k, ok := e.Runner.(runner.Keeper); ok && (d.Stage == core.Publish || !core.Contains([]string{"queued", "running", "waiting_agent"}, d.Status) || recoveryWaiting(d, time.Now())) {
				k.Release(d.ID)
			}
			// The environment of a demand that left the queue stops, with its data (demandenv.go).
			e.envLeft(d)
			delete(e.active, d.ID)
			finished = len(d.Sources) > 0 && core.Finished(d)
		}(d, agent)
	}
	// While the controller drains, the boards are neither read nor written and no triage or proof
	// starts; the coordinations and the turns of the chat still close and release their notices, but
	// none starts (drain.go).
	draining := e.drain != nil
	// The cards of the boards: capture and, in a place no demand took, one triage (triage.go).
	if !draining {
		e.triageTick(ctx, agents)
		// The cards of the boards that become demands by themselves (decision 117, autoimport.go).
		e.autoImportTick(ctx)
	}
	// The derived events: an authorization, the level of trust or the registration of a product changed,
	// or an account came back (reevaluate.go). Before the reconciler: an account back makes it look now.
	if !draining {
		e.reevalTick(ctx)
	}
	// The stops that should have a coordination and have none, and the alert of the stops that wait
	// too long for one (health.go).
	if !draining {
		e.reconcileTick()
		e.alertTick()
	}
	// The coordinations of the stops, in a place left (coordinator.go).
	e.coordTick(ctx, agents)
	// The proofs of preexisting problems at the target commit, in a place left (proof.go).
	if !draining {
		e.proofTick(ctx)
		e.healthTick(ctx)
	}
	// The turns of the chat, in a place left (chat.go).
	e.chatTick(ctx, agents)
	// The notices of the triage, grouped by product (triagenotice.go).
	e.triageNoticeTick()
	// The state of the PRs/MRs of the demands that wait for their merge (decision 111, prwatch.go).
	// The checks run in the background: the card of a PR/MR found merged moves in a round after it.
	if !draining {
		e.prTick(ctx, ds)
	}
	// What is still to be written in the cards of the boards (writeback.go).
	if !draining {
		e.writeTick(ctx)
	}
	// The daily summary of the old stops (stale.go).
	e.staleTick(ds)
	// The ladders of the questions of the stops (questions.go).
	e.questionTick()
	// The summary of the morning on the devices (morning.go).
	e.morningTick()
	// The recurring causes that stopped happening close (recurring.go).
	e.recurringTick()
	// The moments of the deadlines of the waits for a person that came (waitdeadline.go). A give-up runs
	// in the background, out of the engine lock; never while the controller drains.
	if !draining {
		e.deadlineTick(ctx)
	}
}

// warm tells the executor which VM images the enabled products use: it may keep machines of
// them booted, waiting for the next demand.
func (e *Engine) warm() {
	k, ok := e.Runner.(runner.Keeper)
	if !ok {
		return
	}
	products, err := store.List[core.Product](e.Store, "product")
	if err != nil {
		return
	}
	images := []string{}
	for _, p := range products {
		if p.Enabled && p.Windows() && p.VMImage != "" {
			images = core.Add(images, p.VMImage)
		}
	}
	k.Warm(images)
}

// retryHungVM requeues a stage whose VM froze (runner.ErrVMHung), once per stage and cycle:
// a frozen VM is a failure of the infrastructure, not of the agent's work, so the stage starts
// again from the same commit on a new VM without counting a rework cycle. The failed runs
// are the record: a second freeze in the same stage and cycle fails the demand as any error.
func (e *Engine) retryHungVM(d *core.Demand, err error) bool {
	if d.ExecutionBudget.Exhausted() || !errors.Is(err, runner.ErrVMHung) {
		return false
	}
	runs, _ := e.Store.Runs(d.ID)
	hung := 0
	for _, r := range runs {
		if r.Stage == d.Stage && r.Iteration == d.Iteration && strings.HasPrefix(r.Error, runner.ErrVMHung.Error()) {
			hung++
		}
	}
	if hung != 1 {
		return false
	}
	d.Status = "queued"
	d.Error = ""
	reason, _, _ := strings.Cut(security.Redact(err.Error()), " (")
	e.Store.Event(d.ID, "vm_retry", fmt.Sprintf("%s: %s. Nova tentativa automática numa VM nova, sem contar ciclo.", d.Stage, reason))
	return true
}

func (e *Engine) Busy(agentID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, a := range e.active {
		if a.agent == agentID {
			return true
		}
	}
	return false
}

var ErrAgentBusy = errors.New("aguarde a execução desta conta terminar antes de editar")

// UpdateAgent serializes credential/configuration updates with scheduler reservations.
func (e *Engine) UpdateAgent(agentID string, update func() error) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, a := range e.active {
		if a.agent == agentID {
			return ErrAgentBusy
		}
	}
	return update()
}

// Control applies a human action to a demand. by is the authenticated access that
// acted; it is recorded in the demand events.
func (e *Engine) Control(id, action, by string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return err
	}
	if d.Status == "pr_open" {
		return errors.New("PR já criado; gerencie o aceite no provedor")
	}
	if d.Status == core.Merged {
		return errors.New("PR já concluído no provedor: a demanda está encerrada")
	}
	if d.Status == core.PRAbandoned {
		return errors.New("PR abandonado no provedor: reative-o lá e use “Conferir o PR agora”")
	}
	if d.Status == core.Closed {
		return errors.New("demanda concluída sem PR")
	}
	if d.Status == "cancelled" {
		return errors.New("demanda cancelada")
	}
	if d.Status == core.GivenUp && (action == "retry" || action == "pause") {
		return ErrGivenUpReopen
	}
	_, running := e.active[id]
	kind, message := "control", ""
	switch action {
	case "cancel":
		d.Status = "cancelled"
		d.Error = "Cancelada por " + by + "."
		message = d.Error
	case "pause":
		if !core.Contains([]string{"queued", "waiting_agent", "running"}, d.Status) {
			return errors.New("demanda não pode ser pausada neste estado")
		}
		d.Status = "paused"
		d.Error = "Pausada por " + by + "."
		message = d.Error
		// A person who pauses ends the wait for the environment: the release checks at once.
		d.EnvironmentWait = nil
	case "retry":
		if d.ScopeHold && !core.Manual(d) {
			return ErrScopeDecision
		}
		if err := budgetGuard(d); err != nil {
			return err
		}
		if running {
			return errors.New("aguarde o encerramento da execução atual")
		}
		if !core.Contains([]string{"failed", "paused", "waiting_agent"}, d.Status) && !recoveryWaiting(d, time.Now()) {
			return errors.New("demanda não pode ser retomada neste estado")
		}
		if core.CycleLimitReached(d) {
			return errors.New("limite de ciclos atingido: permita mais ciclos ou cancele a demanda")
		}
		// A failure of the Praxis tried again now, or a re-entry that waits brought forward (decision 100).
		retryNow(&d)
		message = "Retomada por " + by + "."
		if d.Status == "paused" {
			message = "Liberada por " + by + "."
		}
		d.Status = "queued"
		d.Error = ""
		d.EnvironmentWait = nil
	case "prioritize", "deprioritize":
		want := action == "prioritize"
		if d.Priority == want {
			return nil
		}
		d.Priority = want
		kind, message = "priority", "Prioridade removida por "+by+"."
		if want {
			message = "Prioridade definida por " + by + "."
		}
	default:
		return errors.New("ação inválida")
	}
	if a, ok := e.active[id]; ok && (action == "cancel" || action == "pause") {
		a.cancel()
	}
	if action == "cancel" || action == "pause" {
		for key, a := range e.active {
			if a.proof {
				var proof core.ProofDoc
				if e.Store.Get(core.ProofKind, key, &proof) == nil && proof.DemandID == id {
					a.cancel()
				}
			}
		}
	}
	// A demand that stops does not hold a machine while it waits.
	if k, ok := e.Runner.(runner.Keeper); ok && (action == "cancel" || action == "pause") {
		k.Release(id)
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", id, d); err != nil {
		return err
	}
	if err := e.Store.Event(id, kind, message); err != nil {
		return err
	}
	if action == "cancel" {
		// A linked demand cancelled before its PR gives the decision back to a human; the linked
		// demand of a cancelled origin goes on, and says so.
		e.unlinkCancelled(d, by)
		if d.Link != nil && d.Link.Decision != nil && d.Link.Decision.DemandID != "" && d.Link.Commit == "" {
			e.Store.Event(d.Link.Decision.DemandID, "link_cancelled", fmt.Sprintf("A demanda de origem “%s” foi cancelada por %s. Esta demanda continua; cancele-a também se a mudança não for mais necessária.", d.Title, by))
		}
		// The card in triage whose approval made this demand goes back to a human (reopen.go).
		e.reopenCard(d, by)
	}
	return nil
}

var ErrNotBacklog = errors.New("um agente já assumiu esta demanda; o pedido não pode mais ser alterado")

// EditBacklog changes the request of a demand nobody has taken yet. It holds the
// scheduler lock, so either the edit lands before an agent is reserved (and the
// agent receives the edited request) or it is refused.
func (e *Engine) EditBacklog(id, by string, edit func(*core.Demand) ([]string, error)) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok || !core.InBacklog(d) {
		return d, ErrNotBacklog
	}
	changed, err := edit(&d)
	if err != nil || len(changed) == 0 {
		return d, err
	}
	d.UpdatedAt = core.Now()
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "edited", "Pedido editado por "+by+": "+strings.Join(changed, ", ")+".")
}

var (
	ErrNoAttachment = errors.New("a demanda não tem anexo")
	// ErrAttachmentInUse refuses the removal while a stage executes: it received the
	// attachment, or is about to, and saves its own copy of the demand when it ends.
	ErrAttachmentInUse = errors.New("uma etapa está em execução com este anexo: pause a demanda ou aguarde a etapa terminar para removê-lo")
)

// RemoveAttachment drops the attachment of a demand, in the backlog or after it. In the
// backlog it is an edit of the request like any other. After an agent took the demand it
// is the only change the request accepts (material sent by mistake): the removal is
// recorded in the demand with its author, and the next stages do not receive the
// attachment. It answers the demand as it was before and as it was saved; the caller
// deletes the zip.
func (e *Engine) RemoveAttachment(id, by string) (old, d core.Demand, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err = e.Store.Get("demand", id, &d); err != nil {
		return d, d, err
	}
	old = d
	if d.Attachment == nil {
		return old, d, ErrNoAttachment
	}
	if _, ok := e.active[id]; ok {
		return old, d, ErrAttachmentInUse
	}
	name := d.Attachment.Name
	message := "Pedido editado por " + by + ": anexo removido (" + name + ")."
	d.Attachment = nil
	d.UpdatedAt = core.Now()
	if !core.InBacklog(old) {
		d.AttachmentRemoved = &core.AttachmentRemoval{Name: name, By: by, At: d.UpdatedAt}
		message = "Anexo removido por " + by + " depois do início da demanda (" + name + "): as próximas etapas não o recebem."
	}
	if err = e.Store.Put("demand", id, d); err != nil {
		return old, old, err
	}
	return old, d, e.Store.Event(id, "edited", message)
}

// MoreCycles lets a demand stopped by the cycle limit rework its pending findings
// for n more cycles. Only this demand's snapshot of the product changes.
func (e *Engine) MoreCycles(id string, n int, text, by string) (core.Demand, error) {
	return e.moreCycles(id, n, 0, text, "", by)
}

// ExtendCost is MoreCycles at the cost ceiling (decision 97): cycles and hours of execution more.
func (e *Engine) ExtendCost(id string, cycles, hours int, text, by string) (core.Demand, error) {
	return e.moreCycles(id, cycles, hours, text, "", by)
}

// moreCycles is MoreCycles with the strategy of the guidance (core.Strategies; empty: none), named in
// the event.
func (e *Engine) moreCycles(id string, n, hours int, text, strategy, by string) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, false)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if core.CostStopped(d) {
		// The cost ceiling (decision 97): cycles, hours or both.
		if _, ok := e.active[id]; ok {
			return d, errors.New("aguarde o encerramento da execução atual")
		}
		if err := e.extendCost(&d, n, hours, text, strategy, by); err != nil {
			return d, err
		}
		d.UpdatedAt = core.Now()
		return d, e.Store.Put("demand", id, d)
	}
	if hours != 0 {
		return d, errors.New("horas de execução só se ampliam numa demanda parada no teto de custo")
	}
	if n < 1 || n > 10 {
		return d, errors.New("informe de 1 a 10 ciclos adicionais")
	}
	if d.Status == core.GivenUp {
		return d, ErrGivenUpReopen
	}
	if _, ok := e.active[id]; ok || !core.CycleLimitReached(d) {
		return d, errors.New("a demanda não está parada por limite de ciclos")
	}
	if d.Impasse && text == "" {
		return d, errors.New("a demanda parou por impasse entre etapas: escreva a orientação que decide o impasse")
	}
	// An impasse spent no cycle: the limit only grows when it would not leave room for n more.
	if limit := d.Iteration + n; limit > d.Product.MaxIterations || d.CycleLimit {
		d.Product.MaxIterations = limit
	}
	d.CycleLimit, d.Impasse = false, false
	message := fmt.Sprintf("%s permitiu mais %d ciclo(s); limite desta demanda: %d.", by, n, d.Product.MaxIterations)
	if text != "" {
		// Every later stage receives the guidance (runner.HistorySection).
		d.HumanNotes = append(d.HumanNotes, core.HumanNote{By: by, At: core.Now(), Text: text})
		message += " Orientação" + strategyClause(strategy) + ": " + text
	}
	e.Store.Event(id, "cycles", message)
	e.restartDevelopment(&d)
	d.UpdatedAt = core.Now()
	return d, e.Store.Put("demand", id, d)
}

// ApplyLimits copies the time limits of the current product registration (stage and gates
// of the same name) to this demand's snapshot of the product; everything else in the
// snapshot stays as frozen at creation. A demand stopped by a failure is queued again,
// since a limit that ran out is the usual reason to ask for this.
func (e *Engine) ApplyLimits(id, by string) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok {
		return d, errors.New("aguarde o encerramento da execução atual")
	}
	if core.Finished(d) || d.Status == core.GivenUp {
		return d, errors.New("demanda encerrada")
	}
	var p core.Product
	if err := e.Store.Get("product", d.ProductID, &p); err != nil {
		return d, errors.New("produto não encontrado no cadastro")
	}
	beforeLimits := d
	changes := core.ApplyLimits(&d.Product, p)
	if len(changes) == 0 {
		return d, errors.New("os limites de tempo desta demanda já são os do cadastro")
	}
	if budgetConditionChanged(beforeLimits, d) {
		d.ExecutionBudget.Blocked = ""
	}
	message := by + " aplicou os limites de tempo do cadastro: " + strings.Join(changes, "; ") + "."
	if d.Status == "failed" && !d.ScopeHold && !core.CycleLimitReached(d) && !d.ExecutionBudget.Exhausted() {
		d.Status = "queued"
		d.Error = ""
		message += " Demanda retomada."
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "limits", message)
}

// waitHuman records that the demand now waits for a human: a proposal awaiting approval, a
// bug blocked because it changes a business rule (kind core.RuleBlocked), the cycle limit, a
// failure or an open PR/MR. Every such transition passes here, once, and sends its notice
// (notify.go) in the background: this may run under the engine lock or not.
func (e *Engine) waitHuman(d core.Demand, kind, message string) {
	id, _ := e.Store.EventID(d.ID, kind, message)
	e.stopped(d, kind, kind, message, id)
}

// stopped calls the people of a stop just recorded (event id, of kind eventKind). In a product with
// an owner the stop becomes a question with a ladder (questions.go), whose rung of the webhook
// sends the notice (noticeKind, reason). Otherwise, in shadow mode the stop gets a coordination
// (coordinator.go), which sends the notice when it ends, with the recommendation in it; without
// one the notice goes now. In any mode, the print of the cause of the stop goes to the ledger of the
// demand first (attempts.go), so the coordination reads which occurrence of its cause it is.
func (e *Engine) stopped(d core.Demand, eventKind, noticeKind, reason string, id int64) {
	e.recordStop(d, eventKind, reason, id)
	// The same cause in other demands of the product (recurring.go), and the deadline of the wait for a
	// person when the product has one (waitdeadline.go).
	e.recurringStop(d, id)
	e.deadlineStop(d, eventKind, id)
	if eventKind != "pr_open" && id != 0 && e.currentProduct(d).Owner != "" {
		e.coordinate(d, eventKind, "", reason, id)
		if e.ask(d, eventKind, noticeKind, reason, id) {
			return
		}
		// The question could not be saved: the stop is not left without a notice.
		e.notice(d, noticeKind, reason)
		return
	}
	if e.coordinate(d, eventKind, noticeKind, reason, id) {
		return
	}
	e.notice(d, noticeKind, reason)
}

var ErrNoProposal = errors.New("a demanda não tem proposta aguardando aprovação")

// pendingProposal loads a demand whose proposal waits for a human, under the engine lock.
func (e *Engine) pendingProposal(id string) (core.Demand, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok || d.Status != core.AwaitingApproval || d.Proposal == nil {
		return d, ErrNoProposal
	}
	return d, nil
}

// ApproveProposal records who approved the proposal of an improvement and sends the demand
// to development. From now on the proposal is part of the request.
// choices decide, in order, the preexisting problems the analysis declared (decision 35).
func (e *Engine) ApproveProposal(id, by string, choices []string) (core.Demand, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	d, err := e.pendingProposal(id)
	if err != nil {
		return d, err
	}
	if core.ContractWaiting(d) {
		// Under the contract (decision 99) the route answers its part; the demand waits for the rest.
		return e.contractParts(d, core.QuestionProposal, core.OptApprove, choices, "", by)
	}
	if err := e.validatePreexistingChoices(&d, choices); err != nil {
		return d, err
	}
	decided, err := core.DecidePreexisting(&d, choices, "", by)
	if err != nil {
		return d, err
	}
	d.Proposal.ApprovedBy, d.Proposal.ApprovedAt = by, core.Now()
	d.Stage, d.Status, d.Error = core.Development, "queued", ""
	d.UpdatedAt = d.Proposal.ApprovedAt
	// The approved proposal is the refinement of the card the demand came from (refine.go).
	refined := e.refineOnApproval(&d)
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	if decided != "" {
		e.Store.Event(id, "preexisting_decided", decided)
	}
	return d, e.Store.Event(id, "proposal_approved", "Proposta aprovada por "+by+"."+refined)
}

// ReturnProposal sends the proposal of an improvement back to the analysis with what was
// missing (ret: text and author; with images, their ID and list, already stored in
// core.ReturnImagesDir). visual asks for a visual proposal from the next analysis on, when the
// demand did not have one. It does not count a development cycle; the analyst who wrote the
// proposal is preferred (Choose).
func (e *Engine) ReturnProposal(id string, ret core.ProposalReturn, visual bool) (core.Demand, error) {
	text, err := core.CleanReturn(ret.Text)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	d, err := e.pendingProposal(id)
	if err != nil {
		return d, err
	}
	ret.Text, ret.At, ret.Visual = text, core.Now(), visual && !d.VisualProposal
	message := "Proposta devolvida por " + ret.By
	if len(ret.Images) > 0 {
		message += fmt.Sprintf(", com %d imagem(ns)", len(ret.Images))
	}
	if ret.Visual {
		d.VisualProposal = true
		message += ", pedindo proposta visual a partir da próxima rodada"
	}
	d.ProposalReturns = append(d.ProposalReturns, ret)
	if d.Contract != nil && d.Contract.State == core.ContractPending {
		// The analysis delivers a new contract with the new proposal (decision 99).
		d.Contract.State = core.ContractReturned
	}
	d.Status, d.Error = "queued", ""
	d.UpdatedAt = core.Now()
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "proposal_returned", message+": "+text)
}

var (
	ErrNoRuleBlock  = errors.New("a demanda não está bloqueada por mudança de regra de negócio")
	ErrKeepRequired = errors.New("informe se as alterações já feitas ficam (keep true, com o texto dizendo o que fica) ou se a demanda recomeça do zero (keep false)")
)

// stageLabels are the names of the stages in human events, as the panel shows them.
var stageLabels = map[core.Stage]string{core.Analysis: "análise de produto", core.Development: "desenvolvimento", core.Testing: "testes", core.Review: "homologação"}

// ruleAnswers are the answers of a business rule declaration in human events.
var ruleAnswers = map[string]string{core.RuleNo: "não muda", core.RuleYes: "muda", core.RuleUncertain: "dúvida"}

// ruleBlocked loads a bug blocked by a business rule declaration, under the engine lock.
func (e *Engine) ruleBlocked(id string) (core.Demand, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok || (d.Status != core.RuleBlocked && !core.ContractWaiting(d)) || d.RuleBlock == nil {
		return d, ErrNoRuleBlock
	}
	return d, nil
}

// blockRule holds a bug for a human: the analysis or the review declared that the fix changes
// a business rule, or was not sure.
func (e *Engine) blockRule(d *core.Demand, r core.Run, rule core.BusinessRule) {
	d.RuleBlock = &core.RuleDeclaration{BusinessRule: rule, Stage: d.Stage, RunID: r.ID, AgentID: r.AgentID, CreatedAt: core.Now()}
	d.Status, d.Error = core.RuleBlocked, ""
	e.waitHuman(*d, core.RuleBlocked, ruleMessage(*d))
}

// ruleMessage is the notice of the business rule block of a demand.
func ruleMessage(d core.Demand) string {
	rule := d.RuleBlock.BusinessRule
	return fmt.Sprintf("Bloqueada na %s: a correção muda regra de negócio (%s). %s", stageLabels[d.RuleBlock.Stage], ruleAnswers[rule.Changes], rule.Change)
}

// AcceptRule records that a human accepted the business rule change of a blocked bug, which
// goes on as a bug: from the analysis to development, from the review to the publication of
// the same reviewed commit (Push and Open still check TestedSHA and ReviewedSHA). text, optional,
// guides the next stages; it never redefines them.
// choices decide, in order, the preexisting problems the analysis declared (decision 35).
func (e *Engine) AcceptRule(id, text, by string, choices []string) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, false)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	d, err := e.ruleBlocked(id)
	if err != nil {
		return d, err
	}
	if core.ContractWaiting(d) {
		// Under the contract (decision 99) the route answers its part; the demand waits for the rest.
		return e.contractParts(d, core.QuestionRule, core.OptAccept, choices, text, by)
	}
	at := d.Stage
	switch at {
	case core.Analysis:
		d.Stage = core.Development
	case core.Review:
		if d.CandidateSHA == "" || d.TestedSHA != d.CandidateSHA || d.ReviewedSHA != d.CandidateSHA {
			return d, errors.New("o commit homologado não corresponde ao commit da demanda")
		}
		d.Stage = core.Publish
	default:
		return d, ErrNoRuleBlock
	}
	if err := e.validatePreexistingChoices(&d, choices); err != nil {
		return d, err
	}
	decided, err := core.DecidePreexisting(&d, choices, text, by)
	if err != nil {
		return d, err
	}
	d.RuleDecisions = append(d.RuleDecisions, core.RuleDecision{Action: core.RuleAccepted, Stage: at, Rule: d.RuleBlock.BusinessRule, By: by, At: core.Now(), Text: text})
	d.RuleBlock = nil
	d.Status, d.Error = "queued", ""
	d.UpdatedAt = core.Now()
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	if decided != "" {
		e.Store.Event(id, "preexisting_decided", decided)
	}
	message := fmt.Sprintf("Mudança de regra de negócio aceita por %s na %s.", by, stageLabels[at])
	if text != "" {
		message += " " + text
	}
	return d, e.Store.Event(id, "rule_accepted", message)
}

// ConvertRule turns a blocked bug into an improvement: the demand goes back to the analysis,
// which writes the proposal a human approves (phase 1), with the previous analysis, the
// declaration that blocked and the human text as its draft. Blocked in the review, keep says
// whether the changes already made stay on the branch (the analysis also receives their diff
// and text says what stays) or the branch goes back to its origin commit, with the cycle and
// the pending findings cleared.
func (e *Engine) ConvertRule(id string, keep *bool, text, by string) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, true)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	d, err := e.ruleBlocked(id)
	if err != nil {
		return d, err
	}
	at := d.Stage
	decision := core.RuleDecision{Action: core.RuleConverted, Stage: at, Rule: d.RuleBlock.BusinessRule, By: by, At: core.Now(), Text: text}
	message := fmt.Sprintf("Convertida em melhoria por %s, bloqueada na %s", by, stageLabels[at])
	switch at {
	case core.Analysis:
		// Nothing was developed: there is nothing to keep.
		message += "."
	case core.Review:
		if keep == nil {
			return d, ErrKeepRequired
		}
		if decision.Keep = *keep; decision.Keep {
			message += ", mantendo as alterações já feitas."
		} else {
			// Not tied to the request: a client that leaves must not cut the reset halfway.
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			err = e.Git.Restart(ctx, &d)
			cancel()
			if err != nil {
				return d, err
			}
			d.Iteration, d.CycleLimit, d.Impasse = 1, false, false
			message += ", descartando as alterações: a branch voltou ao commit de origem e a demanda recomeça do zero."
		}
	default:
		return d, ErrNoRuleBlock
	}
	d.RuleDecisions = append(d.RuleDecisions, decision)
	if d.Contract != nil && d.Contract.State == core.ContractPending {
		// The analysis of the improvement delivers a new contract (decision 99).
		d.Contract.State = core.ContractConverted
	}
	d.Kind, d.Stage, d.Status, d.Error = core.Improvement, core.Analysis, "queued", ""
	// Nothing was pushed yet: the branch takes the improvement's name (core.BranchName).
	d.NameBranch()
	d.RuleBlock, d.RuleFlag = nil, nil
	d.Proposal, d.ProposalReturns = nil, nil
	// The analysis of the improvement declares the preexisting problems again.
	d.Preexisting = nil
	d.Feedback = []string{}
	d.TestedSHA, d.ReviewedSHA = "", ""
	d.UpdatedAt = core.Now()
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "converted", message+" "+text)
}

// waivable reports whether a failed gate failed by its own command, which a waiver covers: a gate
// that did not finish (time limit, hung or lost VM, no resources, stopping controller) proved
// nothing and still fails, waived or not.
func waivable(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var limit *runner.LimitError
	return !errors.As(err, &limit) && operationalError(err) == "" && !errors.Is(err, runner.ErrNoResources)
}

// gateTimedOut reports whether a gate ended by its own time limit, with the stage still running.
func gateTimedOut(ctx context.Context, err error) bool {
	var limit *runner.LimitError
	return ctx.Err() == nil && errors.As(err, &limit)
}

// discardCopies removes the repository copies of one run (stage and gates). A failure only
// leaves disk in use: it is logged and the next start tries again (Recover).
func discardCopies(run string) {
	// The session of the agent (runner.SessionDir) holds its raw conversation: it serves only the
	// reopenings of this run (repair.go).
	for _, name := range []string{"workspace", "gates", "checkpoint-base", runner.SessionDir, filepath.Join("input", core.PrerequisiteSupplementsDir)} {
		if err := os.RemoveAll(filepath.Join(run, name)); err != nil {
			slog.Warn("cópia de trabalho não removida", "caminho", filepath.Join(run, name), "erro", err)
		}
	}
}

// Windows builds leave compiler output next to the sources. Untracked build output
// never enters a delivery, even when the product has no .gitignore for it.
// The evidence folder of the gates is never part of a delivery either.
func (e *Engine) snapshot(ctx context.Context, d *core.Demand, dest string) (string, error) {
	return e.snapshotKnown(ctx, d, dest, nil)
}

// snapshotKnown is snapshot with the times of the files the bench of the role kept (bench.go).
func (e *Engine) snapshotKnown(ctx context.Context, d *core.Demand, dest string, bench map[string]gitops.Stamp) (string, error) {
	if core.Prepared(*d) && !core.Manual(*d) && !core.TestOnly(*d) && (d.ChangeScope == nil || d.ChangeScope.CandidateSHA != d.CandidateSHA || d.ChangeScope.TargetSHA != d.TargetSHA) {
		var err error
		d.ChangeScope, err = e.Git.Scope(ctx, *d)
		if err != nil {
			return "", err
		}
	}
	// The synthetic parent exposes the whole proposed PR, including inherited
	// content. Repository guidance still uses the trusted TargetSHA separately.
	base := d.TargetSHA
	if s := d.ChangeScope; s != nil && s.CandidateSHA == d.CandidateSHA && s.TargetSHA == d.TargetSHA {
		base = s.FinalBaseSHA
	}
	if base == "" {
		base = d.BaseSHA
	}
	// A machine kept for the demand already has most of the files: they keep its times.
	known := bench
	if k, ok := e.Runner.(runner.Keeper); ok && known == nil {
		known = k.Stamps(d.ID)
	}
	sha, err := gitops.Snapshot(ctx, d.Workspace, base, d.CandidateSHA, dest, known)
	if err == nil {
		patterns := []string{core.EvidenceDir + "/"}
		if d.Product.Windows() {
			patterns = append(patterns, gitops.WindowsBuildOutput...)
		}
		err = gitops.Exclude(dest, patterns)
	}
	return sha, err
}

// keepEvidence moves the files a gate left in PRAXIS_EVIDENCE to the run's artifacts and puts
// the evidence summary in the gate output when the tool did not print it already.
func keepEvidence(cr *core.CheckResult, gateDir, output string, index int) error {
	files, summary, err := runner.CollectEvidence(gateDir, output, index, cr.Name)
	cr.Artifacts = files
	summary = strings.ReplaceAll(summary, "\r", "")
	if summary != "" && !strings.Contains(strings.ReplaceAll(cr.Output, "\r", ""), summary) {
		cr.Output += "\n--- resumo das evidências ---\n" + summary
	}
	if err != nil {
		cr.Output += "\nEvidências da verificação não recolhidas: " + err.Error()
	}
	return err
}

func (e *Engine) rework(d *core.Demand, feedback []string) {
	d.Feedback = feedback
	d.TestedSHA = ""
	d.ReviewedSHA = ""
	if core.TestOnly(*d) {
		// Nothing is developed in a test: the person fixes the branch and resumes (testkind.go).
		e.reproveTest(d, feedback)
		return
	}
	if core.Manual(*d) {
		// A human chose this route (Move): a failed test or review does not start development
		// on its own. The human guides and resumes, closes or cancels.
		d.Status = "failed"
		d.Error = fmt.Sprintf("Reprovada na etapa de %s (rota escolhida por um humano, sem desenvolvimento automático). %s", stageLabels[d.Stage], strings.Join(feedback, "; "))
		e.waitHuman(*d, "error", d.Error)
		return
	}
	if costOn(*d) {
		// The cost ceiling (decision 97, cost.go) in place of the limit of cycles of the product.
		e.costRework(d, feedback)
		return
	}
	if d.Iteration >= d.Product.MaxIterations {
		d.Status = "failed"
		d.CycleLimit = true
		d.Error = "Limite de ciclos atingido. " + strings.Join(feedback, "; ")
		e.waitHuman(*d, "cycle_limit", d.Error)
		return
	}
	e.restartDevelopment(d)
}

// conflictFeedback is what development receives for a merge with the target that left conflict
// markers in files (merged: the merge has just been made).
func conflictFeedback(target string, files []string, merged bool) string {
	head := "A entrega ainda tem marcadores de conflito com a branch de destino"
	if merged {
		head = "A branch de destino (" + target + ") avançou e o merge com ela teve conflito"
	}
	return head + " em: " + strings.Join(files, ", ") + ". O controlador gravou o merge com os marcadores de conflito nesses arquivos (linhas <<<<<<<, ======= e >>>>>>>; o lado HEAD é o desta demanda). Resolva cada conflito preservando o que a branch de destino trouxe e o que esta demanda muda, sem deixar marcador, confira que o resto do merge continua íntegro e valide de novo as verificações afetadas."
}

// impasse stops a demand whose tester or reviewer saw that one more cycle would not settle
// its request (runner.HistorySection): a human decides, with a guidance text, and the demand
// goes back to development (MoreCycles). No cycle is spent.
func (e *Engine) impasse(d *core.Demand, conflict string, feedback []string) {
	d.Feedback = feedback
	d.TestedSHA, d.ReviewedSHA = "", ""
	d.Status, d.Impasse = "failed", true
	d.Error = "Impasse entre etapas. " + conflict
	id, _ := e.Store.EventID(d.ID, "impasse", fmt.Sprintf("A etapa de %s parou a demanda sem gastar ciclo: %s", stageLabels[d.Stage], conflict))
	e.stopped(*d, "impasse", "cycle_limit", d.Error, id)
}

// restartDevelopment sends the demand back to development with d.Feedback.
func (e *Engine) restartDevelopment(d *core.Demand) {
	feedback := d.Feedback
	d.Iteration++
	d.Stage = core.Development
	d.Status = "queued"
	d.Error = ""
	e.Store.Event(d.ID, "rework", fmt.Sprintf("Ciclo %d: %s", d.Iteration, strings.Join(feedback, "; ")))
}

// earlier compares two core.Now() instants as times: RFC3339Nano drops trailing zeros, so the
// strings do not always sort.
func earlier(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339Nano, a)
	tb, errB := time.Parse(time.RFC3339Nano, b)
	if errA != nil || errB != nil {
		return a < b
	}
	return ta.Before(tb)
}

// stageMinute is the unit of the product's stage limit; tests shorten it.
var stageMinute = time.Minute

func (e *Engine) Step(parent context.Context, d *core.Demand, a core.Agent) (stepErr error) {
	// The rule of what returns the demand (decision 92), as the settings say at this step: the
	// prompt, the inputs, the judgment of the report and the PR follow it.
	d.Convergence = e.settings().ConvergenceOn() && core.ConvergenceApplies(*d)
	// The official checks once per commit (decision 93, commitchecks.go), as the settings say at this step.
	d.CommitChecks = e.settings().CommitChecksOn() && core.CommitChecksApply(*d)
	// The evidence book (decision 94, book.go), as the settings say at this step.
	d.EvidenceBook, d.Book = e.settings().EvidenceBookOn() && core.EvidenceBookApply(*d), nil
	// A problem older than the demand found after the analysis, treated without a person (decision 95,
	// separate.go), as the settings say at this step.
	d.Separate = e.settings().SeparateOn() && core.SeparateApplies(*d)
	d.BaseCompare = d.Separate && core.BaselineRoundCapability(d.Product) == ""
	// The cost ceiling (decision 97, cost.go) and the arbitration of a finding (decision 98,
	// arbitration.go), as the settings say at this step.
	d.CostCeiling = e.settings().CostCeilingOn() && core.CostApplies(*d)
	d.Arbitrate = e.settings().ArbitrationOn() && d.Convergence && core.CostApplies(*d)
	// The contract of the analysis (decision 99, contract.go), as the settings say at this step: in
	// the analysis, and after it only for a demand whose analysis delivered one (a demand in course
	// keeps the rules of before).
	d.ContractRule = e.settings().ContractOn() && core.ContractApplies(*d) && (d.Stage == core.Analysis || d.Contract != nil && d.Contract.State == core.ContractAnswered)
	// The re-entry after a failure of the platform (decision 100, recovery.go), as the settings say at this step.
	d.AutoRetry = e.settings().AutoRetryOn() && core.RecoveryApplies(*d)
	if e.costBeforeStage(d) {
		// Its hours reached the ceiling: a person extends it or ends the demand.
		return nil
	}
	// Only the typed human reconference can reopen an unmet prerequisite.
	if core.PrerequisitesOpen(*d) && d.Prerequisites.State != "checking" && !(core.Manual(*d) && d.Stage == core.Publish) {
		d.Status = core.PrerequisitesPending
		return nil
	}
	if _, captured := parent.Value(reservedEnvironmentKey{}).(reservedEnvironment); !captured {
		// A direct call (the scheduler captures in Tick): the same selection before the
		// capture, under the scheduler lock, persisted before its event.
		e.mu.Lock()
		p := e.currentProduct(*d)
		if selected := e.preselectDatabase(p, d); selected != "" {
			if err := e.Store.Put("demand", d.ID, d); err != nil {
				e.mu.Unlock()
				return err
			}
			e.Store.Event(d.ID, "database_selected", selected)
		}
		parent = e.captureDemandEnvironment(parent, p, *d)
		e.mu.Unlock()
	}
	if err := e.reserveAttempt(d); err != nil {
		return err
	}
	originStage := d.Stage
	defer func() {
		// A stage that did not start (no room for its VM, the environment of the product down)
		// spent no attempt.
		var down *runner.EnvironmentError
		var envConfig *envConfigError
		if errors.Is(stepErr, runner.ErrNoResources) || errors.As(stepErr, &down) || errors.As(stepErr, &envConfig) {
			d.ExecutionBudget.Attempts--
		}
		if stepErr != nil && parent.Err() == nil && !errors.Is(stepErr, runner.ErrNoResources) {
			if reason := operationalError(stepErr); reason != "" {
				recordOperational(d, reason, "")
			}
		}
	}()
	ctx, budget, cancel := runner.WithPhaseBudget(parent, d.Product, stageMinute)
	defer cancel()
	// stopExtended ends the context a partial delivery goes on in (decision 85). It is deferred
	// here, before everything that closes the run, so that the run is closed with that context
	// still alive: closed first, every such stage would end as a cancelled one.
	stopExtended := func() {}
	defer func() { stopExtended() }()
	ctx, closeRecovery := runner.WithRecoveryWindow(ctx)
	defer closeRecovery()
	recovering := false
	// arbitrating: the stage returned the demand and its finding went to the arbiter (decision 98),
	// whose time is its own: the time limit of the stage that ends meanwhile is not the stage's.
	arbitrating := false
	var beforeRecovery core.PhaseTimes
	// A stage that outlived its limit says so, whatever was running when the time ended
	// (a gate, a copy, a git command). A cancelled or paused run is not a time limit.
	timedOut := func(err error) error {
		if recovering || arbitrating {
			return err
		}
		if parent.Err() != nil {
			return err
		}
		if ctx.Err() != nil {
			d.Stage = originStage
			d.TestedSHA, d.ReviewedSHA = "", ""
			if err == nil {
				err = ctx.Err()
			}
			return runner.BudgetError(ctx, err)
		}
		return runner.BudgetError(ctx, err)
	}
	defer func() { stepErr = timedOut(stepErr) }()
	if d.Stage != core.Publish {
		if !Eligible(a, *d, nil) {
			return errors.New("agente inelegível ou sem independência para esta etapa")
		}
		switch d.Stage {
		case core.Development:
			d.Authors = core.Add(d.Authors, a.ID)
		case core.Testing:
			d.Testers = core.Add(d.Testers, a.ID)
		case core.Review:
			d.Reviewers = core.Add(d.Reviewers, a.ID)
		}
	}
	if len(d.Product.Checks) == 0 {
		return errors.New("produto sem verificações obrigatórias")
	}
	token, err := e.Vault.Get(d.Product.CredentialID)
	if err != nil {
		return err
	}
	fresh := !core.Prepared(*d)
	previousCandidate, previousTarget := d.CandidateSHA, d.TargetSHA
	{
		if !e.Git.PreparationStarted(*d) {
			// Leaving the backlog: the sources of consultation the demand receives (wantedSources:
			// the "always" ones and the ones the request mentions) are frozen with the base, from
			// the current registration of each source product. A source that cannot be resolved
			// stops here, before the worktree exists, so the retry resolves them again.
			if d.Sources, err = e.resolveSources(ctx, wantedSources(*d)); err != nil {
				return err
			}
			if len(d.Sources) > 0 {
				e.Store.Event(d.ID, "sources_frozen", "Fontes de consulta congeladas: "+sourcesList(d.Sources)+".")
			}
		}
		if core.TestOnly(*d) {
			// A test starts at the head of the branch a person developed the card on (testkind.go).
			err = e.Git.PrepareTest(ctx, d, token)
		} else {
			err = e.Git.Prepare(ctx, d, token)
		}
		if err != nil {
			return err
		}
		e.mu.Lock()
		var current core.Demand
		err = e.Store.Get("demand", d.ID, &current)
		if err == nil && (current.Status == "cancelled" || current.Status == "paused") {
			err = context.Canceled
		}
		if err == nil {
			keepHuman(d, current)
			err = e.Store.Put("demand", d.ID, d)
		}
		e.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if previousCandidate != "" && (previousCandidate != d.CandidateSHA || previousTarget != d.TargetSHA) && d.Stage == core.Publish && !core.Manual(*d) {
		if core.TestOnly(*d) {
			d.Stage, d.Status, d.Error = core.Testing, "queued", ""
			return nil
		}
		e.integrate(d, []string{"Uma integração já gravada foi recuperada após reinício; valide novamente o candidato."}, true)
		return nil
	}
	if !core.TestOnly(*d) && !core.Manual(*d) {
		d.ChangeScope, err = e.Git.Scope(ctx, *d)
		if err != nil {
			return err
		}
	}
	if (d.Stage == core.Review || d.Stage == core.Publish) && !core.Manual(*d) {
		if err := e.validateInputPublication(d); err != nil {
			return nil
		}
	}
	if core.TestOnly(*d) {
		// The branch of the person is read again, and an approved test ends here (testkind.go).
		if done, err := e.testStep(ctx, d, token, fresh); done || err != nil {
			return err
		}
	}
	if d.Stage == core.Publish && core.Manual(*d) {
		return e.close(ctx, d, token)
	}
	if d.Stage == core.Review {
		e.mu.Lock()
		err = e.validateDecisionPublication(d)
		e.mu.Unlock()
		if err != nil {
			invalidateDecisionValidation(d)
			return err
		}
	}
	if d.Stage == core.Testing || d.Stage == core.Review || d.Stage == core.Publish {
		// A merge with the target committed with conflicts (MergeTarget) is resolved by
		// development: nothing with the markers is tested, reviewed or published.
		base := d.TargetSHA
		if base == "" {
			base = d.BaseSHA
		}
		files, err := gitops.ConflictMarkers(ctx, d.Workspace, base, d.CandidateSHA)
		if err != nil {
			return err
		}
		if len(files) > 0 {
			recordConflict(d, d.TargetSHA, files)
			e.Store.Event(d.ID, "target_conflict", fmt.Sprintf("A entrega ainda tem marcadores de conflito com a branch de destino em %s; a etapa de %s não roda.", strings.Join(files, ", "), stageLabels[d.Stage]))
			e.integrate(d, []string{conflictFeedback(d.Product.TargetBranch, files, false)})
			return nil
		}
	}
	if d.Stage == core.Publish {
		target, err := e.Git.Target(ctx, *d, token)
		if err != nil {
			return err
		}
		_, targetMissing := gitops.Run(ctx, d.Workspace, "", "", nil, "merge-base", "--is-ancestor", target, d.CandidateSHA)
		if target != d.TargetSHA || targetMissing != nil {
			if err = e.reserveTargetIntegration(d); err != nil {
				if d.AutoRetry && errors.Is(err, ErrExecutionBudget) && d.ExecutionBudget.Blocked == "integration" {
					// The limit of integrations is cost (decision 100): the stop says what conflicts, and with what.
					d.Status, d.Error = "failed", core.IntegrationStopText(*d, target)
					e.waitHuman(*d, "error", d.Error)
					return nil
				}
				return err
			}
			conflicts, err := e.Git.MergeTarget(ctx, d, target)
			if err != nil {
				return err
			}
			if len(conflicts) > 0 {
				recordConflict(d, target, conflicts)
				e.Store.Event(d.ID, "target_conflict", fmt.Sprintf("A branch de destino avançou para %.12s e o merge teve conflito em %s; gravado com os marcadores, a demanda volta ao desenvolvimento.", target, strings.Join(conflicts, ", ")))
				e.integrate(d, []string{conflictFeedback(d.Product.TargetBranch, conflicts, true)}, true)
				return nil
			}
			e.integrate(d, []string{"A branch de destino avançou; revise a integração e valide novamente."}, true)
			return nil
		}
		if !core.ScopeAccepted(*d) {
			d.ScopeHold, d.Status = true, "failed"
			d.Error = "O PR inclui conteúdo herdado da origem ou de autoria desconhecida. Uma pessoa com permissão de decidir deve confirmar este escopo e estes commits no painel."
			e.waitHuman(*d, "error", d.Error)
			return nil
		}
		d.ScopeHold = false
		err = func() error {
			barrier := e.decisionBarrier(d.ProductID)
			barrier.RLock()
			defer barrier.RUnlock()
			if err := e.validateInputPublication(d); err != nil {
				return err
			}
			if err := e.validateDecisionPublication(d); err != nil {
				invalidateDecisionValidation(d)
				return err
			}
			if err := e.Git.Push(ctx, *d, token); err != nil {
				return err
			}
			// Push can take long enough for a bounded decision to expire.
			if err := e.validateDecisionPublication(d); err != nil {
				invalidateDecisionValidation(d)
				return err
			}
			runs, err := e.Store.Runs(d.ID)
			if err != nil {
				return err
			}
			if bookOn(*d) {
				// The proofs of each criterion go to the PR/MR (decision 94, forge/book.go).
				d.Book = e.publishedBook(*d, runs)
			}
			d.PRURL, err = e.Publisher.Open(ctx, *d, runs, token)
			return err
		}()
		if err != nil {
			if errors.Is(err, errPrerequisiteInputsChanged) {
				return nil
			}
			return err
		}
		d.Status = "pr_open"
		// The link of the PR to the card the demand came from is written later (writeback.go):
		// the PR never waits for it nor fails because of it.
		d.CardLink = cardLinkFor(*d)
		os.RemoveAll(filepath.Join(e.Root, "progress", d.ID))
		if core.HumanCheck(*d) {
			// Criteria accepted without verification (unverifiable.go): the PR/MR is open as always,
			// and its notice says it needs a human check.
			e.Store.Event(d.ID, "pr_open", d.PRURL)
			e.humanCheck(d, "PR/MR "+d.PRURL)
			return nil
		}
		e.waitHuman(*d, "pr_open", d.PRURL)
		return nil
	}
	r := core.Run{ID: core.ID(), DemandID: d.ID, Stage: d.Stage, AgentID: a.ID, Harness: a.Harness, Iteration: d.Iteration, Status: "running", InputSHA: d.CandidateSHA, StartedAt: core.Now(), Checks: []core.CheckResult{}}
	var gateReuse *gateRoundReuse
	// The escalation route may set the model of the stage over the account's (ladder.go).
	r.Model = stageModel(*d, a)
	if err = e.Store.Put("run", r.ID, r); err != nil {
		return err
	}
	defer func() {
		r.FinishedAt = core.Now()
		incomplete := stepErr != nil
		for _, c := range r.Checks {
			incomplete = incomplete || c.TimedOut || (c.Failure != nil && c.Failure.Reason == "infrastructure")
		}
		if recovering {
			r.Times = beforeRecovery
			r.Times.Interrupted = incomplete
		} else {
			r.Times = budget.Times(incomplete)
		}
		if stepErr = timedOut(stepErr); stepErr != nil {
			r.Status = "failed"
			r.Error = security.Redact(stepErr.Error())
			// Why the stage gave no result, from the kind of its error (flow.go, decision 88).
			r.Lost = lostOf(stepErr, r, parent.Err() != nil)
		}
		persistErr := e.Store.Put("run", r.ID, r)
		if persistErr != nil && stepErr == nil {
			stepErr = persistErr
		}
		e.healthFailure(*d, r)
		if persistErr == nil {
			e.mu.Lock()
			e.observeIncidentRun(*d, r)
			e.mu.Unlock()
		}
		if stepErr == nil && ctx.Err() == nil {
			if why := e.saveGateReuse(*d, r, gateReuse); why != "" && r.GateReuse != nil {
				r.GateReuse.Reason = why
				_ = e.Store.Put("run", r.ID, r)
			}
		}
	}()
	workspace := filepath.Join(e.Root, "runs", r.ID, "workspace")
	// The session and the bench of the role of the stage (decisions 89 and 90, bench.go): nil when
	// the stage has no role or the sessions per role are off.
	set := e.settings()
	br := e.openBench(d, a, &r, set)
	// The copies of the repository (stage and gates) serve only while the run lasts: what
	// was delivered is in the demand's worktree, and logs, inputs and evidence stay. The workspace
	// of the stage goes back to the bench of its role, in a container.
	defer func() {
		e.keepWorkspace(d, br, workspace, set)
		discardCopies(filepath.Join(e.Root, "runs", r.ID))
	}()
	// A VM keeps the workspace of the demand while it is the same VM; a new one receives the bench
	// of the demand (decision 91), whose files keep the times the VM before gave them.
	keeper, _ := e.Runner.(runner.Keeper)
	vmKept := br != nil && !br.container && keeper != nil && keeper.Stamps(d.ID) != nil
	stamps := br.stamps()
	if br != nil && !br.container && !vmKept {
		stamps = br.vmStamps()
	}
	baseline, err := e.snapshotKnown(ctx, d, workspace, stamps)
	if err != nil {
		return err
	}
	br.restore(ctx, *d, workspace)
	if br != nil && !br.container {
		ctx = runner.WithVMBench(ctx)
		br.warm, br.benchWhy = false, br.vmCold(*d)
		switch {
		case vmKept:
			br.warm, br.benchWhy = true, core.BenchVMKept
		case br.vmSeedable():
			// What the runner says after the job replaces this (closeBench).
			br.warm, br.benchWhy = true, core.BenchVMRestored
		}
	}
	// The latest approved analysis: the plan of development; for the review of a bug, only its
	// business rule declaration; for the analysis of a converted bug, the analysis made before
	// the conversion, as the draft of the proposal.
	var analysis *core.Report
	conversion := d.Conversion()
	drafting := d.Stage == core.Analysis && conversion != nil && !d.Approved()
	// Every stage receives what the others already did (runner.HistorySection).
	history, err := e.Store.Runs(d.ID)
	if err != nil {
		return err
	}
	if d.Stage == core.Development || (d.Stage == core.Review && d.Kind == core.Bug) || drafting {
		for _, old := range history {
			if old.Stage == core.Analysis && old.Status == "passed" && (!drafting || earlier(old.StartedAt, conversion.At)) {
				analysis = old.Report
				break
			}
		}
	}
	var diff []byte
	if runner.DiffDelivered(*d, d.Stage) {
		diff, err = e.Git.ReviewDiff(ctx, *d)
		if err != nil {
			return err
		}
	}
	credential, err := e.Vault.Get(a.CredentialID)
	if err != nil {
		return err
	}
	guidance, err := e.guidance(ctx, d)
	if err != nil {
		return err
	}
	r.Guidance = guidance.Guidance()
	e.Store.Put("run", r.ID, r)
	env, err := e.executionEnvironment(ctx, d)
	if err != nil {
		if d.DatabaseSelection != nil {
			r.Status = "blocked"
			e.holdPrerequisites(d, r, []core.PrerequisiteItem{databaseItem(d.DatabaseSelection.Reference, "Usar a base indicada na demanda.", "cadastro da base: "+err.Error(), d.DatabaseSelection.ProfileID, core.CauseVault)})
			return nil
		}
		return err
	}
	if captured, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment); ok {
		b := captured.binding
		r.InputBinding = &b
	}
	// The sources go to the four stages; the gates receive only the ones of compilation.
	sources, err := e.sourceCopies(ctx, d)
	if err != nil {
		return err
	}
	// The environment of data of the demand (decision 101, demandenv.go), before the agent: created from
	// the reference of the product or found as the stages before left it. The stage and its checks join
	// its network and receive its variables, which replace the ones of the product with the same name.
	use, err := e.prepareEnv(ctx, *d, &r)
	if err != nil {
		return err
	}
	if use != nil {
		defer use.release()
		env = use.override(env)
		ctx = use.attach(ctx)
		e.envAutoDecision(d, &r)
		// The screen of the demand shows what the stage did with the environment while it runs.
		e.Store.Put("run", r.ID, r)
	}
	// The stage and, in testing, the gates receive the test environment and the sources of
	// compilation through the context.
	ctx = runner.WithBuildSources(runner.WithTestEnv(ctx, env), sources)
	// The working notes of this stage outlive the run: an interrupted stage continues from them.
	progress := runner.ProgressDir(e.Root, *d)
	if br != nil {
		// The notes of the role outlive the stage: every entry of the role reads and extends them.
		progress = br.notes
	}
	if err = runner.PrepareProgress(progress, append(security.CredentialValues(credential), env.Values()...)); err != nil {
		return err
	}
	var checkpointBase *gitops.CheckpointBase
	if d.Stage == core.Development {
		private := filepath.Join(e.Root, "runs", r.ID, "checkpoint-base")
		defer os.RemoveAll(private)
		checkpointBase, err = gitops.NewCheckpointBase(ctx, workspace, private)
		if err != nil {
			return err
		}
		e.restoreCheckpoint(ctx, d, &r, checkpointBase, workspace, append(security.CredentialValues(credential), env.Values()...))
	}
	if d.Stage == core.Analysis && d.Triage == nil {
		// A demand approved in the triage before the context was frozen in it gets it from its card.
		d.Triage = e.triageOrigin(*d)
	}
	decisions, err := e.PreexistingDecisions(d.ID)
	if err != nil {
		return err
	}
	if d.Stage == core.Testing && d.CommitChecks {
		// A commit without a result of its checks (a round after development that did not end, a
		// demand in course when decision 93 came) gets one before the tester (commitchecks.go).
		if done, err := e.testingStartChecks(ctx, d, &r, env, decisions); done || err != nil {
			return err
		}
	}
	progressText := runner.ProgressSection(*d, d.Stage)
	if br != nil {
		progressText = runner.RoleProgressSection(*d, d.Stage)
	}
	// The result of the checks of the commit the stage works on (decision 93): a section and a file.
	checksIn := e.commitChecksInput(*d, &r, env, history)
	// The open follow-up cards of the product, for the stage to cite the one of a problem it
	// declares (decision 95, 20/12/2026): a file and a sentence, only when there are some.
	followUps := e.openFollowUps(*d)
	d.OpenFollowUps = len(followUps)
	// The evidence book as it stands for the commit of the stage (decision 94, book.go), before the
	// prompt: the stages work by it.
	if bookOn(*d) {
		// Development receives the checks only to compare the outputs of a check that failed whole
		// on both sides: they are of the commit that came back, never of the one it will deliver.
		bookChecks := checksIn
		if d.Stage == core.Development {
			bookChecks = nil
		}
		state := e.refreshBook(ctx, *d, bookChecks)
		d.Book = &state
	}
	d.TriageDossier = nil
	if d.Stage == core.Analysis {
		d.TriageDossier = e.triageDossier(*d)
	}
	sections := []runner.Section{{Name: runner.BaseSection, Text: runner.Prompt(*d, d.Stage, analysis)}, {Name: "preexisting", Text: runner.PreexistingSection(*d, d.Stage)}, {Name: "decisions", Text: runner.PreexistingDecisionsSection(*d, decisions)}, {Name: "unverifiable", Text: runner.UnverifiableSection(*d, d.Stage)}, {Name: "history", Text: runner.HistorySection(*d, d.Stage, history)}, {Name: "progress", Text: progressText}, {Name: "guidance", Text: runner.GuidanceSection(*d, d.Stage, guidance, env.Names())}, {Name: "sources", Text: runner.SourcesSection(*d, d.Stage, sources, e.optionalSources(*d))}}
	if captured, ok := ctx.Value(reservedEnvironmentKey{}).(reservedEnvironment); ok {
		sections = append(sections, runner.Section{Name: "prerequisites", Text: runner.PrerequisiteSection(*d, captured.profiles, captured.privacy.OutsideDatabases)})
		// The web tools of the harness, by the privacy section of the product (decision 109): only
		// Claude Code receives them (deploy/adapter.mjs), so only its prompt has the rule.
		if captured.privacy.WebSearch && a.Harness == "claude" {
			sections = append(sections, runner.Section{Name: "web", Text: runner.WebSearchSection})
		}
	}
	// The analysis of a product that turned the refusal on may say the request is out of the reach of
	// the platform (decision 117, refusal.go): the option is the one registered now, and the guidance
	// in words is the file of the repository at the commit of the stage.
	refusing := d.Stage == core.Analysis && e.currentProduct(*d).Refusing()
	if refusing {
		sections = append(sections, runner.Section{Name: "reach", Text: runner.ReachSection(d.Stage, guidance.Reach)})
	}
	if text := runner.CommitChecksSection(*d, d.Stage, checksIn); text != "" {
		sections = append(sections, runner.Section{Name: "commitchecks", Text: text})
	}
	// The evidence book: a section and a file; the prompt of return of a role gives only what changed
	// in it since its last entry.
	if d.Book != nil {
		sections = append(sections, runner.Section{Name: runner.BookSectionName, Text: runner.BookSection(*d, d.Stage)})
	}
	// The problems older than the demand already treated separately and the reservations of its
	// criteria (decision 95, separate.go).
	if text := runner.SeparatedSection(*d, d.Stage); text != "" {
		sections = append(sections, runner.Section{Name: "separated", Text: text})
	}
	// The contract of the analysis and what development assumed after it (decision 99, contract.go).
	if d.Stage != core.Analysis {
		if text := core.ContractSection(*d); text != "" {
			sections = append(sections, runner.Section{Name: "contract", Text: text})
		}
		if text := core.PremisesSection(*d, d.Stage); text != "" {
			sections = append(sections, runner.Section{Name: "premises", Text: text})
		}
	}
	// A re-entry after the time limit of the stage continues from where it stopped (decision 100, recovery.go).
	if text := retrySection(*d); text != "" {
		sections = append(sections, runner.Section{Name: "retry", Text: text})
	}
	// The environment of the demand is its alone (decision 101; the whole section with its tool is of part 5c).
	if use != nil {
		sections = append(sections, runner.Section{Name: "environment", Text: core.EnvSection(use.spec, use.resetAt, use.resetBy)})
	}
	recovery := ""
	if checkpointBase != nil && r.CheckpointResult != nil {
		recovery = r.CheckpointResult.Detail
	}
	// A role that goes on with its conversation receives the prompt of return; the whole prompt is
	// what its adapter falls back to (bench.go).
	prompt, promptFull, returnPatch := e.prompts(ctx, br, *d, d.Stage, analysis, sections, history, recovery)
	r.Session = br.runSession()
	runAgent := a.ForRole(r.Stage)
	if r.Model != "" {
		runAgent.Model = r.Model
	}
	req := runner.Request{Demand: *d, Run: r, Agent: runAgent, Credential: credential, Workspace: workspace, Prompt: prompt, Patch: diff, Attachment: core.AttachmentPath(e.Root, *d), Config: guidance, Progress: progress, Sources: sources}
	req.RequirePrerequisites = true
	req.Refusal = refusing
	req.CommitChecks = runner.CommitChecksFile(*d, d.Stage, checksIn)
	req.Book = runner.BookFile(*d, d.Stage)
	req.FollowUps = openFollowUpsFile(followUps)
	br.request(&req)
	req.PromptFull, req.ReturnPatch = promptFull, returnPatch
	// The check of the environment of the product, as registered now (environment.go).
	if reserved, ok := parent.Value(reservedEnvironmentKey{}).(reservedEnvironment); ok {
		req.EnvironmentCheck, req.EnvironmentCheckSeconds = reserved.check, reserved.checkSeconds
		req.WebSearch = reserved.privacy.WebSearch
	}
	req.Supplements = map[string]string{}
	for _, s := range d.Supplements {
		file := core.PrerequisiteSupplementPath(e.Root, d.ID, s)
		if _, checkErr := e.inspectedZip(file, s.Attachment); checkErr != nil {
			r.Status = "blocked"
			e.holdPrerequisites(d, r, []core.PrerequisiteItem{prerequisiteItem("file", s.Attachment.Name, "Receber o material complementar íntegro.", checkErr.Error(), "")})
			return nil
		}
		req.Supplements[s.Attachment.ID] = file
	}
	req.Demand.HumanNotes = core.HumanNotesForStage(d.HumanNotes, r.Stage, time.Now())
	req.Screens = e.proposalScreens(*d)
	if len(d.ProposalReturns) > 0 {
		req.Returns = core.ReturnImagesDir(e.Root, d.ID)
	}
	if _, managed := e.Runner.(interface{ ManagesPhases() }); !managed {
		runner.SetPhase(ctx, "agent")
	}
	checkpointNeeded := checkpointBase != nil
	checkpointPatchOnly := false
	var refreshed string
	// rotated: credentials the harness renewed and then renewed again in a reopening (repair.go).
	var rotated []string
	defer func() {
		// Do not leave the harness's raw patch (possibly containing a secret) in
		// durable notes. Only the controller's validated artifact survives.
		if _, e := os.Lstat(progress); e == nil {
			secrets := append(append(append(security.CredentialValues(credential), security.CredentialValues(refreshed)...), rotated...), env.Values()...)
			if e := runner.PrepareProgress(progress, secrets); e != nil {
				os.RemoveAll(progress)
			}
		}
	}()
	if checkpointNeeded {
		original := *d
		defer func() {
			if checkpointNeeded && d.CandidateSHA == original.CandidateSHA {
				// Freeze the result and the host measurements before the separate
				// recovery window. Its time cannot turn blocked/invalid into timeout.
				stepErr = timedOut(stepErr)
				beforeRecovery = budget.Times(stepErr != nil)
				recovering = true
				cancel()
				started := time.Now()
				secrets := append(append(append(security.CredentialValues(credential), security.CredentialValues(refreshed)...), rotated...), env.Values()...)
				e.captureCheckpoint(ctx, d, &r, original, checkpointBase, workspace, progress, secrets, checkpointPatchOnly)
				beforeRecovery.RecoveryMS += time.Since(started).Milliseconds()
			}
		}()
	}
	res, err := e.Runner.Execute(ctx, req)
	refreshed = res.RefreshedCredential
	// The environment of the product did not pass its check and no agent started: the error is
	// of the environment, not of the account nor of the work, and the demand waits for the next
	// check (environment.go). Any other end means the check passed, or there is none.
	var down *runner.EnvironmentError
	if errors.As(err, &down) {
		// The check failed in the machine of the stage: with an environment of the demand, the
		// controller repairs it before any wait, and the stage starts again at once (decision 102).
		if use != nil && !down.Service && !down.AfterChecks && e.envRepairAfterCheck(ctx, *d, &r, use, env) {
			e.envAutoDecision(d, &r)
			return &envRepairedError{err}
		}
		return err
	}
	d.EnvironmentWait = nil
	// The time of the agent ended: its session is reopened for the report of what it had
	// proved, and the stage goes on with it in a context alive again (decision 85, repair.go).
	// timeLimit is the end the stage keeps when that report is a stop with nothing to decide.
	var timeLimit error
	if extended, stop, partial, partialErr, ok := e.partialDelivery(ctx, parent, d, &r, req, err); ok {
		stopExtended = stop
		timeLimit = &agentError{runner.BudgetError(ctx, err)}
		if res.RefreshedCredential != "" && partial.RefreshedCredential == "" {
			partial.RefreshedCredential = res.RefreshedCredential
		}
		ctx, res, err = extended, partial, partialErr
		refreshed = res.RefreshedCredential
	}
	// A report the controller cannot accept for its form is corrected by the agent in the
	// session of the stage, instead of costing the stage (decision 84, repair.go).
	res, err, rotated = e.repairReport(ctx, d, &r, a, req, res, err, func(res runner.Result, err error) string {
		values := append(append(security.CredentialValues(credential), security.CredentialValues(res.RefreshedCredential)...), rotated...)
		// Every refusal of the independent checks at once (adjustment of the form of the report, 4a1).
		list, more := e.reportRefusals(ctx, *d, r.ID, res, err, workspace, baseline, values, env)
		if !more {
			return list.text()
		}
		// A problem older than the demand that does not stop the stage (decision 95, separate.go).
		sep := e.separation(ctx, *d, r.ID, res.Report, workspace, baseline, timeLimit != nil)
		list.add(sep.refusal)
		// An approval that does not prove each criterion (decision 94, book.go); it depends on the
		// reservations of the declaration above, so it waits for that one to be accepted.
		if sep.refusal == "" {
			if _, err := e.judgeBook(ctx, sep.reserving(*d), r.ID, res.Report, workspace, baseline, history); err != nil {
				list.add(err.Error())
			}
		}
		// The contract of the analysis (decision 99, contract.go): its form, and the questions once.
		if err := contractReportError(*d, res.Report); err != nil {
			list.add(err.Error())
		}
		list.add(contractRefusal(*d, res.Report, r.Repairs))
		return list.text()
	})
	checkpointPatchOnly = res.CheckpointPatchOnly
	refreshed = res.RefreshedCredential
	// The conversation of the role, after its last process: no credential, masked like the log, and
	// the entry counted (bench.go).
	e.closeBench(d, br, &r, res, err == nil, append(append(append(security.CredentialValues(credential), security.CredentialValues(refreshed)...), rotated...), env.Values()...))
	runner.EndAgent(ctx)
	runner.SetPhase(ctx, "collection")
	if err == nil && ctx.Err() != nil {
		err = runner.BudgetError(ctx, ctx.Err())
	}
	if res.RefreshedCredential != "" {
		if _, saveErr := e.Vault.Put(a.CredentialID, res.RefreshedCredential); saveErr != nil {
			return saveErr
		}
	}
	if err != nil {
		// Only this error says something of the account: its credential, its use left (accounts.go).
		return &agentError{err}
	}
	stops := res.Report.Preexisting
	if separateOn(*d) {
		// Under decision 95 only an item of an official check stops a stage.
		stops, _ = core.SplitPreexisting(stops)
	}
	if timeLimit != nil && res.Report.Verdict == "blocked" && len(stops) == 0 && len(res.Report.Unverifiable) == 0 {
		// The partial report says the agent did not finish, with nothing for a person to
		// decide: the stage ends by its time limit, as it would without the report, and the
		// report stays on record for whoever continues.
		r.Report = &res.Report
		r.Partial.Result = "kept"
		e.Store.Event(d.ID, "partial_delivery", fmt.Sprintf("%s: o agente entregou o parecer parcial (%s). A etapa termina pelo limite de tempo, com o parecer registrado na rodada.", r.Stage, firstLine(res.Report.Summary)))
		return timeLimit
	}
	// A finding of a problem older than the demand waits for no person under decision 95: separated.
	var separatedFindings []string
	if separateOn(*d) {
		res.Report.FindingDetails, separatedFindings = core.SeparateFindings(res.Report.FindingDetails)
		var kept []string
		d.FindingsLedger, kept = core.SeparateFindings(d.FindingsLedger)
		for _, id := range kept {
			separatedFindings = core.Add(separatedFindings, id)
		}
	}
	missingPrerequisites, selectedDatabase := e.evaluatePrerequisites(ctx, *d, &r, res.Report)
	prerequisiteHold := len(missingPrerequisites) > 0 || selectedDatabase != nil
	if !prerequisiteHold && d.Stage == core.Analysis && res.Report.Verdict == "blocked" && len(res.Report.Preexisting) > 0 {
		// An analysis that stopped only for problems older than the demand, with everything an
		// approval needs, goes on as approved: the problems wait for a human (decision 35).
		passed := res.Report
		passed.Verdict = "passed"
		if core.ValidateReport(d.Kind, d.Stage, passed) == nil {
			res.Report.Verdict = "passed"
			e.Store.Event(d.ID, "preexisting", "A análise parou por problema preexistente, mas entregou o parecer completo: segue como aprovada e o problema vai para decisão humana.")
		}
	}
	var decisionRound *core.Run
	if d.Stage == core.Review && d.DecisionValidationRunID != "" {
		var observed core.Run
		if err = e.Store.Get("run", d.DecisionValidationRunID, &observed); err != nil {
			return err
		}
		if err = e.validateDecisionRound(d, &observed); err != nil {
			invalidateDecisionValidation(d)
			return err
		}
		decisionRound = &observed
	}
	if err = e.validateReportDecisions(*d, d.Stage, res.Report, decisionRound, d.Stage == core.Development || d.Stage == core.Testing); err != nil {
		if d.Stage == core.Review && decisionRound != nil {
			invalidateDecisionValidation(d)
		}
		return err
	}
	if err = contractReportError(*d, res.Report); err != nil {
		return runner.Refused(err)
	}
	// Only a finding with a ground returns the demand; the rest becomes an observation (decision 92).
	judged, convergence, err := e.judge(ctx, *d, res.Report, r.ID)
	r.Convergence = convergence
	if err != nil {
		return runner.Refused(err)
	}
	res.Report = judged
	ledger, err := core.ConsolidateFindingsKeep(d.FindingsLedger, res.Report, d.Stage, convergenceRule(*d), keptConfirmations(*d))
	if err != nil {
		return err
	}
	e.convergenceEvent(*d, d.Stage, res.Report, convergence)
	// A problem older than the demand that does not stop the stage (decision 95, separate.go): only
	// the items of the official checks go on to decision 35.
	sep := e.separation(ctx, *d, r.ID, res.Report, workspace, baseline, timeLimit != nil)
	if sep.refusal != "" {
		return runner.Refused(errors.New(sep.refusal))
	}
	// Each criterion proved, by the book, a check of the commit or the entry itself (decision 94).
	book, err := e.judgeBook(ctx, sep.reserving(*d), r.ID, res.Report, workspace, baseline, history)
	if err != nil {
		return runner.Refused(err)
	}
	// Preexisting problems are declared by an approved analysis, or by a later stage that stops
	// only for them (decision 35). Under decision 95, only the items of the official checks.
	declared := res.Report
	if separateOn(*d) {
		declared.Preexisting = withoutRule(sep.gate)
	}
	held := d.Stage != core.Analysis && res.Report.Verdict == "blocked" && len(declared.Preexisting) > 0
	if !held && (d.Stage != core.Analysis || res.Report.Verdict != "passed") {
		res.Report.Preexisting = nil
		// The run keeps what the stage declared under the rule.
		for _, it := range sep.items {
			res.Report.Preexisting = append(res.Report.Preexisting, it.Preexisting)
		}
	} else if err = core.ValidatePreexisting(declared.Preexisting, d.Product.Checks); err != nil {
		return errors.New("parecer inválido: " + err.Error())
	} else if !separateOn(*d) {
		declared = res.Report
	}
	// Criteria the platform cannot verify (unverifiable.go): a blocked report that declares them, or
	// a passed one that lists one no decision accepted, holds the demand for a decision on the new
	// ones. A passed report whose items were all accepted goes on, and the gates decide as always.
	var unverifiable []core.Unverifiable
	if !held && core.DeclaresUnverifiable(d.Stage) && (res.Report.Verdict == "blocked" || res.Report.Verdict == "passed") {
		unverifiable = core.NotAccepted(*d, res.Report.Unverifiable)
	}
	// A linked demand is declared only by an approved analysis (decision 31, phase 5), once per
	// demand: a later declaration is recorded and ignored.
	if d.Stage != core.Analysis || res.Report.Verdict != "passed" {
		res.Report.LinkedDemand = nil
	}
	var link *core.DemandLink
	if l := res.Report.LinkedDemand; l != nil && d.Link != nil {
		e.Store.Event(d.ID, "link_ignored", fmt.Sprintf("A análise declarou de novo mudança em outro produto (@%s: %s); a declaração anterior, no produto %s, continua valendo.", l.Source, l.Title, d.Link.ProductName))
	} else if l != nil {
		target, err := e.linkProduct(*d, l.Source)
		if err != nil {
			return err
		}
		link = &core.DemandLink{LinkRequest: *l, ProductID: target.ID, ProductName: target.Name, RunID: r.ID, AgentID: a.ID, DeclaredAt: core.Now()}
		link.Source = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(l.Source), "@"))
	}
	r.Report = &res.Report
	r.Status = res.Report.Verdict
	if d.Stage == core.Development && res.Report.Verdict == "blocked" && !held && len(unverifiable) == 0 && !prerequisiteHold {
		// Ordinary blocked development has no canonical delivery. Recovery uses
		// the private pre-run Git base, never the .git returned by the harness.
		return unfinished("agente não conseguiu comprovar a entrega: " + res.Report.Summary)
	}
	patch, files, err := gitops.Changes(ctx, workspace, baseline)
	if err != nil {
		return err
	}
	values := append(append(security.CredentialValues(credential), security.CredentialValues(res.RefreshedCredential)...), rotated...)
	for _, value := range values {
		if len(value) > 12 && strings.Contains(string(patch), value) {
			return errors.New("a entrega contém uma credencial de execução; alteração recusada")
		}
	}
	if err = envInPatch(patch, env); err != nil {
		return err
	}
	if d.Stage == core.Analysis || d.Stage == core.Review {
		if len(files) > 0 {
			return errors.New("etapa de leitura alterou o código; parecer recusado")
		}
	}
	if refusing && res.Report.OutOfReach != nil {
		// The analysis refused the request as out of the reach of the platform (decision 117,
		// refusal.go): the demand ends here, and nothing else of the report holds it.
		r.Status = "blocked"
		e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
		e.refuse(d, r, a, *res.Report.OutOfReach)
		return nil
	}
	if d.Stage == core.Testing {
		for _, f := range files {
			if !core.TestPath(d.Product.TestPatterns, f) {
				return fmt.Errorf("testador alterou arquivo fora dos padrões de teste: %s", f)
			}
		}
	}
	if prerequisiteHold {
		if (d.Stage == core.Development || d.Stage == core.Testing) && len(files) > 0 {
			if err = e.Git.Apply(ctx, d, patch, fmt.Sprintf("%s: trabalho preservado enquanto aguarda pré-requisitos", d.Stage)); err != nil {
				return err
			}
			r.OutputSHA = d.CandidateSHA
		}
		r.Status = "blocked"
		if len(missingPrerequisites) > 0 {
			e.holdEvaluated(d, r, missingPrerequisites)
			return nil
		}
		message := "Base autorizada selecionada: " + selectedDatabase.ProfileID + ". A etapa será executada novamente com esse ambiente antes de qualquer aprovação."
		if previous := d.DatabaseSelection; previous.Automatic() {
			message = "A etapa pediu a base " + selectedDatabase.Reference + " (perfil " + selectedDatabase.ProfileID + ") no lugar da selecionada automaticamente antes da execução (" + previous.Reference + "). A etapa será executada novamente com esse ambiente antes de qualquer aprovação; outra troca depende de uma pessoa."
		}
		d.DatabaseSelection = selectedDatabase
		d.TestedSHA, d.ReviewedSHA, d.DecisionValidationRunID = "", "", ""
		d.Status, d.Error = "queued", ""
		if d.Stage == core.Review {
			d.Stage = core.Testing
		}
		if k, ok := e.Runner.(runner.Keeper); ok {
			k.Release(d.ID)
		}
		e.Store.Event(d.ID, "database_selected", message)
		return nil
	}
	if core.PrerequisitesOpen(*d) && res.Report.Verdict != "blocked" {
		d.Prerequisites.State = "resolved"
		d.Prerequisites.ResolvedAt = core.Now()
		d.Prerequisites.Revision++
		e.Store.Event(d.ID, "prerequisites_checked", "A etapa conferiu os pré-requisitos no ambiente e nos arquivos recebidos; as verificações e decisões restantes continuam obrigatórias.")
	}
	// What the rule decided without a person (decision 95, separate.go): the problems older than the
	// demand and their cards, the reservations of the criteria, the findings separated; with no
	// criterion provable here, the stop for lack of access.
	if err = e.applySeparation(d, &r, a, sep, res.Report.Verdict, book.Covered, separatedFindings, append(values, env.Values()...)); err != nil {
		return err
	}
	if held {
		// The stage stopped only for problems older than the demand: a human ignores or resolves
		// each one. Development keeps its code, and the demand waits before the testing.
		if d.Stage == core.Development && len(files) > 0 {
			if err = e.Git.Apply(ctx, d, patch, fmt.Sprintf("%s: %s (ciclo %d)", d.Stage, d.Title, d.Iteration)); err != nil {
				return err
			}
			r.OutputSHA = d.CandidateSHA
		}
		e.declarePreexisting(d, r, a, declared)
		return nil
	}
	if len(unverifiable) > 0 {
		// A person accepts or insists on each new criterion; the stage that declared runs again.
		// Development keeps its code meanwhile.
		if d.Stage == core.Development && len(files) > 0 {
			if err = e.Git.Apply(ctx, d, patch, fmt.Sprintf("%s: %s (ciclo %d)", d.Stage, d.Title, d.Iteration)); err != nil {
				return err
			}
			r.OutputSHA = d.CandidateSHA
		}
		r.Status = "blocked"
		if e.contractUnverifiable(d, r, a, unverifiable) {
			// Under the contract (decision 99): a reservation, and the stage again, without a person.
			return nil
		}
		e.declareUnverifiable(d, r, a, unverifiable, res.Report)
		return nil
	}
	if res.Report.Verdict == "blocked" && d.Stage == core.Analysis && d.Kind == core.Bug {
		// The analysis of a bug that stops asks for a human decision, not for a retry: the fix
		// changes (or may change) a business rule, the acceptance criteria contradict each
		// other or cannot be proved, or the repository guidance excludes this kind of request.
		rule := res.Report.BusinessRule
		if !rule.Complete() || !rule.Blocks() {
			// A stop without the declaration: the summary is what the human has to decide on.
			rule = &core.BusinessRule{Changes: core.RuleUncertain, CurrentRule: "Não declarada pela análise.", Source: "Parecer da análise de produto.", Change: res.Report.Summary}
			res.Report.BusinessRule = rule
		}
		r.Status, r.OutputSHA = "passed", d.CandidateSHA
		e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
		if contractOn(*d) {
			// One stop for the whole contract (decision 99): the rule is one of its questions.
			_, err := e.holdContract(d, &r, a, res.Report, rule, nil, core.QuestionRefusals(*d, res.Report.Questions), append(values, env.Values()...))
			return err
		}
		e.blockRule(d, r, *rule)
		return nil
	}
	if res.Report.Verdict == "blocked" && d.Stage == core.Analysis {
		return unfinished("a análise não seguiu com o pedido: " + res.Report.Summary)
	}
	if res.Report.Verdict == "blocked" {
		return unfinished("agente não conseguiu comprovar a entrega: " + res.Report.Summary)
	}
	if d.Stage == core.Development || d.Stage == core.Testing {
		message := fmt.Sprintf("%s: %s (ciclo %d)", d.Stage, d.Title, d.Iteration)
		if core.TestOnly(*d) {
			// This commit goes onto the branch of the person (finishTest): it says what it is.
			message = testCommitMessage(*d)
		}
		if err = e.Git.Apply(ctx, d, patch, message); err != nil {
			return err
		}
	}
	checkpointNeeded = false
	if checkpointBase != nil {
		d.Checkpoint = nil
	}
	if br != nil {
		// The notes of the role stay for its next entry; the draft of the work is delivered.
		os.Remove(filepath.Join(progress, "parcial.patch"))
	} else {
		os.RemoveAll(progress)
	}
	r.OutputSHA = d.CandidateSHA
	d.FindingsLedger = ledger
	e.recordBook(*d, &r, res.Report, book, bookRequired(*d, history), append(values, env.Values()...))
	for i := range d.FindingsLedger {
		for _, current := range res.Report.FindingDetails {
			if current.ID == d.FindingsLedger[i].ID {
				d.FindingsLedger[i].RunID = r.ID
				d.FindingsLedger[i].CandidateSHA = d.CandidateSHA
			}
		}
	}
	improvement := d.Stage == core.Analysis && d.Kind == core.Improvement
	if d.Stage == core.Analysis && res.Report.Verdict == "passed" {
		// Each approved analysis replaces the declaration: its decisions are taken again.
		d.Preexisting = nil
		if len(res.Report.Preexisting) > 0 {
			d.Preexisting = &core.PreexistingBlock{RunID: r.ID, AgentID: a.ID, CreatedAt: core.Now()}
			for _, p := range res.Report.Preexisting {
				d.Preexisting.Items = append(d.Preexisting.Items, core.PreexistingItem{Preexisting: p})
			}
		}
	}
	if res.Report.Verdict == "changes_requested" {
		if improvement {
			// Rework goes to development, which an improvement reaches only with an approved proposal.
			return errors.New("a análise de uma melhoria não pede correções: entregue a proposta (passed) ou explique o impedimento (blocked)")
		}
		if d.Stage == core.Analysis && d.Kind == core.Bug {
			// Nor a bug without the business rule declaration of an approved analysis.
			return errors.New("a análise de uma correção não pede correções: entregue o parecer com a declaração de regra de negócio (passed) ou explique o impedimento (blocked)")
		}
		findings := append([]string{res.Report.Summary}, res.Report.Findings...)
		if convergenceRule(*d) {
			// Development receives only what returns the demand, with its ground beside it; the
			// observations reach it apart, as out of the scope of the demand (runner/convergence.go).
			findings = core.BlockingFeedback(*d, res.Report.Summary, res.Report.FindingDetails)
		}
		// The return is on record before the demand goes back: the stop at the cost ceiling lists it
		// with the cycles before (cost.go). The run is saved again when it closes.
		e.Store.Put("run", r.ID, r)
		conflict := strings.TrimSpace(res.Report.Impasse)
		impasse := conflict != "" && (d.Stage == core.Testing || d.Stage == core.Review) && !core.Manual(*d) && !core.TestOnly(*d)
		if d.Arbitrate && (d.Stage == core.Testing || d.Stage == core.Review) {
			// The arbitration of a finding (decision 98, arbitration.go): out of the time of the stage.
			runner.SetPhase(ctx, "collection")
			arbitrating = true
			if !impasse {
				conflict = ""
			}
			ar := e.arbitrate(parent, d, &r, a, &res.Report, conflict)
			if ar.rerun {
				d.TestedSHA, d.ReviewedSHA = "", ""
				d.Status, d.Error = "queued", ""
				e.Store.Event(d.ID, "arbitration", fmt.Sprintf("Depois da arbitragem, nenhum achado devolve a demanda: a etapa de %s entra de novo, sem gastar ciclo, com a leitura do critério decidida.", stageLabels[d.Stage]))
				return nil
			}
			if ar.ran {
				findings = append(core.BlockingFeedback(*d, res.Report.Summary, res.Report.FindingDetails), ar.extra...)
			}
			if impasse {
				// An impasse no longer waits for a person: it was arbitrated, or there was no arbitration
				// to make, and the demand goes back to development spending a cycle.
				e.Store.Event(d.ID, "arbitration", fmt.Sprintf("A etapa de %s declarou impasse (%s); com a arbitragem ligada, a demanda volta ao desenvolvimento, contando ciclo, sem esperar uma pessoa.", stageLabels[d.Stage], clip(conflict, 300)))
			}
			e.rework(d, findings)
			return nil
		}
		if impasse {
			e.impasse(d, conflict, findings)
			return nil
		}
		e.rework(d, findings)
		return nil
	}
	if improvement {
		if d.VisualProposal && len(res.Screens) == 0 {
			// The executor validates the screens (runner.visualScreens); none is no visual proposal.
			return errors.New("proposta visual pedida e não entregue: a análise aprovada precisa das telas validadas")
		}
		// Each analysis that delivers a proposal is one version of it; its screens stay in its run.
		r.Screens = res.Screens
		// The proposal waits for a human; development starts only once it is approved.
		d.Proposal = &core.DemandProposal{Proposal: *res.Report.Proposal, RunID: r.ID, AgentID: a.ID, CreatedAt: core.Now(), Screens: res.Screens}
		e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
		if contractOn(*d) {
			// The proposal is one question of the contract (decision 99).
			_, err := e.holdContract(d, &r, a, res.Report, nil, link, core.QuestionRefusals(*d, res.Report.Questions), append(values, env.Values()...))
			return err
		}
		if link != nil {
			// The linked demand is decided before the proposal.
			e.declareLink(d, link, core.AwaitingApproval)
			return nil
		}
		d.Status, d.Error = core.AwaitingApproval, ""
		e.waitHuman(*d, core.AwaitingApproval, "Proposta da análise aguardando aprovação de um humano.")
		return nil
	}
	bug, rule := d.Kind == core.Bug, res.Report.BusinessRule
	switch d.Stage {
	case core.Analysis:
		if contractOn(*d) {
			// Every question at once, in one stop (decision 99); nothing to ask, the demand goes on.
			var blocks *core.BusinessRule
			if bug && rule.Blocks() {
				blocks = rule
			}
			held, err := e.holdContract(d, &r, a, res.Report, blocks, link, core.QuestionRefusals(*d, res.Report.Questions), append(values, env.Values()...))
			if err != nil {
				return err
			}
			if held {
				e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
				return nil
			}
			d.Stage = core.Development
			break
		}
		if bug && rule.Blocks() {
			// Before any development is spent: a human decides, first on the linked demand.
			e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
			if link != nil {
				d.RuleBlock = &core.RuleDeclaration{BusinessRule: *rule, Stage: d.Stage, RunID: r.ID, AgentID: r.AgentID, CreatedAt: core.Now()}
				e.declareLink(d, link, core.RuleBlocked)
				return nil
			}
			e.blockRule(d, r, *rule)
			return nil
		}
		if core.PreexistingUndecided(*d) {
			// Before any development is spent: a human ignores or resolves each one.
			e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
			if link != nil {
				e.declareLink(d, link, core.PreexistingPending)
				return nil
			}
			e.holdPreexisting(d)
			return nil
		}
		d.Stage = core.Development
	case core.Development:
		if d.CandidateSHA == d.BaseSHA {
			return unfinished("desenvolvimento não produziu alterações")
		}
		if contractOn(*d) {
			// What development assumed after the analysis (decision 99): in the PR, to testing and review;
			// what changes what the demand delivers is scope, for a person.
			if scope := core.RecordPremises(d, res.Report.Premises, r.ID); len(scope) > 0 {
				e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
				e.contractStop(d, scope)
				return nil
			}
		}
		if bug && rule.Blocks() {
			// The flag never holds the demand: the review weighs it against the real diff.
			d.RuleFlag = &core.RuleDeclaration{BusinessRule: *rule, Stage: d.Stage, RunID: r.ID, AgentID: a.ID, CreatedAt: core.Now()}
			e.Store.Event(d.ID, "rule_flag", fmt.Sprintf("O desenvolvimento sinalizou que a correção mexeu em regra de negócio (%s); a homologação confere o diff. %s", ruleAnswers[rule.Changes], rule.Change))
		}
		d.Stage = core.Testing
		if d.CommitChecks {
			// The official checks of the commit run now, in this run (decision 93, commitchecks.go): a
			// failure of the code goes back to development without starting a tester.
			if done, err := e.developmentChecks(ctx, d, &r, env, decisions); done || err != nil {
				return err
			}
		}
	case core.Testing:
		var rr roundResult
		if d.CommitChecks {
			// The checks of the commit after the tester (decision 93, commitchecks.go): the result the
			// commit already has, when the tester changed nothing, or a new round.
			var outcome string
			var down error
			rr, outcome, down, err = e.commitRound(ctx, d, &r, env, decisions, core.TriggerTestingEnd, &gateReuse)
			if err == nil && outcome == core.RoundEnvironment {
				e.checksEnvironmentStop(d, &r, down)
				return nil
			}
		} else {
			rr, err = e.officialRound(ctx, d, &r, env, decisions, &gateReuse)
		}
		if err != nil {
			return err
		}
		reused, failures, structured, operational, functional := rr.reused, rr.failures, rr.structured, rr.operational, rr.functional
		if len(failures) > 0 {
			d.GateFeedback = structured
			r.Status = "changes_requested"
			// The stop the rework may record (the cycle limit, a test of a card reproved) reads the
			// checks that failed from this run (attempts.go); the deferred save writes it again at the end.
			e.Store.Put("run", r.ID, r)
			if operational && !functional {
				r.Status, r.Lost = "failed", core.LostGates
				e.Store.Put("run", r.ID, r)
				e.stopOperational(d, structured)
			} else {
				e.rework(d, failures)
			}
			return nil
		}
		d.GateFeedback = nil
		if err := e.validateDecisionRound(d, &r); err != nil {
			// Judgment is pending, but the executor completed. Keep this canonical
			// observation available for an explicit human redefinition of resolve.
			d.Status, d.Error = "failed", err.Error()
			d.TestedSHA, d.ReviewedSHA = "", ""
			r.Status = "changes_requested"
			e.waitHuman(*d, "error", d.Error)
			return nil
		}
		if err := e.validateReportDecisions(*d, core.Testing, res.Report, &r, false); err != nil {
			return err
		}
		d.DecisionValidationRunID = ""
		for _, c := range r.Checks {
			if len(c.DecisionApplications) > 0 {
				d.DecisionValidationRunID = r.ID
			}
		}
		if d.Preexisting != nil {
			for _, item := range d.Preexisting.Items {
				if item.Decision == core.PreexistingResolve || len(item.DecisionIDs) > 0 {
					d.DecisionValidationRunID = r.ID
				}
			}
		}
		if gateReuse != nil && !gateReuse.valid && !reused {
			r.GateReuse.Reason = "rodada executada; resultado ou evidência não atende ao contrato de reuso"
		}
		d.TestedSHA = d.CandidateSHA
		d.TestedInputs = r.InputBinding
		d.Stage = core.Review
		if core.TestOnly(*d) {
			// A test has no review: its tests are pushed and the demand ends (finishTest).
			d.Stage = core.Publish
		}
	case core.Review:
		if err := e.validateDecisionPublication(d); err != nil {
			invalidateDecisionValidation(d)
			return err
		}
		// A demand a human moved straight to review has no test of its own: it never opens a PR.
		if d.TestedSHA != d.CandidateSHA && !core.Manual(*d) {
			return errors.New("testes não correspondem ao commit revisado")
		}
		d.ReviewedSHA = d.CandidateSHA
		d.ReviewedInputs = r.InputBinding
		if bug && rule.Blocks() && !e.contractRule(d, r, *rule) {
			// Reviewed, but not published: a human accepts the rule change (the same commit is
			// published) or converts the demand. Accepted in the contract, it goes on (decision 99).
			e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
			e.blockRule(d, r, *rule)
			return nil
		}
		d.Stage = core.Publish
	}
	d.Status = "queued"
	e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
	if link != nil {
		e.declareLink(d, link, "queued")
	}
	return nil
}
