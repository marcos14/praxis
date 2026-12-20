package runner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// The round of the base of decision 96 (engine/baseline.go) on the VM kept for the demand: a check of
// the candidate, the same check on the commit of the target, and the candidate again. The engine
// gives the executor a copy of the demand whose candidate is the target, so the VM receives the files
// of the target, and takes back the ones of the candidate in the next job, newer than the build output
// the base left: the incremental build compiles them again.
func TestKeptVMRunsTheBaseAndComesBackToTheCandidate(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	target := d.BaseSHA
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = d.Workspace
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	os.WriteFile(filepath.Join(d.Workspace, "b.pas"), []byte("unit b; // demand\n"), 0644)
	os.WriteFile(filepath.Join(d.Workspace, "c.pas"), []byte("unit c;\n"), 0644)
	git("add", "-A")
	git("commit", "-qm", "demand")
	d.CandidateSHA = git("rev-parse", "HEAD")
	compile := func(ws string, units ...string) {
		for _, u := range units {
			os.WriteFile(filepath.Join(ws, u+".dcu"), []byte("compiled "+u), 0644)
		}
	}
	// The candidate: everything compiled.
	k.act = func(_, _, ws string) int { compile(ws, "a", "b", "c"); return 0 }
	k.check(d, k.snapshot(d))
	vm := k.boots[0]
	time.Sleep(1100 * time.Millisecond)
	// The base, as the engine runs it: a copy without a parent commit, the times the VM has, and a
	// demand whose candidate is the target.
	base := d
	base.CandidateSHA = target
	dir := filepath.Join(t.TempDir(), "base")
	if _, err := gitops.Snapshot(context.Background(), d.Workspace, "", target, dir, k.Stamps(d.ID)); err != nil {
		t.Fatal(err)
	}
	if err := gitops.Exclude(dir, []string{core.EvidenceDir + "/", "*.dcu"}); err != nil {
		t.Fatal(err)
	}
	var built time.Time
	k.act = func(_, _, ws string) int {
		if b, _ := os.ReadFile(filepath.Join(ws, "b.pas")); string(b) != "unit b;\n" {
			t.Errorf("the base ran on the candidate: b.pas %q", b)
		}
		if _, err := os.Stat(filepath.Join(ws, "c.pas")); err == nil {
			t.Error("a file of the demand stayed in the VM for the base")
		}
		if b, _ := os.ReadFile(filepath.Join(ws, "a.dcu")); string(b) != "compiled a" {
			t.Error("build output of the candidate not kept in the VM")
		}
		// The incremental build of the base compiles b again (its source changed).
		compile(ws, "b")
		info, _ := os.Stat(filepath.Join(ws, "b.dcu"))
		built = info.ModTime()
		return 0
	}
	k.check(base, dir)
	// After a gate the versioned files travel again (the gate does not vouch for what it received);
	// the ones the VM already has keep their times.
	if len(k.boots) != 1 || k.jobs[vm][1] != "a.pas b.pas" || k.gone[vm][1] != "c.pas" {
		t.Fatalf("base job: boots %v received %q removed %q", k.boots, k.jobs[vm], k.gone[vm])
	}
	time.Sleep(1100 * time.Millisecond)
	// The candidate again: the files of the demand come back, newer than the output of the base.
	k.act = func(_, _, ws string) int {
		if b, _ := os.ReadFile(filepath.Join(ws, "b.pas")); string(b) != "unit b; // demand\n" {
			t.Errorf("the candidate did not come back: b.pas %q", b)
		}
		for _, u := range []string{"b", "c"} {
			src, err := os.Stat(filepath.Join(ws, u+".pas"))
			if err != nil {
				t.Fatalf("%s.pas missing", u)
			}
			if !src.ModTime().After(built) {
				t.Errorf("%s.pas (%s) is not newer than the output of the base (%s): the build would not compile it", u, src.ModTime(), built)
			}
		}
		// After a gate the VM does not vouch for the content it received (pool.go, syncIn), so the
		// files of the commit come back with the time of the extraction: no source is older than an
		// output of the base, and the build of the candidate never takes an output of the base.
		for _, u := range []string{"a", "b"} {
			src, _ := os.Stat(filepath.Join(ws, u+".pas"))
			out, _ := os.Stat(filepath.Join(ws, u+".dcu"))
			if src == nil || out == nil || !src.ModTime().After(out.ModTime()) {
				t.Errorf("%s.pas is not newer than %s.dcu", u, u)
			}
		}
		return 0
	}
	k.check(d, k.snapshot(d))
	if len(k.boots) != 1 || !strings.Contains(k.jobs[vm][2], "b.pas c.pas") {
		t.Fatalf("return job: boots %v received %q", k.boots, k.jobs[vm])
	}
}

// With the comparison with the base (decision 96), the stages no longer declare the failure of an
// official check nor stop for it: the exception of decision 35 leaves the section and the schema.
func TestPromptsOfTheBaseComparison(t *testing.T) {
	for _, convergence := range []bool{false, true} {
		on, before := convergenceDemand(convergence), convergenceDemand(convergence)
		on.Separate, on.BaseCompare, before.Separate = true, true, true
		for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
			p, q := Prompt(on, stage, nil), Prompt(before, stage, nil)
			if strings.Contains(p, separateGateStop) || !strings.Contains(p, separateGateBase) || !strings.Contains(q, separateGateStop) || strings.Contains(q, separateGateBase) {
				t.Fatalf("%s %v: the exception of the official check", stage, convergence)
			}
			t.Logf("%s, regra do que devolve %v: %d bytes com a comparação com a base, %d sem (%+d)", stage, convergence, len(p), len(q), len(p)-len(q))
		}
		a := Request{Demand: on, Run: core.Run{Stage: core.Testing}}.schema()
		b := Request{Demand: before, Run: core.Run{Stage: core.Testing}}.schema()
		if !strings.Contains(a, "fora das verificações obrigatórias") || strings.Contains(b, "fora das verificações obrigatórias") {
			t.Fatal("the schema of the comparison with the base")
		}
	}
}
