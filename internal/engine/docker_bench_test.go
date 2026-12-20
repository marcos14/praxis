package engine

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// The sessions per role and the bench (decisions 89 and 90), with real containers, the adapter of
// this tree and the fake CLIs of the test image. The tester asks for a correction in the first
// cycle and confirms it in the second: the developer and the tester each go on with their own
// conversation, from the prompt of return, with the workspace and the cache they left.
func TestDockerRoleSessionsAcrossCycles(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for name, harnesses := range map[string][2]string{"dev-claude-qa-codex": {"claude", "codex"}, "dev-codex-qa-claude": {"codex", "claude"}} {
		t.Run(name, func(t *testing.T) {
			e, d, a, _, pub := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			d.Description += " [qa-pede-correcao]"
			const secret = "valor-da-conversa-987"
			benchTestEnv(t, e, d, secret)
			mode := map[string]string{"claude": "claude_oauth", "codex": "api_key"}
			dev, qa, rv := a, a, a
			dev.Harness, dev.AuthMode = harnesses[0], mode[harnesses[0]]
			qa.ID, qa.Harness, qa.AuthMode = "independent-tester", harnesses[1], mode[harnesses[1]]
			rv.ID = "independent-reviewer"
			for _, x := range []core.Agent{dev, qa, rv} {
				e.Store.Put("agent", x.ID, x)
			}
			for i := 0; i < 10 && d.Status != "pr_open"; i++ {
				agent := map[core.Stage]core.Agent{core.Analysis: dev, core.Development: dev, core.Testing: qa, core.Review: rv, core.Publish: dev}[d.Stage]
				stage := d.Stage
				if err := e.Step(context.Background(), d, agent); err != nil {
					for _, r := range stageRuns(t, e, d) {
						t.Logf("%s %s %+v %s", r.Stage, r.Status, r.Session, core.JSON(r.Report))
					}
					t.Fatalf("%s: %v\n%s", stage, err, core.JSON(d.FindingsLedger))
				}
				e.Store.Put("demand", d.ID, d)
			}
			if d.Status != "pr_open" || pub.calls != 1 {
				t.Fatalf("%s %s", d.Status, d.Error)
			}
			runs := stageRuns(t, e, d)
			want := []struct {
				stage  core.Stage
				mode   string
				reason string
				entry  int
				bench  string
			}{
				{core.Analysis, core.SessionNew, core.SessionFirst, 1, core.BenchCold},
				{core.Development, core.SessionResumed, "", 2, core.BenchWarm},
				{core.Testing, core.SessionNew, core.SessionFirst, 1, core.BenchCold},
				{core.Development, core.SessionResumed, "", 3, core.BenchWarm},
				{core.Testing, core.SessionResumed, "", 2, core.BenchWarm},
				{core.Review, core.SessionNew, core.SessionFirst, 1, core.BenchCold},
			}
			if len(runs) != len(want) {
				t.Fatalf("%d runs", len(runs))
			}
			ids := map[string]string{}
			for i, w := range want {
				r, s := runs[i], runs[i].Session
				if r.Stage != w.stage || s == nil || s.Mode != w.mode || s.Reason != w.reason || s.Entry != w.entry || s.Number != 1 || s.Bench != w.bench || s.HarnessID == "" {
					t.Fatalf("run %d (%s %s): %+v", i, r.Stage, r.Status, s)
				}
				if id, ok := ids[s.Role]; ok && id != s.HarnessID {
					t.Fatalf("run %d: the role %s changed conversation: %s %s", i, s.Role, id, s.HarnessID)
				}
				ids[s.Role] = s.HarnessID
				activity := activityText(t, e, r.ID)
				if w.mode == core.SessionResumed && (!strings.Contains(activity, "reaberta") || !strings.Contains(activity, "lembrar a conversa")) {
					t.Fatalf("run %d resumed without the conversation:\n%s", i, activity)
				}
				prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "input", "prompt.txt"))
				if (w.mode == core.SessionResumed) != strings.HasPrefix(string(prompt), "VOLTA À DEMANDA") {
					t.Fatalf("run %d: prompt %.80q", i, prompt)
				}
				// Claude Code reports the context of the first call: a resumed conversation carries the turns.
				if agentHarness(r, dev, qa, rv) == "claude" && w.mode == core.SessionResumed && s.ContextTokens < 1000 {
					t.Fatalf("run %d: context %d", i, s.ContextTokens)
				}
			}
			// The workspace and the cache of each role came back; the developer's never reached the tester.
			for i, want := range map[int][]string{3: {"dependências já instaladas", "cache de development"}, 4: {"ferramenta do testador já instalada", "cache de testing"}} {
				activity := activityText(t, e, runs[i].ID)
				for _, w := range want {
					if !strings.Contains(activity, w) {
						t.Fatalf("run %d without %q:\n%s", i, w, activity)
					}
				}
			}
			if rs := d.Bench.Roles; rs[core.RoleDev].Entries != 3 || rs[core.RoleQA].Entries != 2 || rs[core.RoleReview].Entries != 1 {
				t.Fatalf("%+v %+v %+v", rs[core.RoleDev], rs[core.RoleQA], rs[core.RoleReview])
			}
			// The conversation at rest is masked like the log, and has no credential.
			bench := filepath.Join(e.Root, "benches", d.ID)
			filepath.WalkDir(bench, func(p string, entry fs.DirEntry, err error) error {
				if err == nil && entry.Type().IsRegular() {
					if strings.HasSuffix(p, "auth.json") || strings.HasSuffix(p, ".credentials.json") {
						t.Fatal("credential in the bench:", p)
					}
					if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) {
						t.Fatal("value of the test environment at rest in", p)
					}
				}
				return nil
			})
			if b, err := os.ReadFile(filepath.Join(bench, "qa", "session", harnesses[1], "conversa.log")); err != nil || !strings.Contains(string(b), "segredo [REDACTED]") {
				t.Fatal("the conversation of the tester was not masked:", string(b), err)
			}
			noSessionOutsideTheBench(t, e, d, bench)
			// The demand ended in a PR: the sweep removes its bench.
			e.sweepBenches(time.Now())
			var saved core.Demand
			e.Store.Get("demand", d.ID, &saved)
			if _, err := os.Stat(bench); !os.IsNotExist(err) || saved.Bench == nil || saved.Bench.RemovedAt == "" {
				t.Fatal("bench of an ended demand:", err, saved.Bench)
			}
		})
	}
}

// A conversation of the role that cannot be resumed (adjustment A of the plan): when the account
// cannot run at all, the conversation comes back untouched and the run fails with the error of the
// account; when only the conversation is gone, the adapter starts a new one with the whole prompt
// and the run is recorded as "lost".
func TestDockerRoleSessionLostAndRestored(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for _, harness := range []string{"claude", "codex"} {
		t.Run(harness, func(t *testing.T) {
			e, d, a, _, _ := fixture(t)
			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
			a.Harness, a.AuthMode = harness, map[string]string{"claude": "claude_oauth", "codex": "api_key"}[harness]
			e.Store.Put("agent", a.ID, a)
			if err := e.Step(context.Background(), d, a); err != nil {
				t.Fatal(err)
			}
			e.Store.Put("demand", d.ID, d)
			role := filepath.Join(e.Root, "benches", d.ID, "dev")
			conv := filepath.Join(role, "session", harness, "conversa.log")
			before, err := os.ReadFile(conv)
			if err != nil {
				t.Fatal(err)
			}
			id, _ := os.ReadFile(filepath.Join(role, "session", "session-id"))

			// The account has no use left: both attempts fail before any work.
			os.WriteFile(filepath.Join(role, "cache", "sem-cota"), []byte("x"), 0644)
			err = e.Step(context.Background(), d, a)
			if err == nil || !strings.Contains(err.Error(), "usage limit") {
				t.Fatal(err)
			}
			failed := lastRun(t, e, d)
			if failed.Lost != core.LostAccount || failed.Session == nil || failed.Session.Mode != core.SessionResumed {
				t.Fatalf("%s %+v", failed.Lost, failed.Session)
			}
			if after, _ := os.ReadFile(conv); string(after) != string(before) {
				t.Fatalf("the conversation changed:\n%s\n%s", before, after)
			}
			if again, _ := os.ReadFile(filepath.Join(role, "session", "session-id")); string(again) != string(id) {
				t.Fatal("the id of the conversation changed")
			}
			if _, err := os.Stat(filepath.Join(role, "session", ".anterior")); !os.IsNotExist(err) {
				t.Fatal("the aside folder stayed")
			}
			if rs := d.Bench.Roles[core.RoleDev]; rs.Number != 1 || rs.Entries != 1 {
				t.Fatalf("the failed resumption counted: %+v", rs)
			}
			if activity := activityText(t, e, failed.ID); !strings.Contains(activity, "vale o erro da retomada") {
				t.Fatal(activity)
			}

			// The conversation is gone (the harness lost it): a new one, with the whole prompt.
			os.Remove(filepath.Join(role, "cache", "sem-cota"))
			os.Remove(conv)
			d.Status = "running"
			if err := e.Step(context.Background(), d, a); err != nil {
				t.Fatal(err)
			}
			e.Store.Put("demand", d.ID, d)
			lost := lastRun(t, e, d)
			if s := lost.Session; s == nil || s.Mode != core.SessionNew || s.Reason != core.SessionLost || s.Number != 2 || s.Entry != 1 {
				t.Fatalf("%s %+v", lost.Status, lost.Session)
			}
			if activity := activityText(t, e, lost.ID); !strings.Contains(activity, "tenta uma conversa nova com o prompt completo") {
				t.Fatal(activity)
			}
			if rs := d.Bench.Roles[core.RoleDev]; rs.Number != 2 || rs.Entries != 1 || rs.LastRunID != lost.ID {
				t.Fatalf("%+v", rs)
			}
			// The second attempt of the adapter is part of the run: three runs, one entry per stage pass.
			if runs := stageRuns(t, e, d); len(runs) != 3 {
				t.Fatal(len(runs), "runs")
			}
		})
	}
}

// With the sessions per role off, the stages run as before the phase: a conversation per run,
// removed with it, and no bench.
func TestDockerRoleSessionsOffRunAsBefore(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, pub := fixture(t)
	set := core.DefaultSettings
	set.RoleSessions = "off"
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
	for i := 0; i < 5; i++ {
		stage := d.Stage
		if err := e.Step(context.Background(), d, stageAgent(a, stage)); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != "pr_open" || pub.calls != 1 || d.Bench != nil {
		t.Fatal(d.Status, d.Bench)
	}
	if _, err := os.Stat(filepath.Join(e.Root, "benches")); !os.IsNotExist(err) {
		t.Fatal("bench with the sessions off")
	}
	for _, r := range stageRuns(t, e, d) {
		prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "input", "prompt.txt"))
		if r.Session != nil || !strings.Contains(string(prompt), "REGISTRO DE ANDAMENTO") || strings.Contains(string(prompt), "NOTAS DO SEU PAPEL") {
			t.Fatalf("%s: %+v", r.Stage, r.Session)
		}
		if _, err := os.Stat(filepath.Join(e.Root, "runs", r.ID, runner.SessionDir)); !os.IsNotExist(err) {
			t.Fatal("the conversation of the run outlived it")
		}
		if activity := activityText(t, e, r.ID); strings.Contains(activity, "reaberta") {
			t.Fatal(r.Stage, "resumed with the sessions off")
		}
	}
}

// benchTestEnv gives the product a test environment with one value, which the fake CLI repeats in
// its conversation (FIXTURE_SEGREDO).
func benchTestEnv(t *testing.T, e *Engine, d *core.Demand, value string) {
	t.Helper()
	source := filepath.Join(filepath.Dir(d.Product.RepoURL), "source")
	os.MkdirAll(filepath.Join(source, ".praxis"), 0700)
	os.WriteFile(filepath.Join(source, ".praxis", "ambiente-teste.env"), []byte("# Segredo do ambiente de teste.\nFIXTURE_SEGREDO=\n"), 0644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "ambiente"}, {"push", d.Product.RepoURL, "main"}} {
		if out, err := gitops.Run(context.Background(), source, "", "", nil, args...); err != nil {
			t.Fatal(string(out), err)
		}
	}
	envID, err := e.Vault.Put("", `{"FIXTURE_SEGREDO":"`+value+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	d.Product.TestEnv, d.Product.TestEnvID = []string{"FIXTURE_SEGREDO"}, envID
	e.Store.Put("product", d.ProductID, d.Product)
}

// noSessionOutsideTheBench walks what the runs of the demand keep (inputs, outputs, artifacts,
// logs, activity) and the demand and runs as the API returns them: no file of a conversation and no
// path of the bench (adjustment E of the plan).
func noSessionOutsideTheBench(t *testing.T, e *Engine, d *core.Demand, bench string) {
	t.Helper()
	for _, r := range stageRuns(t, e, d) {
		root := filepath.Join(e.Root, "runs", r.ID)
		filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			switch entry.Name() {
			case "conversa.log", "conversa.json", "session-id", "praxis-session.json", runner.SessionDir:
				t.Fatal("file of a conversation outside the bench:", p)
			}
			if entry.Type().IsRegular() {
				b, _ := os.ReadFile(p)
				for _, bad := range []string{bench, "benches/" + d.ID, "/session/"} {
					if strings.Contains(string(b), bad) {
						t.Fatalf("%s holds %q", p, bad)
					}
				}
			}
			return nil
		})
		body := core.JSON(r)
		if strings.Contains(body, bench) || strings.Contains(body, "benches") {
			t.Fatal("path of the bench in the run:", body)
		}
	}
	if body := core.JSON(d); strings.Contains(body, bench) || strings.Contains(body, "benches") {
		t.Fatal("path of the bench in the demand")
	}
}

func stageRuns(t *testing.T, e *Engine, d *core.Demand) []core.Run {
	t.Helper()
	all, err := e.Store.Runs(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs := []core.Run{}
	for _, r := range all {
		if core.StageRun(r) {
			runs = append(runs, r)
		}
	}
	sort.SliceStable(runs, func(i, j int) bool { return earlier(runs[i].StartedAt, runs[j].StartedAt) })
	return runs
}

func activityText(t *testing.T, e *Engine, runID string) string {
	t.Helper()
	events, err := runner.ReadActivity(runner.ActivityPath(e.Root, runID), 0, 5000)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, ev := range events {
		b.WriteString(ev.Kind + " " + ev.Title + " " + ev.Detail + "\n")
	}
	// The outputs of the commands are in the log of the run.
	log, _ := os.ReadFile(filepath.Join(e.Root, "runs", runID, "run.log"))
	return b.String() + string(log)
}

func agentHarness(r core.Run, agents ...core.Agent) string {
	for _, a := range agents {
		if a.ID == r.AgentID {
			return a.Harness
		}
	}
	return ""
}
