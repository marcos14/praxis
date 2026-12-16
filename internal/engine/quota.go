package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// Check of the franchise of an account (decision 57). An account without use left pauses until the
// moment the provider gave (accounts.go) and comes back by itself then. But whoever administers the
// account may give it use before that (a reset of the franchise, credits bought), and the controller
// has no way to know: a person asks it to check. The check is one run of the harness as small as a
// run can be (runner/probe.go), with the credential of the account and each model it works with, the
// same path a stage takes: what the provider answers to it is what it would answer to a stage.
//   - accepted: the pause ends now and the account is back in the draw;
//   - still refused for the limit of use: the pause stays, until the moment the provider gives now;
//   - credential refused: the account leaves the draw, as when a stage meets the refusal;
//   - anything else (the provider down, the limit of time): nothing changes, and the person is told.
// The check spends a little of the use of the account when it is accepted, and only runs when a
// person asks. While it runs it holds the account (no stage is drawn to it and its registration is
// not edited) and a place among what runs.

// quotaLimit is how long the check of one account may take, all its models together.
var quotaLimit = 3 * time.Minute

// quotaStage names the run of the check where a stage is named (the label of its container).
const quotaStage core.Stage = "quota"

// The ways a check ends (QuotaState.Outcome).
const (
	QuotaBack    = "back"    // the provider accepted the account: the pause ended
	QuotaLimited = "limited" // still refused for the limit of use: the pause stays
	QuotaRefused = "refused" // the credential was refused: the account left the draw
	QuotaFailed  = "failed"  // the check told nothing: nothing changed
)

// QuotaState is the check of the franchise of an account as the panel shows it: running, or how the
// latest one asked since the controller started ended, in words.
type QuotaState struct {
	Running bool   `json:"running"`
	At      string `json:"at,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Text    string `json:"text,omitempty"`
}

var (
	// ErrNotPaused refuses to check an account that is not waiting for its limit of use.
	ErrNotPaused = errors.New("a conta não está em espera por limite de uso")
	// ErrQuotaRunning refuses a second check of an account while one runs.
	ErrQuotaRunning = errors.New("a validação da franquia desta conta já está em andamento")
	// ErrQuotaBusy refuses to check an account that is working: its run says whether it has use.
	ErrQuotaBusy = errors.New("a conta está em execução agora; aguarde ela terminar")
	// ErrQuotaDraining refuses a check while the controller drains: nothing new starts.
	ErrQuotaDraining = errors.New("o controlador está em dreno para implantação e não começa validações agora")
)

// quotaKey is the key of the check of an account among what runs (active).
func quotaKey(agentID string) string { return "quota:" + agentID }

// CheckQuota asks for the check of the franchise of the account id, paused for its limit of use, by
// the person by. It only reserves the account and records the request: the next round of the queue
// starts the check (quotaTick), and QuotaStates tells how it goes.
func (e *Engine) CheckQuota(id, by string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var a core.Agent
	if err := e.Store.Get("agent", id, &a); err != nil {
		return err
	}
	if _, ok := e.active[quotaKey(id)]; ok {
		return ErrQuotaRunning
	}
	for _, x := range e.active {
		if x.agent == id {
			return ErrQuotaBusy
		}
	}
	if until := parseStamp(a.CooldownUntil); !a.Enabled || a.CredentialID == "" || a.Quarantine != nil || !until.After(time.Now()) {
		return ErrNotPaused
	}
	if e.drain != nil {
		return ErrQuotaDraining
	}
	if e.quotaAsked == nil {
		e.quotaAsked, e.quotaLast = map[string]string{}, map[string]QuotaState{}
	}
	// Reserved from now on; the round that starts the check gives it its context.
	e.active[quotaKey(id)] = active{agent: id, quota: true, cancel: func() {}}
	e.quotaAsked[id] = by
	delete(e.quotaLast, id)
	return nil
}

// QuotaStates are the checks of the franchise by account: the ones asked or running, and how the
// latest of each other account ended.
func (e *Engine) QuotaStates() map[string]QuotaState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.quotaStates()
}

// quotaStates is read under mu, including with account configuration (SnapshotAgents).
func (e *Engine) quotaStates() map[string]QuotaState {
	out := map[string]QuotaState{}
	for id, s := range e.quotaLast {
		out[id] = s
	}
	for _, a := range e.active {
		if a.quota {
			out[a.agent] = QuotaState{Running: true}
		}
	}
	return out
}

// quotaTick, under mu, starts the checks asked since the last round. A drain that began meanwhile
// starts none.
func (e *Engine) quotaTick(ctx context.Context) {
	for id, by := range e.quotaAsked {
		delete(e.quotaAsked, id)
		var a core.Agent
		if e.Store.Get("agent", id, &a) != nil {
			delete(e.active, quotaKey(id))
			continue
		}
		if e.drain != nil {
			e.quotaEnd(a, by, QuotaFailed, fmt.Sprintf("A franquia da conta %s não foi validada: o controlador entrou em dreno para implantação. Peça de novo quando ele voltar.", a.Name))
			delete(e.active, quotaKey(id))
			continue
		}
		credential, err := e.Vault.Get(a.CredentialID)
		if err != nil {
			e.quotaEnd(a, by, QuotaFailed, fmt.Sprintf("A franquia da conta %s não foi validada: a credencial não pôde ser lida do cofre.", a.Name))
			delete(e.active, quotaKey(id))
			continue
		}
		runCtx, cancel := context.WithTimeout(ctx, quotaLimit)
		e.active[quotaKey(id)] = active{agent: id, quota: true, cancel: cancel}
		e.wg.Add(1)
		go func(a core.Agent, by, credential string) {
			defer e.wg.Done()
			defer cancel()
			err := e.probeQuota(runCtx, a, credential)
			e.finishQuota(ctx, runCtx, a, by, err)
		}(a, by, credential)
	}
}

// quotaModels are the models the account works with, one for each of its roles, without repeating:
// the limit of use of a provider may be of a model, and the account is back when all of them answer.
func quotaModels(a core.Agent) []string {
	out := []string{}
	for _, role := range a.Roles {
		if m := a.ModelFor(role); !core.Contains(out, m) {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		out = append(out, a.ModelFor(""))
	}
	return out
}

// probeQuota runs the check of the account a: one run of the harness for each model it works with,
// until one is refused. Nothing of it is kept: no run is recorded, and its folder is removed. The
// error of the harness is an agentError, the only one that says something of the account.
func (e *Engine) probeQuota(ctx context.Context, a core.Agent, credential string) error {
	for _, model := range quotaModels(a) {
		id := core.ID()
		root := filepath.Join(e.Root, "runs", id)
		workspace := filepath.Join(root, "workspace")
		if err := os.MkdirAll(workspace, 0777); err != nil {
			return err
		}
		os.Chmod(workspace, 0777)
		account := a
		account.Model = model
		// Always a Linux container with the runner of the platform, as the general conversation: the
		// check reads no product.
		reader := core.Demand{ID: quotaKey(a.ID), Title: "Validação da franquia de " + a.Name, Kind: core.Improvement, Stage: core.Analysis,
			Product: core.Product{Name: "Praxis", Platform: "linux", RunnerImage: "praxis-runner:local"}}
		run := core.Run{ID: id, DemandID: reader.ID, Stage: quotaStage, AgentID: a.ID, Harness: a.Harness, Iteration: 1, Status: "running", StartedAt: core.Now(), Checks: []core.CheckResult{}}
		res, err := e.Runner.Execute(ctx, runner.Request{Demand: reader, Run: run, Agent: account, Credential: credential, Workspace: workspace, Prompt: runner.ProbePrompt, Probe: true})
		os.RemoveAll(root)
		if res.RefreshedCredential != "" {
			// A session renewed by the harness is the credential of the account from now on.
			if _, saveErr := e.Vault.Put(a.CredentialID, res.RefreshedCredential); saveErr != nil {
				return saveErr
			}
			credential = res.RefreshedCredential
		}
		if err != nil {
			return &agentError{err}
		}
	}
	return nil
}

// finishQuota records how the check of the account a, asked by by, ended. parent is the context of
// the engine: when it is done the controller is stopping, and the check told nothing.
func (e *Engine) finishQuota(parent, ctx context.Context, a core.Agent, by string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer delete(e.active, quotaKey(a.ID))
	if parent.Err() != nil {
		return
	}
	var latest core.Agent
	if e.Store.Get("agent", a.ID, &latest) != nil {
		return
	}
	now := time.Now()
	switch {
	case err == nil:
		latest.CooldownUntil, latest.LastError = "", ""
		if saveErr := e.Store.Put("agent", latest.ID, latest); saveErr != nil {
			e.quotaEnd(latest, by, QuotaFailed, fmt.Sprintf("A franquia da conta %s foi aceita pelo provedor, mas a conta não pôde ser gravada: %s.", latest.Name, saveErr))
			return
		}
		// A stop that waited for an account of coordination is looked at by the round that sees the pause
		// gone (reevalTick), as when a pause ends by time.
		e.quotaEnd(latest, by, QuotaBack, fmt.Sprintf("Franquia validada: o provedor aceitou a conta %s. Ela voltou ao sorteio.", latest.Name))
	case credentialRefused(err) && ctx.Err() == nil:
		reason, _ := credentialInvalid(security.Redact(err.Error()))
		e.quarantine(a.ID, reason, nil)
		e.quotaEnd(latest, by, QuotaRefused, fmt.Sprintf("A credencial da conta %s foi recusada (%s). Ela saiu do sorteio até alguém salvar a credencial de novo.", latest.Name, reason))
	case rateLimited(err) && ctx.Err() == nil:
		_, until := usageLimit(security.Redact(err.Error()), now)
		e.pauseAccount(a.ID, until, now)
		// The pause kept is the later of the one it had and the one the provider gives now.
		if e.Store.Get("agent", a.ID, &latest) == nil {
			if t := parseStamp(latest.CooldownUntil); !t.IsZero() {
				until = t
			}
			latest.LastError += fmt.Sprintf(" Franquia conferida em %s, a pedido de %s: o provedor ainda recusa a conta.", core.ClockText(now, now), by)
			e.Store.Put("agent", latest.ID, latest)
		}
		e.quotaEnd(latest, by, QuotaLimited, fmt.Sprintf("A conta %s continua sem cota: o provedor ainda a recusa. Segue em espera até %s.", latest.Name, core.ClockText(until, now)))
	default:
		reason := "a chamada de teste terminou com erro, sem dizer se há franquia"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = fmt.Sprintf("a chamada de teste passou do limite de %d min", int(quotaLimit/time.Minute))
		} else if why, ok := infraFailure(security.Redact(err.Error())); ok && fromAgent(err) {
			reason = why
		}
		slog.Warn("validação de franquia sem resposta", "conta", latest.Name, "erro", security.Redact(err.Error()))
		rest := "Nada mudou."
		if until := parseStamp(latest.CooldownUntil); until.After(now) {
			rest = "Nada mudou: ela segue em espera até " + core.ClockText(until, now) + "."
		}
		e.quotaEnd(latest, by, QuotaFailed, fmt.Sprintf("Não foi possível validar a franquia da conta %s: %s. %s", latest.Name, reason, rest))
	}
}

// quotaEnd keeps how a check ended, for the panel, and records it with who asked. Under mu.
func (e *Engine) quotaEnd(a core.Agent, by, outcome, text string) {
	if e.quotaLast == nil {
		e.quotaLast = map[string]QuotaState{}
	}
	e.quotaLast[a.ID] = QuotaState{At: core.Now(), Outcome: outcome, Text: text}
	e.Store.Event("", "agent_quota_checked", by+" · "+text)
}
