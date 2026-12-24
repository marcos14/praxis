package runner

import (
	"context"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGuest stands in for the booted VM: it sees the same directories the guest
// would reach through \\host.lan\Data and acts on them directly.
type fakeGuest struct {
	share  Share
	act    func(Share, io.Writer) error
	closed bool
}

func (g *fakeGuest) Close() error { g.closed = true; return nil }
func (g *fakeGuest) Run(_ context.Context, command string, out io.Writer) error {
	if command != `\\host.lan\Data\run.cmd` {
		return errors.New("unexpected command " + command)
	}
	return g.act(g.share, out)
}

func fakeVM(t *testing.T, act func(Share, io.Writer) error) (*WinVM, *fakeGuest, *int) {
	t.Helper()
	guest := &fakeGuest{act: act}
	cleaned := 0
	w := &WinVM{Root: t.TempDir(), Instance: "test"}
	w.Launch = func(_ context.Context, name, image string, share Share) (Guest, func(), error) {
		if image != "win11-delphi" || !strings.HasPrefix(name, "praxis-test-vm-") {
			t.Fatalf("launch %s %s", name, image)
		}
		guest.share = share
		return guest, func() { cleaned++ }, nil
	}
	return w, guest, &cleaned
}

func windowsDemand() core.Demand {
	return core.Demand{Product: core.Product{Platform: "windows", VMImage: "win11-delphi"}}
}

func TestWindowsStageSharesOnlyItsRunAndDiscardsCredential(t *testing.T) {
	w, _, cleaned := fakeVM(t, func(s Share, out io.Writer) error {
		for _, f := range []string{"run.cmd", "adapter.mjs"} {
			if _, err := os.Stat(filepath.Join(s.Root, f)); err != nil {
				return err
			}
		}
		if b, _ := os.ReadFile(filepath.Join(s.Mounts["auth"], "credential.json")); !strings.Contains(string(b), "sk-ant-test-credential") {
			return errors.New("credential not delivered")
		}
		if _, ro := s.Mounts["input:ro"]; !ro {
			return errors.New("input must be read-only")
		}
		io.WriteString(out, "token sk-ant-test-credential used\n")
		os.WriteFile(filepath.Join(s.Mounts["workspace"], "Unit1.pas"), []byte("unit Unit1;\r\n"), 0644)
		report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[],"tests":[]}`
		return os.WriteFile(filepath.Join(s.Mounts["output"], "report.json"), []byte(report), 0644)
	})
	workspace := filepath.Join(w.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	r := Request{Demand: windowsDemand(), Run: core.Run{ID: "r1", Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Workspace: workspace, Prompt: "p"}
	res, err := w.Execute(context.Background(), r)
	if err != nil || res.Report.Verdict != "passed" {
		t.Fatal(res, err)
	}
	root := filepath.Join(w.Root, "runs", "r1")
	if *cleaned != 1 {
		t.Fatal("VM not discarded")
	}
	for _, gone := range []string{"auth", "vm"} {
		if _, err := os.Stat(filepath.Join(root, gone)); !os.IsNotExist(err) {
			t.Fatal(gone + " survived the run")
		}
	}
	if log, _ := os.ReadFile(filepath.Join(root, "run.log")); strings.Contains(string(log), "sk-ant-test-credential") || !strings.Contains(string(log), "[REDACTED]") {
		t.Fatalf("log not redacted: %s", log)
	}
	if _, err := os.Stat(filepath.Join(workspace, "Unit1.pas")); err != nil {
		t.Fatal("workspace changes lost")
	}
	script := string(executeScript)
	if !strings.Contains(script, "\r\n") || !strings.Contains(script, `node %S%\adapter.mjs`) || strings.Count(script, "robocopy") < 3 {
		t.Fatal(script)
	}
}

func TestWindowsGateRunsProductCommandWithoutCredentials(t *testing.T) {
	var command string
	w, _, cleaned := fakeVM(t, func(s Share, out io.Writer) error {
		if len(s.Mounts) != 1 || s.Mounts["workspace"] == "" {
			return errors.New("gate must see only the workspace")
		}
		b, err := os.ReadFile(filepath.Join(s.Root, "check.cmd"))
		command = string(b)
		io.WriteString(out, "1 passed\n")
		return err
	})
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	check := core.Check{Name: "build", Kind: "build", Command: "call rsvars.bat\nmsbuild App.dproj", TimeoutSeconds: 60}
	res, err := w.Check(context.Background(), windowsDemand(), gates, check, nil)
	if err != nil || !res.Passed || !strings.Contains(res.Output, "1 passed") {
		t.Fatal(res, err)
	}
	if command != "@echo off\r\ncall rsvars.bat\r\nmsbuild App.dproj\r\n" {
		t.Fatalf("%q", command)
	}
	entries, _ := os.ReadDir(filepath.Dir(gates))
	if len(entries) != 1 || *cleaned != 1 {
		t.Fatal("control directory or VM survived the gate", entries)
	}
}

func TestWindowsGateFailureAndTimeout(t *testing.T) {
	w, _, _ := fakeVM(t, func(Share, io.Writer) error { return errors.New("exit status 1") })
	gates := filepath.Join(w.Root, "gates")
	os.MkdirAll(gates, 0700)
	res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 60}, nil)
	if err == nil || res.Passed {
		t.Fatal("failed command reported as passed")
	}
	slow := &WinVM{Root: w.Root, Instance: "test", Launch: func(_ context.Context, _, _ string, s Share) (Guest, func(), error) {
		return &blockingGuest{}, func() {}, nil
	}}
	start := time.Now()
	res, err = slow.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 1}, nil)
	if !errors.Is(err, context.DeadlineExceeded) || res.Passed || time.Since(start) > 10*time.Second {
		t.Fatal(res, err)
	}
	// The gate says which limit ended it, in the error and at the end of its output.
	if err.Error() != "limite de tempo da verificação esgotado (1 s)" || !strings.HasSuffix(res.Output, err.Error()) {
		t.Fatalf("limit not named: %v / %q", err, res.Output)
	}
	// When the time of the stage ends first, the gate says so.
	stage, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, err = slow.Check(stage, windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 60}, nil); !errors.Is(err, context.DeadlineExceeded) || err.Error() != "limite de tempo da etapa esgotado" {
		t.Fatal("stage limit in a gate:", err)
	}
}

type blockingGuest struct{}

func (blockingGuest) Close() error { return nil }
func (blockingGuest) Run(ctx context.Context, _ string, _ io.Writer) error {
	<-ctx.Done()
	return ctx.Err()
}

// sessionVM launches nothing: agent plays the image's session agent on the share, and the
// controller side (awaitSession and fileGuest) runs for real. The SSH diagnostic is
// replaced by diagnostic, and the number of times it ran is counted.
type sessionTest struct {
	*WinVM
	diagnoses  int
	diagnostic func() (string, error)
}

func sessionVM(t *testing.T, agent func(Share)) *sessionTest {
	t.Helper()
	s := &sessionTest{WinVM: &WinVM{Root: t.TempDir(), Instance: "test", Channel: ChannelSession, Boot: time.Minute}}
	s.diagnostic = func() (string, error) { return "== query session\r\n>console Docker 1 Ativo\r\n", nil }
	s.Launch = func(ctx context.Context, name, _ string, share Share) (Guest, func(), error) {
		job, err := os.ReadFile(filepath.Join(share.Root, "session.cmd"))
		if err != nil || !strings.Contains(string(job), `call %S%\run.cmd <nul >%S%\session.out 2>%S%\session.err`) || !strings.Contains(string(job), "\r\n") {
			t.Fatalf("session job not written before the boot: %q %v", job, err)
		}
		go agent(share)
		guest := s.sessionGuest(name, share.Root)
		guest.diagnose = func() (string, error) { s.diagnoses++; return s.diagnostic() }
		return guest, func() {}, nil
	}
	return s
}

func appendFile(t *testing.T, path, text string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Error(err)
		return
	}
	f.WriteString(text)
	f.Close()
}

// finish writes the exit status the way session.cmd does: a temporary file renamed into place.
func finish(t *testing.T, dir, code string) {
	os.WriteFile(filepath.Join(dir, "session.tmp"), []byte(code+"\r\n"), 0600)
	if err := os.Rename(filepath.Join(dir, "session.tmp"), filepath.Join(dir, "session.exit")); err != nil {
		t.Error(err)
	}
}

type timedLines struct {
	mu    sync.Mutex
	lines []string
	at    []time.Time
}

func (l *timedLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, strings.TrimRight(string(p), "\n"))
	l.at = append(l.at, time.Now())
	return len(p), nil
}

func TestWindowsSessionGateStreamsOutputAndKeepsExitStatus(t *testing.T) {
	var finished time.Time
	w := sessionVM(t, func(s Share) {
		time.Sleep(200 * time.Millisecond)
		os.WriteFile(filepath.Join(s.Root, "session.ready"), []byte("1\r\n"), 0600)
		out, errs := filepath.Join(s.Root, "session.out"), filepath.Join(s.Root, "session.err")
		appendFile(t, out, "compilando\r\nparte ")
		appendFile(t, errs, "aviso no stderr\r\n")
		time.Sleep(2500 * time.Millisecond)
		appendFile(t, out, "final\r\n")
		os.WriteFile(filepath.Join(s.Mounts["workspace"], "tela.png"), []byte("png"), 0600)
		finished = time.Now()
		finish(t, s.Root, "3")
	})
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	live := &timedLines{}
	res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "ui", Command: "start notepad", TimeoutSeconds: 60}, live)
	if err == nil || res.Passed || !strings.Contains(err.Error(), "código 3") {
		t.Fatal("exit status lost", res, err)
	}
	// A partial stdout line is never joined with a stderr line.
	got := strings.Join(live.lines, "|")
	if !strings.Contains(got, "compilando\r") || !strings.Contains(got, "aviso no stderr\r") || !strings.Contains(got, "parte final\r") {
		t.Fatal(got)
	}
	if !live.at[0].Before(finished) {
		t.Fatal("output was not streamed while the job ran")
	}
	if _, err := os.Stat(filepath.Join(gates, "tela.png")); err != nil {
		t.Fatal("file produced by the gate lost")
	}
	if entries, _ := os.ReadDir(filepath.Dir(gates)); len(entries) != 1 {
		t.Fatal("control directory survived the gate", entries)
	}
	if w.diagnoses != 0 {
		t.Fatal("a job with its own exit status needs no diagnostic")
	}
}

func TestWindowsSessionStageRedactsAndDescribesTheDesktop(t *testing.T) {
	w := sessionVM(t, func(s Share) {
		os.WriteFile(filepath.Join(s.Root, "session.ready"), []byte("1\r\n"), 0600)
		out := filepath.Join(s.Root, "session.out")
		// A secret split between two writes of the guest.
		appendFile(t, out, "token sk-ant-test-cre")
		time.Sleep(1200 * time.Millisecond)
		appendFile(t, out, "dential used\r\n")
		report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[],"tests":[]}`
		os.WriteFile(filepath.Join(s.Mounts["output"], "report.json"), []byte(report), 0644)
		finish(t, s.Root, "0")
	})
	workspace := filepath.Join(w.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	r := Request{Demand: windowsDemand(), Run: core.Run{ID: "r1", Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Workspace: workspace, Prompt: "p"}
	res, err := w.Execute(context.Background(), r)
	if err != nil || res.Report.Verdict != "passed" {
		t.Fatal(res, err)
	}
	root := filepath.Join(w.Root, "runs", "r1")
	if log, _ := os.ReadFile(filepath.Join(root, "run.log")); strings.Contains(string(log), "test-cre") || !strings.Contains(string(log), "[REDACTED]") {
		t.Fatalf("log not redacted: %s", log)
	}
	if prompt, _ := os.ReadFile(filepath.Join(root, "input", "prompt.txt")); !strings.Contains(string(prompt), "área de trabalho") || strings.Contains(string(prompt), "sessão 0") {
		t.Fatalf("prompt: %s", prompt)
	}
	for _, gone := range []string{"auth", "vm"} {
		if _, err := os.Stat(filepath.Join(root, gone)); !os.IsNotExist(err) {
			t.Fatal(gone + " survived the run")
		}
	}
}

func TestWindowsSSHStageDescribesSessionZero(t *testing.T) {
	w, _, _ := fakeVM(t, func(s Share, _ io.Writer) error {
		if _, err := os.Stat(filepath.Join(s.Root, "session.cmd")); err == nil {
			return errors.New("SSH channel wrote a session job: the image's agent would run it too")
		}
		prompt, _ := os.ReadFile(filepath.Join(s.Mounts["input:ro"], "prompt.txt"))
		if !strings.Contains(string(prompt), "sessão 0") {
			return errors.New("prompt misses the session 0 note")
		}
		return errors.New("stop")
	})
	workspace := filepath.Join(w.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	_, err := w.Execute(context.Background(), Request{Demand: windowsDemand(), Run: core.Run{ID: "r1", Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "api_key"}, Credential: "x", Workspace: workspace, Prompt: "p"})
	if err == nil || !strings.Contains(err.Error(), "stop") {
		t.Fatal(err)
	}
}

func TestWindowsSessionWithoutAgentFailsClearly(t *testing.T) {
	dir := t.TempDir()
	w := &WinVM{Channel: ChannelSession, Boot: 3 * time.Second}
	err := w.awaitSession(context.Background(), "praxis-test-missing", dir)
	if err == nil || !strings.Contains(err.Error(), "session.ready") || !strings.Contains(err.Error(), "agente de sessão") {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "session.ready"), []byte("0\r\n"), 0600)
	if err = w.awaitSession(context.Background(), "praxis-test-missing", dir); err == nil || !strings.Contains(err.Error(), "incompatível") {
		t.Fatal(err)
	}

	// A stage whose job is never taken: the SSH diagnostic goes to run.log, redacted, and
	// the job is not run over SSH instead.
	s := sessionVM(t, func(Share) {})
	s.Boot = 3 * time.Second
	s.diagnostic = func() (string, error) {
		return "== tarefa do agente de sessao\r\nERRO: O sistema nao pode encontrar o arquivo especificado.\r\ntoken sk-ant-test-credential\r\n", nil
	}
	workspace := filepath.Join(s.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	r := Request{Demand: windowsDemand(), Run: core.Run{ID: "r1", Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Workspace: workspace, Prompt: "p"}
	_, err = s.Execute(context.Background(), r)
	if err == nil || !strings.Contains(err.Error(), "session.ready") || !strings.Contains(err.Error(), "diagnóstico da VM por SSH") || s.diagnoses != 1 {
		t.Fatal(s.diagnoses, err)
	}
	log, _ := os.ReadFile(filepath.Join(s.Root, "runs", "r1", "run.log"))
	if !strings.Contains(string(log), "tarefa do agente de sessao") || strings.Contains(string(log), "sk-ant-test-credential") {
		t.Fatalf("diagnostic missing or not redacted: %s", log)
	}

	// SSH may not answer either: the error says so and the run still ends.
	s.diagnostic = func() (string, error) { return "", errors.New("VM não respondeu por SSH em 30s") }
	_, err = s.Execute(context.Background(), r)
	if err == nil || !strings.Contains(err.Error(), "diagnóstico por SSH indisponível") {
		t.Fatal(err)
	}
}

func TestWindowsSessionTimeoutAndRecovery(t *testing.T) {
	w := sessionVM(t, func(s Share) {
		os.WriteFile(filepath.Join(s.Root, "session.ready"), []byte("1\r\n"), 0600)
	})
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	start := time.Now()
	res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 1}, nil)
	if !errors.Is(err, context.DeadlineExceeded) || res.Passed || time.Since(start) > 10*time.Second {
		t.Fatal(res, err)
	}
	// A job that hangs is diagnosed over SSH before the VM goes; the gate output carries it.
	if w.diagnoses != 1 || !strings.Contains(res.Output, "diagnóstico da VM por SSH") || !strings.Contains(res.Output, "console Docker 1") {
		t.Fatal(w.diagnoses, res.Output)
	}
	// A run cancelled by the controller is not diagnosed.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(2500*time.Millisecond, cancel)
	if _, err = w.Check(ctx, windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 60}, nil); !errors.Is(err, context.Canceled) || w.diagnoses != 1 {
		t.Fatal(w.diagnoses, err)
	}
	// A controller stopped mid-run leaves raw guest output behind; recovery removes it.
	for _, dir := range []string{filepath.Join(w.Root, "runs", "r2", "vm"), filepath.Join(w.Root, "runs", "r2", "vm-x")} {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "session.out"), []byte("raw"), 0600)
	}
	os.MkdirAll(filepath.Join(w.Root, "runs", "r2", "workspace", "vm"), 0700)
	if err := w.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"vm", "vm-x"} {
		if _, err := os.Stat(filepath.Join(w.Root, "runs", "r2", dir)); !os.IsNotExist(err) {
			t.Fatal(dir + " survived recovery")
		}
	}
	if _, err := os.Stat(filepath.Join(w.Root, "runs", "r2", "workspace", "vm")); err != nil {
		t.Fatal("recovery removed a workspace directory")
	}
}

// beat plays the guest's heartbeat (aliveScript) until stop is closed: a counter rewritten
// in session.alive, here every 200 ms instead of 5 s.
func beat(dir string, stop <-chan struct{}) {
	for n := 1; ; n++ {
		os.WriteFile(filepath.Join(dir, "session.alive"), []byte(strconv.Itoa(n)+" 21/11/2026 13:00:00,00\r\n"), 0600)
		select {
		case <-stop:
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func TestWindowsSessionHeartbeatKeepsSilentJobAlive(t *testing.T) {
	stop := make(chan struct{})
	defer close(stop)
	w := sessionVM(t, func(s Share) {
		if b, err := os.ReadFile(filepath.Join(s.Root, "alive.cmd")); err != nil || !strings.Contains(string(b), `>%S%\session.alive echo %N%`) || !strings.Contains(string(b), "\r\n") {
			t.Errorf("heartbeat not written before the boot: %q %v", b, err)
		}
		os.WriteFile(filepath.Join(s.Root, "session.ready"), []byte("1\r\n"), 0600)
		go beat(s.Root, stop)
		// No output for three times the limit: a long, silent build.
		time.Sleep(4500 * time.Millisecond)
		appendFile(t, filepath.Join(s.Root, "session.out"), "fim\r\n")
		finish(t, s.Root, "0")
	})
	w.Hang = 1500 * time.Millisecond
	if job := string(sessionScript); !strings.Contains(job, `start "" /b cmd /d /c C:\w\alive.cmd`) {
		t.Fatal(job)
	}
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 60}, nil)
	if err != nil || !res.Passed || !strings.Contains(res.Output, "fim") || w.diagnoses != 0 {
		t.Fatal(w.diagnoses, res, err)
	}
}

func TestWindowsSessionWithoutHeartbeatIsHungVM(t *testing.T) {
	stop := make(chan struct{})
	w := sessionVM(t, func(s Share) {
		os.WriteFile(filepath.Join(s.Root, "session.ready"), []byte("1\r\n"), 0600)
		appendFile(t, filepath.Join(s.Root, "session.out"), "compilando\r\n")
		// The guest freezes after one second: the heartbeat stops, the job never ends.
		go beat(s.Root, stop)
		time.Sleep(time.Second)
		close(stop)
	})
	w.Hang = 2 * time.Second
	w.diagnostic = func() (string, error) {
		return "== SSH sem resposta: VM não respondeu por SSH em 30s\r\n== container da VM visto pelo host\r\nestado=running pausado=false\r\ncpu=100.00%\r\n", errors.New("VM não respondeu por SSH em 30s")
	}
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	start := time.Now()
	res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 60}, nil)
	took := time.Since(start)
	if !errors.Is(err, ErrVMHung) || errors.Is(err, context.DeadlineExceeded) || res.Passed || took < 2500*time.Millisecond || took > 6*time.Second {
		t.Fatal(took, res, err)
	}
	if !strings.HasPrefix(err.Error(), "VM travada: sem sinal de vida há 2 s") || !strings.Contains(err.Error(), "diagnóstico por SSH indisponível") {
		t.Fatal(err)
	}
	// What the host sees of the container reaches the gate output even without SSH.
	if w.diagnoses != 1 || !strings.Contains(res.Output, "cpu=100.00%") || !strings.Contains(res.Output, "compilando") {
		t.Fatal(w.diagnoses, res.Output)
	}
}

// The stage's own time limit expiring (the demand's context) still yields the diagnostic:
// it runs under its own time limit.
func TestWindowsSessionStageTimeoutIsDiagnosed(t *testing.T) {
	stop := make(chan struct{})
	defer close(stop)
	w := sessionVM(t, func(s Share) {
		os.WriteFile(filepath.Join(s.Root, "session.ready"), []byte("1\r\n"), 0600)
		go beat(s.Root, stop)
	})
	workspace := filepath.Join(w.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := Request{Demand: windowsDemand(), Run: core.Run{ID: "r1", Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Workspace: workspace, Prompt: "p"}
	_, err := w.Execute(ctx, r)
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrVMHung) || w.diagnoses != 1 || !strings.Contains(err.Error(), "diagnóstico da VM por SSH na saída") {
		t.Fatal(w.diagnoses, err)
	}
	if log, _ := os.ReadFile(filepath.Join(w.Root, "runs", "r1", "run.log")); !strings.Contains(string(log), "console Docker 1") {
		t.Fatalf("diagnostic missing from run.log: %s", log)
	}
}

type namedExecutor struct {
	Executor
	name string
	seen *[]string
}

func (n namedExecutor) Execute(context.Context, Request) (Result, error) {
	*n.seen = append(*n.seen, n.name)
	return Result{}, nil
}
func (n namedExecutor) Recover(context.Context) error {
	*n.seen = append(*n.seen, "recover-"+n.name)
	return nil
}

func TestRouterSelectsExecutorByProductPlatform(t *testing.T) {
	seen := []string{}
	x := &Router{Linux: namedExecutor{name: "linux", seen: &seen}, Windows: namedExecutor{name: "windows", seen: &seen}}
	x.Execute(context.Background(), Request{Demand: core.Demand{}})
	x.Execute(context.Background(), Request{Demand: windowsDemand()})
	x.Recover(context.Background())
	// Containers are removed before the VM disks they hold open.
	if strings.Join(seen, ",") != "linux,windows,recover-linux,recover-windows" {
		t.Fatal(seen)
	}
}

func TestUnconfiguredWindowsExecutionFailsExplicitly(t *testing.T) {
	w := &WinVM{Root: t.TempDir(), Instance: "test"}
	gates := filepath.Join(w.Root, "gates")
	os.MkdirAll(gates, 0700)
	res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 5}, nil)
	if err == nil || res.Passed || !strings.Contains(err.Error(), "PRAXIS_VM_IMAGES_DIR") {
		t.Fatal(res, err)
	}
}

// The browser of the VM stops updating itself before any job works: every kind of job, once in
// the life of the VM, before the work, and without ending an installer that already runs.
func TestGuestScriptStopsTheBrowserUpdate(t *testing.T) {
	for name, script := range map[string]string{"stage": string(executeScript), "repair": string(repairScript), "gate": string(checkScript), "gates": string(gatesScript)} {
		lines := strings.Split(script, "\r\n")
		at := func(part string) int {
			for i, line := range lines {
				if strings.Contains(line, part) {
					return i
				}
			}
			return -1
		}
		quiet, mark, work := at("Disable-ScheduledTask"), at("copy /y nul "+browserQuiet), at(`cd /d C:\w\workspace`)
		if quiet < 0 || mark != quiet+1 || work < mark {
			t.Fatalf("%s: quiet=%d mark=%d work=%d\n%s", name, quiet, mark, work, script)
		}
		for _, i := range []int{quiet, mark} {
			if !strings.HasPrefix(lines[i], "if not exist "+browserQuiet+" ") {
				t.Fatalf("%s: not once in the life of the VM: %s", name, lines[i])
			}
		}
		line := lines[quiet]
		for _, want := range []string{"'MicrosoftEdgeUpdate*'", "Stop-Service", "-StartupType Disabled", "Get-Process MicrosoftEdgeUpdate | Stop-Process", ">nul 2>&1"} {
			if !strings.Contains(line, want) {
				t.Fatalf("%s: missing %q in %s", name, want, line)
			}
		}
		// The installer is not ended, the line is one command for cmd, and it never decides the job.
		if strings.Contains(strings.ToLower(line), "setup") || strings.ContainsAny(line, "%()") || strings.Contains(line, "exit /b") {
			t.Fatalf("%s: %s", name, line)
		}
	}
}
