package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// vmRunner is the session runner of a kept VM: Stamps says whether the VM of the demand still
// exists, and each run reports what became of the bench of the VM (decision 91).
type vmRunner struct {
	sessionRunner
	stamps map[string]gitops.Stamp
	// next is what the runner says of the bench in the next run; seen, the time the workspace of
	// each run gave the versioned file.
	next   runner.VMBench
	seen   []time.Time
	tester core.Agent
}

func (v *vmRunner) Stamps(string) map[string]gitops.Stamp { return v.stamps }
func (v *vmRunner) Release(string)                        {}
func (v *vmRunner) Warm([]string)                         {}

func (v *vmRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	info, _ := os.Stat(filepath.Join(r.Workspace, "README.md"))
	v.seen = append(v.seen, info.ModTime())
	res, err := v.sessionRunner.Execute(ctx, r)
	vb := v.next
	res.VMBench = &vb
	return res, err
}

func vmBenchFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *vmRunner) {
	t.Helper()
	e, d, a, _ := benchFixture(t)
	f := &vmRunner{}
	e.Runner = f
	d.Product.Platform, d.Product.VMImage = "windows", "win11-teste"
	tester := a
	tester.ID, tester.Name, tester.Roles = core.ID(), "Testadora", []core.Stage{core.Testing, core.Review}
	e.Store.Put("agent", tester.ID, tester)
	f.tester = tester
	return e, d, a, f
}

// vmStep runs the step of the demand with the developer, or with the tester in the testing.
func vmStep(t *testing.T, e *Engine, d *core.Demand, a core.Agent) core.Run {
	t.Helper()
	if d.Stage == core.Testing || d.Stage == core.Review {
		a = e.Runner.(*vmRunner).tester
	}
	return benchStep(t, e, d, a)
}

// The bench of the VM of the demand: the engine opens its folder for the runner, a new VM after the
// swap gets the times the bench kept for the versioned files, and the run records what the runner
// saw (kept, restored, new), with the seed, in the panel and in the flow.
func TestVMBenchOfTheDemand(t *testing.T) {
	e, d, a, f := vmBenchFixture(t)
	vm := runner.VMBenchDir(e.Root, d.ID)
	f.next = runner.VMBench{Reason: core.BenchVMNew, Saved: true}
	first := vmStep(t, e, d, a)
	if s := first.Session; s.Bench != core.BenchCold || s.BenchReason != core.BenchVMNew {
		t.Fatalf("%+v", s)
	}
	if info, err := os.Stat(vm); err != nil || !info.IsDir() {
		t.Fatal("the folder of the bench of the VM was not opened:", err)
	}
	// What the runner saved after the job: build output and the times of the VM for the versioned files.
	tree, err := gitops.Tree(context.Background(), d.Workspace, d.CandidateSHA)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(vm, "workspace"), 0700)
	os.WriteFile(filepath.Join(vm, "workspace", "a.dcu"), []byte("compilado"), 0600)
	stamped := time.Unix(1600000000, 0)
	b, _ := json.Marshal(map[string]gitops.Stamp{"README.md": {Blob: tree["README.md"], Unix: stamped.Unix()}})
	os.WriteFile(filepath.Join(vm, runner.VMBenchStamps), b, 0600)

	// The VM was replaced: the snapshot gives the versioned file the time of the VM before, the prompt
	// of return says the workspace is as the role left it, and the run records the restoration.
	f.next = runner.VMBench{Reason: core.BenchVMRestored, Files: 3, Bytes: 3 << 20, Skipped: 1, Extract: 1500 * time.Millisecond, Saved: true}
	second := vmStep(t, e, d, a)
	if !f.seen[1].Equal(stamped) {
		t.Fatalf("the new VM did not get the times of the bench: %v", f.seen[1])
	}
	if req := f.last(); !strings.Contains(req.Prompt, "ficou como você deixou") {
		t.Fatal(req.Prompt)
	}
	if s := second.Session; s.Bench != core.BenchWarm || s.BenchReason != core.BenchVMRestored || s.BenchFiles != 3 || s.BenchBytes != 3<<20 || s.BenchSkipped != 1 || s.BenchSeedMS != 1500 {
		t.Fatalf("%+v", s)
	}
	if kinds := eventKinds(t, e, d.ID); !strings.Contains(kinds, "bench_vm_skipped") {
		t.Fatal(kinds)
	}

	// The VM is kept: its own times win over the bench, and the run is warm by the VM.
	f.stamps = map[string]gitops.Stamp{"README.md": {Blob: tree["README.md"], Unix: 1650000000}}
	f.next = runner.VMBench{Reason: core.BenchVMKept, Saved: true}
	third := vmStep(t, e, d, a)
	if !f.seen[2].Equal(time.Unix(1650000000, 0)) {
		t.Fatalf("the times of the kept VM were not used: %v", f.seen[2])
	}
	if s := third.Session; s.Bench != core.BenchWarm || s.BenchReason != core.BenchVMKept {
		t.Fatalf("%+v", s)
	}

	// The flow tells the three apart.
	runs, _ := e.Store.Runs(d.ID)
	out := flowSessions(map[string][]core.Run{d.ID: runs}, nil, func(time.Time) bool { return true })
	if out.ByReason[core.BenchVMNew].Runs != 1 || out.ByReason[core.BenchVMRestored].Runs != 1 || out.ByReason[core.BenchVMKept].Runs != 1 {
		t.Fatalf("%+v", out.ByReason)
	}
}

// A seed that failed and a bench that could not be saved cost nothing to the stage: the run is
// cold with the reason, the events say what happened, and the next new VM starts cold with it.
func TestVMBenchFailuresDoNotCostTheStage(t *testing.T) {
	e, d, a, f := vmBenchFixture(t)
	vm := runner.VMBenchDir(e.Root, d.ID)
	os.MkdirAll(filepath.Join(vm, "workspace"), 0700)
	os.WriteFile(filepath.Join(vm, "workspace", "a.dcu"), []byte("compilado"), 0600)
	f.next = runner.VMBench{Reason: core.BenchVMNew, SeedFailed: true, Why: "extracao terminou com erro em 1 parte(s)"}
	run := vmStep(t, e, d, a)
	if run.Status != "passed" && run.Report == nil {
		t.Fatalf("the stage was lost: %+v", run)
	}
	if s := run.Session; s.Bench != core.BenchCold || s.BenchReason != core.BenchDiscarded {
		t.Fatalf("%+v", s)
	}
	if d.Bench.VMLost != core.BenchDiscarded || !strings.Contains(eventKinds(t, e, d.ID), "bench_vm_seed_failed") {
		t.Fatal(d.Bench.VMLost, eventKinds(t, e, d.ID))
	}
	// The next VM is new and cold for that reason; once the bench follows it again, the loss is over.
	f.next = runner.VMBench{Reason: core.BenchVMNew, Saved: true}
	run = vmStep(t, e, d, a)
	if s := run.Session; s.Bench != core.BenchCold || s.BenchReason != core.BenchDiscarded || d.Bench.VMLost != "" {
		t.Fatalf("%+v %q", s, d.Bench.VMLost)
	}
	f.stamps = map[string]gitops.Stamp{}
	f.next = runner.VMBench{Reason: core.BenchVMKept, Discarded: true}
	run = vmStep(t, e, d, a)
	if s := run.Session; s.Bench != core.BenchWarm || d.Bench.VMLost != core.BenchDiscarded || !strings.Contains(eventKinds(t, e, d.ID), "bench_vm_discarded") {
		t.Fatalf("%+v %q", s, d.Bench.VMLost)
	}
}

// Over the ceiling of disk of the demand the bench of the VM is discarded after the step, with an
// event; the conversations stay, and the next new VM starts cold for that reason.
func TestVMBenchOverTheCeilingIsDiscarded(t *testing.T) {
	e, d, a, f := vmBenchFixture(t)
	set := core.DefaultSettings
	set.BenchMaxGB = 1
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	vm := runner.VMBenchDir(e.Root, d.ID)
	f.next = runner.VMBench{Reason: core.BenchVMNew, Saved: true}
	vmStep(t, e, d, a)
	// The runner saved more than the ceiling (a sparse file: the size counts, not the disk).
	os.MkdirAll(filepath.Join(vm, "workspace"), 0700)
	big, _ := os.Create(filepath.Join(vm, "workspace", "grande.dcu"))
	big.Truncate(3 << 29)
	big.Close()
	os.WriteFile(filepath.Join(vm, "mirror"), []byte("praxis-x-vm-pool-1"), 0600)
	f.stamps = map[string]gitops.Stamp{}
	f.next = runner.VMBench{Reason: core.BenchVMKept, Saved: true}
	vmStep(t, e, d, a)
	for _, gone := range []string{"workspace", "mirror"} {
		if _, err := os.Stat(filepath.Join(vm, gone)); !os.IsNotExist(err) {
			t.Fatal(gone, "stayed over the ceiling")
		}
	}
	if d.Bench.VMLost != core.BenchTrimmed || d.Bench.Bytes >= 1<<30 || !strings.Contains(eventKinds(t, e, d.ID), "bench_trimmed") {
		t.Fatal(d.Bench.VMLost, d.Bench.Bytes, eventKinds(t, e, d.ID))
	}
	if _, err := os.Stat(filepath.Join(runner.RoleDir(e.Root, d.ID, core.RoleDev), "session")); err != nil {
		t.Fatal("the conversation went with the bench of the VM:", err)
	}
	f.stamps = nil
	f.next = runner.VMBench{Reason: core.BenchVMNew, Saved: true}
	run := vmStep(t, e, d, a)
	if s := run.Session; s.Bench != core.BenchCold || s.BenchReason != core.BenchTrimmed {
		t.Fatalf("%+v", s)
	}
	// The demand ends: the bench of the VM goes with the rest.
	d.Status = core.GivenUp
	e.Store.Put("demand", d.ID, d)
	e.sweepBenches(time.Now())
	if _, err := os.Stat(vm); !os.IsNotExist(err) {
		t.Fatal("the bench of the VM outlived the demand")
	}
}
