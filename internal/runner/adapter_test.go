package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/marcos14/praxis/deploy"
	"github.com/marcos14/praxis/internal/core"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// adapterRun is one execution of the embedded deploy/adapter.mjs against a fake
// harness that replays a recorded output. No model is called.
type adapterRun struct {
	stdout, stderr string
	code           int
	root, out      string
	args           []string
}

const fixtureReport = `{"verdict":"passed","summary":"Compilou e os testes passaram.","plan":[],"assumptions":[],"findings":[],"evidence":[],"tests":[]}`

func runAdapter(t *testing.T, harness, fixture string, extra ...string) adapterRun {
	t.Helper()
	return runAdapterIn(t, t.TempDir(), false, harness, fixture, extra...)
}

// runAdapterIn runs the adapter in root, which a second run of the same stage shares with the
// first; resume asks it to reopen the session the first one kept.
func runAdapterIn(t *testing.T, root string, resume bool, harness, fixture string, extra ...string) adapterRun {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dirs := map[string]string{}
	for _, d := range []string{"input", "out", "auth", "work", "bin"} {
		dirs[d] = filepath.Join(root, d)
		os.MkdirAll(dirs[d], 0700)
	}
	mode := map[string]string{"claude": "claude_oauth", "codex": "codex_auth_json"}[harness]
	// An extra "@name=value" is a field of the request; any other one, a variable of the environment.
	request := map[string]string{"harness": harness, "model": "modelo-x", "effort": "high", "auth_mode": mode, "stage": "testing", "resume": map[bool]string{true: "1"}[resume]}
	var environment []string
	for _, e := range extra {
		if name, value, ok := strings.Cut(strings.TrimPrefix(e, "@"), "="); ok && strings.HasPrefix(e, "@") {
			request[name] = value
		} else {
			environment = append(environment, e)
		}
	}
	files := map[string]string{
		filepath.Join(dirs["input"], "request.json"):   core.JSON(request),
		filepath.Join(dirs["input"], "schema.json"):    ReportSchema,
		filepath.Join(dirs["input"], "prompt.txt"):     "Teste o pedido.",
		filepath.Join(dirs["input"], "mcp.json"):       `{"mcpServers":{}}`,
		filepath.Join(dirs["auth"], "credential.json"): `{"value":"sk-ant-oat01-fixture-credential"}`,
		filepath.Join(root, "adapter.mjs"):             string(deploy.Adapter),
		filepath.Join(dirs["bin"], "fake-harness.mjs"): mustRead(t, filepath.Join("testdata", "fake-harness.mjs")),
	}
	// The adapter resolves npm .cmd shims on Windows and runs the command by name elsewhere.
	if runtime.GOOS == "windows" {
		files[filepath.Join(dirs["bin"], harness+".cmd")] = "@ECHO off\r\nSET dp0=%~dp0\r\n\"%dp0%\\node.exe\" \"%dp0%\\fake-harness.mjs\" %*\r\n"
	} else {
		files[filepath.Join(dirs["bin"], harness)] = "#!/bin/sh\nexec node \"$(dirname \"$0\")/fake-harness.mjs\" \"$@\"\n"
	}
	for p, body := range files {
		if err := os.WriteFile(p, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	fixturePath, _ := filepath.Abs(filepath.Join("testdata", fixture))
	argsFile := filepath.Join(root, "args.json")
	cmd := exec.Command(node, filepath.Join(root, "adapter.mjs"))
	cmd.Env = append(os.Environ(), "PATH="+dirs["bin"]+string(os.PathListSeparator)+os.Getenv("PATH"),
		"PRAXIS_INPUT="+dirs["input"], "PRAXIS_OUT="+dirs["out"], "PRAXIS_AUTH="+dirs["auth"], "PRAXIS_WORKSPACE="+dirs["work"],
		"PRAXIS_FAKE_FIXTURE="+fixturePath, "PRAXIS_FAKE_ARGS="+argsFile, "PRAXIS_FAKE_REPORT="+fixtureReport)
	cmd.Env = append(cmd.Env, environment...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	run := adapterRun{stdout: stdout.String(), stderr: stderr.String(), root: root, out: dirs["out"]}
	if exit, ok := err.(*exec.ExitError); ok {
		run.code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(argsFile); err == nil {
		json.Unmarshal(b, &run.args)
	}
	return run
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// activity passes the adapter output through the controller's stream, as the
// executors do, and returns the stored events in a compact form.
func (a adapterRun) activity(t *testing.T) ([]string, string) {
	t.Helper()
	dir := filepath.Join(a.root, "run")
	os.MkdirAll(dir, 0700)
	s, err := newRunStream(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Write([]byte(a.stdout))
	s.Stderr().Write([]byte(a.stderr))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	events, err := ReadActivity(filepath.Join(dir, "activity.jsonl"), 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for i, e := range events {
		if e.Seq != i+1 || e.TS == "" {
			t.Fatalf("event %d: %+v", i, e)
		}
		line := strings.Join([]string{e.Kind, e.State, e.Op, e.Name}, "/") + " " + e.Title
		if e.Exit != nil {
			line += fmt.Sprintf(" (exit %d)", *e.Exit)
		}
		out = append(out, line)
	}
	return out, mustRead(t, filepath.Join(dir, "run.log"))
}

// rawLines are the stdout lines that are not activity: the harness output, unchanged.
func (a adapterRun) rawLines() []string {
	out := []string{}
	for _, line := range strings.Split(strings.TrimRight(a.stdout, "\n"), "\n") {
		if !strings.HasPrefix(line, ActivityPrefix) {
			out = append(out, strings.TrimRight(line, "\r"))
		}
	}
	return out
}

func expectEvents(t *testing.T, got, want []string, details string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("activity:\n%s\n\nwant:\n%s\n\nstdout:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"), details)
	}
}

func TestAdapterClaudeStreamProducesActivityAndReport(t *testing.T) {
	run := runAdapter(t, "claude", "claude-stream.jsonl")
	if run.code != 0 {
		t.Fatalf("exit %d\n%s\n%s", run.code, run.stdout, run.stderr)
	}
	joined := strings.Join(run.args, " ")
	if !strings.Contains(joined, "-p --output-format stream-json --verbose --json-schema") {
		t.Fatal("claude flags:", joined)
	}
	report := mustRead(t, filepath.Join(run.out, "report.json"))
	if !strings.Contains(report, `"summary":"Testes independentes passaram."`) || !json.Valid([]byte(report)) {
		t.Fatal(report)
	}
	fixture := strings.Split(strings.TrimRight(strings.ReplaceAll(mustRead(t, filepath.Join("testdata", "claude-stream.jsonl")), "\r", ""), "\n"), "\n")
	if raw := run.rawLines(); len(raw) != len(fixture) || !strings.HasPrefix(raw[0], `{"type":"system","subtype":"init"`) || !strings.HasPrefix(raw[len(raw)-1], `{"type":"result"`) {
		t.Fatalf("raw harness output not forwarded intact: %d lines, want %d", len(raw), len(fixture))
	}
	events, log := run.activity(t)
	expectEvents(t, events, []string{
		"info/// Sessão Claude Code iniciada · claude-opus-5-5",
		"text/// Vou ler o modelo e rodar os testes.",
		"file/started/read/ src/Livros.Model.pas",
		"file/done/read/ src/Livros.Model.pas",
		"file/started/edit/ src/Livros.Model.pas",
		"file/done/edit/ src/Livros.Model.pas",
		"command/started// go test ./...",
		"info/// Nova tentativa da API (1/10): overloaded",
		"command/done// go test ./...",
		"command/started// dcc32 Livros.dpr",
		"command/failed// dcc32 Livros.dpr",
		"tool/started//Grep TLivro em src",
		"tool/done//Grep TLivro em src",
		"file/started/write/ tests/Livros.Tests.pas",
		"file/done/write/ tests/Livros.Tests.pas",
		"tool/done//TodoWrite plano: 1 de 2 itens concluídos",
		"result//passed/ Testes independentes passaram.",
	}, run.stdout)
	if !strings.Contains(log, `{"type":"result"`) || !strings.Contains(log, "fake harness stderr line") || strings.Contains(log, ActivityPrefix) {
		t.Fatal("run.log must keep the raw harness output and stderr:\n" + log)
	}
	list, _ := ReadActivity(filepath.Join(run.root, "run", "activity.jsonl"), 0, 100)
	if list[8].Detail != "ok  \tlivros\t0.2s" || list[10].Detail != "Fatal: F1026 File not found: 'Livros.dpr'" || list[6].Ref != "toolu_03" || list[8].Ref != "toolu_03" {
		t.Fatalf("%+v\n%+v", list[8], list[10])
	}
	if !strings.Contains(list[16].Detail, "duração 81 s · 9 turnos · custo estimado US$ 0.42") {
		t.Fatal(list[16].Detail)
	}
}

func TestAdapterCodexProducesActivity(t *testing.T) {
	run := runAdapter(t, "codex", "codex-exec.jsonl")
	if run.code != 0 {
		t.Fatalf("exit %d\n%s\n%s", run.code, run.stdout, run.stderr)
	}
	if len(run.rawLines()) != 17 {
		t.Fatalf("raw output: %d lines", len(run.rawLines()))
	}
	events, _ := run.activity(t)
	// Command titles come from real Windows runs: Codex joins the shell arguments in POSIX
	// quoting, and the title shows the command without its quoting and escapes.
	expectEvents(t, events, []string{
		"info/// Sessão Codex iniciada",
		"text/// Vou compilar e rodar os testes.",
		"command/started// dcc32 -B Livros.dpr",
		"command/done// dcc32 -B Livros.dpr (exit 0)",
		"command/started// npm test",
		"command/failed// npm test (exit 1)",
		`command/started// git status --short; Test-Path 'C:\Program Files (x86)\Embarcadero\Studio\23.0\bin\rsvars.bat'`,
		`command/started// rg --files --hidden -g '!.git'`,
		`command/started// call "C:\Program Files (x86)\Embarcadero\Studio\23.0\bin\rsvars.bat" dcc32 -B Livros.dpr`,
		`command/started// git apply --check C:\w\input\change.patch; if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }; rg -n '^diff' x`,
		"file/done/edit/ src/Livros.Model.pas",
		"file/done/create/ tests/Novo.pas",
		"tool/done//Plano plano: 1 de 2 itens concluídos",
		"result//passed/ Compilou e os testes passaram.",
	}, run.stdout)
}

// The model and the effort of the request reach each harness the way it takes them; in Codex both
// come before the "-" of the prompt.
func TestAdapterPassesModelAndEffort(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "env.json")
	run := runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_FAKE_ENV="+envFile)
	if args := strings.Join(run.args, " "); run.code != 0 || !strings.HasSuffix(args, "--model modelo-x") || !strings.Contains(mustRead(t, envFile), `"CLAUDE_CODE_EFFORT_LEVEL":"high"`) {
		t.Fatal(run.code, args, mustRead(t, envFile))
	}
	run = runAdapter(t, "codex", "codex-exec.jsonl")
	if args := strings.Join(run.args, " "); run.code != 0 || !strings.HasSuffix(args, `--model modelo-x -c model_reasoning_effort="high" -`) {
		t.Fatal(run.code, args)
	}
}

// A turn after the report (the agent scheduled its own return, or a command it left in the
// background ended) closes with a result of its own, without a report. The report already delivered
// is the one of the stage; only a newer report replaces it.
func TestAdapterKeepsTheReportDeliveredBeforeALaterTurn(t *testing.T) {
	fixture := strings.TrimRight(mustRead(t, filepath.Join("testdata", "claude-stream.jsonl")), "\r\n")
	late := `{"type":"result","subtype":"success","is_error":false,"num_turns":1,"total_cost_usd":0.5,"result":"O parecer já foi entregue."}`
	dir := t.TempDir()
	file := filepath.Join(dir, "late.jsonl")
	os.WriteFile(file, []byte(fixture+"\n"+late+"\n"), 0600)
	run := runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_FAKE_FIXTURE="+file, "PRAXIS_SESSION="+filepath.Join(dir, "session"))
	if run.code != 0 {
		t.Fatalf("exit %d\n%s", run.code, run.stderr)
	}
	if report := mustRead(t, filepath.Join(run.out, "report.json")); !strings.Contains(report, `"summary":"Testes independentes passaram."`) {
		t.Fatal(report)
	}
	events, _ := run.activity(t)
	if n := len(events); n < 2 || events[n-2] != "result//passed/ Testes independentes passaram." || events[n-1] != "info/// Turno depois do parecer: vale o parecer já entregue" {
		t.Fatal(events)
	}
	// The turns add up; the cost of the last result is already the one of the whole process.
	if info := mustRead(t, filepath.Join(run.out, "praxis-session.json")); !strings.Contains(info, `"turns":10`) || !strings.Contains(info, `"cost_usd":0.5`) {
		t.Fatal(info)
	}
	// The stage is one turn: the agent cannot schedule its own return.
	if args := strings.Join(run.args, " "); !strings.Contains(args, "--disallowedTools ScheduleWakeup,CronCreate") {
		t.Fatal(args)
	}

	// A later turn that fails does not undo the report either.
	failed := `{"type":"result","subtype":"error_during_execution","is_error":true,"num_turns":1,"result":"falha"}`
	os.WriteFile(file, []byte(fixture+"\n"+failed+"\n"), 0600)
	if run = runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_FAKE_FIXTURE="+file); run.code != 0 {
		t.Fatalf("exit %d\n%s", run.code, run.stderr)
	}

	// A newer report replaces the first one.
	newer := `{"type":"result","subtype":"success","is_error":false,"num_turns":2,"result":"{}","structured_output":{"verdict":"passed","summary":"Parecer refeito."}}`
	os.WriteFile(file, []byte(fixture+"\n"+newer+"\n"), 0600)
	run = runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_FAKE_FIXTURE="+file)
	if report := mustRead(t, filepath.Join(run.out, "report.json")); run.code != 0 || !strings.Contains(report, `"summary":"Parecer refeito."`) {
		t.Fatal(run.code, report)
	}

	// Without a report before it, a result without one is still a failure of the stage.
	os.WriteFile(file, []byte(late+"\n"), 0600)
	if run = runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_FAKE_FIXTURE="+file); run.code != 1 {
		t.Fatal(run.code, run.stderr)
	}
}

func TestAdapterReportsHarnessFailures(t *testing.T) {
	// A Claude result without structured output: no report, one error event, exit 1.
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken.jsonl")
	os.WriteFile(broken, []byte(`{"type":"result","subtype":"error_max_turns","is_error":true,"result":"limite de turnos","num_turns":50}`+"\n"), 0600)
	run := runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_FAKE_FIXTURE="+broken)
	if run.code != 1 || !strings.Contains(run.stderr, "Claude não retornou structured_output válido") {
		t.Fatal(run.code, run.stderr)
	}
	if _, err := os.Stat(filepath.Join(run.out, "report.json")); !os.IsNotExist(err) {
		t.Fatal("report written for a failed run")
	}
	events, _ := run.activity(t)
	expectEvents(t, events, []string{"error/// Claude encerrou sem parecer estruturado (error_max_turns)"}, run.stdout)

	// Codex turn failure.
	failed := filepath.Join(dir, "failed.jsonl")
	os.WriteFile(failed, []byte(`{"type":"thread.started","thread_id":"x"}`+"\n"+`{"type":"turn.failed","error":{"message":"usage limit reached"}}`+"\n"), 0600)
	run = runAdapter(t, "codex", "codex-exec.jsonl", "PRAXIS_FAKE_FIXTURE="+failed)
	if run.code != 1 {
		t.Fatal(run.code, run.stderr)
	}
	events, _ = run.activity(t)
	expectEvents(t, events, []string{"info/// Sessão Codex iniciada", "error/// usage limit reached", "error/// Codex reportou falha"}, run.stdout)

	// A dropped connection Codex recovered from is shown, and the completed turn still delivers.
	fixture, err := os.ReadFile(filepath.Join("testdata", "codex-exec.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	recovered := filepath.Join(dir, "recovered.jsonl")
	os.WriteFile(recovered, append([]byte(`{"type":"error","message":"Reconnecting... 2/5 (stream disconnected before completion)"}`+"\n"), fixture...), 0600)
	run = runAdapter(t, "codex", "codex-exec.jsonl", "PRAXIS_FAKE_FIXTURE="+recovered)
	if run.code != 0 {
		t.Fatal(run.code, run.stderr)
	}
	if _, err := os.Stat(filepath.Join(run.out, "report.json")); err != nil {
		t.Fatal("no report after a recovered connection:", err)
	}

	// Non-zero exit of the harness keeps its code and shows its stderr.
	run = runAdapter(t, "codex", "codex-exec.jsonl", "PRAXIS_FAKE_EXIT=3")
	if run.code != 3 {
		t.Fatal(run.code)
	}
	list, _ := run.activity(t)
	last := list[len(list)-1]
	if last != "error/// codex terminou com código 3" {
		t.Fatal(list)
	}
}

// With a session folder the harness keeps its conversation, and a second run of the adapter
// reopens it by the id the first one recorded. A new stage empties the folder first: the
// conversation of another run is never there.
func TestAdapterKeepsTheClaudeSessionAndReopensIt(t *testing.T) {
	root := t.TempDir()
	session := filepath.Join(root, "session")
	os.MkdirAll(filepath.Join(session, "claude", "projects"), 0700)
	os.WriteFile(filepath.Join(session, "claude", "projects", "outra-rodada.jsonl"), []byte("conversa de outra rodada"), 0600)
	run := runAdapterIn(t, root, false, "claude", "claude-stream.jsonl", "PRAXIS_SESSION="+session)
	if run.code != 0 {
		t.Fatalf("exit %d\n%s\n%s", run.code, run.stdout, run.stderr)
	}
	id := strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id")))
	args := strings.Join(run.args, " ")
	if len(id) != 36 || !strings.Contains(args, "--session-id "+id) || strings.Contains(args, "--no-session-persistence") || strings.Contains(args, "--resume") {
		t.Fatal(id, args)
	}
	if _, err := os.Stat(filepath.Join(session, "claude", "projects", "outra-rodada.jsonl")); !os.IsNotExist(err) {
		t.Fatal("a new stage kept the conversation of another run")
	}
	if info, err := os.Stat(filepath.Join(session, "claude")); err != nil || !info.IsDir() {
		t.Fatal("the Claude Code folder is not in the session folder")
	}
	// What the session holds stays for the reopening.
	os.WriteFile(filepath.Join(session, "claude", "conversa.jsonl"), []byte("conversa desta rodada"), 0600)
	again := runAdapterIn(t, root, true, "claude", "claude-stream.jsonl", "PRAXIS_SESSION="+session)
	args = strings.Join(again.args, " ")
	if again.code != 0 || !strings.Contains(args, "--resume "+id) || strings.Contains(args, "--session-id") || strings.Contains(args, "--no-session-persistence") || !strings.Contains(args, "--json-schema") {
		t.Fatal(again.code, args, again.stderr)
	}
	if mustRead(t, filepath.Join(session, "claude", "conversa.jsonl")) != "conversa desta rodada" || strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id"))) != id {
		t.Fatal("the reopening did not keep the session")
	}
	events, _ := again.activity(t)
	if len(events) == 0 || events[0] != "info/// Sessão Claude Code reaberta · claude-opus-5-5" {
		t.Fatal(events)
	}
	// Without a session folder nothing is kept, as before.
	plain := runAdapter(t, "claude", "claude-stream.jsonl")
	if args := strings.Join(plain.args, " "); !strings.Contains(args, "--no-session-persistence") || strings.Contains(args, "--session-id") {
		t.Fatal(args)
	}
}

// Codex keeps its conversations beside its credential file: the home goes to the session
// folder and the credential only visits it. The reopening is "exec resume", which takes the id
// and the message last and has no --sandbox.
func TestAdapterKeepsTheCodexSessionAndReopensIt(t *testing.T) {
	root := t.TempDir()
	session, auth := filepath.Join(root, "session"), filepath.Join(root, "auth", "codex", "auth.json")
	os.MkdirAll(filepath.Dir(auth), 0700)
	os.WriteFile(auth, []byte(`{"tokens":"antes"}`), 0600)
	run := runAdapterIn(t, root, false, "codex", "codex-exec.jsonl", "PRAXIS_SESSION="+session, `PRAXIS_FAKE_AUTH={"tokens":"renovada"}`)
	if run.code != 0 {
		t.Fatalf("exit %d\n%s\n%s", run.code, run.stdout, run.stderr)
	}
	const id = "01a1fcbe-75c2-7ce3-9ea3-da01cb3a0f62"
	args := strings.Join(run.args, " ")
	if strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id"))) != id || strings.Contains(args, "--ephemeral") || !strings.HasPrefix(args, "exec --json --ignore-user-config --sandbox danger-full-access") {
		t.Fatal(args)
	}
	// The harness saw the credential in its home, renewed it, and it went back to the auth folder.
	if got := mustRead(t, filepath.Join(root, "seen-auth.json")); got != `{"tokens":"antes"}` {
		t.Fatal("codex did not receive the credential in its home:", got)
	}
	if mustRead(t, auth) != `{"tokens":"renovada"}` {
		t.Fatal("renewed credential did not return to the auth folder")
	}
	if _, err := os.Stat(filepath.Join(session, "codex", "auth.json")); !os.IsNotExist(err) {
		t.Fatal("the credential stayed in the session folder")
	}
	again := runAdapterIn(t, root, true, "codex", "codex-exec.jsonl", "PRAXIS_SESSION="+session)
	args = strings.Join(again.args, " ")
	if again.code != 0 || !strings.HasPrefix(args, `exec resume --json --ignore-user-config -c sandbox_mode="danger-full-access" -c approval_policy="never"`) || strings.Contains(args, "--sandbox") || !strings.HasSuffix(args, `--model modelo-x -c model_reasoning_effort="high" `+id+" -") {
		t.Fatal(again.code, args, again.stderr)
	}
	events, _ := again.activity(t)
	if len(events) == 0 || events[0] != "info/// Sessão Codex reaberta" {
		t.Fatal(events)
	}
}

// A reopening without the session of the stage says so and starts no harness.
func TestAdapterRefusesToReopenAMissingSession(t *testing.T) {
	root := t.TempDir()
	for _, env := range [][]string{{"PRAXIS_SESSION=" + filepath.Join(root, "session")}, nil} {
		run := runAdapterIn(t, root, true, "claude", "claude-stream.jsonl", env...)
		if run.code != 3 || !strings.Contains(run.stderr, "A sessão do agente desta etapa não está mais disponível") || run.args != nil {
			t.Fatal(run.code, run.stderr, run.args)
		}
	}
}

// The controller ends the harness of a job without ending the job (a kept VM whose agent ran
// out of time): the adapter ends the harness when the stop file appears, exits with 124 and
// keeps the session, which is then reopened for the partial report.
func TestAdapterEndsTheHarnessWhenToldToStop(t *testing.T) {
	root := t.TempDir()
	session, stop, hanging := filepath.Join(root, "session"), filepath.Join(root, "agent.stop"), filepath.Join(root, "hanging")
	var pid string
	go func() {
		for range 600 {
			if b, err := os.ReadFile(hanging); err == nil && len(b) > 0 {
				pid = string(b)
				os.WriteFile(stop, []byte("1\r\n"), 0600)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	started := time.Now()
	run := runAdapterIn(t, root, false, "claude", "claude-stream.jsonl", "PRAXIS_SESSION="+session, "PRAXIS_STOP="+stop, "PRAXIS_FAKE_HANG="+hanging)
	if run.code != 124 || time.Since(started) > 25*time.Second {
		t.Fatalf("exit %d after %s\n%s\n%s", run.code, time.Since(started), run.stdout, run.stderr)
	}
	if _, err := os.Stat(filepath.Join(run.out, "report.json")); !os.IsNotExist(err) {
		t.Fatal("a stopped harness left a report")
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Stat("/proc/" + pid); pid == "" || !os.IsNotExist(err) {
			t.Fatal("the harness outlived the stop:", pid, err)
		}
	}
	events, _ := run.activity(t)
	if !strings.Contains(strings.Join(events, "\n"), "O tempo do agente acabou: o controlador interrompeu o claude.") {
		t.Fatal(events)
	}
	// The session of the stopped harness is the one the reopening continues.
	id := strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id")))
	again := runAdapterIn(t, root, true, "claude", "claude-stream.jsonl", "PRAXIS_SESSION="+session, "PRAXIS_STOP="+stop+".outro")
	if args := strings.Join(again.args, " "); again.code != 0 || len(id) != 36 || !strings.Contains(args, "--resume "+id) {
		t.Fatal(again.code, id, args, again.stderr)
	}
}

// The check of the environment of the product (environment.go) runs before the harness, in the
// workspace, with the environment of the stage and without the credential of the agent. When
// it passes, the stage goes on as always.
func TestAdapterChecksTheEnvironmentBeforeTheHarness(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the command of the fixture is a POSIX shell one")
	}
	root := t.TempDir()
	seen := filepath.Join(root, "visto.txt")
	check := `echo "base=$BASE_DE_TESTE pasta=$(pwd) token=${CLAUDE_CODE_OAUTH_TOKEN:-nenhum} chave=${ANTHROPIC_API_KEY:-nenhuma}" > "` + seen + `"
echo conferido`
	run := runAdapterIn(t, root, false, "claude", "claude-stream.jsonl", "@environment_check="+check, "@environment_check_seconds=30", "BASE_DE_TESTE=desenv")
	if run.code != 0 || run.args == nil {
		t.Fatalf("exit %d\n%s\n%s", run.code, run.stdout, run.stderr)
	}
	if got := strings.TrimSpace(mustRead(t, seen)); got != "base=desenv pasta="+filepath.Join(root, "work")+" token=nenhum chave=nenhuma" {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(run.out, "environment.json")); !os.IsNotExist(err) {
		t.Fatal("a check that passed left its file")
	}
	events, _ := run.activity(t)
	all := strings.Join(events, "\n")
	if before, after := strings.Index(all, "Conferência do ambiente de teste do produto"), strings.Index(all, "Sessão Claude Code iniciada"); before < 0 || after < before || !strings.Contains(all, "Ambiente de teste do produto conferido") {
		t.Fatal(all)
	}
	// A reopening does not check: its stage already ran in this environment.
	os.Remove(seen)
	session := filepath.Join(root, "session")
	if first := runAdapterIn(t, root, false, "claude", "claude-stream.jsonl", "PRAXIS_SESSION="+session); first.code != 0 {
		t.Fatal(first.code, first.stderr)
	}
	again := runAdapterIn(t, root, true, "claude", "claude-stream.jsonl", "PRAXIS_SESSION="+session, "@environment_check=exit 7")
	if _, err := os.Stat(seen); again.code != 0 || !os.IsNotExist(err) {
		t.Fatal("a reopening ran the check:", again.code, again.stderr)
	}
}

// A check that fails, or that does not end in its time, starts no harness: the adapter says
// why in environment.json and exits with 94.
func TestAdapterStartsNoHarnessWhenTheEnvironmentIsDown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the command of the fixture is a POSIX shell one")
	}
	for name, c := range map[string]struct {
		check, seconds, want string
		timedOut             bool
	}{
		"failed":    {"echo 'Unable to complete network request to host'; echo detalhe >&2; exit 3", "30", "Unable to complete network request to host", false},
		"timed out": {"echo conectando; sleep 60", "1", "conectando", true},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			os.MkdirAll(filepath.Join(root, "auth", "codex"), 0700)
			os.WriteFile(filepath.Join(root, "auth", "codex", "auth.json"), []byte(`{"tokens":{"access_token":"fixture-codex-token"}}`), 0600)
			started := time.Now()
			run := runAdapterIn(t, root, false, "codex", "codex-exec.jsonl", "@environment_check="+c.check, "@environment_check_seconds="+c.seconds, "PRAXIS_SESSION="+filepath.Join(root, "session"))
			if run.code != 94 || run.args != nil || time.Since(started) > 20*time.Second {
				t.Fatalf("exit %d after %s, harness args %v\n%s\n%s", run.code, time.Since(started), run.args, run.stdout, run.stderr)
			}
			var seen struct {
				Exit     int    `json:"exit"`
				TimedOut bool   `json:"timed_out"`
				Seconds  int    `json:"seconds"`
				Output   string `json:"output"`
			}
			if err := json.Unmarshal([]byte(mustRead(t, filepath.Join(run.out, "environment.json"))), &seen); err != nil {
				t.Fatal(err)
			}
			if seen.TimedOut != c.timedOut || !strings.Contains(seen.Output, c.want) || (!c.timedOut && (seen.Exit != 3 || !strings.Contains(seen.Output, "detalhe"))) || strconv.Itoa(seen.Seconds) != c.seconds {
				t.Fatalf("%+v", seen)
			}
			if _, err := os.Stat(filepath.Join(run.out, "report.json")); !os.IsNotExist(err) {
				t.Fatal("a stage that did not start left a report")
			}
			// The credential of Codex does not stay in the session folder of a harness that never started.
			if _, err := os.Stat(filepath.Join(root, "session", "codex", "auth.json")); !os.IsNotExist(err) {
				t.Fatal("credential left in the session folder:", err)
			}
			if !strings.Contains(mustRead(t, filepath.Join(root, "auth", "codex", "auth.json")), "fixture-codex-token") {
				t.Fatal("the credential did not go back to the auth folder")
			}
			events, _ := run.activity(t)
			if all := strings.Join(events, "\n"); !strings.Contains(all, "Ambiente de teste do produto indisponível: o agente não foi iniciado") || strings.Contains(all, "Sessão Codex iniciada") {
				t.Fatal(all)
			}
		})
	}
}
