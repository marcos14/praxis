package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/forge"
	"github.com/junsoft/orquestrador-harness/internal/gitops"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"github.com/junsoft/orquestrador-harness/internal/store"
	"log/slog"
	"math/big"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type active struct {
	agent, product string
	windows        bool
	cancel         context.CancelFunc
}
type Engine struct {
	Store         *store.Store
	Vault         *security.Vault
	Git           *gitops.Git
	Runner        runner.Executor
	Publisher     forge.Publisher
	Root          string
	MaxConcurrent int
	MaxVMs        int // simultaneous demands on Windows products; each one boots a VM per stage
	mu            sync.Mutex
	active        map[string]active
	wg            sync.WaitGroup
}

func New(s *store.Store, v *security.Vault, g *gitops.Git, r runner.Executor, p forge.Publisher, root string) *Engine {
	return &Engine{Store: s, Vault: v, Git: g, Runner: r, Publisher: p, Root: root, MaxConcurrent: 4, MaxVMs: 2, active: map[string]active{}}
}
func Eligible(a core.Agent, d core.Demand, busy map[string]bool) bool {
	if !a.Enabled || a.CredentialID == "" || busy[a.ID] {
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
	candidates := []core.Agent{}
	prior := map[core.Stage][]string{core.Development: d.Authors, core.Testing: d.Testers, core.Review: d.Reviewers}[d.Stage]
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
	if err := e.Runner.Recover(ctx); err != nil {
		return err
	}
	demands, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		return err
	}
	for _, d := range demands {
		if d.Status != "running" {
			continue
		}
		if d.Workspace != "" {
			sha, err := gitops.Head(ctx, d.Workspace)
			if err != nil {
				d.Status = "failed"
				d.Error = err.Error()
			} else {
				if sha != d.CandidateSHA {
					d.CandidateSHA = sha
					d.TestedSHA = ""
					d.ReviewedSHA = ""
					d.Stage = core.Testing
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
		e.Store.Event(d.ID, "recovery", "Execução interrompida recuperada; sessão anterior não será reutilizada.")
	}
	runs, err := store.List[core.Run](e.Store, "run")
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.Status == "running" {
			r.Status = "interrupted"
			r.FinishedAt = core.Now()
			if err = e.Store.Put("run", r.ID, r); err != nil {
				return err
			}
		}
	}
	return nil
}
func (e *Engine) Loop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			e.mu.Lock()
			for _, a := range e.active {
				a.cancel()
			}
			e.mu.Unlock()
			e.wg.Wait()
			return
		case <-ticker.C:
			e.Tick(ctx)
		}
	}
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
	for i := len(ds) - 1; i >= 0; i-- {
		d := ds[i]
		if d.Status != "queued" && d.Status != "waiting_agent" {
			continue
		}
		if _, ok := e.active[d.ID]; ok || len(e.active) >= e.MaxConcurrent {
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
			if a.product == d.ProductID {
				count++
			}
			if a.windows {
				vms++
			}
		}
		if count >= d.Product.MaxConcurrent || (d.Product.Windows() && vms >= e.MaxVMs) {
			continue
		}
		var agent core.Agent
		if d.Stage != core.Publish {
			var ok bool
			agent, ok = Choose(agents, d, busy)
			if !ok {
				if d.Status != "waiting_agent" {
					d.Status = "waiting_agent"
					d.Error = "Aguardando conta disponível e independente para esta etapa."
					d.UpdatedAt = core.Now()
					e.Store.Put("demand", d.ID, d)
					e.Store.Event(d.ID, "waiting", d.Error)
				}
				continue
			}
		}
		runCtx, cancel := context.WithCancel(ctx)
		e.active[d.ID] = active{agent: agent.ID, product: d.ProductID, windows: d.Product.Windows(), cancel: cancel}
		d.Status = "running"
		d.Error = ""
		d.UpdatedAt = core.Now()
		switch d.Stage {
		case core.Development:
			d.Authors = core.Add(d.Authors, agent.ID)
		case core.Testing:
			d.Testers = core.Add(d.Testers, agent.ID)
		case core.Review:
			d.Reviewers = core.Add(d.Reviewers, agent.ID)
		}
		if err = e.Store.Put("demand", d.ID, d); err != nil {
			cancel()
			delete(e.active, d.ID)
			continue
		}
		e.Store.Event(d.ID, "stage_started", string(d.Stage)+" · "+agent.Name)
		e.wg.Add(1)
		go func(d core.Demand, a core.Agent) {
			defer e.wg.Done()
			defer cancel()
			err := e.Step(runCtx, &d, a)
			e.mu.Lock()
			defer e.mu.Unlock()
			var current core.Demand
			if d.PRURL != "" {
				d.Status = "pr_open"
				d.Error = ""
			} else if e.Store.Get("demand", d.ID, &current) == nil && (current.Status == "cancelled" || current.Status == "paused") {
				d.Status = current.Status
				d.Error = current.Error
			} else if err != nil {
				d.Status = "failed"
				d.Error = security.Redact(err.Error())
				lower := strings.ToLower(d.Error)
				if a.ID != "" && (strings.Contains(lower, "rate limit") || strings.Contains(lower, "usage limit") || strings.Contains(lower, "quota") || strings.Contains(lower, "429")) {
					var latest core.Agent
					if e.Store.Get("agent", a.ID, &latest) == nil {
						latest.CooldownUntil = time.Now().Add(15 * time.Minute).UTC().Format(time.RFC3339)
						latest.LastError = "Limite de uso; pausa de 15 minutos."
						e.Store.Put("agent", a.ID, latest)
					}
					d.Status = "waiting_agent"
				}
				e.Store.Event(d.ID, "error", d.Error)
			}
			d.UpdatedAt = core.Now()
			if err := e.Store.Put("demand", d.ID, d); err != nil {
				slog.Error("persistência de demanda", "id", d.ID, "erro", err)
			}
			delete(e.active, d.ID)
		}(d, agent)
	}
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

func (e *Engine) Control(id, action string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return err
	}
	if d.Status == "pr_open" {
		return errors.New("PR já criado; gerencie o aceite no provedor")
	}
	switch action {
	case "cancel":
		d.Status = "cancelled"
		d.Error = "Cancelada pelo solicitante."
	case "pause":
		d.Status = "paused"
		d.Error = "Pausada pelo solicitante."
	case "retry":
		if _, ok := e.active[id]; ok {
			return errors.New("aguarde o encerramento da execução atual")
		}
		if !core.Contains([]string{"failed", "paused", "waiting_agent"}, d.Status) {
			return errors.New("demanda não pode ser retomada neste estado")
		}
		d.Status = "queued"
		d.Error = ""
	default:
		return errors.New("ação inválida")
	}
	if a, ok := e.active[id]; ok {
		a.cancel()
	}
	d.UpdatedAt = core.Now()
	if err := e.Store.Put("demand", id, d); err != nil {
		return err
	}
	return e.Store.Event(id, "control", action)
}
// Windows builds leave compiler output next to the sources. Untracked build output
// never enters a delivery, even when the product has no .gitignore for it.
func (e *Engine) snapshot(ctx context.Context, d *core.Demand, dest string) (string, error) {
	sha, err := gitops.Snapshot(ctx, d.Workspace, d.CandidateSHA, dest)
	if err == nil && d.Product.Windows() {
		err = gitops.Exclude(dest, gitops.WindowsBuildOutput)
	}
	return sha, err
}
func (e *Engine) rework(d *core.Demand, feedback []string) {
	d.Feedback = feedback
	d.TestedSHA = ""
	d.ReviewedSHA = ""
	if d.Iteration >= d.Product.MaxIterations {
		d.Status = "failed"
		d.Error = "Limite de ciclos atingido. " + strings.Join(feedback, "; ")
		return
	}
	d.Iteration++
	d.Stage = core.Development
	d.Status = "queued"
	d.Error = ""
	e.Store.Event(d.ID, "rework", fmt.Sprintf("Ciclo %d: %s", d.Iteration, strings.Join(feedback, "; ")))
}
func (e *Engine) Step(ctx context.Context, d *core.Demand, a core.Agent) (stepErr error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(d.Product.StageTimeoutMinutes)*time.Minute)
	defer cancel()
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
	if d.Workspace == "" {
		if err = e.Git.Prepare(ctx, d, token); err != nil {
			return err
		}
		e.mu.Lock()
		var current core.Demand
		err = e.Store.Get("demand", d.ID, &current)
		if err == nil && (current.Status == "cancelled" || current.Status == "paused") {
			err = context.Canceled
		}
		if err == nil {
			err = e.Store.Put("demand", d.ID, d)
		}
		e.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if d.Stage == core.Publish {
		target, err := e.Git.Target(ctx, *d, token)
		if err != nil {
			return err
		}
		if target != d.TargetSHA {
			if err = e.Git.MergeTarget(ctx, d, target); err != nil {
				return err
			}
			e.rework(d, []string{"A branch de destino avançou; revise a integração e valide novamente."})
			return nil
		}
		if err = e.Git.Push(ctx, *d, token); err != nil {
			return err
		}
		runs, err := e.Store.Runs(d.ID)
		if err != nil {
			return err
		}
		d.PRURL, err = e.Publisher.Open(ctx, *d, runs, token)
		if err != nil {
			return err
		}
		d.Status = "pr_open"
		e.Store.Event(d.ID, "pr_open", d.PRURL)
		return nil
	}
	r := core.Run{ID: core.ID(), DemandID: d.ID, Stage: d.Stage, AgentID: a.ID, Harness: a.Harness, Iteration: d.Iteration, Status: "running", InputSHA: d.CandidateSHA, StartedAt: core.Now(), Checks: []core.CheckResult{}}
	if err = e.Store.Put("run", r.ID, r); err != nil {
		return err
	}
	defer func() {
		r.FinishedAt = core.Now()
		if stepErr != nil {
			r.Status = "failed"
			r.Error = security.Redact(stepErr.Error())
		}
		if err := e.Store.Put("run", r.ID, r); err != nil && stepErr == nil {
			stepErr = err
		}
	}()
	workspace := filepath.Join(e.Root, "runs", r.ID, "workspace")
	baseline, err := e.snapshot(ctx, d, workspace)
	if err != nil {
		return err
	}
	var analysis *core.Report
	if d.Stage == core.Development {
		runs, err := e.Store.Runs(d.ID)
		if err != nil {
			return err
		}
		for _, old := range runs {
			if old.Stage == core.Analysis && old.Status == "passed" {
				analysis = old.Report
				break
			}
		}
	}
	var diff []byte
	if d.Stage == core.Review {
		diff, err = gitops.Run(ctx, d.Workspace, "", "", nil, "diff", "--binary", d.TargetSHA, d.CandidateSHA)
		if err != nil {
			return err
		}
	}
	credential, err := e.Vault.Get(a.CredentialID)
	if err != nil {
		return err
	}
	res, err := e.Runner.Execute(ctx, runner.Request{Demand: *d, Run: r, Agent: a, Credential: credential, Workspace: workspace, Prompt: runner.Prompt(*d, d.Stage, analysis), Patch: diff})
	if res.RefreshedCredential != "" {
		if _, saveErr := e.Vault.Put(a.CredentialID, res.RefreshedCredential); saveErr != nil {
			return saveErr
		}
	}
	if err != nil {
		return err
	}
	if err = core.ValidateReport(d.Stage, res.Report); err != nil {
		return err
	}
	r.Report = &res.Report
	r.Status = res.Report.Verdict
	patch, files, err := gitops.Changes(ctx, workspace, baseline)
	if err != nil {
		return err
	}
	values := append(security.CredentialValues(credential), security.CredentialValues(res.RefreshedCredential)...)
	for _, value := range values {
		if len(value) > 12 && strings.Contains(string(patch), value) {
			return errors.New("a entrega contém uma credencial de execução; alteração recusada")
		}
	}
	if d.Stage == core.Analysis || d.Stage == core.Review {
		if len(files) > 0 {
			return errors.New("etapa de leitura alterou o código; parecer recusado")
		}
	}
	if d.Stage == core.Testing {
		for _, f := range files {
			if !core.TestPath(d.Product.TestPatterns, f) {
				return fmt.Errorf("testador alterou arquivo fora dos padrões de teste: %s", f)
			}
		}
	}
	if res.Report.Verdict == "blocked" {
		return errors.New("agente não conseguiu comprovar a entrega: " + res.Report.Summary)
	}
	if d.Stage == core.Development || d.Stage == core.Testing {
		if err = e.Git.Apply(ctx, d, patch, fmt.Sprintf("%s: %s (ciclo %d)", d.Stage, d.Title, d.Iteration)); err != nil {
			return err
		}
	}
	r.OutputSHA = d.CandidateSHA
	if res.Report.Verdict == "changes_requested" {
		e.rework(d, append([]string{res.Report.Summary}, res.Report.Findings...))
		return nil
	}
	switch d.Stage {
	case core.Analysis:
		d.Stage = core.Development
	case core.Development:
		if d.CandidateSHA == d.BaseSHA {
			return errors.New("desenvolvimento não produziu alterações")
		}
		d.Stage = core.Testing
	case core.Testing:
		gateDir := filepath.Join(e.Root, "runs", r.ID, "gates")
		gateBase, err := e.snapshot(ctx, d, gateDir)
		if err != nil {
			return err
		}
		failures := []string{}
		for _, check := range d.Product.Checks {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			cr, checkErr := e.Runner.Check(ctx, *d, gateDir, check)
			r.Checks = append(r.Checks, cr)
			e.Store.Event(d.ID, "check", check.Name+": "+fmt.Sprint(cr.Passed))
			if checkErr != nil || !cr.Passed {
				failures = append(failures, check.Name+": "+cr.Output)
			}
		}
		_, changed, err := gitops.Changes(ctx, gateDir, gateBase)
		if err != nil {
			return err
		}
		if len(changed) > 0 {
			failures = append(failures, "Verificações alteraram arquivos versionáveis: "+strings.Join(changed, ", "))
		}
		if len(failures) > 0 {
			r.Status = "changes_requested"
			e.rework(d, failures)
			return nil
		}
		d.TestedSHA = d.CandidateSHA
		d.Stage = core.Review
	case core.Review:
		if d.TestedSHA != d.CandidateSHA {
			return errors.New("testes não correspondem ao commit revisado")
		}
		d.ReviewedSHA = d.CandidateSHA
		d.Stage = core.Publish
	}
	d.Status = "queued"
	e.Store.Event(d.ID, "stage_completed", string(r.Stage)+": "+res.Report.Summary)
	return nil
}
