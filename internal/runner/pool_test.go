package runner

import (
	"archive/tar"
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// keptTest plays the kept VMs: for every VM "booted" it runs the loop of serveScript on the
// share (wait for job.N.go, run job N) and what workspace.ps1 does in the guest (remove,
// extract, compare with the list, deliver). The disk of each VM is a folder that lasts as
// long as the VM, so what one job leaves there is what the next one finds.
type keptTest struct {
	*WinVM
	t       *testing.T
	mu      sync.Mutex
	boots   []string            // names of the VMs booted, in order
	dropped map[string]bool     // VMs discarded
	disks   map[string]string   // workspace of each VM
	jobs    map[string][]string // per VM: what each job received in its archive, sorted
	gone    map[string][]string // per VM: what each job was told to remove
	// refuse makes the next job of a VM that already holds a workspace fail to receive it.
	refuse bool
	// act is the job itself: it works on the workspace of the VM and returns the exit status.
	act func(vm, job, workspace string) int
	// The sources of consultation of each VM (what fontes.ps1 does: vmsources_test.go): the
	// folder that plays C:\w\fontes, what each source held after its extraction, and per job the
	// sources received (sorted, "-" for a job without the script). failSource makes the
	// extraction of a source fail.
	fontes     map[string]string
	where      map[string]map[string]string // per VM: the folder of each source of compilation
	extracted  map[string]map[string]string
	sourceJobs map[string][]string
	failSource func(vm, slug string) bool
	// seeds are, per VM, the files each job received from the bench of the demand (vmbench.go),
	// sorted; failSeed makes the extraction of the next seed fail after its first file.
	seeds    map[string][]string
	failSeed bool
}

func keptVM(t *testing.T) *keptTest {
	t.Helper()
	k := &keptTest{WinVM: &WinVM{Root: t.TempDir(), Instance: "test", Channel: ChannelSession, Reuse: true, Boot: time.Minute}, t: t, dropped: map[string]bool{}, disks: map[string]string{}, jobs: map[string][]string{}, gone: map[string][]string{},
		fontes: map[string]string{}, where: map[string]map[string]string{}, extracted: map[string]map[string]string{}, sourceJobs: map[string][]string{}, seeds: map[string][]string{}}
	k.act = func(string, string, string) int { return 0 }
	k.Launch = func(ctx context.Context, name, image string, share Share) (Guest, func(), error) {
		if job, _ := os.ReadFile(filepath.Join(share.Root, "session.cmd")); !strings.Contains(string(job), `if exist %R%\job.%N%.go goto run`) {
			t.Errorf("loop not written before the boot: %q", job)
		}
		disk := t.TempDir()
		fontes := filepath.Join(t.TempDir(), "fontes")
		stop := make(chan struct{})
		done := make(chan struct{})
		var stopOnce sync.Once
		stopVM := func() {
			stopOnce.Do(func() {
				close(stop)
				<-done
				k.mu.Lock()
				k.dropped[name] = true
				k.mu.Unlock()
			})
		}
		// Stop the simulated guest before TempDir removes files it still writes.
		// Register before publishing the boot to a test waiting on Warm.
		t.Cleanup(stopVM)
		k.mu.Lock()
		k.boots = append(k.boots, name)
		k.disks[name] = disk
		// The folder that plays C:\w holds C:\w\fontes and the sources of compilation.
		k.fontes[name] = fontes
		os.MkdirAll(k.fontes[name], 0755)
		k.where[name] = map[string]string{}
		k.extracted[name] = map[string]string{}
		k.mu.Unlock()
		go func() {
			defer close(done)
			k.serve(name, share.Root, disk, stop)
		}()
		guest := k.sessionGuest(name, share.Root)
		guest.alive = func(context.Context) error { return nil }
		guest.diagnose = func() (string, error) { return "diagnóstico", nil }
		return guest, stopVM, nil
	}
	return k
}

func (k *keptTest) serve(name, root, disk string, stop chan struct{}) {
	os.WriteFile(filepath.Join(root, "session.ready"), []byte("1\r\n"), 0600)
	for n := 1; ; n++ {
		for {
			if _, err := os.Stat(filepath.Join(root, fmt.Sprintf("job.%d.go", n))); err == nil {
				break
			}
			os.WriteFile(filepath.Join(root, "serve.alive"), []byte(strconv.Itoa(n)), 0600)
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
		job := filepath.Join(root, fmt.Sprintf("job.%d", n))
		os.WriteFile(filepath.Join(job, "session.alive"), []byte("1"), 0600)
		code := k.run(name, job, disk)
		os.WriteFile(filepath.Join(job, "session.exit"), []byte(strconv.Itoa(code)+"\r\n"), 0600)
	}
}

// run is one job in the guest: workspace in, the job, workspace out.
func (k *keptTest) run(name, job, disk string) int {
	for _, f := range []string{"run.cmd", "job.cmd", "job.ps1", "alive.cmd"} {
		if _, err := os.Stat(filepath.Join(job, f)); err != nil {
			k.t.Errorf("job without %s", f)
		}
	}
	var removed, received []string
	k.mu.Lock()
	refuse := k.refuse && len(k.jobs[name]) > 0
	if refuse {
		k.refuse = false
	}
	k.mu.Unlock()
	if refuse {
		os.WriteFile(filepath.Join(job, "session.out"), []byte("workspace.0.tar: a.pas: Can't unlink already-existing object\r\n"), 0600)
		return 90
	}
	if raw, err := os.ReadFile(filepath.Join(job, workspaceGone)); err == nil {
		for _, rel := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			os.Remove(filepath.Join(disk, filepath.FromSlash(rel)))
			if !strings.HasPrefix(rel, ".git/") {
				removed = append(removed, rel)
			}
		}
	}
	for i := 0; i < workspaceParts; i++ {
		f, err := os.Open(filepath.Join(job, fmt.Sprintf(workspacePart, i)))
		if err != nil {
			return 90
		}
		tr := tar.NewReader(f)
		for {
			h, err := tr.Next()
			if err != nil {
				break
			}
			to := filepath.Join(disk, filepath.FromSlash(h.Name))
			if h.Typeflag == tar.TypeDir {
				os.MkdirAll(to, 0755)
				continue
			}
			os.MkdirAll(filepath.Dir(to), 0755)
			b, _ := io.ReadAll(tr)
			os.WriteFile(to, b, 0644)
			os.Chtimes(to, h.ModTime, h.ModTime)
			if !strings.HasPrefix(h.Name, ".git/") {
				received = append(received, h.Name)
			}
		}
		f.Close()
	}
	sort.Strings(received)
	sort.Strings(removed)
	k.seedIn(name, job, disk)
	k.mu.Lock()
	k.jobs[name] = append(k.jobs[name], strings.Join(received, " "))
	k.gone[name] = append(k.gone[name], strings.Join(removed, " "))
	k.mu.Unlock()
	if code := k.sourcesIn(name, job); code != 0 {
		return code
	}
	code := k.act(name, job, disk)
	defer k.sourcesCheck(name, job)
	// The delivery: what differs from the list the controller sent.
	known := map[string]string{}
	raw, _ := os.ReadFile(filepath.Join(job, workspaceList))
	for _, line := range strings.Split(string(raw), "\n") {
		if f := strings.SplitN(line, "\t", 3); len(f) == 3 {
			known[f[2]] = f[0] + "\t" + f[1]
		}
	}
	out, err := os.Create(filepath.Join(job, workspaceDelta+".tmp"))
	if err != nil {
		return 91
	}
	z := zip.NewWriter(out)
	var list strings.Builder
	filepath.Walk(disk, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return err
		}
		rel, _ := filepath.Rel(disk, p)
		rel = filepath.ToSlash(rel)
		state := fmt.Sprintf("%d\t%d", info.Size(), info.ModTime().Unix())
		before, ok := known[rel]
		delete(known, rel)
		if ok && before == state {
			return nil
		}
		b, _ := os.ReadFile(p)
		e, _ := z.Create(rel)
		e.Write(b)
		fmt.Fprintf(&list, "C\t%s\t%s\n", state, rel)
		return nil
	})
	for rel := range known {
		fmt.Fprintf(&list, "D\t%s\n", rel)
	}
	z.Close()
	out.Close()
	os.WriteFile(filepath.Join(job, workspaceChange), []byte(list.String()), 0600)
	os.Rename(filepath.Join(job, workspaceDelta+".tmp"), filepath.Join(job, workspaceDelta))
	return code
}

// seedIn is what workspace.ps1 does with the seed of the bench: extracted without overwriting a
// file (tar -k: an existing file fails the part), and, when that fails, the files of seed.list as
// it brought them removed and seed.failed written; the job goes on.
func (k *keptTest) seedIn(name, job, disk string) {
	var got []string
	failed := ""
	k.mu.Lock()
	fail := k.failSeed
	k.failSeed = false
	k.mu.Unlock()
	parts := 0
	for i := 0; i < workspaceParts; i++ {
		f, err := os.Open(filepath.Join(job, fmt.Sprintf(seedPart, i)))
		if err != nil {
			continue
		}
		parts++
		tr := tar.NewReader(f)
		for {
			h, err := tr.Next()
			if err != nil {
				break
			}
			if h.Typeflag != tar.TypeReg {
				failed = "não é arquivo: " + h.Name
				continue
			}
			to := filepath.Join(disk, filepath.FromSlash(h.Name))
			if _, err := os.Lstat(to); err == nil {
				failed = "Already exists: " + h.Name
				continue
			}
			if fail && len(got) > 0 {
				failed = "falha simulada"
				break
			}
			os.MkdirAll(filepath.Dir(to), 0755)
			b, _ := io.ReadAll(tr)
			os.WriteFile(to, b, 0644)
			os.Chtimes(to, h.ModTime, h.ModTime)
			got = append(got, h.Name)
		}
		f.Close()
	}
	if parts == 0 {
		return
	}
	if failed != "" {
		raw, _ := os.ReadFile(filepath.Join(job, seedList))
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.SplitN(line, "\t", 3)
			if len(f) != 3 {
				continue
			}
			to := filepath.Join(disk, filepath.FromSlash(f[2]))
			if info, err := os.Lstat(to); err == nil && strconv.FormatInt(info.Size(), 10) == f[0] && strconv.FormatInt(info.ModTime().Unix(), 10) == f[1] {
				os.Remove(to)
			}
		}
		os.WriteFile(filepath.Join(job, seedFailed), []byte(failed), 0600)
		got = nil
	} else {
		os.WriteFile(filepath.Join(job, seedOK), []byte("42"), 0600)
	}
	sort.Strings(got)
	k.mu.Lock()
	k.seeds[name] = append(k.seeds[name], strings.Join(got, " "))
	k.mu.Unlock()
}

// product is a repository with two versioned files and one commit; it returns the demand.
func keptDemand(t *testing.T) core.Demand {
	t.Helper()
	repo := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"}, args...)...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(repo, "a.pas"), []byte("unit a;\n"), 0644)
	os.WriteFile(filepath.Join(repo, "b.pas"), []byte("unit b;\n"), 0644)
	git("add", "-A")
	git("commit", "-qm", "base")
	sha := git("rev-parse", "HEAD")
	return core.Demand{ID: "d1", Workspace: repo, BaseSHA: sha, CandidateSHA: sha, Product: core.Product{Platform: "windows", VMImage: "win11-delphi"}}
}

// snapshot is what the engine does before a job: the files of the commit, with the times the
// VM of the demand already has, and the build output ignored.
func (k *keptTest) snapshot(d core.Demand) string {
	k.t.Helper()
	dest := filepath.Join(k.t.TempDir(), "workspace")
	if _, err := gitops.Snapshot(context.Background(), d.Workspace, d.BaseSHA, d.CandidateSHA, dest, k.Stamps(d.ID)); err != nil {
		k.t.Fatal(err)
	}
	if err := gitops.Exclude(dest, []string{core.EvidenceDir + "/", "*.dcu"}); err != nil {
		k.t.Fatal(err)
	}
	return dest
}

func (k *keptTest) check(d core.Demand, dir string) core.CheckResult {
	k.t.Helper()
	res, err := k.Check(context.Background(), d, dir, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 30}, nil)
	if err != nil {
		k.t.Fatal(res.Output, err)
	}
	return res
}

func TestKeptVMServesTheJobsOfADemandAndReceivesOnlyWhatChanged(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	// First job: the VM is new and receives everything; the job compiles (ignored output) and
	// leaves a file that is neither versioned nor ignored.
	k.act = func(_, _, ws string) int {
		os.WriteFile(filepath.Join(ws, "a.dcu"), []byte("compiled"), 0644)
		os.WriteFile(filepath.Join(ws, "rascunho.txt"), []byte("x"), 0644)
		return 0
	}
	first := k.snapshot(d)
	k.check(d, first)
	if len(k.boots) != 1 || k.jobs[k.boots[0]][0] != "a.pas b.pas" {
		t.Fatalf("first job: %v %v", k.boots, k.jobs)
	}
	for _, f := range []string{"a.dcu", "rascunho.txt"} {
		if _, err := os.Stat(filepath.Join(first, f)); err != nil {
			t.Fatalf("%s not delivered", f)
		}
	}
	// The demand advances: b.pas changes and c.pas is new.
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = d.Workspace
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	os.WriteFile(filepath.Join(d.Workspace, "b.pas"), []byte("unit b; // changed\n"), 0644)
	os.WriteFile(filepath.Join(d.Workspace, "c.pas"), []byte("unit c;\n"), 0644)
	git("add", "-A")
	git("commit", "-qm", "dev")
	d.CandidateSHA = git("rev-parse", "HEAD")
	// Second job, same VM. The first one ran as a gate, which does not vouch for the content
	// of what it sent, so everything versioned is sent once more; from then on only changes.
	k.act = func(string, string, string) int { return 0 }
	req := Request{Demand: d, Run: core.Run{ID: "r2", Stage: core.Testing}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Prompt: "p"}
	stage := func(id string, act func(vm, job, ws string) int) {
		t.Helper()
		k.act = func(vm, job, ws string) int {
			if b, _ := os.ReadFile(filepath.Join(job, "auth", "credential.json")); !strings.Contains(string(b), "sk-ant-test-credential") {
				t.Error("credential not in the job folder")
			}
			if b, _ := os.ReadFile(filepath.Join(job, "input", "prompt.txt")); !strings.HasPrefix(string(b), "p") {
				t.Errorf("prompt not in the job folder: %q", b)
			}
			os.WriteFile(filepath.Join(job, "session.out"), []byte("token sk-ant-test-credential used\n"), 0600)
			os.WriteFile(filepath.Join(filepath.Dir(job), "progress", "andamento.md"), []byte("nota"), 0600)
			code := act(vm, job, ws)
			os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(`{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[{"criterion":"c","action":"a","result":"r","artifact":""}],"tests":[{"name":"t","command":"c","status":"passed"}]}`), 0644)
			return code
		}
		req.Run.ID, req.Workspace, req.Progress = id, k.snapshot(req.Demand), filepath.Join(k.Root, "progress", id)
		os.MkdirAll(req.Progress, 0700)
		if res, err := k.Execute(context.Background(), req); err != nil || res.Report.Verdict != "passed" {
			t.Fatal(res, err)
		}
	}
	stage("r2", func(string, string, string) int { return 0 })
	vm := k.boots[0]
	if len(k.boots) != 1 || k.jobs[vm][1] != "a.pas b.pas c.pas" || k.gone[vm][1] != "rascunho.txt" {
		t.Fatalf("second job: boots %v received %q removed %q", k.boots, k.jobs[vm], k.gone[vm])
	}
	// What the job left in the run: output, notes, redacted log; nothing of it in the share.
	root := filepath.Join(k.Root, "runs", "r2")
	if log, _ := os.ReadFile(filepath.Join(root, "run.log")); strings.Contains(string(log), "sk-ant-test-credential") || !strings.Contains(string(log), "[REDACTED]") {
		t.Fatalf("log not redacted: %s", log)
	}
	if b, _ := os.ReadFile(filepath.Join(req.Progress, "andamento.md")); string(b) != "nota" {
		t.Fatal("working notes not saved")
	}
	if left, _ := filepath.Glob(filepath.Join(k.Root, "pool", vm, "job.*")); len(left) != 0 {
		t.Fatalf("job folders left in the share: %v", left)
	}
	// Third job, same commit: nothing versioned travels, the build output stayed in the VM and
	// the stage changes a.pas.
	stage("r3", func(_, _, ws string) int {
		if b, _ := os.ReadFile(filepath.Join(ws, "a.dcu")); string(b) != "compiled" {
			t.Error("build output not kept in the VM")
		}
		if _, err := os.Stat(filepath.Join(ws, "rascunho.txt")); err == nil {
			t.Error("unversioned file of an earlier job still in the VM")
		}
		later := time.Now().Add(5 * time.Second)
		os.WriteFile(filepath.Join(ws, "a.pas"), []byte("unit a; // by the agent\n"), 0644)
		os.Chtimes(filepath.Join(ws, "a.pas"), later, later)
		return 0
	})
	if k.jobs[vm][2] != "" || k.gone[vm][2] != "" {
		t.Fatalf("third job: received %q removed %q", k.jobs[vm][2], k.gone[vm][2])
	}
	if b, _ := os.ReadFile(filepath.Join(req.Workspace, "a.pas")); !strings.Contains(string(b), "by the agent") {
		t.Fatal("change of the stage not delivered")
	}
	if _, err := os.Stat(filepath.Join(req.Workspace, "a.dcu")); err == nil {
		t.Fatal("build output the job did not touch was delivered again")
	}
	// Fourth job: the commit still has the old a.pas, so the VM gets it back.
	stage("r4", func(_, _, ws string) int {
		if b, _ := os.ReadFile(filepath.Join(ws, "a.pas")); string(b) != "unit a;\n" {
			t.Errorf("VM not equal to the commit: %q", b)
		}
		return 0
	})
	if k.jobs[vm][3] != "a.pas" {
		t.Fatalf("fourth job: received %q", k.jobs[vm][3])
	}
	// The demand stops: its VM goes.
	k.Release(d.ID)
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.dropped[vm] })
	if k.Stamps(d.ID) != nil {
		t.Fatal("VM still known after the release")
	}
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("condition not reached")
		}
	}
}

func TestKeptVMIsDiscardedWhenAJobDoesNotDeliver(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	k.check(d, k.snapshot(d))
	// The job goes over its limit: the state of the VM is unknown, the next job gets another.
	k.act = func(string, string, string) int { time.Sleep(3 * time.Second); return 0 }
	res, err := k.Check(context.Background(), d, k.snapshot(d), core.Check{Name: "build", Command: "x", TimeoutSeconds: 1}, nil)
	if err == nil || res.Passed || !strings.HasPrefix(err.Error(), "limite de tempo da verificação esgotado (1 s)") {
		t.Fatal(res, err)
	}
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.dropped[k.boots[0]] })
	k.act = func(string, string, string) int { return 0 }
	k.check(d, k.snapshot(d))
	if len(k.boots) != 2 || k.jobs[k.boots[1]][0] != "a.pas b.pas" {
		t.Fatalf("new VM expected with the whole workspace: %v %v", k.boots, k.jobs)
	}
	// A gate that fails still delivers: the VM stays.
	k.act = func(string, string, string) int { return 3 }
	if res, err := k.Check(context.Background(), d, k.snapshot(d), core.Check{Name: "build", Command: "x", TimeoutSeconds: 30}, nil); err == nil || res.Passed || !strings.Contains(err.Error(), "código 3") {
		t.Fatal(res, err)
	}
	k.act = func(string, string, string) int { return 0 }
	k.check(d, k.snapshot(d))
	if len(k.boots) != 2 {
		t.Fatalf("VM of a failed gate was discarded: %v", k.boots)
	}
}

func TestKeptVMsWaitBootedAndRespectTheLimit(t *testing.T) {
	k := keptVM(t)
	k.Waiting, k.MaxVMs = 1, 2
	k.Warm([]string{"win11-delphi"})
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return len(k.boots) == 1 })
	// Asking again boots nothing more.
	k.Warm([]string{"win11-delphi"})
	d := keptDemand(t)
	k.check(d, k.snapshot(d))
	// The demand took the waiting VM, and another one waits in its place.
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return len(k.boots) == 2 })
	uses := k.Uses()
	if uses[k.boots[0]][0] != "d1" || uses[k.boots[1]][0] != "" {
		t.Fatalf("uses: %v", uses)
	}
	// A second demand takes the waiting one; the limit of two leaves no room for a third VM.
	other := keptDemand(t)
	other.ID = "d2"
	k.check(other, k.snapshot(other))
	k.Warm([]string{"win11-delphi"})
	time.Sleep(100 * time.Millisecond)
	if len(k.boots) != 2 {
		t.Fatalf("limit of VMs not respected: %v", k.boots)
	}
	// A third demand: the VM that has been free the longest gives its place.
	third := keptDemand(t)
	third.ID = "d3"
	k.check(third, k.snapshot(third))
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.dropped[k.boots[0]] })
	if len(k.boots) != 3 || k.dropped[k.boots[1]] {
		t.Fatalf("eviction: boots %v dropped %v", k.boots, k.dropped)
	}
	// The VM of a demand without a job for longer than Idle goes; an image no longer in use
	// has no waiting VM.
	k.Idle = time.Millisecond
	time.Sleep(20 * time.Millisecond)
	k.Warm(nil)
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return len(k.dropped) == 3 })
	if err := k.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(k.Root, "pool")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("shares of the kept VMs survived the recovery")
	}
}

func TestKeptVMScriptsAndGates(t *testing.T) {
	loop := string(serveScript)
	for _, part := range []string{"\r\n", `set S=%R%\job.%N%`, `powershell -NoProfile -ExecutionPolicy Bypass -File %S%\job.ps1`, `start "" /b cmd /d /c C:\w\alive.cmd`} {
		if !strings.Contains(loop, part) {
			t.Fatalf("loop without %q", part)
		}
	}
	// A job finds its own folder as the share, and nothing of the job before.
	if !strings.Contains(string(executeScript), "if not defined S set S="+guestShare) || !strings.Contains(string(executeScript), `for %%D in (input auth out) do if exist C:\w\%%D rmdir /s /q C:\w\%%D`) || !strings.Contains(string(executeScript), `if exist C:\w\auth rmdir /s /q C:\w\auth`) {
		t.Fatal(string(executeScript))
	}
	if !strings.Contains(jobLauncher, "0x2000") || !strings.Contains(jobLauncher, "session.exit") {
		t.Fatal("launcher without the job object or the exit status")
	}
	if !strings.Contains(vmEntry, `smb3 directory leases=no`) {
		t.Fatal("share would hide new jobs from a running VM")
	}
	// The gates of a round run in the VM of the demand, one job each.
	k := keptVM(t)
	if s, err := k.OpenGates(context.Background(), keptDemand(t), t.TempDir()); s != nil || err != nil {
		t.Fatal(s, err)
	}
	// Without the session channel there is no loop to serve the jobs.
	if (&WinVM{Reuse: true, Channel: ChannelSSH}).kept() {
		t.Fatal("VM kept under SSH")
	}
}

func TestKeptVMThatCannotReceiveTheWorkspaceGivesItsJobToANewOne(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	k.check(d, k.snapshot(d))
	// The VM of the demand refuses the files of the second job: the job runs on another VM,
	// which receives everything, and the output tells what happened.
	k.refuse = true
	res := k.check(d, k.snapshot(d))
	if len(k.boots) != 2 || k.jobs[k.boots[1]][0] != "a.pas b.pas" || !strings.Contains(res.Output, "Can't unlink") || !strings.Contains(res.Output, "recomeça numa VM nova") {
		t.Fatalf("boots %v jobs %v output %q", k.boots, k.jobs, res.Output)
	}
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.dropped[k.boots[0]] })
	// A new VM that fails the same way is not tried again.
	k.check(d, k.snapshot(d))
	if len(k.boots) != 2 {
		t.Fatalf("VM not kept after the retry: %v", k.boots)
	}
}

func TestKeptStagePreparationRetryDoesNotStartRecoveryWindow(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	k.check(d, k.snapshot(d))
	ctx, closeWindow := WithRecoveryWindow(context.Background())
	defer closeWindow()
	window := ctx.Value(recoveryWindowKey{}).(*recoveryWindow)
	k.refuse = true
	k.act = func(_, job, _ string) int {
		window.mu.Lock()
		began := window.ctx != nil
		window.mu.Unlock()
		if began {
			t.Error("preparation retry consumed recovery window")
		}
		if err := os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(`{"verdict":"passed","summary":"valid retry"}`), 0600); err != nil {
			t.Error(err)
			return 1
		}
		return 0
	}
	r := Request{Demand: d, Run: core.Run{ID: "retry-stage", Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: k.snapshot(d)}
	result, err := k.Execute(ctx, r)
	if err != nil || result.Report.Verdict != "passed" || len(k.boots) != 2 {
		t.Fatalf("retry failed: %+v %v boots %v", result, err, k.boots)
	}
	window.mu.Lock()
	began := window.ctx != nil
	window.mu.Unlock()
	if began {
		t.Fatal("normal successful collection consumed recovery window")
	}
}

// The reopening of a session (repair.go) is a job of the VM that ran the stage: the same VM,
// the script that keeps the output the report cites, and the request that tells the adapter to
// continue the conversation. No other VM is taken for it, and a reopening that fails leaves
// the run as it was.
func TestKeptVMReopensTheSessionOfItsStage(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	var scripts, requests, prompts []string
	exit := 0
	k.act = func(_, job, _ string) int {
		for name, list := range map[string]*[]string{"run.cmd": &scripts, "input/request.json": &requests, "input/prompt.txt": &prompts} {
			b, _ := os.ReadFile(filepath.Join(job, filepath.FromSlash(name)))
			*list = append(*list, string(b))
		}
		if exit != 0 {
			return exit
		}
		if err := os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(fmt.Sprintf(`{"verdict":"passed","summary":"entrega %d"}`, len(scripts))), 0600); err != nil {
			t.Error(err)
		}
		return 0
	}
	ctx, _, stop := WithPhaseBudget(context.Background(), d.Product, time.Minute)
	defer stop()
	r := Request{Demand: d, Run: core.Run{ID: "etapa-1", Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: k.snapshot(d)}
	if res, err := k.Execute(ctx, r); err != nil || res.Report.Summary != "entrega 1" {
		t.Fatal(res.Report, err)
	}
	// Only the run whose stage ran last has its session there.
	other := r
	other.Run.ID = "etapa-0"
	if _, err := k.Repair(ctx, other, "x"); !errors.Is(err, ErrNoSession) || len(scripts) != 1 {
		t.Fatal(err, len(scripts))
	}
	res, err := k.Repair(ctx, r, "CORREÇÃO DO PARECER: o motivo.")
	if err != nil || res.Report.Summary != "entrega 2" || len(k.boots) != 1 {
		t.Fatal(res.Report, err, k.boots)
	}
	if !strings.Contains(scripts[0], "for %%D in (input auth out) do") || !strings.Contains(scripts[1], "for %%D in (input auth) do") {
		t.Fatal("the reopening must keep the output of the stage, and a new stage must not")
	}
	for i, script := range scripts {
		if !strings.Contains(script, `set PRAXIS_SESSION=C:\w\session`) || !strings.Contains(script, `if exist C:\w\out\report.json del /q C:\w\out\report.json`) {
			t.Fatal("job", i, "without the session folder or with the refused report:", script)
		}
	}
	if strings.Contains(requests[0], "resume") || !strings.Contains(requests[1], `"resume":"1"`) || prompts[1] != "CORREÇÃO DO PARECER: o motivo." || prompts[0] != windowsSessionNote(true) || prompts[0] == "" {
		t.Fatal(requests, prompts[1])
	}
	log, _ := os.ReadFile(filepath.Join(k.Root, "runs", "etapa-1", "run.log"))
	if _, err := os.Stat(filepath.Join(k.Root, "runs", "etapa-1", "auth")); !os.IsNotExist(err) || log == nil {
		t.Fatal("credential folder survived the reopening:", err)
	}
	// A reopening that fails: its error is not a refusal, the budget of the run is not frozen
	// by it, and the VM, whose job may still be running, is discarded.
	exit = 1
	_, err = k.Repair(ctx, r, "de novo")
	if err == nil || errors.Is(err, ErrNoSession) || errors.As(err, new(*ReportRefusal)) || BudgetError(ctx, nil) != nil || ctx.Err() != nil {
		t.Fatal(err, BudgetError(ctx, nil), ctx.Err())
	}
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.dropped[k.boots[0]] })
	if _, err := k.Repair(ctx, r, "x"); !errors.Is(err, ErrNoSession) || len(k.boots) != 1 {
		t.Fatal("a reopening booted a VM or found a session in none:", err, k.boots)
	}
}

// The time of the agent ends in a kept VM (decision 85). The controller ends the harness and
// not the job: the job delivers the output and the workspace, the VM stays with the session of
// the stage, the budget of the run is not frozen, and the reopening that asks for the partial
// report runs in that same VM.
func TestKeptVMStopsTheAgentOutOfTimeAndKeepsItsSession(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	d.Product.StageTimeoutMinutes = 1
	var mu sync.Mutex
	var jobs []string
	k.act = func(_, job, _ string) int {
		mu.Lock()
		jobs = append(jobs, job)
		n := len(jobs)
		mu.Unlock()
		script, _ := os.ReadFile(filepath.Join(job, "run.cmd"))
		if !strings.Contains(string(script), `set PRAXIS_STOP=%S%\agent.stop`) {
			t.Error("job without the stop file of its harness")
		}
		if n > 1 {
			os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(`{"verdict":"blocked","summary":"parcial"}`), 0600)
			return 0
		}
		os.WriteFile(filepath.Join(job, "agent.started"), nil, 0600)
		// The harness never ends by itself: only the stop of the controller ends it.
		for range 600 {
			if _, err := os.Stat(filepath.Join(job, "agent.stop")); err == nil {
				os.WriteFile(filepath.Join(job, "output", "evidencia.txt"), []byte("o que a etapa já tinha produzido"), 0600)
				return 124
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Error("the controller never stopped the harness")
		return 1
	}
	parent := context.Background()
	// One "minute" of the stage: time enough for the VM to boot, little for the agent.
	ctx, _, stop := WithPhaseBudget(parent, d.Product, 6*time.Second)
	defer stop()
	r := Request{Demand: d, Run: core.Run{ID: "etapa-1", Stage: core.Testing}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: k.snapshot(d)}
	_, err := k.Execute(ctx, r)
	if err == nil || !strings.Contains(err.Error(), "limite de tempo de execução do agente esgotado") {
		t.Fatal(err)
	}
	log, _ := os.ReadFile(filepath.Join(k.Root, "runs", "etapa-1", "run.log"))
	if !strings.Contains(string(log), "O controlador interrompeu o processo do agente na VM") {
		t.Fatalf("%s", log)
	}
	if b, _ := os.ReadFile(filepath.Join(k.Root, "runs", "etapa-1", "output", "evidencia.txt")); string(b) != "o que a etapa já tinha produzido" {
		t.Fatal("the output of the stopped job did not come back")
	}
	k.mu.Lock()
	dropped := k.dropped[k.boots[0]]
	k.mu.Unlock()
	if dropped || len(k.boots) != 1 {
		t.Fatal("the VM of the stopped job was discarded:", k.boots)
	}
	next, stopNext, ok := ExtendAfterAgent(ctx, parent)
	if !ok {
		t.Fatal("the budget of the run was frozen: no partial delivery")
	}
	defer stopNext()
	res, err := k.Repair(next, r, PartialPrompt(core.Testing))
	if err != nil || res.Report.Verdict != "blocked" || res.Report.Summary != "parcial" || len(k.boots) != 1 || len(jobs) != 2 {
		t.Fatal(res.Report, err, k.boots, len(jobs))
	}
	if b, _ := os.ReadFile(filepath.Join(k.Root, "runs", "etapa-1", "output", "evidencia.txt")); string(b) != "o que a etapa já tinha produzido" {
		t.Fatal("the reopening lost the output of the stage")
	}
}

// A job that does not end after its harness was told to stop is given up as before: the
// failure is frozen and the VM is discarded.
func TestKeptVMThatIgnoresTheStopIsDiscarded(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	d.Product.StageTimeoutMinutes = 1
	stopGrace = 300 * time.Millisecond
	defer func() { stopGrace = 5 * time.Minute }()
	// Closed before the cleanup that stops the simulated guest, which waits for its job.
	release := make(chan struct{})
	defer close(release)
	k.act = func(_, job, _ string) int {
		os.WriteFile(filepath.Join(job, "agent.started"), nil, 0600)
		<-release
		return 1
	}
	parent := context.Background()
	ctx, _, stop := WithPhaseBudget(parent, d.Product, 6*time.Second)
	defer stop()
	r := Request{Demand: d, Run: core.Run{ID: "etapa-1", Stage: core.Testing}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: k.snapshot(d)}
	if _, err := k.Execute(ctx, r); err == nil || !strings.Contains(err.Error(), "limite de tempo de execução do agente esgotado") {
		t.Fatal(err)
	}
	if _, _, ok := ExtendAfterAgent(ctx, parent); ok {
		t.Fatal("a job that was given up left the run open")
	}
	if _, err := k.Repair(ctx, r, "x"); !errors.Is(err, ErrNoSession) {
		t.Fatal(err)
	}
}

// The check of the environment of the product fails in a kept VM (environment.go): the job
// ended by itself and left the VM as it was. The error is the one of the environment, the
// budget of the run is not frozen, the VM stays for the next check and what the adapter left
// is not an artifact.
func TestKeptVMWhoseEnvironmentIsDownStaysForTheNextCheck(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	down := true
	k.act = func(_, job, _ string) int {
		request, _ := os.ReadFile(filepath.Join(job, "input", "request.json"))
		if !strings.Contains(string(request), `"environment_check":"conferir-base"`) || !strings.Contains(string(request), `"environment_check_seconds":"120"`) {
			t.Errorf("job without the check of its product: %s", request)
		}
		if down {
			os.WriteFile(filepath.Join(job, "output", "environment.json"), []byte(`{"exit":2,"timed_out":false,"seconds":120,"output":"base fora do ar com fixture-credential"}`), 0600)
			return 94
		}
		os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(`{"verdict":"passed","summary":"entregue"}`), 0600)
		return 0
	}
	ctx, _, stop := WithPhaseBudget(context.Background(), d.Product, time.Minute)
	defer stop()
	r := Request{Demand: d, Run: core.Run{ID: "etapa-1", Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: k.snapshot(d), EnvironmentCheck: "conferir-base"}
	_, err := k.Execute(ctx, r)
	var environment *EnvironmentError
	if !errors.As(err, &environment) || environment.Exit != 2 || environment.Output != "base fora do ar com [REDACTED]" {
		t.Fatal(err)
	}
	if ctx.Err() != nil || BudgetError(ctx, nil) != nil {
		t.Fatal("the failed check froze the budget of the run:", ctx.Err(), BudgetError(ctx, nil))
	}
	if _, statErr := os.Stat(filepath.Join(k.Root, "runs", "etapa-1", "output", "environment.json")); !os.IsNotExist(statErr) {
		t.Fatal("the result of the check stayed as an artifact")
	}
	down = false
	r.Run.ID = "etapa-2"
	res, err := k.Execute(ctx, r)
	if err != nil || res.Report.Summary != "entregue" || len(k.boots) != 1 {
		t.Fatal(res.Report, err, "the VM of the failed check did not stay:", k.boots)
	}
}
