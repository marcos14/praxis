package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

// fakeEnvs is the service of the environments of the demands without Docker: it records what the
// engine asks.
type fakeEnvs struct {
	mu        sync.Mutex
	ups       []runner.EnvSpec
	exists    map[string]bool
	running   map[string]bool
	stops     []string
	removes   []string
	removeErr error
	onRemove  func(name string)
	upErr     error
	blockUp   chan struct{}
	upCalled  chan struct{}
	// upFails makes the next EnvUp calls start the service but not make it ready; forced makes the
	// stops kill the service; stopSeconds and discards record what the engine asked.
	upFails     int
	forced      bool
	stopSeconds []int
	discards    []string
}

func newFakeEnvs() *fakeEnvs {
	return &fakeEnvs{exists: map[string]bool{}, running: map[string]bool{}}
}

func (f *fakeEnvs) EnvName(key string) string { return "fake-amb-" + key }
func (f *fakeEnvs) EnvUp(ctx context.Context, s runner.EnvSpec) (runner.EnvUpResult, error) {
	f.mu.Lock()
	f.ups = append(f.ups, s)
	block, called := f.blockUp, f.upCalled
	f.mu.Unlock()
	if called != nil {
		called <- struct{}{}
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			f.mu.Lock()
			f.exists[s.Name] = true
			f.mu.Unlock()
			return runner.EnvUpResult{Created: true}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.upErr != nil {
		return runner.EnvUpResult{}, f.upErr
	}
	res := runner.EnvUpResult{Created: !f.exists[s.Name], Started: !f.running[s.Name]}
	f.exists[s.Name], f.running[s.Name] = true, true
	if f.upFails > 0 {
		f.upFails--
		return res, &runner.EnvironmentError{Service: true, TimedOut: true, Seconds: s.ReadySeconds}
	}
	return res, nil
}
func (f *fakeEnvs) EnvStop(_ context.Context, name string, seconds int) (*core.EnvStop, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops = append(f.stops, name)
	f.stopSeconds = append(f.stopSeconds, seconds)
	if !f.running[name] {
		return nil, nil
	}
	f.running[name] = false
	stop := &core.EnvStop{Seconds: seconds, Exit: 0, At: core.Now()}
	if f.forced {
		stop.Exit, stop.Forced, stop.MS = 137, true, int64(seconds)*1000
	}
	return stop, nil
}
func (f *fakeEnvs) EnvDiscard(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.discards = append(f.discards, name)
	delete(f.exists, name)
	delete(f.running, name)
	return nil
}
func (f *fakeEnvs) EnvRemove(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onRemove != nil {
		f.onRemove(name)
	}
	if f.removeErr != nil {
		return f.removeErr
	}
	f.removes = append(f.removes, name)
	delete(f.exists, name)
	delete(f.running, name)
	return nil
}
func (f *fakeEnvs) EnvList(context.Context) ([]runner.EnvUnit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []runner.EnvUnit{}
	for name := range f.exists {
		out = append(out, runner.EnvUnit{Name: name, Running: f.running[name]})
	}
	return out, nil
}
func (f *fakeEnvs) EnvSubnets(context.Context) ([]string, error) {
	return []string{"172.17.0.0/16", "10.231.0.0/28"}, nil
}

// envSeen is a runner that keeps what each stage and check received of the environment of its demand.
type envSeen struct {
	*fakeRunner
	mu       sync.Mutex
	networks []string
	vars     [][]string
	testEnv  []runner.TestEnv
	checks   []string
}

func (s *envSeen) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	s.mu.Lock()
	s.networks = append(s.networks, runner.EnvNetworkFrom(ctx))
	s.vars = append(s.vars, runner.EnvVarsFrom(ctx))
	s.testEnv = append(s.testEnv, runner.TestEnvFrom(ctx))
	s.mu.Unlock()
	return s.fakeRunner.Execute(ctx, r)
}

func (s *envSeen) Check(ctx context.Context, d core.Demand, ws string, c core.Check, live io.Writer) (core.CheckResult, error) {
	s.mu.Lock()
	s.checks = append(s.checks, runner.EnvNetworkFrom(ctx))
	s.mu.Unlock()
	return s.fakeRunner.Check(ctx, d, ws, c, live)
}

func testEnvSpec() *core.DemandEnvSpec {
	return &core.DemandEnvSpec{Enabled: true, Image: "praxis-runner:test", Command: []string{"node", "/servico/servidor.mjs"}, Port: 8080, Mounts: []core.EnvMount{{From: "dados", To: "/dados", Mode: core.EnvCopy}, {From: "servico", To: "/servico", Mode: core.EnvShared}}, ReadyCommand: "true", ReadySeconds: 30, Variables: map[string]string{"DADOS_URL": "http://{host}:{porta}/", "DADOS_HOST": "{host}"}, MemoryMB: 256, CPUs: 1}
}

// envFixture is the fixture with a product that adheres to the environment of the demands (after the
// demand started: the demand keeps the product it froze), its reference and the fake service.
func envFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *envSeen, *fakeEnvs) {
	t.Helper()
	e, d, a, f, _ := fixture(t)
	seen := &envSeen{fakeRunner: f}
	e.Runner = seen
	envs := newFakeEnvs()
	e.Envs = envs
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.DemandEnvironment = testEnvSpec()
	e.Store.Put("product", p.ID, p)
	ref := EnvReferenceDir(e.Root, p)
	os.MkdirAll(filepath.Join(ref, "dados"), 0o750)
	os.MkdirAll(filepath.Join(ref, "servico"), 0o755)
	os.WriteFile(filepath.Join(ref, "dados", "registros.json"), []byte(`{"clientes":["A"]}`), 0o640)
	os.WriteFile(filepath.Join(ref, "servico", "servidor.mjs"), []byte("// serviço de dados de teste\n"), 0o644)
	return e, d, a, seen, envs
}

func envRecord(t *testing.T, e *Engine, id string) core.DemandEnv {
	t.Helper()
	var rec core.DemandEnv
	if err := e.Store.Get(core.DemandEnvKind, id, &rec); err != nil {
		t.Fatal("no record of the environment", err)
	}
	return rec
}

func envEventKinds(t *testing.T, e *Engine, id string) []string {
	t.Helper()
	events, _ := e.Store.Events(id, 0)
	out := []string{}
	for _, ev := range events {
		out = append(out, ev.Kind)
	}
	return out
}

func countKind(kinds []string, kind string) int {
	n := 0
	for _, k := range kinds {
		if k == kind {
			n++
		}
	}
	return n
}

func TestDemandEnvCreatedFromReferenceKeptAndGivenToTheStage(t *testing.T) {
	e, d, a, seen, envs := envFixture(t)
	ctx := context.Background()
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	rec := envRecord(t, e, d.ID)
	if rec.State != core.EnvRunning || rec.Generation != 1 || rec.Subnet != "10.231.0.16/28" || rec.IP != "10.231.0.18" || rec.Bytes == 0 || rec.Revision == "" {
		t.Fatalf("%+v", rec)
	}
	data := envDataDir(e.Root, d.ID)
	info, err := os.Stat(filepath.Join(data, "dados", "registros.json"))
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatal("copy without the mode of the reference", info, err)
	}
	if dir, _ := os.Stat(filepath.Join(data, "dados")); dir.Mode().Perm() != 0o750 {
		t.Fatal(dir.Mode())
	}
	if _, err := os.Stat(data + ".novo"); !os.IsNotExist(err) {
		t.Fatal("temporary copy left behind")
	}
	if len(envs.ups) != 1 {
		t.Fatal(envs.ups)
	}
	up := envs.ups[0]
	ref := EnvReferenceDir(e.Root, e.currentProduct(*d))
	if up.Name != "fake-amb-"+d.ID || up.IP != "10.231.0.18" || up.Range != "10.231.0.24/29" || up.Mounts["/dados"] != filepath.Join(data, "dados") || up.Mounts["/servico:ro"] != filepath.Join(ref, "servico") || up.ReadyCommand != "true" {
		t.Fatalf("%+v", up)
	}
	if seen.networks[0] != up.Name || strings.Join(seen.vars[0], " ") != "DADOS_HOST=10.231.0.18 DADOS_URL=http://10.231.0.18:8080/ PRAXIS_AMBIENTE=1 PRAXIS_AMBIENTE_HOST=10.231.0.18 PRAXIS_AMBIENTE_PORTA=8080" {
		t.Fatal(seen.networks, seen.vars)
	}
	if !strings.Contains(seen.prompts[core.Analysis], "AMBIENTE DA DEMANDA") || !strings.Contains(seen.prompts[core.Analysis], "DADOS_URL") {
		t.Fatal("the prompt does not say the environment is the demand's")
	}
	runs, _ := e.Store.Runs(d.ID)
	if runs[0].Environment == nil || runs[0].Environment.Action != core.EnvCreated || runs[0].Environment.Bytes == 0 || runs[0].Environment.Generation != 1 {
		t.Fatalf("%+v", runs[0].Environment)
	}
	if kinds := envEventKinds(t, e, d.ID); countKind(kinds, "environment_created") != 1 {
		t.Fatal(kinds)
	}
	// The next stage finds it up: no copy, no event, the same address; its checks join the network.
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if len(envs.ups) != 2 || envs.ups[1].IP != "10.231.0.18" {
		t.Fatal(envs.ups)
	}
	runs, _ = e.Store.Runs(d.ID)
	last := runs[0]
	for _, r := range runs {
		if r.StartedAt > last.StartedAt {
			last = r
		}
	}
	if last.Environment == nil || last.Environment.Action != core.EnvKept || last.Environment.Bytes != 0 {
		t.Fatalf("%+v", last.Environment)
	}
	if kinds := envEventKinds(t, e, d.ID); countKind(kinds, "environment_created") != 1 || countKind(kinds, "environment_started") != 0 {
		t.Fatal(kinds)
	}
	if len(seen.checks) == 0 || seen.checks[0] != up.Name {
		t.Fatal("official checks without the network of the environment", seen.checks)
	}
}

func TestDemandEnvVariableReplacesTheOneOfTheProduct(t *testing.T) {
	e, d, a, seen, _ := envFixture(t)
	secret, _ := e.Vault.Put("", `{"DADOS_HOST":"servidor-compartilhado","DADOS_SENHA":"senha-de-teste"}`)
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.TestEnv, p.TestEnvID = []string{"DADOS_HOST", "DADOS_SENHA"}, secret
	e.Store.Put("product", p.ID, p)
	d.Product.TestEnv, d.Product.TestEnvID = p.TestEnv, p.TestEnvID
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if env := seen.testEnv[0]; env["DADOS_SENHA"] != "senha-de-teste" || env["DADOS_HOST"] != "" {
		t.Fatal("the variable of the environment did not replace the one of the product", env.Names())
	}
}

func TestDemandEnvOffOrWithoutRegistrationIsAsBefore(t *testing.T) {
	for _, off := range []string{"switch", "registration"} {
		e, d, a, seen, envs := envFixture(t)
		if off == "switch" {
			set := core.DefaultSettings
			set.DemandEnvironments = "off"
			if err := e.Store.Put(core.SettingsKind, core.SettingsID, set); err != nil {
				t.Fatal(err)
			}
		} else {
			var p core.Product
			e.Store.Get("product", d.ProductID, &p)
			p.DemandEnvironment = nil
			e.Store.Put("product", p.ID, p)
		}
		for i := 0; i < 2; i++ {
			if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
				t.Fatal(err)
			}
		}
		recs, _ := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
		if len(envs.ups) != 0 || len(recs) != 0 {
			t.Fatal(off, envs.ups, recs)
		}
		for i := range seen.networks {
			if seen.networks[i] != "" || len(seen.vars[i]) != 0 {
				t.Fatal(off, seen.networks, seen.vars)
			}
		}
		for _, check := range seen.checks {
			if check != "" {
				t.Fatal(off, "check joined a network")
			}
		}
		for stage, prompt := range seen.prompts {
			if strings.Contains(prompt, "AMBIENTE DA DEMANDA") {
				t.Fatal(off, stage)
			}
		}
		runs, _ := e.Store.Runs(d.ID)
		for _, r := range runs {
			b, _ := json.Marshal(r)
			if r.Environment != nil || strings.Contains(string(b), `"environment"`) {
				t.Fatal(off, string(b))
			}
		}
		if _, err := os.Stat(filepath.Join(e.Root, envFolder, "demandas")); !os.IsNotExist(err) {
			t.Fatal(off, "a folder of copies exists")
		}
	}
}

// The keys of the checks, of the base and of the book are, without an environment of the demand, the
// bytes of before (decision 93, 94 and 96).
func TestDemandEnvKeysAreTheOnesOfBeforeWithoutIt(t *testing.T) {
	d := core.Demand{DatabaseSelection: &core.DatabaseSelection{ProfileID: "p1", Reference: "BASE"}}
	before, _ := json.Marshal(struct {
		Revision string
		Binding  *core.InputBinding
		Database *core.DatabaseSelection
		Sources  []core.DemandSource
	}{Database: d.DatabaseSelection})
	if envPrint(context.Background(), d) != reuseHash(before) {
		t.Fatal("the print of the environment of the book changed without an environment of the demand")
	}
	u := &envUse{revision: "abc", reference: "def"}
	ctx := context.WithValue(context.Background(), envUseKey{}, u)
	if envPrint(ctx, d) == reuseHash(before) || envRevision(ctx) != "abc" || envReferenceRevision(ctx) != "def" {
		t.Fatal("the environment of the demand is not in the keys")
	}
}

func TestDemandEnvReferenceMissingStopsForWhoeverAdministers(t *testing.T) {
	e, d, a, _, envs := envFixture(t)
	ref := EnvReferenceDir(e.Root, e.currentProduct(*d))
	os.RemoveAll(filepath.Join(ref, "servico"))
	before := d.ExecutionBudget
	err := e.Step(context.Background(), d, stageAgent(a, d.Stage))
	var cfg *envConfigError
	if !errors.As(err, &cfg) || !strings.Contains(err.Error(), "falta servico") || len(envs.ups) != 0 {
		t.Fatal(err, envs.ups)
	}
	if d.ExecutionBudget.Attempts != before.Attempts {
		t.Fatal("a stage that did not start spent an attempt")
	}
	if class, _ := recoveryClass(*d, err); class != core.RecoverEnvConfig {
		t.Fatal(class)
	}
	if !d.AutoRetry || !e.recoverStage(d, err, before) {
		t.Fatal("not handled as a failure of the Praxis")
	}
	if d.Status != "failed" || d.Recovery == nil || d.Recovery.Stop == nil || d.Recovery.Stop.Class != core.RecoverEnvConfig || d.Recovery.Stop.Watch != 0 || !core.PlatformStopped(*d) {
		t.Fatalf("%+v", d.Recovery)
	}
	if !strings.Contains(d.Error, "sem nova tentativa automática") || !strings.Contains(d.Error, "falta servico") {
		t.Fatal(d.Error)
	}
	// It never comes back by itself.
	e.mu.Lock()
	e.watchRecovery([]core.Demand{*d}, time.Now().Add(48*time.Hour))
	e.mu.Unlock()
	var stored core.Demand
	e.Store.Get("demand", d.ID, &stored)
	if stored.Status == "queued" {
		t.Fatal("configuration error re-entered by itself")
	}
	// The whole folder missing says so too.
	os.RemoveAll(ref)
	if _, err := e.envReference(e.currentProduct(*d), *testEnvSpec()); err == nil || !strings.Contains(err.Error(), "não existe") {
		t.Fatal(err)
	}
}

func TestDemandEnvCancelledInTheMiddleLeavesNothing(t *testing.T) {
	e, d, a, _, envs := envFixture(t)
	envs.blockUp, envs.upCalled = make(chan struct{}), make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- e.Step(ctx, d, stageAgent(a, d.Stage)) }()
	<-envs.upCalled
	cancel()
	if err := <-done; err == nil {
		t.Fatal("cancelled stage ended well")
	}
	data := envDataDir(e.Root, d.ID)
	for _, p := range []string{data, data + ".novo"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("left behind", p)
		}
	}
	var rec core.DemandEnv
	if e.Store.Get(core.DemandEnvKind, d.ID, &rec) == nil {
		t.Fatalf("record left behind %+v", rec)
	}
	if len(envs.removes) == 0 || envs.removes[0] != "fake-amb-"+d.ID || len(envs.exists) != 0 {
		t.Fatal("container or network left behind", envs.removes, envs.exists)
	}
	// A copy cancelled before it ends leaves no temporary folder either.
	p := e.currentProduct(*d)
	ref, err := e.envReference(p, *p.DemandEnvironment)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := e.envCopy(cancelled, *p.DemandEnvironment, ref, data); err == nil {
		t.Fatal("cancelled copy ended well")
	}
	for _, p := range []string{data, data + ".novo"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("left behind", p)
		}
	}
}

func TestDemandEnvStopsOutOfTheQueueAndIsRemovedByTimeAndRecreated(t *testing.T) {
	e, d, a, _, envs := envFixture(t)
	ctx := context.Background()
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	name := "fake-amb-" + d.ID
	// Paused by a person: the service stops, the data stay.
	d.Status = "paused"
	e.Store.Put("demand", d.ID, d)
	e.mu.Lock()
	e.envLeft(*d)
	e.mu.Unlock()
	e.wg.Wait()
	rec := envRecord(t, e, d.ID)
	if rec.State != core.EnvStopped || rec.StoppedAt == "" || envs.running[name] || len(envs.stops) != 1 {
		t.Fatalf("%+v %v", rec, envs.stops)
	}
	if _, err := os.Stat(envDataDir(e.Root, d.ID)); err != nil {
		t.Fatal("data gone with the stop")
	}
	// Two days stopped: it stays.
	e.sweepEnvs(ctx, 0, time.Now().Add(48*time.Hour))
	if envRecord(t, e, d.ID).State != core.EnvStopped {
		t.Fatal("removed before the days stopped")
	}
	// Three days stopped: removed, with the reason.
	e.sweepEnvs(ctx, 0, time.Now().Add(73*time.Hour))
	rec = envRecord(t, e, d.ID)
	if rec.State != core.EnvRemoved || !strings.Contains(rec.RemovedWhy, "3 dia(s)") || envs.exists[name] {
		t.Fatalf("%+v", rec)
	}
	if _, err := os.Stat(envDataDir(e.Root, d.ID)); !os.IsNotExist(err) {
		t.Fatal("data left behind")
	}
	// The demand comes back: a new copy, with an event.
	d.Status = "running"
	e.Store.Put("demand", d.ID, d)
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	rec = envRecord(t, e, d.ID)
	kinds := envEventKinds(t, e, d.ID)
	if rec.State != core.EnvRunning || rec.Generation != 2 || countKind(kinds, "environment_recreated") != 1 || countKind(kinds, "environment_removed") != 1 || countKind(kinds, "environment_stopped") != 1 {
		t.Fatal(rec, kinds)
	}
	// Ended: kept 72 hours after its stop, then removed.
	d.Status = "pr_open"
	e.Store.Put("demand", d.ID, d)
	e.sweepEnvs(ctx, 0, time.Now())
	if envRecord(t, e, d.ID).State != core.EnvStopped {
		t.Fatal("ended demand kept its service up")
	}
	e.sweepEnvs(ctx, 0, time.Now().Add(71*time.Hour))
	if envRecord(t, e, d.ID).State != core.EnvStopped {
		t.Fatal("removed before 72 hours")
	}
	e.sweepEnvs(ctx, 0, time.Now().Add(73*time.Hour))
	if rec = envRecord(t, e, d.ID); rec.State != core.EnvRemoved || !strings.Contains(rec.RemovedWhy, "72 h depois do fim") {
		t.Fatalf("%+v", rec)
	}
}

func TestDemandEnvSweepRemovesOrphansAndEnvsOfDemandsGone(t *testing.T) {
	e, d, a, _, envs := envFixture(t)
	ctx := context.Background()
	if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	// Orphans: a container of a creation interrupted, folders without a record.
	envs.exists["fake-amb-orfao"] = true
	for _, dir := range []string{envDataDir(e.Root, "orfao"), envDataDir(e.Root, "outra") + ".novo", envBaseDir(e.Root, "run1")} {
		os.MkdirAll(dir, 0o700)
	}
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	e.sweepEnvs(ctx, 0, time.Now().Add(30*24*time.Hour))
	if envs.exists["fake-amb-orfao"] || !envs.exists["fake-amb-"+d.ID] || !envs.running["fake-amb-"+d.ID] {
		t.Fatal("orphan kept, or the environment of a demand in the queue touched", envs.exists)
	}
	for _, dir := range []string{envDataDir(e.Root, "orfao"), envDataDir(e.Root, "outra") + ".novo", envBaseDir(e.Root, "run1")} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("orphan folder kept", dir)
		}
	}
	if _, err := os.Stat(envDataDir(e.Root, d.ID)); err != nil {
		t.Fatal("data of a demand in the queue removed")
	}
	// The demand is gone: its environment goes, and its record.
	e.Store.Delete("demand", d.ID)
	e.sweepEnvs(ctx, 0, time.Now())
	var rec core.DemandEnv
	if e.Store.Get(core.DemandEnvKind, d.ID, &rec) == nil || envs.exists["fake-amb-"+d.ID] {
		t.Fatal("environment of a demand that does not exist kept")
	}
}

func TestDemandEnvDiskCeilingWaitsWithoutAnAgentAndFreesRoom(t *testing.T) {
	e, d, a, _, envs := envFixture(t)
	ctx := context.Background()
	set := core.DefaultSettings
	set.EnvironmentMaxGB = 1
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	e.Store.Put("agent", a.ID, a)
	mb := int64(1 << 20)
	mk := func(status string, state string, stopped time.Duration) core.Demand {
		x := core.Demand{ID: core.ID(), ProductID: d.ProductID, Product: d.Product, Title: status, Status: status, Stage: core.Development, Iteration: 1, CreatedAt: core.Now()}
		e.Store.Put("demand", x.ID, x)
		os.MkdirAll(envDataDir(e.Root, x.ID), 0o700)
		rec := core.DemandEnv{DemandID: x.ID, ProductID: x.ProductID, Name: "fake-amb-" + x.ID, Subnet: "10.231.9.0/28", IP: "10.231.9.2", Port: 8080, State: state, Bytes: 600 * mb, Generation: 1, CreatedAt: core.Now(), UsedAt: core.Now()}
		if state == core.EnvStopped {
			rec.StoppedAt = time.Now().Add(-stopped).UTC().Format(time.RFC3339Nano)
		}
		e.Store.Put(core.DemandEnvKind, x.ID, rec)
		envs.exists[rec.Name] = true
		return x
	}
	ended := mk("pr_open", core.EnvStopped, time.Hour)
	paused := mk("paused", core.EnvStopped, 2*time.Hour)
	queued := mk("running", core.EnvRunning, 0)
	// The size of the reference, as the creation measures it.
	e.envMu.Lock()
	e.envRefSize = map[string]int64{d.ProductID: 100 * mb}
	e.envMu.Unlock()
	d.Status, d.Stage = "queued", core.Analysis
	e.Store.Put("demand", d.ID, d)
	// The first round holds the demand while another sweep runs, so its request for room is not
	// heard; the next one, still holding it, frees room for it. The sweep of the first round is
	// held here: left to the clock, the sweep by the time sometimes ended before the hold asked for
	// room, the room was free one round earlier and the demand started in the second one.
	e.envSweeping.Store(true)
	e.Tick(ctx)
	e.wg.Wait()
	e.envSweeping.Store(false)
	e.Tick(ctx)
	e.wg.Wait()
	e.mu.Lock()
	_, started := e.active[d.ID]
	waits := len(e.envWaits)
	e.mu.Unlock()
	if started {
		t.Fatal("an agent was drawn for a demand over the ceiling")
	}
	if kinds := envEventKinds(t, e, d.ID); countKind(kinds, "environment_disk_wait") != 1 || countKind(kinds, "stage_started") != 0 || waits != 1 {
		t.Fatal(kinds, waits)
	}
	// The sweep freed room: the ended first, then the one stopped the longest; never the one in the queue.
	if envRecord(t, e, ended.ID).State != core.EnvRemoved || envRecord(t, e, paused.ID).State != core.EnvRemoved || envRecord(t, e, queued.ID).State != core.EnvRunning {
		t.Fatal(envRecord(t, e, ended.ID).State, envRecord(t, e, paused.ID).State, envRecord(t, e, queued.ID).State)
	}
	if !strings.Contains(envRecord(t, e, ended.ID).RemovedWhy, "teto") {
		t.Fatal(envRecord(t, e, ended.ID).RemovedWhy)
	}
	// The next round fits.
	e.mu.Lock()
	recs, _ := store.List[core.DemandEnv](e.Store, core.DemandEnvKind)
	hold := e.envDiskHold(*d, e.currentProduct(*d), set, func() []core.DemandEnv { return recs })
	e.mu.Unlock()
	if hold {
		t.Fatal("still waiting with room")
	}
	report, err := e.Environments()
	if err != nil || len(report.Items) != 1 || report.MaxBytes != 1<<30 || report.UsedBytes != 600*mb {
		t.Fatalf("%+v %v", report, err)
	}
}

func TestRemoveEnvRefusesARunningDemand(t *testing.T) {
	e, d, a, _, envs := envFixture(t)
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	d.Status = "running"
	e.Store.Put("demand", d.ID, d)
	if err := e.RemoveEnv(context.Background(), d.ID, "Pessoa"); err == nil {
		t.Fatal("removed the environment of a running demand")
	}
	d.Status = "paused"
	e.Store.Put("demand", d.ID, d)
	if err := e.RemoveEnv(context.Background(), d.ID, "Pessoa"); err != nil {
		t.Fatal(err)
	}
	rec := envRecord(t, e, d.ID)
	if rec.State != core.EnvRemoved || rec.RemovedWhy != "removido por Pessoa" || envs.exists["fake-amb-"+d.ID] {
		t.Fatalf("%+v", rec)
	}
	if err := e.RemoveEnv(context.Background(), d.ID, "Pessoa"); err == nil {
		t.Fatal("removed twice")
	}
}

func TestDemandEnvBaseRoundRunsInATemporaryEnvironment(t *testing.T) {
	e, d, a, _, envs := envFixture(t)
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	p := e.currentProduct(*d)
	u := &envUse{name: "fake-amb-" + d.ID, spec: *p.DemandEnvironment, product: p}
	r := &core.Run{ID: core.ID(), Environment: &core.RunEnvironment{Action: core.EnvKept}}
	tmp, drop, err := e.baseEnv(context.Background(), *d, r, u)
	if err != nil {
		t.Fatal(err)
	}
	dir := envBaseDir(e.Root, r.ID)
	last := envs.ups[len(envs.ups)-1]
	if tmp.name != "fake-amb-b"+r.ID || last.Name != tmp.name || last.Mounts["/dados"] != filepath.Join(dir, "dados") || tmp.ip == envRecord(t, e, d.ID).IP || countKind(envEventKinds(t, e, d.ID), "environment_base") != 1 {
		t.Fatalf("%+v %+v", tmp, last)
	}
	if _, err := os.Stat(filepath.Join(dir, "dados", "registros.json")); err != nil {
		t.Fatal("temporary environment not copied from the reference")
	}
	if !e.envInUse(tmp.name) {
		t.Fatal("temporary environment not protected from the sweep")
	}
	drop()
	if _, err := os.Stat(dir); !os.IsNotExist(err) || envs.exists[tmp.name] || e.envInUse(tmp.name) {
		t.Fatal("temporary environment left behind")
	}
	if !envs.exists["fake-amb-"+d.ID] {
		t.Fatal("the environment of the demand was touched")
	}
}

// A service and a network of the name without a record (an undo whose removal failed, a store restored
// from a backup older than the environment) go before the copy: the new copy is the one mounted. A
// removal that fails copies nothing and is a failure of the infrastructure.
func TestDemandEnvLeftoverOfTheNameGoesBeforeTheCopy(t *testing.T) {
	e, d, _, _, envs := envFixture(t)
	ctx := context.Background()
	name := envs.EnvName(d.ID)
	data := envDataDir(e.Root, d.ID)
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(data, "antigo"), []byte("geração anterior"), 0o644)
	envs.exists[name], envs.running[name] = true, true
	envs.removeErr = errors.New("rede ainda em uso")
	_, err := e.prepareEnv(ctx, *d, &core.Run{ID: core.ID()})
	var infra *runner.InfrastructureError
	if !errors.As(err, &infra) || !strings.Contains(err.Error(), "não pôde ser removida") || len(envs.ups) != 0 {
		t.Fatal("a leftover that could not go was copied over", err, envs.ups)
	}
	if _, err := os.Stat(filepath.Join(data, "antigo")); err != nil {
		t.Fatal("copied over before the leftover went")
	}
	if err := e.Store.Get(core.DemandEnvKind, d.ID, &core.DemandEnv{}); err == nil {
		t.Fatal("record of an environment that was not created")
	}
	envs.removeErr = nil
	envs.onRemove = func(string) {
		if _, err := os.Stat(filepath.Join(data, "antigo")); err != nil {
			t.Error("the copy came before the removal of the leftover")
		}
	}
	r := &core.Run{ID: core.ID()}
	use, err := e.prepareEnv(ctx, *d, r)
	if err != nil {
		t.Fatal(err)
	}
	use.release()
	if len(envs.removes) != 1 || envs.removes[0] != name || len(envs.ups) != 1 || r.Environment.Action != core.EnvCreated {
		t.Fatal(envs.removes, envs.ups, r.Environment)
	}
	if _, err := os.Stat(filepath.Join(data, "antigo")); !os.IsNotExist(err) {
		t.Fatal("the folder of the leftover is still the one mounted")
	}
	if _, err := os.Stat(filepath.Join(data, "dados", "registros.json")); err != nil {
		t.Fatal("no new copy", err)
	}
}
