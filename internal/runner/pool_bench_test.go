package runner

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// benchTest is a kept VM whose demand has the bench of its VM on (decision 91).
type benchTest struct {
	*keptTest
	d     core.Demand
	bench string
	ctx   context.Context
}

func newBenchTest(t *testing.T) *benchTest {
	t.Helper()
	k := keptVM(t)
	d := keptDemand(t)
	b := &benchTest{keptTest: k, d: d, bench: VMBenchDir(k.Root, d.ID), ctx: WithVMBench(context.Background())}
	if err := os.MkdirAll(b.bench, 0700); err != nil {
		t.Fatal(err)
	}
	return b
}

// snapshot is what the engine does: the times of the VM of the demand, or, when it has none, the
// ones the bench kept (engine.snapshotKnown).
func (b *benchTest) snapshot() string {
	b.t.Helper()
	stamps := b.Stamps(b.d.ID)
	if stamps == nil {
		if raw, err := os.ReadFile(filepath.Join(b.bench, VMBenchStamps)); err == nil {
			json.Unmarshal(raw, &stamps)
		}
	}
	dest := filepath.Join(b.t.TempDir(), "workspace")
	if _, err := gitops.Snapshot(context.Background(), b.d.Workspace, b.d.BaseSHA, b.d.CandidateSHA, dest, stamps); err != nil {
		b.t.Fatal(err)
	}
	if err := gitops.Exclude(dest, []string{core.EvidenceDir + "/", "*.dcu", "out/"}); err != nil {
		b.t.Fatal(err)
	}
	return dest
}

func (b *benchTest) stage(ctx context.Context, id string) Result {
	b.t.Helper()
	ctx, _, stop := WithPhaseBudget(ctx, b.d.Product, time.Minute)
	defer stop()
	res, err := b.Execute(ctx, Request{Demand: b.d, Run: core.Run{ID: id, Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: b.snapshot()})
	if err != nil {
		b.t.Fatal(id, err)
	}
	if res.VMBench == nil {
		b.t.Fatal(id, "without the bench of the VM in the result")
	}
	return res
}

// files lists the regular files of a folder, by slash path.
func files(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, " ")
}

func report(job string) {
	os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(`{"verdict":"passed","summary":"ok"}`), 0600)
}

// The bench follows the VM of the demand job after job (stage and gate), with only what git ignores;
// a new VM receives it after the workspace, with the times it had, and never what the commit has,
// a link, or a name or a path Windows refuses; the bench then keeps only what the VM received.
func TestKeptVMBenchFollowsTheVMAndSeedsTheNextOne(t *testing.T) {
	b := newBenchTest(t)
	work := filepath.Join(b.bench, vmBenchWork)
	built := time.Unix(1700000000, 0)
	k := b.keptTest
	k.act = func(_, job, ws string) int {
		os.MkdirAll(filepath.Join(ws, "out"), 0755)
		for name, body := range map[string]string{"a.dcu": "a compilado", "b.dcu": "b compilado", "out/app.exe": "programa", "rascunho.txt": "x"} {
			os.WriteFile(filepath.Join(ws, filepath.FromSlash(name)), []byte(body), 0644)
			os.Chtimes(filepath.Join(ws, filepath.FromSlash(name)), built, built)
		}
		report(job)
		return 0
	}
	res := b.stage(b.ctx, "etapa-1")
	if vb := res.VMBench; vb.Reason != core.BenchVMNew || !vb.Saved || vb.Files != 0 {
		t.Fatalf("%+v", vb)
	}
	if got := files(t, work); got != "a.dcu b.dcu out/app.exe" {
		t.Fatal("bench after the first job:", got)
	}
	if info, err := os.Stat(filepath.Join(work, "a.dcu")); err != nil || !info.ModTime().Equal(built) {
		t.Fatal("the bench lost the time of the build output:", err)
	}
	if m, _ := os.ReadFile(filepath.Join(b.bench, vmBenchMirror)); string(m) != k.boots[0] {
		t.Fatalf("the bench does not follow the VM: %q", m)
	}
	var stamps map[string]gitops.Stamp
	raw, _ := os.ReadFile(filepath.Join(b.bench, VMBenchStamps))
	if json.Unmarshal(raw, &stamps); stamps["a.pas"].Blob == "" || stamps["b.pas"].Blob == "" {
		t.Fatalf("stamps: %s", raw)
	}

	// A gate in the same VM: what it removed and built reaches the bench too.
	k.act = func(_, _, ws string) int {
		os.Remove(filepath.Join(ws, "b.dcu"))
		os.WriteFile(filepath.Join(ws, "c.dcu"), []byte("c compilado"), 0644)
		os.Chtimes(filepath.Join(ws, "c.dcu"), built, built)
		return 0
	}
	if res, err := b.Check(b.ctx, b.d, b.snapshot(), core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 30}, nil); err != nil || !res.Passed {
		t.Fatal(res.Output, err)
	}
	if got := files(t, work); got != "a.dcu c.dcu out/app.exe" || len(k.boots) != 1 {
		t.Fatal("bench after the gate:", got, k.boots)
	}

	// What the next VM must not receive: a versioned file, a folder where the commit has a file, a
	// file git does not ignore, a reserved name, a path past MAX_PATH and a link.
	long := "out/" + strings.Repeat("x", 250) + ".dcu"
	outside := filepath.Join(t.TempDir(), "fora.dcu")
	os.WriteFile(outside, []byte("fora"), 0644)
	for name, body := range map[string]string{"a.pas": "unit falsa;", "b.pas/z.dcu": "z", "nota.txt": "n", "aux.dcu": "reservado", long: "longo"} {
		os.MkdirAll(filepath.Dir(filepath.Join(work, filepath.FromSlash(name))), 0755)
		os.WriteFile(filepath.Join(work, filepath.FromSlash(name)), []byte(body), 0644)
	}
	os.Symlink(outside, filepath.Join(work, "link.dcu"))

	// The VM is replaced: the new one receives the bench.
	k.Release(b.d.ID)
	var seen string
	var times []time.Time
	k.act = func(_, job, ws string) int {
		seen = files(t, ws)
		for _, name := range []string{"a.dcu", "a.pas"} {
			info, _ := os.Stat(filepath.Join(ws, name))
			times = append(times, info.ModTime())
		}
		if pas, _ := os.ReadFile(filepath.Join(ws, "a.pas")); string(pas) != "unit a;\n" {
			t.Errorf("a versioned file came from the bench: %q", pas)
		}
		report(job)
		return 0
	}
	res = b.stage(b.ctx, "etapa-3")
	if len(k.boots) != 2 {
		t.Fatal("the VM was not replaced:", k.boots)
	}
	vb := res.VMBench
	if vb.Reason != core.BenchVMRestored || vb.Files != 3 || vb.Skipped != 3 || !vb.Saved || vb.Extract != 42*time.Millisecond || vb.SeedFailed {
		t.Fatalf("%+v", vb)
	}
	if k.seeds[k.boots[1]][0] != "a.dcu c.dcu out/app.exe" {
		t.Fatal("seed:", k.seeds[k.boots[1]])
	}
	for _, not := range []string{"aux.dcu", "nota.txt", "link.dcu", "z.dcu", "xxxx"} {
		if strings.Contains(seen, not) {
			t.Fatalf("%s reached the new VM: %s", not, seen)
		}
	}
	if !times[0].Equal(built) {
		t.Fatal("the build output lost its time:", times[0])
	}
	if want := time.Unix(stamps["a.pas"].Unix, 0); !times[1].Equal(want) {
		t.Fatalf("the versioned file did not keep the time of the VM before: %v, want %v", times[1], want)
	}
	if got := files(t, work); got != "a.dcu c.dcu out/app.exe" {
		t.Fatal("the bench was not left as the new VM:", got)
	}
	if m, _ := os.ReadFile(filepath.Join(b.bench, vmBenchMirror)); string(m) != k.boots[1] {
		t.Fatalf("the bench does not follow the new VM: %q", m)
	}
	if b, _ := os.ReadFile(outside); string(b) != "fora" {
		t.Fatal("the link was followed")
	}
	// The log of the run names what was left out.
	log, _ := os.ReadFile(filepath.Join(k.Root, "runs", "etapa-3", "run.log"))
	if !strings.Contains(string(log), "aux.dcu") || !strings.Contains(string(log), "restaurada na VM nova") {
		t.Fatalf("log: %s", log)
	}
}

// A seed the VM could not extract costs nothing to the stage: the job goes on cold, the bench is
// discarded (the next VM starts cold, not into the same failure), and the VM serves no other job.
func TestKeptVMSeedThatFailsLeavesTheStageCold(t *testing.T) {
	b := newBenchTest(t)
	k := b.keptTest
	k.act = func(_, job, ws string) int {
		os.WriteFile(filepath.Join(ws, "a.dcu"), []byte("a"), 0644)
		os.WriteFile(filepath.Join(ws, "b.dcu"), []byte("b"), 0644)
		report(job)
		return 0
	}
	b.stage(b.ctx, "etapa-1")
	k.Release(b.d.ID)
	k.failSeed = true
	var seen string
	k.act = func(_, job, ws string) int {
		seen = files(t, ws)
		report(job)
		return 0
	}
	res := b.stage(b.ctx, "etapa-2")
	if vb := res.VMBench; vb.Reason != core.BenchVMNew || !vb.SeedFailed || vb.Why != "falha simulada" || vb.Saved {
		t.Fatalf("%+v", vb)
	}
	if strings.Contains(seen, ".dcu") {
		t.Fatal("part of a failed seed stayed in the VM:", seen)
	}
	if _, err := os.Stat(filepath.Join(b.bench, vmBenchWork)); !os.IsNotExist(err) {
		t.Fatal("the bench was not discarded")
	}
	if _, err := os.Stat(filepath.Join(b.bench, vmBenchMirror)); !os.IsNotExist(err) {
		t.Fatal("the bench still follows a VM")
	}
	// The next stage: another VM, cold, followed by the bench again.
	res = b.stage(b.ctx, "etapa-3")
	if len(k.boots) != 3 || res.VMBench.Reason != core.BenchVMNew || !res.VMBench.Saved {
		t.Fatalf("%v %+v", k.boots, res.VMBench)
	}
}

// A bench that cannot be saved costs nothing to the stage either: it is discarded, nothing is
// written through a link in it, and the VM goes on serving the demand.
func TestKeptVMBenchThatCannotBeSavedIsDiscarded(t *testing.T) {
	b := newBenchTest(t)
	k := b.keptTest
	work := filepath.Join(b.bench, vmBenchWork)
	k.act = func(_, job, ws string) int {
		os.MkdirAll(filepath.Join(ws, "out"), 0755)
		os.WriteFile(filepath.Join(ws, "out", "app.exe"), []byte("1"), 0644)
		report(job)
		return 0
	}
	b.stage(b.ctx, "etapa-1")
	elsewhere := t.TempDir()
	os.RemoveAll(filepath.Join(work, "out"))
	os.Symlink(elsewhere, filepath.Join(work, "out"))
	k.act = func(_, job, ws string) int {
		os.WriteFile(filepath.Join(ws, "out", "novo.exe"), []byte("2"), 0644)
		report(job)
		return 0
	}
	res := b.stage(b.ctx, "etapa-2")
	if vb := res.VMBench; vb.Reason != core.BenchVMKept || !vb.Discarded || vb.Saved {
		t.Fatalf("%+v", vb)
	}
	if got := files(t, elsewhere); got != "" {
		t.Fatal("written through a link of the bench:", got)
	}
	if _, err := os.Lstat(work); !os.IsNotExist(err) {
		t.Fatal("the bench was not discarded")
	}
	res = b.stage(b.ctx, "etapa-3")
	if len(k.boots) != 1 || res.VMBench.Reason != core.BenchVMKept || res.VMBench.Saved {
		t.Fatalf("%v %+v", k.boots, res.VMBench)
	}
}

// Without the bench on for the stage (the sessions per role off) a new VM receives nothing and the
// bench does not follow it; without the folder of the bench nothing is written.
func TestKeptVMWithoutTheBenchRunsAsBefore(t *testing.T) {
	b := newBenchTest(t)
	k := b.keptTest
	os.MkdirAll(filepath.Join(b.bench, vmBenchWork), 0700)
	os.WriteFile(filepath.Join(b.bench, vmBenchWork, "a.dcu"), []byte("antigo"), 0644)
	var seen string
	k.act = func(_, job, ws string) int {
		seen = files(t, ws)
		os.WriteFile(filepath.Join(ws, "b.dcu"), []byte("b"), 0644)
		report(job)
		return 0
	}
	res := b.stage(context.Background(), "etapa-1")
	if strings.Contains(seen, "a.dcu") || res.VMBench.Reason != core.BenchVMNew || res.VMBench.Saved {
		t.Fatalf("%s %+v", seen, res.VMBench)
	}
	if got := files(t, filepath.Join(b.bench, vmBenchWork)); got != "a.dcu" {
		t.Fatal("the bench changed with the stage off:", got)
	}
	os.RemoveAll(b.bench)
	k.Release(b.d.ID)
	b.stage(b.ctx, "etapa-2")
	if _, err := os.Stat(b.bench); !os.IsNotExist(err) {
		t.Fatal("the runner created the bench of the demand")
	}
}

// The choice of the seed, by itself: case of letters as Windows sees it, a file of the commit in
// the way, names and paths Windows refuses.
func TestSelectSeed(t *testing.T) {
	dir, work := t.TempDir(), t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*.dcu\nbin/\n"), 0644)
	os.MkdirAll(filepath.Join(dir, "Lib"), 0755)
	os.WriteFile(filepath.Join(dir, "Lib", "A.dcu"), []byte("versionado à força"), 0644)
	os.WriteFile(filepath.Join(dir, "bin"), []byte("um arquivo onde a bancada tem pasta"), 0644)
	for _, name := range []string{"lib/a.dcu", "lib/b.dcu", "bin/app.dcu", "x.pas", "COM1.dcu", "lpt9.txt.dcu", "sem-ponto./a.dcu", "dois:pontos.dcu", "espaco.dcu ", "ok/c.dcu"} {
		p := filepath.Join(work, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0755)
		os.WriteFile(p, []byte("x"), 0644)
	}
	picked, skipped, err := selectSeed(context.Background(), work, dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for name := range picked {
		got = append(got, name)
	}
	sort.Strings(got)
	if strings.Join(got, " ") != "lib/b.dcu ok/c.dcu" {
		t.Fatal(got)
	}
	if len(skipped) != 5 {
		t.Fatal(skipped)
	}
	for name, want := range map[string]string{"a.dcu": "", "CON": "nome reservado do Windows", "con.txt": "nome reservado do Windows", "a/b ": "nome que o Windows não aceita", "a<b": "nome que o Windows não aceita", "tab\tx": "nome que o Windows não aceita", strings.Repeat("y", 244): "", strings.Repeat("y", 245): "caminho longo demais para o Windows", "ação/ç.dcu": ""} {
		if got := windowsRefuses(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// A bench written before decision 108 (it has no format) is discarded, never read: its build output
// came through links and holds as real folders what the project keeps as a junction. The new VM
// starts cold and the bench follows it from there; the bench of a VM kept since before goes whole.
func TestKeptVMBenchOfAnotherFormatIsDiscarded(t *testing.T) {
	b := newBenchTest(t)
	work := filepath.Join(b.bench, vmBenchWork)
	os.MkdirAll(filepath.Join(work, "saida"), 0755)
	os.WriteFile(filepath.Join(work, "saida", "velho.dcu"), []byte("de antes"), 0644)
	os.WriteFile(filepath.Join(b.bench, vmBenchMirror), []byte("uma-vm-de-antes"), 0600)
	k := b.keptTest
	var seen string
	k.act = func(_, job, ws string) int {
		seen = files(t, ws)
		os.WriteFile(filepath.Join(ws, "novo.dcu"), []byte("compilado"), 0644)
		report(job)
		return 0
	}
	res := b.stage(b.ctx, "etapa-1")
	if strings.Contains(seen, "velho.dcu") || res.VMBench.Files != 0 || !res.VMBench.Saved {
		t.Fatalf("the new VM received a bench of another format: %q %+v", seen, res.VMBench)
	}
	if got := files(t, work); got != "novo.dcu" {
		t.Fatal("bench after the first job of the new VM:", got)
	}
	if f, _ := os.ReadFile(filepath.Join(b.bench, vmBenchFormat)); string(f) != vmBenchCurrent {
		t.Fatalf("format of the bench: %q", f)
	}
	if m, _ := os.ReadFile(filepath.Join(b.bench, vmBenchMirror)); string(m) != k.boots[0] {
		t.Fatalf("the bench does not follow the new VM: %q", m)
	}

	// The VM kept since before: the bench follows it and has no format.
	os.Remove(filepath.Join(b.bench, vmBenchFormat))
	k.act = func(_, job, ws string) int {
		os.WriteFile(filepath.Join(ws, "outro.dcu"), []byte("compilado"), 0644)
		report(job)
		return 0
	}
	res = b.stage(b.ctx, "etapa-2")
	if !res.VMBench.Discarded || res.VMBench.Saved || realDir(work) || len(k.boots) != 1 {
		t.Fatalf("%+v work %v boots %d", res.VMBench, realDir(work), len(k.boots))
	}
	// The next new VM starts cold and is followed again.
	k.Release(b.d.ID)
	k.act = func(_, job, ws string) int {
		seen = files(t, ws)
		os.WriteFile(filepath.Join(ws, "terceiro.dcu"), []byte("compilado"), 0644)
		report(job)
		return 0
	}
	res = b.stage(b.ctx, "etapa-3")
	if strings.Contains(seen, ".dcu") || !res.VMBench.Saved || files(t, work) != "terceiro.dcu" || !benchCurrent(b.bench) {
		t.Fatalf("%q %+v %s", seen, res.VMBench, files(t, work))
	}
}

// The build output a project reaches through a link to a folder reaches the bench once, where it
// really is (decision 108): the VM does not go into the link, so the next VM never receives a real
// folder where the project keeps its link. (The guest is simulated here; the real one is in
// TestWindowsVMBenchDoesNotFollowAJunction.)
func TestKeptVMBenchHoldsWhatIsBehindALinkOnce(t *testing.T) {
	b := newBenchTest(t)
	work := filepath.Join(b.bench, vmBenchWork)
	k := b.keptTest
	k.act = func(_, job, ws string) int {
		os.MkdirAll(filepath.Join(ws, "saida-perfis", "padrao"), 0755)
		os.Symlink(filepath.Join("saida-perfis", "padrao"), filepath.Join(ws, "saida"))
		os.WriteFile(filepath.Join(ws, "saida", "u.dcu"), []byte("compilado pela ligação"), 0644)
		report(job)
		return 0
	}
	if res := b.stage(b.ctx, "etapa-1"); !res.VMBench.Saved {
		t.Fatalf("%+v", res.VMBench)
	}
	if got := files(t, work); got != "saida-perfis/padrao/u.dcu" {
		t.Fatal("bench:", got)
	}
	k.Release(b.d.ID)
	var seen string
	var link os.FileInfo
	k.act = func(_, job, ws string) int {
		seen = files(t, ws)
		link, _ = os.Lstat(filepath.Join(ws, "saida"))
		report(job)
		return 0
	}
	if res := b.stage(b.ctx, "etapa-2"); res.VMBench.Reason != core.BenchVMRestored || res.VMBench.Files != 1 {
		t.Fatalf("%+v", res.VMBench)
	}
	if !strings.Contains(seen, "saida-perfis/padrao/u.dcu") || link != nil {
		t.Fatalf("the new VM: %q, and where the project keeps its link: %v", seen, link)
	}
}
