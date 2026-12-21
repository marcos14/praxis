package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// The bench of a demand in a Windows VM (decision 91). The VM of a demand keeps its workspace while
// it is the same VM (decision 28); the bench keeps, in the data of the controller, what git ignores
// in that workspace (the build output), so that a new VM for the demand starts from it instead of
// building everything again. It is per demand, like the workspace of the VM: the roles share it.
//
// Saved after every job of the VM the bench follows (its mirror), from the delivery of the job: the
// new and changed files git ignores (the C lines of the list the VM returns) and the removed ones
// (the D lines). The times the VM has for the versioned files it holds as the commit has them go
// to stamps.json, for the snapshot of the next new VM (engine.snapshotKnown).
//
// Seeded on the first job of a new VM for the demand, after the workspace: what the bench holds
// that git ignores in the commit of the job, never over a file of the commit, never through a link,
// never with a name or a path Windows refuses. A seed that fails leaves the job cold.

const (
	seedPart   = "seed.%d.tar" // the seed, extracted by workspace.ps1 after the workspace
	seedList   = "seed.list"   // size, time and path of every file of the seed
	seedOK     = "seed.ok"     // written by the VM: milliseconds of the extraction
	seedFailed = "seed.failed" // written by the VM: why the extraction failed

	vmBenchWork = "workspace" // what git ignores, as the VM had it after its last job
	// VMBenchStamps are the times of the versioned files of the VM the bench follows.
	VMBenchStamps = "stamps.json"
	vmBenchMirror = "mirror" // the name of the VM the bench follows
	// vmBenchFormat names how the bench was written; vmBenchCurrent is the way of now. A bench of
	// another way is discarded, never read: until decision 108 the delivery of the VM followed a
	// link to a folder, and such a bench holds as real folders what the project keeps as a junction.
	vmBenchFormat  = "format"
	vmBenchCurrent = "2"

	guestWorkspacePrefix = `C:\w\workspace\`
	windowsPathMax       = 259 // MAX_PATH without the final null
)

// VMBenchDir is the folder of the bench of a demand for its Windows VM.
func VMBenchDir(root, demandID string) string { return filepath.Join(BenchDir(root, demandID), "vm") }

type vmBenchKey struct{}

// WithVMBench says that the jobs of the context are of a stage with the bench of its demand on: a
// new VM receives the seed of the bench and becomes the VM the bench follows.
func WithVMBench(ctx context.Context) context.Context {
	return context.WithValue(ctx, vmBenchKey{}, true)
}

func vmBenchOn(ctx context.Context) bool {
	on, _ := ctx.Value(vmBenchKey{}).(bool)
	return on
}

// VMBench is what became of the bench in the job of a stage in a kept VM.
type VMBench struct {
	// Reason is how the workspace came: core.BenchVMKept, core.BenchVMRestored or core.BenchVMNew.
	Reason string
	// Files and Bytes are the seed; Skipped, the entries of the bench left out of it because
	// Windows refuses their name or path, or because they are links.
	Files   int
	Bytes   int64
	Skipped int
	// Pack and Extract are the time of the seed in the controller and in the VM.
	Pack, Extract time.Duration
	// SeedFailed: the seed did not reach the VM, for Why; the bench was discarded and the VM serves
	// only this job.
	SeedFailed bool
	Why        string
	// Saved: the bench follows the VM after the job. Discarded: it could not be saved and was removed.
	Saved, Discarded bool
}

// seedPlan is the seed of the first job of a new VM.
type seedPlan struct {
	on      bool            // the stage asked for the bench (WithVMBench)
	picked  map[string]bool // the files of the bench the commit of the job accepts
	files   int
	bytes   int64
	skipped []string
	pack    time.Duration
	failed  string // why the seed could not be sent
}

// benchCurrent reports a bench written as the benches of now are.
func benchCurrent(bench string) bool {
	b, err := gitops.ReadCheckpointFile(bench, vmBenchFormat, 16)
	return err == nil && string(b) == vmBenchCurrent
}

// realDir reports a folder that is not a link.
func realDir(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.IsDir()
}

var windowsReserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true}

func init() {
	for i := 0; i <= 9; i++ {
		windowsReserved["COM"+strconv.Itoa(i)] = true
		windowsReserved["LPT"+strconv.Itoa(i)] = true
	}
}

// windowsRefuses says why Windows cannot hold a file of the workspace with this slash path ("" when
// it can): a reserved or invalid character, a part that ends in a dot or a space, a device name, or
// a path past MAX_PATH in C:\w\workspace.
func windowsRefuses(name string) string {
	if len(utf16.Encode([]rune(guestWorkspacePrefix+name))) > windowsPathMax {
		return "caminho longo demais para o Windows"
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || strings.ContainsAny(part, `<>:"|?*\`) {
			return "nome que o Windows não aceita"
		}
		for _, r := range part {
			if r < 0x20 {
				return "nome que o Windows não aceita"
			}
		}
		base := strings.ToUpper(part)
		if i := strings.IndexByte(base, '.'); i >= 0 {
			base = base[:i]
		}
		if windowsReserved[strings.TrimRight(base, " ")] {
			return "nome reservado do Windows"
		}
	}
	return ""
}

// benchKeeps reports an entry of the workspace the bench can hold: not the repository nor the
// evidence of a gate.
func benchKeeps(name string) bool {
	for _, skip := range []string{".git", core.EvidenceDir} {
		if name == skip || strings.HasPrefix(name, skip+"/") {
			return false
		}
	}
	return true
}

// selectSeed chooses the files of the bench (work) that go to a new VM whose workspace is dir: the
// regular files git ignores in dir, that dir does not have in any case of letters (a versioned file
// always comes from the commit), below no file of dir, and that Windows can hold. skipped are the
// entries left out for their name, their path or for being links, with the reason.
func selectSeed(ctx context.Context, work, dir string) (picked map[string]bool, skipped []string, err error) {
	// Windows does not tell A.dcu from a.dcu: what the workspace has, without case, and whether it is
	// a folder.
	has := map[string]bool{}
	err = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel, _ := filepath.Rel(dir, p); rel != "." {
			has[strings.ToLower(filepath.ToSlash(rel))] = e.IsDir()
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	taken := map[string]bool{}
	var candidates []string
	err = filepath.WalkDir(work, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, _ := filepath.Rel(work, p)
		if rel == "." {
			return nil
		}
		name := filepath.ToSlash(rel)
		lower := strings.ToLower(name)
		folder, held := has[lower]
		switch {
		case !benchKeeps(name):
		case windowsRefuses(name) != "":
			skipped = append(skipped, fmt.Sprintf("%.200q: %s", name, windowsRefuses(name)))
		case e.IsDir():
			if !held || folder {
				return nil
			}
			// A file of the commit where the bench has a folder: the commit wins.
		case !e.Type().IsRegular():
			skipped = append(skipped, fmt.Sprintf("%.200q: link ou arquivo especial", name))
			return nil
		case held || taken[lower]:
			// The commit has it, or the bench has it already in another case of letters.
			return nil
		default:
			taken[lower] = true
			candidates = append(candidates, name)
			return nil
		}
		if e.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, skipped, err
	}
	keep, err := ignored(ctx, dir, candidates)
	if err != nil {
		return nil, skipped, err
	}
	picked = map[string]bool{}
	for _, name := range candidates {
		if keep[name] {
			picked[name] = true
		}
	}
	return picked, skipped, nil
}

// plantSeed, on the first job of a new VM, puts in the job folder the seed of the bench of the
// demand and adds its files to the list of what the VM holds (next). A seed that cannot be prepared
// leaves the job cold; only a failure to write the list of the job is an error.
func (w *WinVM) plantSeed(ctx context.Context, v *poolVM, job, dir string, next map[string]fileState) error {
	v.seed = nil
	bench := VMBenchDir(w.Root, v.demand)
	if !realDir(bench) {
		return nil
	}
	plan := &seedPlan{on: vmBenchOn(ctx)}
	v.seed = plan
	work := filepath.Join(bench, vmBenchWork)
	if !plan.on || !realDir(work) {
		return nil
	}
	if !benchCurrent(bench) {
		// Written before decision 108: the new VM starts cold and the bench follows it from here.
		slog.Info("Bancada da VM gravada de outro jeito; descartada, a VM nova começa fria", "vm", v.name, "demanda", v.demand)
		discardVMBench(bench)
		return nil
	}
	started := time.Now()
	picked, skipped, err := selectSeed(ctx, work, dir)
	plan.skipped = skipped
	if err != nil {
		plan.failed = "escolha dos arquivos: " + err.Error()
		return nil
	}
	plan.picked = picked
	if len(picked) == 0 {
		return nil
	}
	listed := map[string]fileState{}
	had := func(name string, size, unix int64) (int64, int64, bool) {
		listed[name] = fileState{size: size, unix: unix}
		return 0, 0, false
	}
	sent, err := packTree(ctx, work, job, packing{part: seedPart, list: seedList, pick: func(name string) bool { return picked[name] }, had: had})
	if err != nil {
		plan.failed = "empacotamento: " + err.Error()
		return nil
	}
	plan.files, plan.bytes, plan.pack = sent.files, sent.bytes, time.Since(started)
	raw, err := os.ReadFile(filepath.Join(job, seedList))
	if err == nil {
		var f *os.File
		if f, err = os.OpenFile(filepath.Join(job, workspaceList), os.O_APPEND|os.O_WRONLY, 0600); err == nil {
			_, err = f.Write(raw)
			if e := f.Close(); err == nil {
				err = e
			}
		}
	}
	if err != nil {
		return fmt.Errorf("lista da bancada da VM: %w", err)
	}
	for name, f := range listed {
		next[name] = f
	}
	return nil
}

// seedNote writes in the log of the job what the seed of a new VM will be.
func seedNote(stream io.Writer, plan *seedPlan) {
	if plan == nil || stream == nil {
		return
	}
	if len(plan.skipped) > 0 {
		shown := plan.skipped
		if len(shown) > 10 {
			shown = shown[:10]
		}
		fmt.Fprintf(stream, "\n[Praxis] A bancada da demanda deixou %d arquivo(s) fora da VM nova (o Windows não os aceita ou são links): %s.\n", len(plan.skipped), strings.Join(shown, "; "))
	}
	switch {
	case plan.failed != "":
		fmt.Fprintf(stream, "\n[Praxis] A bancada da demanda não pôde ser preparada para a VM nova (%s); a etapa segue com a VM fria.\n", plan.failed)
	case plan.files > 0:
		fmt.Fprintf(stream, "\n[Praxis] A VM nova recebe a bancada da demanda: %d arquivo(s) que o Git ignora, %.1f MB (empacotados em %s).\n", plan.files, float64(plan.bytes)/(1<<20), plan.pack.Round(time.Millisecond))
	}
}

// seedOutcome reads, after the job, how the workspace of the VM came (info) and whether the seed
// reached it. A seed that failed discards the bench, whose next VM starts cold, and the VM, which
// may hold a file the extraction cut: it reports whether the VM can serve another job.
func (w *WinVM) seedOutcome(v *poolVM, job string, reused bool, info *VMBench, stream io.Writer) bool {
	info.Reason = core.BenchVMNew
	if reused {
		info.Reason = core.BenchVMKept
	}
	plan := v.seed
	if plan == nil {
		return true
	}
	info.Skipped = len(plan.skipped)
	why := plan.failed
	if why == "" && plan.files > 0 {
		if raw, err := gitops.ReadCheckpointFile(job, seedOK, 64); err == nil {
			ms, _ := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
			info.Reason, info.Files, info.Bytes, info.Pack, info.Extract = core.BenchVMRestored, plan.files, plan.bytes, plan.pack, time.Duration(ms)*time.Millisecond
			slog.Info("Bancada restaurada na VM nova", "vm", v.name, "demanda", v.demand, "arquivos", plan.files, "bytes", plan.bytes, "empacotar", plan.pack.Round(time.Millisecond).String(), "extrair", info.Extract.String())
			if stream != nil {
				fmt.Fprintf(stream, "\n[Praxis] Bancada da demanda restaurada na VM nova em %s.\n", info.Extract.Round(time.Millisecond))
			}
			return true
		}
		why = "a VM não extraiu a bancada"
		if raw, err := gitops.ReadCheckpointFile(job, seedFailed, 4096); err == nil {
			why = strings.ToValidUTF8(strings.TrimSpace(string(raw)), "?")
		}
	}
	if why == "" {
		return true
	}
	info.SeedFailed, info.Why = true, why
	v.seed = nil
	slog.Warn("Bancada não restaurada na VM nova; bancada descartada", "vm", v.name, "demanda", v.demand, "motivo", why)
	discardVMBench(VMBenchDir(w.Root, v.demand))
	// Prepared and never sent: the VM holds nothing of it and goes on.
	return plan.files == 0
}

// discardVMBench removes what the bench keeps of the VM; the folder stays, so the next new VM is
// followed again.
func discardVMBench(bench string) {
	os.Remove(filepath.Join(bench, vmBenchMirror))
	os.Remove(filepath.Join(bench, VMBenchStamps))
	os.RemoveAll(filepath.Join(bench, vmBenchWork))
}

// keepBench makes the bench of the demand follow its VM after a job whose delivery was complete:
// on the first job of a new VM the bench keeps only what the VM received of it and starts to
// follow the VM; then the new and changed files git ignores come in, the removed ones go out, and
// the times of the versioned files are written. A failure discards the bench (the job is not
// affected); a bench that follows another VM, or none, is left as it is.
func (w *WinVM) keepBench(ctx context.Context, v *poolVM, dir string, changed, removed []string, info *VMBench) {
	plan := v.seed
	v.seed = nil
	bench := VMBenchDir(w.Root, v.demand)
	if !realDir(bench) {
		return
	}
	work := filepath.Join(bench, vmBenchWork)
	mirror := filepath.Join(bench, vmBenchMirror)
	fail := func(err error) {
		slog.Warn("Bancada da VM não guardada; bancada descartada", "vm", v.name, "demanda", v.demand, "erro", err)
		discardVMBench(bench)
		info.Discarded = true
	}
	if plan != nil {
		if !plan.on || plan.failed != "" {
			return
		}
		if err := pruneBench(work, plan.picked); err != nil {
			fail(err)
			return
		}
		if err := os.MkdirAll(work, 0700); err != nil {
			fail(err)
			return
		}
		if err := writeAtomic(mirror, []byte(v.name)); err != nil {
			fail(err)
			return
		}
		if err := writeAtomic(filepath.Join(bench, vmBenchFormat), []byte(vmBenchCurrent)); err != nil {
			fail(err)
			return
		}
	}
	if b, err := gitops.ReadCheckpointFile(bench, vmBenchMirror, 4096); err != nil || string(b) != v.name || !realDir(work) {
		return
	}
	if !benchCurrent(bench) {
		// The bench of a VM kept since before decision 108: what it holds came through links. It is
		// discarded whole (a part of a build output is worse than none); the next new VM starts cold.
		slog.Info("Bancada da VM gravada de outro jeito; descartada", "vm", v.name, "demanda", v.demand)
		discardVMBench(bench)
		info.Discarded = true
		return
	}
	var names []string
	for _, name := range changed {
		if benchKeeps(name) {
			names = append(names, name)
		}
	}
	keep, err := ignored(ctx, dir, names)
	if err != nil {
		fail(err)
		return
	}
	d := newDelivery(work)
	for _, name := range removed {
		if err := d.remove(name); err != nil {
			fail(err)
			return
		}
	}
	for _, name := range names {
		if !keep[name] {
			continue
		}
		if err := benchPut(d, dir, name); err != nil {
			fail(err)
			return
		}
	}
	stamps := map[string]gitops.Stamp{}
	w.pmu.Lock()
	for name, f := range v.files {
		if f.blob != "" {
			stamps[name] = gitops.Stamp{Blob: f.blob, Unix: f.unix}
		}
	}
	w.pmu.Unlock()
	b, err := json.Marshal(stamps)
	if err == nil {
		err = writeAtomic(filepath.Join(bench, VMBenchStamps), b)
	}
	if err != nil {
		fail(err)
		return
	}
	info.Saved = true
}

// pruneBench removes from the bench what the VM did not receive of it: files the commit now has,
// that git no longer ignores, or that Windows does not accept.
func pruneBench(work string, picked map[string]bool) error {
	if !realDir(work) {
		return nil
	}
	return filepath.WalkDir(work, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(work, p)
		if picked[filepath.ToSlash(rel)] && e.Type().IsRegular() {
			return nil
		}
		return os.Remove(p)
	})
}

// benchPut puts in the bench the file the delivery of the job wrote in the workspace: a link to
// the same file when the disk allows it (the workspace of the run is removed when the run ends),
// a copy otherwise. A file the workspace does not hold as a regular file, below real folders, is
// not taken.
func benchPut(d *delivery, dir, name string) error {
	src := dir
	for i, part := range strings.Split(name, "/") {
		src = filepath.Join(src, part)
		info, err := os.Lstat(src)
		if err != nil {
			return nil
		}
		if last := i == len(strings.Split(name, "/"))-1; (last && !info.Mode().IsRegular()) || (!last && !info.IsDir()) {
			return nil
		}
	}
	if !d.folder(strings.TrimSuffix(path.Dir(name), ".")) {
		return fmt.Errorf("pasta da bancada não pôde ser criada para %.200q", name)
	}
	full := filepath.Join(d.dir, filepath.FromSlash(name))
	if _, err := os.Lstat(full); err == nil {
		if err := os.RemoveAll(full); err != nil {
			return err
		}
	}
	if os.Link(src, full) == nil {
		return nil
	}
	tmp := full + ".praxis-tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	from, err := os.Open(src)
	if err != nil {
		return err
	}
	defer from.Close()
	info, err := from.Stat()
	if err != nil {
		return err
	}
	to, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	if e := to.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chtimes(tmp, info.ModTime(), info.ModTime())
	}
	if err == nil {
		err = os.Rename(tmp, full)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func writeAtomic(name string, b []byte) error {
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, name)
}
