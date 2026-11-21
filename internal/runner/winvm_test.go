package runner

import (
	"context"
	"errors"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"io"
	"os"
	"path/filepath"
	"strings"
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
		if image != "win11-delphi" || !strings.HasPrefix(name, "oh-test-vm-") {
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
	res, err := w.Check(context.Background(), windowsDemand(), gates, check)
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
	res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 60})
	if err == nil || res.Passed {
		t.Fatal("failed command reported as passed")
	}
	slow := &WinVM{Root: w.Root, Instance: "test", Launch: func(_ context.Context, _, _ string, s Share) (Guest, func(), error) {
		return &blockingGuest{}, func() {}, nil
	}}
	start := time.Now()
	res, err = slow.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 1})
	if !errors.Is(err, context.DeadlineExceeded) || res.Passed || time.Since(start) > 10*time.Second {
		t.Fatal(res, err)
	}
}

type blockingGuest struct{}

func (blockingGuest) Close() error { return nil }
func (blockingGuest) Run(ctx context.Context, _ string, _ io.Writer) error {
	<-ctx.Done()
	return ctx.Err()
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
	res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "t", Command: "x", TimeoutSeconds: 5})
	if err == nil || res.Passed || !strings.Contains(err.Error(), "ORCH_VM_IMAGES_DIR") {
		t.Fatal(res, err)
	}
}
