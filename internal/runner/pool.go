package runner

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/deploy"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// A Windows VM can serve a whole demand instead of one stage (WinVM.Reuse): the analysis,
// the development, the testing, its gates and the review run one after the other on the
// same machine, as on the machine of a developer. What that saves is the boot and the copy
// of the repository in every stage and round of gates; what it gives up is the clean machine:
// build output, files outside the workspace and installed state of one stage reach the next.
// The versioned files never do: before each job the workspace of the VM is made equal to the
// commit of the stage (syncIn), and only files git ignores are kept.
//
// A VM is never shared between demands: it is discarded when its demand stops (PR, human
// decision, failure) or stays without a job for Idle. VMs booted ahead (Warm) wait without a
// demand, so that the first stage of the next one does not wait for a boot.
//
// The VM runs a loop (serveScript) that waits for the next job in its share; each job has a
// folder there with what a one-job VM would find in the root of the share. The loop needs
// the share to show the VM the files the controller writes while it runs (vmEntry).

// Keeper is an executor that keeps a machine for a demand between its jobs.
type Keeper interface {
	// Stamps tells what the machine of a demand already has in its workspace, for a snapshot
	// that keeps the times of those files; nil when there is no such machine.
	Stamps(demandID string) map[string]gitops.Stamp
	// Release discards the machine of a demand that will not run its next job soon.
	Release(demandID string)
	// Warm says which VM images are in use, so that machines of them wait already booted.
	Warm(images []string)
}

func (x *Router) Stamps(demandID string) map[string]gitops.Stamp {
	if k, ok := x.Windows.(Keeper); ok {
		return k.Stamps(demandID)
	}
	return nil
}

func (x *Router) Release(demandID string) {
	if k, ok := x.Windows.(Keeper); ok {
		k.Release(demandID)
	}
}

func (x *Router) Warm(images []string) {
	if k, ok := x.Windows.(Keeper); ok {
		k.Warm(images)
	}
}

const (
	defaultIdle = 15 * time.Minute
	// A waiting VM is replaced after this long: Windows left on for days drifts.
	warmAge = 24 * time.Hour
	// After a waiting VM failed to boot, no other is tried for its image for this long.
	warmRetry = 10 * time.Minute
	// A loop that did not write its sign of life for this long is not given a job.
	serveStale = 2 * time.Minute
)

// serveScript is the job of the boot of a kept VM, called by the session agent: it waits for
// job.N.go in the share and runs job N from its folder, forever. S is the share as a job
// sees it: its own folder. The heartbeat of a job runs outside the launcher, which ends the
// processes the job left behind.
var serveScript = []byte(strings.Join([]string{
	"@echo off",
	"chcp 65001 >nul",
	"title Praxis",
	"echo VM do Praxis: os trabalhos chegam pelo controlador e a saida segue para ele.",
	"set R=" + guestShare,
	`cd /d C:\`,
	`if not exist C:\w mkdir C:\w`,
	"set N=0",
	":next",
	"set /a N+=1",
	":wait",
	`if exist %R%\job.%N%.go goto run`,
	`(>%R%\serve.alive echo %N% %date% %time%) 2>nul`,
	"ping -n 3 127.0.0.1 >nul",
	"goto wait",
	":run",
	`set S=%R%\job.%N%`,
	`copy /y %S%\alive.cmd C:\w\alive.cmd >nul`,
	`start "" /b cmd /d /c C:\w\alive.cmd`,
	`powershell -NoProfile -ExecutionPolicy Bypass -File %S%\job.ps1`,
	// Without the launcher the exit status would never come: the controller would wait.
	`if not exist %S%\session.exit (>%S%\session.tmp echo 97) & move /y %S%\session.tmp %S%\session.exit >nul`,
	`cd /d C:\`,
	"goto next",
	"",
}, "\r\n"))

// jobScript is one job of a kept VM, as sessionScript is the job of a one-job VM.
var jobScript = []byte(strings.Join([]string{
	"@echo off",
	`call %S%\run.cmd <nul >%S%\session.out 2>%S%\session.err`,
	"exit /b %ERRORLEVEL%",
	"",
}, "\r\n"))

// jobLauncher runs jobScript inside a Windows job object and writes the exit status. When it
// ends, Windows ends every process the job started and left running (a program with a window,
// a compiler server): the next job of the VM does not find them.
//
//go:embed job.ps1
var jobLauncher string

type fileState struct {
	size, unix int64
	blob       string // content in the product's repository, when it is known to be that
}

// poolVM is one kept VM. The fields are guarded by WinVM.pmu, except files and sources, which
// only the job in progress changes (a demand runs one job at a time) and replaces under the lock.
type poolVM struct {
	name, image, root string
	demand            string // empty while it waits for one
	what              string // the job in progress, for the resources page
	busy, doomed      bool
	jobs              int
	// session is the run whose stage ran here last: its conversation is in the VM (repair.go).
	session    string
	born, used time.Time
	booted     chan struct{} // closed when the boot ended; then err and stop are set
	err        error
	stop       func()
	guest      Guest
	cancel     context.CancelFunc
	files      map[string]fileState
	// sources are the sources the VM holds intact (in C:\w\fontes, or where the project expects
	// one of compilation), by slug, with the key of each (stageSources, vmsources.go).
	sources map[string]string
	// seed is the seed of the bench of the demand sent to the first job of the VM (vmbench.go),
	// until that job ends.
	seed *seedPlan
}

func (w *WinVM) kept() bool { return w.Reuse && w.Channel == ChannelSession }

func (w *WinVM) idle() time.Duration {
	if w.Idle > 0 {
		return w.Idle
	}
	return defaultIdle
}

// bootLocked starts a VM with the loop; the caller holds pmu.
func (w *WinVM) bootLocked(image string) *poolVM {
	if w.pool == nil {
		w.pool = map[string]*poolVM{}
	}
	name := "praxis-" + w.Instance + "-vm-pool-" + core.ID()
	ctx, cancel := context.WithCancel(context.Background())
	v := &poolVM{name: name, image: image, root: filepath.Join(w.Root, "pool", name), born: time.Now(), used: time.Now(), booted: make(chan struct{}), cancel: cancel, files: map[string]fileState{}, sources: map[string]string{}}
	w.pool[name] = v
	go func() {
		defer close(v.booted)
		started := time.Now()
		err := os.MkdirAll(v.root, 0700)
		if err == nil {
			err = os.WriteFile(filepath.Join(v.root, "session.cmd"), serveScript, 0600)
		}
		if err != nil {
			v.err = err
			return
		}
		launch := w.Launch
		if launch == nil {
			launch = w.launch
		}
		guest, cleanup, err := launch(ctx, name, image, Share{Root: v.root, Labels: UseLabels("", "pool", "", image)})
		if err != nil {
			v.err = err
			return
		}
		v.stop, v.guest = cleanup, guest
		if s, ok := guest.(sessionChannel); ok {
			if err = s.Ready(ctx); err != nil {
				var out strings.Builder
				v.err = diagnosed(ctx, s, &limitedWriter{w: &out, n: 8 << 10}, err)
				if ctx.Err() == nil {
					slog.Warn("VM mantida não ficou pronta", "vm", name, "imagem", image, "erro", v.err, "diagnostico", out.String())
				}
				return
			}
		}
		slog.Info("VM mantida pronta", "vm", name, "imagem", image, "boot", time.Since(started).Round(time.Second).String())
	}()
	return v
}

// dropLocked discards a VM; the caller holds pmu.
func (w *WinVM) dropLocked(v *poolVM) {
	if w.pool[v.name] != v {
		return
	}
	delete(w.pool, v.name)
	v.cancel()
	go func() {
		<-v.booted
		if v.stop != nil {
			v.stop()
		}
		os.RemoveAll(v.root)
	}()
}

// state reports a VM whose boot ended: failed, or ready.
func (v *poolVM) state() (ended bool, err error) {
	select {
	case <-v.booted:
		return true, v.err
	default:
		return false, nil
	}
}

// healthy reports whether a booted, free VM can take a job: its container runs and its loop
// gave a sign of life lately (or a job ended just now).
func (w *WinVM) healthy(v *poolVM) bool {
	if ended, err := v.state(); !ended {
		return true
	} else if err != nil {
		return false
	}
	last := v.used
	if info, err := os.Stat(filepath.Join(v.root, "serve.alive")); err == nil && info.ModTime().After(last) {
		last = info.ModTime()
	}
	return time.Since(last) < serveStale
}

// acquire gives the VM of a demand: the one it already has, a waiting one of the image, or a
// new one. The caller releases it.
func (w *WinVM) acquire(ctx context.Context, demand, image string) (*poolVM, error) {
	w.pmu.Lock()
	if w.pool == nil {
		w.pool = map[string]*poolVM{}
	}
	var v *poolVM
	for _, c := range w.pool {
		if c.demand != demand || c.busy {
			continue
		}
		if c.image == image && !c.doomed && w.healthy(c) && v == nil {
			v = c
		} else {
			w.dropLocked(c)
		}
	}
	if v == nil {
		// A waiting one: ready before still booting, older before newer.
		rank := func(c *poolVM) int {
			if ended, _ := c.state(); ended {
				return 0
			}
			return 1
		}
		for _, c := range w.pool {
			if c.demand != "" || c.busy || c.image != image {
				continue
			}
			if !w.healthy(c) {
				w.dropLocked(c)
				continue
			}
			if v == nil || rank(c) < rank(v) || (rank(c) == rank(v) && c.born.Before(v.born)) {
				v = c
			}
		}
	}
	if v == nil {
		w.roomLocked()
		v = w.bootLocked(image)
	}
	v.demand, v.busy = demand, true
	w.pmu.Unlock()
	w.reconcile()
	select {
	case <-v.booted:
	case <-ctx.Done():
		w.release(v, false)
		return nil, ctx.Err()
	}
	if v.err != nil {
		w.release(v, false)
		return nil, v.err
	}
	if err := alive(ctx, v.name); err != nil {
		w.release(v, false)
		return nil, err
	}
	return v, nil
}

// roomLocked discards a VM that is not working when the limit of VMs is reached: one that
// waits without a demand first, then the one that has been free the longest.
func (w *WinVM) roomLocked() {
	if w.MaxVMs <= 0 || len(w.pool) < w.MaxVMs {
		return
	}
	var out *poolVM
	for _, c := range w.pool {
		if c.busy {
			continue
		}
		switch {
		case out == nil:
			out = c
		case (c.demand == "") != (out.demand == ""):
			if c.demand == "" {
				out = c
			}
		case c.used.Before(out.used):
			out = c
		}
	}
	if out != nil {
		w.dropLocked(out)
	}
}

// release ends the use of a VM by a job. A VM whose job did not deliver the workspace is
// in an unknown state and is discarded.
func (w *WinVM) release(v *poolVM, keep bool) {
	w.pmu.Lock()
	v.busy, v.what, v.used = false, "", time.Now()
	if !keep || v.doomed {
		w.dropLocked(v)
	}
	w.pmu.Unlock()
}

func (w *WinVM) Release(demandID string) {
	w.pmu.Lock()
	defer w.pmu.Unlock()
	for _, v := range w.pool {
		if v.demand != demandID || demandID == "" {
			continue
		}
		if v.busy {
			v.doomed = true
		} else {
			w.dropLocked(v)
		}
	}
}

func (w *WinVM) Warm(images []string) {
	w.pmu.Lock()
	w.wanted = append([]string{}, images...)
	w.pmu.Unlock()
	w.reconcile()
}

// reconcile discards the VMs that waited too long and boots the waiting ones that are missing.
func (w *WinVM) reconcile() {
	if !w.kept() {
		return
	}
	w.pmu.Lock()
	defer w.pmu.Unlock()
	if w.pool == nil {
		w.pool = map[string]*poolVM{}
	}
	waiting := map[string]int{}
	for _, v := range w.pool {
		if v.busy {
			continue
		}
		ended, err := v.state()
		switch {
		case v.demand != "":
			if time.Since(v.used) > w.idle() {
				w.dropLocked(v)
			}
		case ended && err != nil:
			if w.failed == nil {
				w.failed = map[string]time.Time{}
			}
			w.failed[v.image] = time.Now()
			w.dropLocked(v)
		case !core.Contains(w.wanted, v.image) || time.Since(v.born) > warmAge || waiting[v.image] >= w.Waiting:
			w.dropLocked(v)
		default:
			waiting[v.image]++
		}
	}
	for _, image := range w.wanted {
		// A VM that only waits is not booted over the reserve of the server.
		for waiting[image] < w.Waiting && (w.MaxVMs <= 0 || len(w.pool) < w.MaxVMs) && time.Since(w.failed[image]) > warmRetry && w.fits(context.Background(), image, false) == nil {
			w.bootLocked(image)
			waiting[image]++
		}
	}
}

func (w *WinVM) Stamps(demandID string) map[string]gitops.Stamp {
	w.pmu.Lock()
	defer w.pmu.Unlock()
	for _, v := range w.pool {
		if v.demand == demandID && demandID != "" && !v.doomed {
			stamps := make(map[string]gitops.Stamp, len(v.files))
			for name, f := range v.files {
				if f.blob != "" {
					stamps[name] = gitops.Stamp{Blob: f.blob, Unix: f.unix}
				}
			}
			return stamps
		}
	}
	return nil
}

// Uses tells what each kept VM is doing, by container name: the demand it serves and the job
// in progress. The labels of the container cannot: it is created before it has a demand.
func (w *WinVM) Uses() map[string][2]string {
	w.pmu.Lock()
	defer w.pmu.Unlock()
	uses := map[string][2]string{}
	for _, v := range w.pool {
		what := v.what
		switch {
		case v.demand == "":
			what = "à espera de uma demanda"
		case !v.busy:
			what = "à espera da próxima etapa"
		}
		uses[v.name] = [2]string{v.demand, what}
	}
	return uses
}

// open prepares the folder of the next job of a VM, with what every job has.
func (w *WinVM) open(ctx context.Context, v *poolVM, script []byte, d core.Demand) (string, error) {
	dir := filepath.Join(v.root, "job."+strconv.Itoa(v.jobs+1))
	err := os.MkdirAll(dir, 0700)
	launcher := strings.ReplaceAll(strings.ReplaceAll(jobLauncher, "\r\n", "\n"), "\n", "\r\n")
	for name, body := range map[string][]byte{"run.cmd": script, "alive.cmd": aliveScript, "job.cmd": jobScript, "job.ps1": []byte(launcher)} {
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, name), body, 0600)
		}
	}
	if err == nil {
		err = writeRobo(dir)
	}
	if err == nil {
		err = writeTestEnv(dir, TestEnvFrom(ctx))
	}
	if err == nil {
		err = writeSetup(dir, d.Product)
	}
	return dir, err
}

// start hands the prepared job to the loop of the VM and follows it to its end.
func (w *WinVM) start(ctx context.Context, v *poolVM, dir string, limit time.Duration, out io.Writer) error {
	v.jobs++
	mark := filepath.Join(v.root, filepath.Base(dir)+".go")
	if err := os.WriteFile(mark+".tmp", []byte("1\r\n"), 0600); err != nil {
		return err
	}
	if err := os.Rename(mark+".tmp", mark); err != nil {
		return err
	}
	defer os.Remove(mark)
	// The guest of the boot follows the root of the share; the one of a job, its folder.
	guest := w.sessionGuest(v.name, dir)
	if boot, ok := v.guest.(*fileGuest); ok {
		copy := *boot
		copy.dir = dir
		guest = &copy
	}
	parent := ctx
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	if limit == 0 {
		StartAgentDeadline(ctx)
	}
	err := guest.Run(ctx, "", out)
	if limit == 0 {
		EndAgent(ctx)
	}
	if ctx.Err() != nil {
		err = limitError(parent, ctx, limit, ctx.Err())
	} else if err == nil {
		return nil
	} else if !errors.Is(err, ErrVMHung) {
		err = fmt.Errorf("comando na VM terminou com erro: %w", err)
	}
	var exit *exitError
	if !errors.As(err, &exit) {
		return diagnosed(parent, guest, out, err)
	}
	return err
}

// syncIn puts in the job folder what makes the workspace of the VM equal to dir: the files the
// VM does not have (the archive), the ones it must remove and the list of what it will then
// hold. A versioned file the VM has with the content of the commit is not sent again; of the
// files that are not in dir, the VM keeps only the ones git ignores (build output). pristine
// says that dir is a snapshot nobody changed: its versioned files are the ones of the commit.
func (w *WinVM) syncIn(ctx context.Context, v *poolVM, job string, d core.Demand, dir string, pristine bool) error {
	fresh := v.jobs == 0
	v.seed = nil
	blobs := map[string]string{}
	if d.Workspace != "" && d.CandidateSHA != "" {
		tree, err := gitops.Tree(ctx, d.Workspace, d.CandidateSHA)
		if err != nil {
			return err
		}
		blobs = tree
	}
	next := make(map[string]fileState, len(v.files))
	sent, bytesSent := 0, int64(0)
	had := func(name string, size, unix int64) (int64, int64, bool) {
		blob := blobs[name]
		if strings.HasPrefix(name, ".git/") {
			blob = ""
		}
		if old, ok := v.files[name]; ok {
			same := old.size == size && old.unix == unix
			if blob != "" && old.blob != "" {
				same = old.blob == blob
			}
			if same {
				next[name] = old
				return old.size, old.unix, true
			}
		}
		if !pristine {
			blob = ""
		}
		next[name] = fileState{size: size, unix: unix, blob: blob}
		sent++
		bytesSent += size
		return 0, 0, false
	}
	if err := packWorkspace(ctx, dir, job, had); err != nil {
		return err
	}
	var left []string
	for name := range v.files {
		if _, ok := next[name]; !ok {
			left = append(left, name)
		}
	}
	keep, err := ignored(ctx, dir, left)
	if err != nil {
		return err
	}
	var list, gone bytes.Buffer
	removed := 0
	for _, name := range left {
		// The evidence of a gate is of that gate; the repository of a snapshot is of that snapshot.
		if keep[name] && !strings.HasPrefix(name, ".git/") && !strings.HasPrefix(name, core.EvidenceDir+"/") {
			old := v.files[name]
			next[name] = old
			fmt.Fprintf(&list, "%d\t%d\t%s\n", old.size, old.unix, name)
		} else {
			gone.WriteString(name + "\n")
			removed++
		}
	}
	if list.Len() > 0 {
		f, err := os.OpenFile(filepath.Join(job, workspaceList), os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(list.Bytes())
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
	}
	if gone.Len() > 0 {
		if err := os.WriteFile(filepath.Join(job, workspaceGone), gone.Bytes(), 0600); err != nil {
			return err
		}
	}
	// A new VM: what git ignores comes from the bench of the demand (vmbench.go).
	if fresh {
		if err := w.plantSeed(ctx, v, job, dir, next); err != nil {
			return err
		}
	}
	slog.Info("Workspace da VM mantida", "vm", v.name, "trabalho", v.jobs+1, "enviados", sent, "bytes", bytesSent, "mantidos", len(next)-sent, "removidos", removed)
	w.pmu.Lock()
	v.files = next
	w.pmu.Unlock()
	return nil
}

// ignored tells which of the names git ignores in dir. The names need not exist. The
// configuration of the repository may have come from a VM: it runs nothing here.
func ignored(ctx context.Context, dir string, names []string) (map[string]bool, error) {
	keep := map[string]bool{}
	if len(names) == 0 {
		return keep, nil
	}
	cmd := exec.CommandContext(ctx, "git", "-c", "core.hooksPath="+os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.excludesFile=", "check-ignore", "--no-index", "-z", "--stdin")
	cmd.Dir = dir
	cmd.Env = gitops.Environment()
	cmd.Stdin = strings.NewReader(strings.Join(names, "\x00") + "\x00")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// Exit status 1: none of the names is ignored.
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return nil, fmt.Errorf("git check-ignore: %s", strings.TrimSpace(stderr.String()))
	}
	for _, name := range strings.Split(string(out), "\x00") {
		if name != "" {
			keep[name] = true
		}
	}
	return keep, nil
}

// syncOut applies what the job delivered to dir and records it as the state of the VM. It
// reports whether the VM can serve another job: only a complete partial delivery says what
// its workspace holds now. Then the bench of the demand follows the VM (keepBench, vmbench.go).
func (w *WinVM) syncOut(ctx context.Context, v *poolVM, job, dir string, info *VMBench) (bool, error) {
	raw, listErr := gitops.ReadCheckpointFile(job, workspaceChange, 32<<20)
	_, zipErr := os.Stat(filepath.Join(job, workspaceDelta))
	if err := returnWorkspaceContext(ctx, job, dir); err != nil {
		v.seed = nil
		return false, err
	}
	if listErr != nil || zipErr != nil {
		v.seed = nil
		return false, nil
	}
	var changed, removed []string
	ok := func() bool {
		w.pmu.Lock()
		defer w.pmu.Unlock()
		for _, line := range strings.Split(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"), "\n") {
			f := strings.SplitN(strings.TrimRight(line, "\r"), "\t", 4)
			clean := func(raw string) string { return path.Clean("/" + strings.ReplaceAll(raw, `\`, "/"))[1:] }
			switch {
			case f[0] == "D" && len(f) == 2:
				delete(v.files, clean(f[1]))
				removed = append(removed, clean(f[1]))
			case f[0] == "C" && len(f) == 4:
				size, e1 := strconv.ParseInt(f[1], 10, 64)
				unix, e2 := strconv.ParseInt(f[2], 10, 64)
				if e1 != nil || e2 != nil {
					return false
				}
				v.files[clean(f[3])] = fileState{size: size, unix: unix}
				changed = append(changed, clean(f[3]))
			}
		}
		return true
	}()
	if !ok {
		v.seed = nil
		return false, nil
	}
	if info == nil {
		info = &VMBench{}
	}
	w.keepBench(ctx, v, dir, changed, removed, info)
	return true, nil
}

// phases logs where the time of a job in a kept VM went.
func phases(v *poolVM, job string, started, sent time.Time) {
	at := func(file string) time.Time {
		if info, err := os.Stat(filepath.Join(job, file)); err == nil {
			return info.ModTime()
		}
		return time.Time{}
	}
	in, done := at(workspaceMark), at(workspaceDone)
	fields := []any{"vm", v.name, "trabalho", v.jobs, "vm_e_envio", sent.Sub(started).Round(time.Second).String()}
	if !in.IsZero() {
		fields = append(fields, "workspace_entrada", in.Sub(sent).Round(time.Second).String())
		sources, placed := sourcePhases(job, in)
		fields = append(fields, sources...)
		if placed.IsZero() {
			placed = in
		}
		if !done.IsZero() {
			fields = append(fields, "trabalho_em_si", done.Sub(placed).Round(time.Second).String(), "workspace_saida", time.Since(done).Round(time.Second).String())
		}
	}
	slog.Info("Fases da VM mantida", append(fields, "total", time.Since(started).Round(time.Second).String())...)
}

// sessionIn puts the conversation of a role in the folder of a job: a new conversation goes as an
// empty folder, so the job knows it has one.
func sessionIn(src, dst string) error {
	if err := os.MkdirAll(src, 0700); err != nil {
		return err
	}
	return copyTree(src, dst)
}

// sessionBack brings the conversation the job left in its folder back to the folder of the role,
// replacing the one before only when the whole of it came: a job whose copy failed, or that never
// wrote it back, leaves the folder of the role as it was. It reports whether it came back.
func sessionBack(ctx context.Context, job, dst string) bool {
	if _, err := os.Stat(job + ".failed"); err == nil {
		return false
	}
	if info, err := os.Lstat(job); err != nil || !info.IsDir() {
		return false
	}
	next := dst + ".new"
	os.RemoveAll(next)
	if err := copyTreeContext(ctx, job, next); err != nil {
		os.RemoveAll(next)
		return false
	}
	old := dst + ".old"
	os.RemoveAll(old)
	if err := os.Rename(dst, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		os.RemoveAll(next)
		return false
	}
	if err := os.Rename(next, dst); err != nil {
		os.Rename(old, dst)
		return false
	}
	os.RemoveAll(old)
	return true
}

// executeKept runs a stage in the VM of its demand. in, out and auth are the folders of the
// run: the VM cannot mount them (it booted before the run existed), so they are copied to the
// job folder and what the job wrote is copied back.
func (w *WinVM) executeKept(ctx context.Context, r Request, in, out, auth string, stream io.Writer) error {
	if r.resume {
		// Only the VM that ran the stage has the session: there is no other one to try.
		_, err := w.executeOnce(ctx, r, in, out, auth, stream)
		return err
	}
	reused, err := w.executeOnce(ctx, r, in, out, auth, stream)
	if what := syncFailed(ctx, reused, err); what != "" {
		slog.Warn("VM mantida não recebeu "+what+"; etapa repetida numa VM nova", "demanda", r.Demand.ID, "etapa", r.Run.Stage)
		io.WriteString(stream, "\n[Praxis] A VM mantida da demanda não recebeu "+what+"; a etapa recomeça numa VM nova, que recebe o repositório e as fontes inteiros.\n")
		_, err = w.executeOnce(ctx, r, in, out, auth, stream)
	}
	return err
}

// syncFailed reports a job that never started because a VM that already held a workspace could
// not be made equal to the commit (a file in use or protected, left by the job before), or could
// not take or keep the sources of consultation of the job: what it did not receive, or "". The
// VM was discarded (it delivered nothing); the job is worth one more try on a new one, which
// receives everything. On a new VM the same failure is the error of the job.
func syncFailed(ctx context.Context, reused bool, err error) string {
	var exit *exitError
	if !reused || ctx.Err() != nil || !errors.As(err, &exit) {
		return ""
	}
	switch exit.code {
	case 90:
		return "os arquivos alterados"
	case sourcesExit:
		return "as fontes de consulta"
	}
	return ""
}

func (w *WinVM) executeOnce(ctx context.Context, r Request, in, out, auth string, stream io.Writer) (reused bool, err error) {
	SetPhase(ctx, "preparation")
	started := time.Now()
	var v *poolVM
	script := executeScript
	if r.resume {
		v, err = w.acquireSession(ctx, r.Demand.ID, r.Run.ID)
		script = repairScript
	} else {
		v, err = w.acquire(ctx, r.Demand.ID, r.Demand.Product.VMImage)
	}
	if err != nil {
		return false, err
	}
	reused = v.jobs > 0
	keep := false
	defer func() { w.release(v, keep) }()
	bench := &VMBench{}
	if r.vmBench != nil {
		*r.vmBench = VMBench{}
		bench = r.vmBench
	}
	w.pmu.Lock()
	v.what = string(r.Run.Stage)
	// The adapter empties the session folder for a new stage: from here on the VM holds this one.
	v.session = ""
	if keepsSession(r) {
		v.session = r.Run.ID
	}
	w.pmu.Unlock()
	job, err := w.open(ctx, v, script, r.Demand)
	// The folder holds the credential and the raw output of the job.
	defer os.RemoveAll(job)
	if err == nil {
		err = os.WriteFile(filepath.Join(job, "adapter.mjs"), deploy.Adapter, 0600)
	}
	for _, copy := range [][2]string{{in, "input"}, {auth, "auth"}} {
		if err == nil {
			err = copyTree(copy[0], filepath.Join(job, copy[1]))
		}
	}
	// The conversation of the role goes in the job and comes back with it (decision 89): the VM
	// keeps it only while the job runs.
	if err == nil && r.Session != "" && keepsSession(r) {
		err = sessionIn(r.Session, filepath.Join(job, "session"))
	}
	// The working notes stay in the root of the share, where the prompt says they are; the
	// ones of the job before are not for this one.
	notesDir := filepath.Join(v.root, "progress")
	os.RemoveAll(notesDir)
	defer os.RemoveAll(notesDir)
	if err == nil && r.Progress != "" {
		err = copyProgress(ctx, r.Progress, notesDir)
	}
	if err == nil {
		err = os.MkdirAll(filepath.Join(job, "output"), 0700)
	}
	if err == nil {
		err = w.syncIn(ctx, v, job, r.Demand, r.Workspace, true)
	}
	// The sources go once per VM: only the ones it does not hold with the same key.
	sources, had := stageSources(r.Sources), w.takeSources(v)
	var sent []sourceSent
	if err == nil {
		sent, err = writeSources(ctx, job, sources, had, true)
	}
	if err != nil {
		return reused, err
	}
	reportSources(stream, v.name, sent)
	seedNote(stream, v.seed)
	defer w.watchScreen(v.name, ScreenInfo{DemandID: r.Demand.ID, Kind: "stage", RunID: r.Run.ID})()
	// The working notes reach the data folder while the stage runs: they must outlive it.
	notes := make(chan struct{})
	saved := make(chan struct{})
	go func() {
		defer close(saved)
		for {
			select {
			case <-notes:
				return
			case <-time.After(20 * time.Second):
				if r.Progress != "" {
					copyProgress(context.Background(), notesDir, r.Progress)
				}
			}
		}
	}()
	began := time.Now()
	stopWatch := watchAgent(ctx, job)
	err = sourceFailure(job, sources, w.start(ctx, v, job, 0, stream))
	stopWatch()
	seeded := w.seedOutcome(v, job, reused, bench, stream)
	// The time of the agent ended: the harness is ended and the job is left to finish
	// (stopAgent). With that the VM stays, with the workspace and the session of the stage, and
	// the budget of the run is not frozen: the run may go on with a partial report.
	stopped := err != nil && !r.resume && keepsSession(r) && agentTimedOut(ctx) && stopAgent(job, stream)
	SetPhase(ctx, "collection")
	if r.resume && err != nil {
		// A reopening that failed leaves standing the refusal it was to correct: nothing is
		// salvaged from it, the budget of the run is not frozen by it, and the VM, whose job
		// may still be running, serves no other one.
		close(notes)
		<-saved
		return reused, err
	}
	if syncFailed(ctx, reused, err) != "" {
		// The agent never started. A replacement VM uses the normal preparation
		// budget and must not inherit a recovery deadline from this attempt.
		close(notes)
		<-saved
		return reused, err
	}
	collection := ctx
	if stopped {
		// The job ended by itself: what it delivered is collected as of any job, in a time of
		// its own, since the context of the run is over.
		err = BudgetError(ctx, err)
		var finishCollection context.CancelFunc
		collection, finishCollection = context.WithTimeout(context.WithoutCancel(ctx), stopGrace)
		defer finishCollection()
	} else if err != nil && !environmentStopped(err) {
		err = BeginRecovery(ctx, err)
		var finishCollection context.CancelFunc
		collection, finishCollection = RecoveryContext(ctx)
		defer finishCollection()
	}
	w.holdSources(v, job, sources)
	close(notes)
	<-saved
	if r.Progress != "" {
		copyProgress(collection, notesDir, r.Progress)
	}
	if e := copyTreeContext(collection, filepath.Join(job, "output"), out); e != nil && err == nil {
		err = e
	}
	if b, e := gitops.ReadCheckpointFile(filepath.Join(job, "auth"), "codex/auth.json", 1<<20); e == nil {
		if e = os.MkdirAll(filepath.Join(auth, "codex"), 0700); e == nil {
			os.WriteFile(filepath.Join(auth, "codex", "auth.json"), b, 0600)
		}
	}
	if r.Session != "" && keepsSession(r) {
		saved := sessionBack(collection, filepath.Join(job, "session"), r.Session)
		if r.sessionSaved != nil {
			*r.sessionSaved = saved
		}
	}
	phases(v, job, started, began)
	_, deltaErr := os.Lstat(filepath.Join(job, workspaceDelta))
	_, fullErr := os.Lstat(filepath.Join(job, workspaceOut))
	reusable, back := w.syncOut(collection, v, job, r.Workspace, bench)
	if r.workspaceReturned != nil {
		*r.workspaceReturned = back == nil && (deltaErr == nil || fullErr == nil)
	}
	if back != nil && err == nil {
		err = back
	}
	keep = reusable && back == nil && seeded
	return reused, err
}

// checkKept runs a gate in the VM of its demand.
func (w *WinVM) checkKept(ctx context.Context, d core.Demand, workspace string, c core.Check, stream io.Writer) error {
	reused, err := w.checkOnce(ctx, d, workspace, c, stream)
	if what := syncFailed(ctx, reused, err); what != "" {
		slog.Warn("VM mantida não recebeu "+what+"; verificação repetida numa VM nova", "demanda", d.ID, "verificacao", c.Name)
		io.WriteString(stream, "\n[Praxis] A VM mantida da demanda não recebeu "+what+"; a verificação recomeça numa VM nova, com o repositório inteiro.\n")
		_, err = w.checkOnce(ctx, d, workspace, c, stream)
	}
	return err
}

func (w *WinVM) checkOnce(ctx context.Context, d core.Demand, workspace string, c core.Check, stream io.Writer) (reused bool, err error) {
	started := time.Now()
	v, err := w.acquire(ctx, d.ID, d.Product.VMImage)
	if err != nil {
		return false, infrastructure(err)
	}
	reused = v.jobs > 0
	keep := false
	defer func() { w.release(v, keep) }()
	w.pmu.Lock()
	v.what = c.Name
	w.pmu.Unlock()
	job, err := w.open(ctx, v, checkScript, d)
	defer os.RemoveAll(job)
	if err == nil {
		// The cases a human waived in this check (waived.go): robo leaves them out.
		var body []byte
		if body, err = waivedCmd(c.Command, WaivedCasesFrom(ctx, c.Name), job, "waived.txt"); err == nil {
			err = os.WriteFile(filepath.Join(job, "check.cmd"), body, 0600)
		}
	}
	if err == nil {
		err = w.syncIn(ctx, v, job, d, workspace, false)
	}
	// A gate receives the sources of compilation, sent only when the VM does not hold them; it
	// keeps the sources of consultation of the stage before, without receiving them. All are
	// checked at the end like after a stage.
	had, build := w.takeSources(v), BuildSourcesFrom(ctx)
	sources := gateSources(build, had)
	var sent []sourceSent
	if err == nil {
		sent, err = writeSources(ctx, job, sources, had, true)
	}
	if err != nil {
		return reused, infrastructure(err)
	}
	if len(build) > 0 {
		reportSources(stream, v.name, sent)
	}
	seedNote(stream, v.seed)
	defer w.watchScreen(v.name, ScreenInfo{DemandID: d.ID, Kind: "gate", Gate: c.Name})()
	began := time.Now()
	err = sourceFailure(job, sources, w.start(ctx, v, job, time.Duration(c.TimeoutSeconds)*time.Second, stream))
	bench := &VMBench{}
	seeded := w.seedOutcome(v, job, reused, bench, stream)
	w.holdSources(v, job, sources)
	phases(v, job, started, began)
	reusable, back := w.syncOut(ctx, v, job, workspace, bench)
	if back != nil && err == nil {
		err = infrastructure(back)
	}
	keep = reusable && back == nil && seeded
	return reused, err
}

// copyTree copies the regular files of src into dst, creating its folders. Links and
// anything else are left out: one side of every copy is a folder a VM writes to.
func copyTree(src, dst string) error {
	return copyTreeContext(context.Background(), src, dst)
}

func copyTreeContext(ctx context.Context, src, dst string) error {
	if _, err := os.Lstat(src); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var total int64
	entries := 0
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		switch {
		case info.IsDir():
			return os.MkdirAll(to, 0700)
		case !info.Mode().IsRegular():
			return nil
		}
		total += info.Size()
		entries++
		if info.Size() > maxDeliveryFile || total > maxDeliveryBytes || entries > maxDeliveryEntries {
			return errors.New("cópia da VM excede limite")
		}
		from, err := os.Open(p)
		if err != nil {
			return err
		}
		defer from.Close()
		f, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, contextReader{ctx, from})
		if e := f.Close(); err == nil {
			err = e
		}
		if err == nil {
			err = os.Chtimes(to, info.ModTime(), info.ModTime())
		}
		return err
	})
}
