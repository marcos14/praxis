package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

// quotaRunner answers the checks of the franchise: it keeps each request, fails with the texts of
// fail, in order, and, with hold, waits for it before answering.
type quotaRunner struct {
	*fakeRunner
	reqs []runner.Request
	fail []string
	hold chan struct{}
}

func (r *quotaRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	r.reqs = append(r.reqs, req)
	// The folders of the run exist while it runs, as the ones a real runner writes.
	os.WriteFile(filepath.Join(filepath.Dir(req.Workspace), "run.log"), []byte("log\n"), 0600)
	if r.hold != nil {
		select {
		case <-r.hold:
		case <-ctx.Done():
			return runner.Result{}, ctx.Err()
		}
	}
	if len(r.fail) > 0 {
		text := r.fail[0]
		r.fail = r.fail[1:]
		if text != "" {
			return runner.Result{}, fmt.Errorf("container terminou com erro: exit status 1: %s", text)
		}
	}
	return runner.Result{Report: core.Report{Verdict: "passed", Summary: "ok"}}, nil
}

// pausedAccount pauses the account id for its limit of use, for d from now.
func pausedAccount(t *testing.T, e *Engine, id string, d time.Duration) core.Agent {
	t.Helper()
	var a core.Agent
	if err := e.Store.Get("agent", id, &a); err != nil {
		t.Fatal(err)
	}
	a.CooldownUntil = time.Now().Add(d).Truncate(time.Second).UTC().Format(time.RFC3339)
	a.LastError = "Limite de uso da conta; sem cota até mais tarde."
	e.Store.Put("agent", a.ID, a)
	return a
}

func account(t *testing.T, e *Engine, id string) core.Agent {
	t.Helper()
	var a core.Agent
	if err := e.Store.Get("agent", id, &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// checkNow asks for the check of the account id and runs the round that makes it, to its end.
func checkNow(t *testing.T, e *Engine, id string) QuotaState {
	t.Helper()
	if err := e.CheckQuota(id, "Ana"); err != nil {
		t.Fatal(err)
	}
	e.Tick(context.Background())
	e.wg.Wait()
	return e.QuotaStates()[id]
}

func TestAgentSnapshotKeepsQuotaCompletionAndAvailabilityTogether(t *testing.T) {
	e, _, a, _, _ := fixture(t)
	team(t, e, a)
	a = pausedAccount(t, e, "conta-1", time.Hour)
	if err := e.CheckQuota(a.ID, "Ana"); err != nil {
		t.Fatal(err)
	}
	before, err := e.SnapshotAgents()
	if err != nil || !before.Busy[a.ID] || !before.Quota[a.ID].Running {
		t.Fatal(before, err)
	}
	// Model the transition inside finishQuota: a concurrent list must not observe
	// the old registration and then the new quota result after the lock is released.
	e.mu.Lock()
	started := make(chan struct{})
	read := make(chan AgentsSnapshot, 1)
	readErr := make(chan error, 1)
	go func() { close(started); snapshot, err := e.SnapshotAgents(); read <- snapshot; readErr <- err }()
	<-started
	select {
	case <-read:
		e.mu.Unlock()
		t.Fatal("snapshot did not share the transition lock")
	case <-time.After(20 * time.Millisecond):
	}
	a.CooldownUntil, a.LastError = "", ""
	err = e.Store.Put("agent", a.ID, a)
	e.quotaEnd(a, "Ana", QuotaBack, "Franquia validada")
	delete(e.active, quotaKey(a.ID))
	e.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	after := <-read
	if err = <-readErr; err != nil {
		t.Fatal(err)
	}
	if after.Busy[a.ID] || after.Quota[a.ID].Running || after.Quota[a.ID].Outcome != QuotaBack {
		t.Fatal(after)
	}
	for _, got := range after.Agents {
		if got.ID == a.ID && got.CooldownUntil != "" {
			t.Fatal("completed check paired with old cooldown", got)
		}
	}
}

// A person asks the controller to check the franchise of an account paused for its limit of use: one
// small run of the harness with the account and, accepted by the provider, the pause ends at once and
// the account is back in the draw. Nothing of the run is kept.
func TestQuotaCheckBringsAPausedAccountBack(t *testing.T) {
	e, _, a, f, _ := fixture(t)
	r := &quotaRunner{fakeRunner: f}
	e.Runner = r
	team(t, e, a)
	// Only an account that waits for its limit of use is checked.
	if err := e.CheckQuota("conta-1", "Ana"); !errors.Is(err, ErrNotPaused) {
		t.Fatal(err)
	}
	if err := e.CheckQuota("nao-existe", "Ana"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	pausedAccount(t, e, "conta-1", 2*time.Hour)
	if err := e.CheckQuota("conta-1", "Ana"); err != nil {
		t.Fatal(err)
	}
	// Asked: the account is held until the check ends, and a second one is refused.
	if s := e.QuotaStates()["conta-1"]; !s.Running {
		t.Fatalf("%+v", s)
	}
	if err := e.CheckQuota("conta-1", "Ana"); !errors.Is(err, ErrQuotaRunning) {
		t.Fatal(err)
	}
	if err := e.UpdateAgent("conta-1", func() error { return nil }); !errors.Is(err, ErrAgentBusy) || !e.Busy("conta-1") {
		t.Fatal(err)
	}
	// It is no stage of a demand.
	if demands, _ := e.Live(); len(demands) != 0 {
		t.Fatal(demands)
	}
	e.Tick(context.Background())
	e.wg.Wait()
	got := account(t, e, "conta-1")
	if got.CooldownUntil != "" || got.LastError != "" || got.Quarantine != nil {
		t.Fatalf("%+v", got)
	}
	s := e.QuotaStates()["conta-1"]
	if s.Running || s.Outcome != QuotaBack || s.At == "" || !strings.Contains(s.Text, "Franquia validada") || !strings.Contains(s.Text, "Conta A") {
		t.Fatalf("%+v", s)
	}
	if e.Busy("conta-1") {
		t.Fatal("the account stayed held")
	}
	// The run: the prompt and the schema of the check, the account with its credential, a Linux
	// container of the platform, and nothing kept of it.
	if len(r.reqs) != 1 {
		t.Fatal(len(r.reqs))
	}
	req := r.reqs[0]
	if !req.Probe || req.Prompt != runner.ProbePrompt || req.Agent.ID != "conta-1" || req.Credential != "test-secret-not-real" || req.Demand.Product.Platform != "linux" || req.Demand.Product.RunnerImage == "" || len(req.Sources) != 0 {
		t.Fatalf("%+v", req)
	}
	if _, err := os.Stat(filepath.Join(e.Root, "runs", req.Run.ID)); !os.IsNotExist(err) {
		t.Fatal("the folder of the check was kept", err)
	}
	if runs, _ := store.List[core.Run](e.Store, "run"); len(runs) != 0 {
		t.Fatal("the check recorded a run", runs)
	}
	events, _ := e.Store.Events("", 0)
	last := events[len(events)-1]
	if last.Kind != "agent_quota_checked" || !strings.HasPrefix(last.Message, "Ana · Franquia validada") {
		t.Fatalf("%+v", last)
	}
	// Back in the draw, it is no longer checked.
	if err := e.CheckQuota("conta-1", "Ana"); !errors.Is(err, ErrNotPaused) {
		t.Fatal(err)
	}
}

// An account the provider still refuses stays paused, until the moment the provider gives now; a
// refused credential takes it out of the draw; and a check that told nothing changes nothing.
func TestQuotaCheckThatDoesNotBringTheAccountBack(t *testing.T) {
	e, _, a, f, _ := fixture(t)
	r := &quotaRunner{fakeRunner: f}
	e.Runner = r
	team(t, e, a)

	// Still without use: the pause goes to the moment the provider gives now, when it is later.
	before := pausedAccount(t, e, "conta-1", time.Hour)
	reset := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	r.fail = []string{fmt.Sprintf(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","five_hour":{"utilization":1,"resetsAt":%d}}}`, reset.Unix())}
	s := checkNow(t, e, "conta-1")
	got := account(t, e, "conta-1")
	until, err := time.Parse(time.RFC3339, got.CooldownUntil)
	if err != nil || !until.Equal(reset.Add(time.Minute)) || got.CooldownUntil == before.CooldownUntil {
		t.Fatalf("%+v", got)
	}
	if !strings.HasPrefix(got.LastError, "Limite de uso da conta; sem cota até ") || !strings.Contains(got.LastError, "a pedido de Ana: o provedor ainda recusa a conta.") {
		t.Fatal(got.LastError)
	}
	if s.Outcome != QuotaLimited || !strings.Contains(s.Text, "continua sem cota") || !strings.Contains(s.Text, core.ClockText(until, time.Now())) {
		t.Fatalf("%+v", s)
	}
	// An earlier moment than the pause it has does not shorten it.
	r.fail = []string{"Claude AI usage limit reached"}
	if s = checkNow(t, e, "conta-1"); s.Outcome != QuotaLimited || account(t, e, "conta-1").CooldownUntil != got.CooldownUntil {
		t.Fatalf("%+v %+v", s, account(t, e, "conta-1"))
	}

	// The credential refused: out of the draw, as when a stage meets the refusal.
	pausedAccount(t, e, "conta-2", time.Hour)
	r.fail = []string{"API Error: 401 OAuth token has expired"}
	s = checkNow(t, e, "conta-2")
	if got = account(t, e, "conta-2"); got.Quarantine == nil || got.Quarantine.Reason != "o token OAuth da conta expirou" {
		t.Fatalf("%+v", got)
	}
	if s.Outcome != QuotaRefused || !strings.Contains(s.Text, "o token OAuth da conta expirou") {
		t.Fatalf("%+v", s)
	}

	// The provider down: nothing changes, and the person is told why.
	before = pausedAccount(t, e, "conta-3", time.Hour)
	r.fail = []string{"fetch failed"}
	s = checkNow(t, e, "conta-3")
	if got = account(t, e, "conta-3"); got.CooldownUntil != before.CooldownUntil || got.LastError != before.LastError || got.Quarantine != nil {
		t.Fatalf("%+v", got)
	}
	if s.Outcome != QuotaFailed || !strings.Contains(s.Text, "erro de rede ao falar com o provedor") || !strings.Contains(s.Text, "Nada mudou") {
		t.Fatalf("%+v", s)
	}

	// The limit of time of the check: the same.
	old := quotaLimit
	quotaLimit = 30 * time.Millisecond
	defer func() { quotaLimit = old }()
	r.hold = make(chan struct{})
	s = checkNow(t, e, "conta-3")
	if got = account(t, e, "conta-3"); got.CooldownUntil != before.CooldownUntil || s.Outcome != QuotaFailed || !strings.Contains(s.Text, "passou do limite") {
		t.Fatalf("%+v %+v", s, got)
	}
}

// The account is checked with each model it works with, one run for each, until one is refused: the
// limit of a provider may be of one model.
func TestQuotaCheckRunsEachModelOfTheAccount(t *testing.T) {
	e, _, a, f, _ := fixture(t)
	r := &quotaRunner{fakeRunner: f}
	e.Runner = r
	a.ID, a.Name, a.Model = "conta-m", "Conta M", "modelo-a"
	a.Roles = []core.Stage{core.Analysis, core.Development, core.Testing, core.Coordination}
	a.RoleModels = map[core.Stage]string{core.Testing: "modelo-b", core.Coordination: "modelo-a"}
	e.Store.Put("agent", a.ID, a)
	pausedAccount(t, e, a.ID, time.Hour)
	if s := checkNow(t, e, a.ID); s.Outcome != QuotaBack {
		t.Fatalf("%+v", s)
	}
	if len(r.reqs) != 2 || r.reqs[0].Agent.Model != "modelo-a" || r.reqs[1].Agent.Model != "modelo-b" {
		t.Fatalf("%d runs", len(r.reqs))
	}
	// The second model still refused: the account stays paused.
	r.reqs = nil
	pausedAccount(t, e, a.ID, time.Hour)
	r.fail = []string{"", "You've hit your limit · resets 6:30pm"}
	if s := checkNow(t, e, a.ID); s.Outcome != QuotaLimited || account(t, e, a.ID).CooldownUntil == "" || len(r.reqs) != 2 {
		t.Fatalf("%+v", s)
	}
}

// While the controller drains nothing new starts, a check included; one that runs is counted among
// what the drain waits for, and the controller stopping leaves the account as it was.
func TestQuotaCheckAndTheDrain(t *testing.T) {
	e, _, a, f, _ := fixture(t)
	r := &quotaRunner{fakeRunner: f, hold: make(chan struct{})}
	e.Runner = r
	team(t, e, a)
	before := pausedAccount(t, e, "conta-1", time.Hour)
	pausedAccount(t, e, "conta-2", time.Hour)
	ctx, stop := context.WithCancel(context.Background())
	if err := e.CheckQuota("conta-1", "Ana"); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx)
	// Asked before the drain and not started yet: it is not started.
	if err := e.CheckQuota("conta-2", "Ana"); err != nil {
		t.Fatal(err)
	}
	status, err := e.Drain(time.Hour, false, "Ana")
	if err != nil || status.QuotaChecks != 2 || status.Running != 2 {
		t.Fatalf("%+v %v", status, err)
	}
	if err := e.CheckQuota("conta-3", "Ana"); !errors.Is(err, ErrNotPaused) {
		t.Fatal(err)
	}
	pausedAccount(t, e, "conta-3", time.Hour)
	if err := e.CheckQuota("conta-3", "Ana"); !errors.Is(err, ErrQuotaDraining) {
		t.Fatal(err)
	}
	e.Tick(ctx)
	if s := e.QuotaStates()["conta-2"]; s.Running || s.Outcome != QuotaFailed || !strings.Contains(s.Text, "dreno") || e.Busy("conta-2") {
		t.Fatalf("%+v", s)
	}
	if status = e.Draining(); status.QuotaChecks != 1 {
		t.Fatalf("%+v", status)
	}
	// The controller stops with the check running: nothing is recorded, the account stays paused.
	stop()
	e.shutdown()
	if s, ok := e.QuotaStates()["conta-1"]; ok || e.Busy("conta-1") {
		t.Fatalf("%+v", s)
	}
	if got := account(t, e, "conta-1"); got.CooldownUntil != before.CooldownUntil {
		t.Fatalf("%+v", got)
	}
}
