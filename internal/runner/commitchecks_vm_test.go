package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The checks of the commit right after development (decision 93) go by the path of any gate: on a
// product in a Windows VM they run in the VM kept for the demand, which still has the build output
// development left, and the testing that follows uses the same VM.
func TestKeptVMRunsTheChecksOfTheCommitRightAfterDevelopment(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[{"criterion":"c","action":"a","result":"r","artifact":""}],"tests":[{"name":"t","command":"c","status":"passed"}]}`
	stage := func(id string, s core.Stage, act func(ws string)) {
		t.Helper()
		k.act = func(_, job, ws string) int {
			act(ws)
			os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(report), 0644)
			return 0
		}
		req := Request{Demand: d, Run: core.Run{ID: id, Stage: s}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Prompt: "p"}
		req.Workspace, req.Progress = k.snapshot(d), filepath.Join(k.Root, "progress", id)
		os.MkdirAll(req.Progress, 0700)
		if res, err := k.Execute(context.Background(), req); err != nil || res.Report.Verdict != "passed" {
			t.Fatal(res, err)
		}
	}
	// Development compiles (ignored output) and changes b.pas; the controller commits it.
	var delivered string
	stage("dev", core.Development, func(ws string) {
		os.WriteFile(filepath.Join(ws, "a.dcu"), []byte("compiled"), 0644)
		os.WriteFile(filepath.Join(ws, "b.pas"), []byte("unit b; // by development\n"), 0644)
		delivered = ws
	})
	b, _ := os.ReadFile(filepath.Join(delivered, "b.pas"))
	os.WriteFile(filepath.Join(d.Workspace, "b.pas"), b, 0644)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "dev"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = d.Workspace
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	out, _ := exec.Command("git", "-C", d.Workspace, "rev-parse", "HEAD").Output()
	d.CandidateSHA = strings.TrimSpace(string(out))
	// The checks of that commit, right after: the same VM, with the commit and the build output.
	k.act = func(_, _, ws string) int {
		if c, _ := os.ReadFile(filepath.Join(ws, "a.dcu")); string(c) != "compiled" {
			t.Error("the checks after development compiled from nothing")
		}
		if c, _ := os.ReadFile(filepath.Join(ws, "b.pas")); !strings.Contains(string(c), "by development") {
			t.Error("the checks did not run on the commit of development")
		}
		return 0
	}
	if res := k.check(d, k.snapshot(d)); !res.Passed {
		t.Fatal(res.Output)
	}
	// Testing, on the same commit, in the same VM.
	stage("qa", core.Testing, func(ws string) {
		if c, _ := os.ReadFile(filepath.Join(ws, "a.dcu")); string(c) != "compiled" {
			t.Error("testing lost the build output")
		}
	})
	if len(k.boots) != 1 || len(k.jobs[k.boots[0]]) != 3 {
		t.Fatalf("one VM for development, the checks and testing: %v %v", k.boots, k.jobs)
	}
}
