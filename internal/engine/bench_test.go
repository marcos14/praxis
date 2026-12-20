package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// sessionRunner is the fake runner with the session of the adapter: a new conversation writes its
// id in the folder, a resumption needs it, and the result says how it went.
type sessionRunner struct {
	fakeRunner
	requests []runner.Request
	// fail makes the next run work in its conversation and end with this error.
	fail error
	// files are written in the session folder by each run (path: size), as a harness writes its
	// conversation and its caches.
	files map[string]int
}

func (s *sessionRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	s.requests = append(s.requests, r)
	res, err := s.fakeRunner.Execute(ctx, r)
	if r.Session != "" {
		mode := "new"
		if r.SessionMode == runner.SessionContinue {
			mode = "resumed"
		} else {
			os.MkdirAll(r.Session, 0700)
			os.WriteFile(filepath.Join(r.Session, "session-id"), []byte("conversa-"+r.Run.ID), 0600)
		}
		// The harness repeats the credential in its conversation: the controller masks it at rest.
		os.WriteFile(filepath.Join(r.Session, "conversa.jsonl"), []byte(`{"text":"vi `+r.Credential+`"}`+"\n"), 0600)
		for rel, size := range s.files {
			p := filepath.Join(r.Session, filepath.FromSlash(rel))
			os.MkdirAll(filepath.Dir(p), 0700)
			os.WriteFile(p, bytes.Repeat([]byte("x"), size), 0600)
		}
		res.Session = &runner.SessionInfo{Mode: mode, HarnessID: "conversa", Worked: true}
		res.SessionSaved = true
	}
	if s.fail != nil {
		err, s.fail = s.fail, nil
		return runner.Result{Session: res.Session, SessionSaved: res.SessionSaved}, err
	}
	return res, err
}

func (s *sessionRunner) last() runner.Request { return s.requests[len(s.requests)-1] }

func benchFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *sessionRunner) {
	t.Helper()
	e, d, a, _, _ := fixture(t)
	f := &sessionRunner{}
	e.Runner = f
	e.Store.Put("agent", a.ID, a)
	return e, d, a, f
}

func benchStep(t *testing.T, e *Engine, d *core.Demand, a core.Agent) core.Run {
	t.Helper()
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatalf("%s: %v", d.Stage, err)
	}
	e.Store.Put("demand", d.ID, d)
	return lastRun(t, e, d)
}

// The developer goes from the analysis to the development in the same conversation: the
// development receives the prompt of return, with the whole prompt to fall back to, and the run
// records the resumption.
func TestRoleSessionGoesFromTheAnalysisToTheDevelopment(t *testing.T) {
	e, d, a, f := benchFixture(t)
	first := benchStep(t, e, d, a)
	if s := first.Session; s == nil || s.Role != core.RoleDev || s.Mode != core.SessionNew || s.Reason != core.SessionFirst || s.Entry != 1 || s.Number != 1 {
		t.Fatalf("%+v", first.Session)
	}
	req := f.last()
	if req.Session != filepath.Join(e.Root, "benches", d.ID, "dev", "session") || req.SessionMode != "" || req.Progress != filepath.Join(e.Root, "benches", d.ID, "dev", "notas") || !strings.Contains(req.Prompt, "NOTAS DO SEU PAPEL") || strings.Contains(req.Prompt, "REGISTRO DE ANDAMENTO") {
		t.Fatalf("%s %s %s", req.Session, req.SessionMode, req.Progress)
	}
	if d.Stage != core.Development {
		t.Fatal(d.Stage)
	}
	second := benchStep(t, e, d, a)
	req = f.last()
	if req.SessionMode != runner.SessionContinue || !strings.HasPrefix(req.Prompt, "VOLTA À DEMANDA: Desenvolvimento, 2ª entrada") || !strings.Contains(req.Prompt, "A ANÁLISE FOI APROVADA") || req.PromptFull == "" || strings.HasPrefix(req.PromptFull, "VOLTA") {
		t.Fatalf("%s\n---\n%s", req.SessionMode, req.Prompt)
	}
	if s := second.Session; s == nil || s.Mode != core.SessionResumed || s.Entry != 2 || s.Number != 1 || s.HarnessID != "conversa" {
		t.Fatalf("%+v", second.Session)
	}
	rs := d.Bench.Roles[core.RoleDev]
	if rs.Entries != 2 || rs.LastRunID != second.ID || rs.AgentID != a.ID || len(rs.Sections) == 0 {
		t.Fatalf("%+v", rs)
	}
	// The conversation at rest has no credential value of the run.
	b, _ := os.ReadFile(filepath.Join(e.Root, "benches", d.ID, "dev", "session", "conversa.jsonl"))
	if strings.Contains(string(b), "test-secret-not-real") || !strings.Contains(string(b), "[REDACTED]") {
		t.Fatal(string(b))
	}
}

// With the sessions per role off, a stage runs as before the decision: no bench, no session of
// the role, the notes of the stage and the whole prompt.
func TestRoleSessionsOffKeepsTheRunAsBefore(t *testing.T) {
	e, d, a, f := benchFixture(t)
	set := core.DefaultSettings
	set.RoleSessions = "off"
	if err := e.Store.Put(core.SettingsKind, core.SettingsID, set); err != nil {
		t.Fatal(err)
	}
	for d.Stage != core.Publish {
		stage := d.Stage
		run := benchStep(t, e, d, stageAgent(a, stage))
		req := f.last()
		if run.Session != nil || req.Session != "" || req.SessionMode != "" || req.PromptFull != "" || req.ReturnPatch != nil || req.Cache != "" {
			t.Fatalf("%s: %+v %q %q", stage, run.Session, req.Session, req.SessionMode)
		}
		if !strings.Contains(req.Progress, filepath.Join(e.Root, "progress", d.ID)) || !strings.Contains(req.Prompt, "REGISTRO DE ANDAMENTO") || strings.Contains(req.Prompt, "NOTAS DO SEU PAPEL") || strings.Contains(req.Prompt, "VOLTA À DEMANDA") || strings.Contains(req.Prompt, "NOTAS DE PASSAGEM") {
			t.Fatalf("%s: %s", stage, req.Progress)
		}
	}
	if d.Bench != nil {
		t.Fatalf("%+v", d.Bench)
	}
	if _, err := os.Stat(filepath.Join(e.Root, "benches")); !os.IsNotExist(err) {
		t.Fatal("bench created with the sessions off")
	}
	// The choice of the account is the draw of before.
	agents := []core.Agent{a}
	if got, ok, wait := e.chooseFor(agents, *d, nil, time.Now()); wait != nil || (ok && got.ID != a.ID) {
		t.Fatal(got, ok, wait)
	}
}

// A demand in course when the phase was published has no bench: its next stage starts a new
// conversation, as a first entry, without error.
func TestRoleSessionOfADemandFromBeforeThePhase(t *testing.T) {
	e, d, a, f := benchFixture(t)
	d.Stage, d.Iteration = core.Testing, 2
	old := core.Run{ID: core.ID(), DemandID: d.ID, Stage: core.Testing, AgentID: "independent-tester", Iteration: 1, Status: "changes_requested", StartedAt: "2026-12-19T10:00:00Z", FinishedAt: "2026-12-19T10:05:00Z", Report: &core.Report{Verdict: "changes_requested", Summary: "Faltou o negativo."}}
	e.Store.Put("run", old.ID, old)
	e.Store.Put("demand", d.ID, d)
	run := benchStep(t, e, d, stageAgent(a, core.Testing))
	if s := run.Session; s == nil || s.Mode != core.SessionNew || s.Reason != core.SessionFirst || s.Number != 1 {
		t.Fatalf("%+v", run.Session)
	}
	// The role had delivered before the record: the new conversation gets the notes of passage.
	if req := f.last(); !strings.Contains(req.Prompt, "NOTAS DE PASSAGEM") || !strings.Contains(req.Prompt, "Faltou o negativo.") {
		t.Fatal(req.Prompt)
	}
}

// Another account takes the role: a new conversation, numbered, with the notes of passage.
func TestRoleSessionOnAnotherAccountStartsAnother(t *testing.T) {
	e, d, a, f := benchFixture(t)
	benchStep(t, e, d, a)
	b := a
	b.ID, b.Name = core.ID(), "Outra conta"
	e.Store.Put("agent", b.ID, b)
	run := benchStep(t, e, d, b)
	if s := run.Session; s == nil || s.Mode != core.SessionNew || s.Reason != core.SessionAccount || s.Number != 2 || s.Entry != 1 {
		t.Fatalf("%+v", run.Session)
	}
	if req := f.last(); req.SessionMode != "" || !strings.Contains(req.Prompt, "NOTAS DE PASSAGEM") || !strings.Contains(req.Prompt, "a conta que a mantinha") {
		t.Fatal(req.Prompt)
	}
	if rs := d.Bench.Roles[core.RoleDev]; rs.AgentID != b.ID || rs.Number != 2 || rs.Entries != 1 {
		t.Fatalf("%+v", rs)
	}
}

// Past the ceiling of entries the next entry starts a new conversation.
func TestRoleSessionCeilingOfEntries(t *testing.T) {
	e, d, a, f := benchFixture(t)
	set := core.DefaultSettings
	set.SessionMaxEntries = 1
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	benchStep(t, e, d, a)
	run := benchStep(t, e, d, a)
	if s := run.Session; s.Mode != core.SessionNew || s.Reason != core.SessionCeilingEntries || s.Number != 2 {
		t.Fatalf("%+v", s)
	}
	if req := f.last(); !strings.Contains(req.Prompt, "teto de entradas") {
		t.Fatal(req.Prompt)
	}
}

// The ceiling of size counts the conversation of the harness, not the caches it downloads into its
// folder: a Codex session with tens of megabytes of plugins goes on until its rollouts reach it.
func TestRoleSessionCeilingOfSizeCountsOnlyTheConversation(t *testing.T) {
	e, d, a, f := benchFixture(t)
	set := core.DefaultSettings
	set.SessionMaxMB = 1
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	f.files = map[string]int{"codex/plugins/cache/modelos.bin": 3 << 20, "codex/cache/codex_apps_tools/x.json": 1 << 20, "codex/sessions/2026/12/20/rollout-1.jsonl": 100 << 10}
	benchStep(t, e, d, a)
	run := benchStep(t, e, d, a)
	if s := run.Session; s.Mode != core.SessionResumed || s.Bytes != 100<<10 {
		t.Fatalf("the caches counted as conversation: %+v", s)
	}
	// They are not counted, and they stay: the resumption may use them.
	if info, err := os.Stat(filepath.Join(e.Root, "benches", d.ID, "dev", "session", "codex", "plugins", "cache", "modelos.bin")); err != nil || info.Size() != 3<<20 {
		t.Fatal("the cache of the harness was removed:", err)
	}
	// The same session whose rollouts reach the ceiling starts again.
	e, d, a, f = benchFixture(t)
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	f.files = map[string]int{"codex/sessions/2026/12/20/rollout-1.jsonl": 1 << 20}
	benchStep(t, e, d, a)
	run = benchStep(t, e, d, a)
	if s := run.Session; s.Mode != core.SessionNew || s.Reason != core.SessionCeilingSize {
		t.Fatalf("%+v", s)
	}
}

// The account of the role: taken when it can, waited for when it is busy or in a short usage limit,
// and replaced when the wait is over or the limit is long.
func TestChooseForKeepsTheAccountOfTheRole(t *testing.T) {
	e, d, a, _ := benchFixture(t)
	a.Roles = core.AgentStages
	other := a
	other.ID, other.Name, other.Roles = core.ID(), "Outra", []core.Stage{core.Analysis, core.Development}
	tester, reviewer := a, a
	tester.ID, tester.Roles = core.ID(), []core.Stage{core.Testing}
	reviewer.ID, reviewer.Roles = core.ID(), []core.Stage{core.Review}
	agents := []core.Agent{a, other, tester, reviewer}
	d.Stage = core.Development
	d.Bench = &core.Bench{Roles: map[string]*core.RoleSession{core.RoleDev: {AgentID: a.ID, Harness: a.Harness, Number: 1, Entries: 1}}}
	now := time.Now()
	for i := 0; i < 20; i++ {
		if got, ok, wait := e.chooseFor(agents, *d, map[string]bool{}, now); !ok || wait != nil || got.ID != a.ID {
			t.Fatal("the account of the role was not taken:", got.Name, ok, wait)
		}
	}
	// Busy: the demand waits, from the first time, up to the limit.
	_, ok, wait := e.chooseFor(agents, *d, map[string]bool{a.ID: true}, now)
	if ok || wait == nil || wait.Why != "busy" || wait.AgentID != a.ID {
		t.Fatal(ok, wait)
	}
	d.RoleWait = wait
	if _, _, again := e.chooseFor(agents, *d, map[string]bool{a.ID: true}, now.Add(10*time.Minute)); again == nil || again.Since != wait.Since {
		t.Fatal("the wait restarted:", again)
	}
	if got, ok, w := e.chooseFor(agents, *d, map[string]bool{a.ID: true}, now.Add(16*time.Minute)); !ok || w != nil || got.ID != other.ID {
		t.Fatal("the wait did not end in another account:", got.Name, ok, w)
	}
	d.RoleWait = nil
	// A usage limit that ends within the wait: wait for it; a longer one: another account at once.
	agents[0].CooldownUntil = now.Add(5 * time.Minute).UTC().Format(time.RFC3339Nano)
	if _, _, w := e.chooseFor(agents, *d, map[string]bool{}, now); w == nil || w.Why != "cooldown" || w.Until != agents[0].CooldownUntil {
		t.Fatal(w)
	}
	agents[0].CooldownUntil = now.Add(2 * time.Hour).UTC().Format(time.RFC3339Nano)
	if got, ok, w := e.chooseFor(agents, *d, map[string]bool{}, now); !ok || w != nil || got.ID != other.ID {
		t.Fatal(got.Name, ok, w)
	}
	// Disabled: another account at once.
	agents[0].CooldownUntil, agents[0].Enabled = "", false
	if got, ok, w := e.chooseFor(agents, *d, map[string]bool{}, now); !ok || w != nil || got.ID != other.ID {
		t.Fatal(got.Name, ok, w)
	}
}

// The analysis prefers, without forcing, an account that can go on into the development.
func TestChooseForPrefersADeveloperForTheAnalysis(t *testing.T) {
	e, d, a, _ := benchFixture(t)
	analyst := a
	analyst.ID, analyst.Roles = core.ID(), []core.Stage{core.Analysis}
	dev := a
	dev.ID, dev.Roles = core.ID(), []core.Stage{core.Analysis, core.Development}
	tester := a
	tester.ID, tester.Roles = core.ID(), []core.Stage{core.Testing}
	reviewer := a
	reviewer.ID, reviewer.Roles = core.ID(), []core.Stage{core.Review}
	agents := []core.Agent{analyst, dev, tester, reviewer}
	for i := 0; i < 20; i++ {
		if got, ok, _ := e.chooseFor(agents, *d, map[string]bool{}, time.Now()); !ok || got.ID != dev.ID {
			t.Fatal("the analysis went to an account that cannot develop")
		}
	}
	if got, ok, _ := e.chooseFor(agents, *d, map[string]bool{dev.ID: true}, time.Now()); !ok || got.ID != analyst.ID {
		t.Fatal("the preference forced a wait")
	}
}

// The bench of a demand that ended is removed by the sweep, and a person can start the sessions of
// a demand again, but not while it runs.
func TestBenchSweepAndReset(t *testing.T) {
	e, d, a, _ := benchFixture(t)
	benchStep(t, e, d, a)
	dir := filepath.Join(e.Root, "benches", d.ID)
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	d.Status = "running"
	e.Store.Put("demand", d.ID, d)
	if err := e.ResetBench(d.ID, "Ana"); err == nil {
		t.Fatal("reset while running")
	}
	d.Status = "queued"
	e.Store.Put("demand", d.ID, d)
	if err := e.ResetBench(d.ID, "Ana"); err != nil {
		t.Fatal(err)
	}
	var saved core.Demand
	e.Store.Get("demand", d.ID, &saved)
	if _, err := os.Stat(dir); !os.IsNotExist(err) || saved.Bench == nil || saved.Bench.RemovedAt == "" || saved.Bench.Roles != nil {
		t.Fatal(err, saved.Bench)
	}
	// The next entry of the role: a new conversation, "removed".
	run := benchStep(t, e, &saved, a)
	if run.Session.Reason != core.SessionRemoved {
		t.Fatalf("%+v", run.Session)
	}
	// Ended: the sweep removes it.
	saved.Status = "cancelled"
	e.Store.Put("demand", saved.ID, saved)
	e.sweepBenches(time.Now())
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the bench of an ended demand stayed")
	}
	// Idle past the limit: removed too, with an event.
	other, _ := func() (*core.Demand, error) {
		c := saved
		c.ID, c.Status, c.Bench = core.ID(), "queued", nil
		return &c, nil
	}()
	os.MkdirAll(filepath.Join(e.Root, "benches", other.ID, "dev", "session"), 0700)
	e.Store.Put("demand", other.ID, other)
	e.sweepBenches(time.Now().Add(8 * 24 * time.Hour))
	if _, err := os.Stat(filepath.Join(e.Root, "benches", other.ID)); !os.IsNotExist(err) {
		t.Fatal("the idle bench stayed")
	}
	// A folder of a demand that no longer exists goes too.
	os.MkdirAll(filepath.Join(e.Root, "benches", "sem-demanda"), 0700)
	e.sweepBenches(time.Now())
	if _, err := os.Stat(filepath.Join(e.Root, "benches", "sem-demanda")); !os.IsNotExist(err) {
		t.Fatal("orphan bench stayed")
	}
}

// A first entry of the role that worked in its conversation but ended without a report the
// controller took (refused, out of time) is still in the conversation: the next entry resumes it
// and says that the entry before did not deliver.
func TestRoleSessionResumesAnEntryThatDidNotDeliver(t *testing.T) {
	e, d, a, f := benchFixture(t)
	f.fail = errors.New("parecer ausente ou excede limite")
	if err := e.Step(context.Background(), d, a); err == nil {
		t.Fatal("the failed run passed")
	}
	e.Store.Put("demand", d.ID, d)
	failed := lastRun(t, e, d)
	rs := d.Bench.Roles[core.RoleDev]
	if rs.Entries != 1 || rs.LastRunID != failed.ID {
		t.Fatalf("%+v", rs)
	}
	d.Status = "running"
	second := benchStep(t, e, d, a)
	req := f.last()
	if second.Session.Mode != core.SessionResumed || second.Session.Entry != 2 || !strings.Contains(req.Prompt, "que terminou sem parecer aceito") {
		t.Fatalf("%+v\n%s", second.Session, req.Prompt)
	}
	if rs := d.Bench.Roles[core.RoleDev]; rs.LastRunID != second.ID || rs.Entries != 2 {
		t.Fatalf("%+v", rs)
	}
}

// The wait for the account of the role in the queue (decision 89): the demand shows why and until
// when, with one event, and is not written again at every tick; when the account comes back, the
// stage runs on it.
func TestTickWaitsForTheAccountOfTheRole(t *testing.T) {
	e, d, a, _ := benchFixture(t)
	accounts := team(t, e, a)
	mine := accounts[0]
	d.Stage, d.Status = core.Development, "queued"
	d.Bench = &core.Bench{Roles: map[string]*core.RoleSession{core.RoleDev: {AgentID: mine.ID, Harness: mine.Harness, Number: 1, Entries: 1}}}
	e.Store.Put("demand", d.ID, d)
	until := time.Now().Add(5 * time.Minute).UTC()
	mine.CooldownUntil = until.Format(time.RFC3339Nano)
	e.Store.Put("agent", mine.ID, mine)
	saved := tickDemand(t, e, d.ID)
	if saved.Status != "waiting_agent" || saved.RoleWait == nil || saved.RoleWait.Why != "cooldown" || !strings.HasPrefix(saved.Error, "Aguardando a conta do papel (Conta A, sem cota por pouco tempo) até ") {
		t.Fatalf("%s %+v", saved.Error, saved.RoleWait)
	}
	again := tickDemand(t, e, d.ID)
	if again.UpdatedAt != saved.UpdatedAt || strings.Count(eventKinds(t, e, d.ID), "waiting") != 1 {
		t.Fatal("the wait was written again:", again.UpdatedAt, saved.UpdatedAt, eventKinds(t, e, d.ID))
	}
	mine.CooldownUntil = ""
	e.Store.Put("agent", mine.ID, mine)
	ran := tickDemand(t, e, d.ID)
	if ran.RoleWait != nil || lastRun(t, e, &ran).AgentID != mine.ID {
		t.Fatalf("%s %+v", ran.Status, ran.RoleWait)
	}
}

// The bench of a demand is removed by the sweep, by a person or at the end of the stage that ended
// the demand while other writers may save the demand (a person who prioritizes it, a writer outside
// the engine lock): the removal, which can take long, never makes their change get lost, because
// only the bench is written after it, on the demand as it is then.
func TestBenchRemovalKeepsWhatOthersSaved(t *testing.T) {
	prioritize := func(e *Engine) func(string) {
		return func(id string) {
			var d core.Demand
			e.Store.Get("demand", id, &d)
			d.Priority, d.HumanNotes = true, append(d.HumanNotes, core.HumanNote{By: "Ana", Text: "nota salva durante a remoção"})
			e.Store.Put("demand", id, d)
		}
	}
	check := func(t *testing.T, e *Engine, id string) {
		t.Helper()
		var saved core.Demand
		e.Store.Get("demand", id, &saved)
		if !saved.Priority || len(saved.HumanNotes) == 0 || saved.Bench == nil || saved.Bench.RemovedAt == "" || saved.Bench.Roles != nil {
			t.Fatalf("priority %v notes %v bench %+v", saved.Priority, saved.HumanNotes, saved.Bench)
		}
		if _, err := os.Stat(filepath.Join(e.Root, "benches", id)); !os.IsNotExist(err) {
			t.Fatal("bench stayed:", err)
		}
	}
	t.Run("sweep", func(t *testing.T) {
		e, d, a, _ := benchFixture(t)
		benchStep(t, e, d, a)
		d.Status = "cancelled"
		e.Store.Put("demand", d.ID, d)
		e.benchRemoved = prioritize(e)
		e.mu.Lock()
		e.sweepBenches(time.Now())
		e.mu.Unlock()
		check(t, e, d.ID)
	})
	t.Run("reset", func(t *testing.T) {
		e, d, a, _ := benchFixture(t)
		benchStep(t, e, d, a)
		e.benchRemoved = prioritize(e)
		if err := e.ResetBench(d.ID, "Ana"); err != nil {
			t.Fatal(err)
		}
		check(t, e, d.ID)
	})
	t.Run("end of the stage", func(t *testing.T) {
		e, d, a, _ := benchFixture(t)
		team(t, e, a)
		for d.Stage != core.Publish {
			benchStep(t, e, d, stageAgent(a, d.Stage))
		}
		d.Status = "queued"
		e.Store.Put("demand", d.ID, d)
		e.benchRemoved = prioritize(e)
		if saved := tickDemand(t, e, d.ID); saved.Status != "pr_open" {
			t.Fatal(saved.Status, saved.Error)
		}
		check(t, e, d.ID)
	})
}
