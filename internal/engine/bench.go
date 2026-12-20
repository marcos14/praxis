package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// The session and the bench of each role of a demand (decisions 89 and 90). A stage of a role
// resumes the conversation the role left, on the same account, with a prompt of return; in a
// container it also finds the workspace the role left, with what git ignores (installed
// dependencies, build output), and its cache folder. Everything lives under benches/<demand> in
// the data of the controller, is never served, and is removed when the demand ends.

// benchRun is the session and the bench of the role of one run.
type benchRun struct {
	role    string
	dir     string // benches/<demand>/<role>
	session string // the conversation of the harness
	notes   string // the notes of the role (PRAXIS_PROGRESS)
	// container: the bench keeps the workspace (work) and the cache of the role.
	container bool
	work      string
	cache     string
	// vm is the bench of the Windows VM of the demand (decision 91), shared by the roles.
	vm string

	resume bool
	reason string
	// prev is the session of the role before this run, when there was one.
	prev *core.RoleSession
	rs   *core.RoleSession

	warm     bool
	benchWhy string
	// kept are the entries of the workspace restored from the bench, relative to it.
	kept []string
	// tracked are the files of the commit of the run (name: blob) and how they were when the agent
	// got them, for the stamps of the next entry.
	tracked map[string]string
	before  map[string]fileStat
	// sections are the hashes of the parts of the whole prompt of this run.
	sections map[string]string
}

type fileStat struct {
	size int64
	mod  time.Time
}

const (
	benchStamps = "stamps.json"
	benchesDir  = "benches"
)

// settings are the settings in force.
func (e *Engine) settings() core.Settings { return LoadSettings(e.Store, core.DefaultSettings) }

// openBench decides the session of the role of the run (resumed or new, and why) and prepares the
// folders of the role. Nil when the run has no role or the sessions per role are off: the run is
// then as before the decision.
func (e *Engine) openBench(d *core.Demand, a core.Agent, r *core.Run, s core.Settings) *benchRun {
	if d.Stage == core.Publish {
		return nil
	}
	role := core.RoleOf(r.Stage)
	if role == "" || !s.RoleSessionsOn() {
		return nil
	}
	if d.Bench == nil {
		d.Bench = &core.Bench{}
	}
	if d.Bench.Roles == nil {
		d.Bench.Roles = map[string]*core.RoleSession{}
	}
	dir := runner.RoleDir(e.Root, d.ID, role)
	br := &benchRun{role: role, dir: dir, session: filepath.Join(dir, "session"), notes: filepath.Join(dir, "notas"), container: !d.Product.Windows()}
	if br.container {
		br.work, br.cache = filepath.Join(dir, "workspace"), filepath.Join(dir, "cache")
	} else {
		// The folder says to the runner that the bench of the demand follows its VM.
		br.vm = runner.VMBenchDir(e.Root, d.ID)
		if err := os.MkdirAll(br.vm, 0700); err != nil {
			slog.Warn("pasta da bancada da VM", "erro", err)
		}
	}
	rs := d.Bench.Roles[role]
	if rs != nil {
		prev := *rs
		br.prev = &prev
	}
	kept := runner.SessionKept(br.session)
	switch {
	case rs != nil && rs.Entries == 0 && rs.AgentID == a.ID && rs.Harness == a.Harness:
		// A conversation planned that never ran (the run failed before the harness): it is still the
		// new one, for the same reason.
		br.reason = rs.Reason
	default:
		br.resume, br.reason = core.SessionPlan(rs, d.Bench.RemovedAt != "", a, s.SessionEntries(), s.SessionBytes(), kept)
	}
	now := core.Now()
	if br.resume {
		next := *rs
		br.rs = &next
	} else {
		os.RemoveAll(br.session)
		number := 1
		if rs != nil {
			number = rs.Number
			if rs.Entries > 0 {
				number++
			}
		}
		br.rs = &core.RoleSession{AgentID: a.ID, Harness: a.Harness, Number: number, Reason: br.reason, StartedAt: now}
		if rs != nil {
			// What the role's last entry was stays known to the controller: the notes of passage
			// summarize it, and the workspace of the role is still the one it left.
			br.rs.LastRunID, br.rs.LastStage, br.rs.LastSHA, br.rs.LastAt, br.rs.BenchLost = rs.LastRunID, rs.LastStage, rs.LastSHA, rs.LastAt, rs.BenchLost
		}
	}
	if err := os.MkdirAll(br.session, 0700); err != nil {
		slog.Warn("pasta da sessão do papel", "erro", err)
	}
	os.MkdirAll(br.notes, 0700)
	if br.cache != "" {
		os.MkdirAll(br.cache, 0700)
	}
	// The notes of a demand that had them before the roles: the ones of the stage carry over once.
	if _, err := os.Stat(filepath.Join(br.notes, "andamento.md")); os.IsNotExist(err) {
		if b, err := gitops.ReadCheckpointFile(runner.ProgressDir(e.Root, *d), "andamento.md", 1<<20); err == nil {
			os.WriteFile(filepath.Join(br.notes, "andamento.md"), b, 0600)
		}
	}
	d.Bench.Roles[role] = br.rs
	return br
}

// runSession is the record of the session of the run, as planned; closeBench completes it.
func (br *benchRun) runSession() *core.RunSession {
	if br == nil {
		return nil
	}
	s := &core.RunSession{Role: br.role, Mode: core.SessionNew, Reason: br.reason, Number: br.rs.Number, Entry: br.rs.Entries + 1, Bench: core.BenchCold, BenchReason: br.benchWhy}
	if br.resume {
		s.Mode, s.Reason = core.SessionResumed, ""
	}
	if br.warm {
		s.Bench = core.BenchWarm
	}
	return s
}

// stamps are the times the files of the workspace of the role had, when the agent did not change
// them: the snapshot of the next entry gives them the same, so a build does not take them as new.
func (br *benchRun) stamps() map[string]gitops.Stamp {
	if br == nil || !br.container {
		return nil
	}
	b, err := gitops.ReadCheckpointFile(br.dir, benchStamps, 64<<20)
	if err != nil {
		return nil
	}
	var stamps map[string]gitops.Stamp
	if json.Unmarshal(b, &stamps) != nil {
		return nil
	}
	return stamps
}

// vmStamps are the times the VM the bench of the demand followed gave the versioned files: the
// snapshot for a new VM gives them the same, so the build output of the seed is not taken as old.
func (br *benchRun) vmStamps() map[string]gitops.Stamp {
	if br == nil || br.vm == "" {
		return nil
	}
	b, err := gitops.ReadCheckpointFile(br.vm, runner.VMBenchStamps, 64<<20)
	if err != nil {
		return nil
	}
	var stamps map[string]gitops.Stamp
	if json.Unmarshal(b, &stamps) != nil {
		return nil
	}
	return stamps
}

// vmSeedable reports a bench of the VM with a file to give a new VM.
func (br *benchRun) vmSeedable() bool {
	found := false
	work := filepath.Join(br.vm, "workspace")
	if info, err := os.Lstat(work); err != nil || !info.IsDir() {
		return false
	}
	filepath.WalkDir(work, func(p string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// vmCold is why a new VM of the demand starts without what git ignores.
func (br *benchRun) vmCold(d core.Demand) string {
	if d.Bench != nil && d.Bench.VMLost != "" {
		return d.Bench.VMLost
	}
	return core.BenchVMNew
}

// restore moves into the fresh workspace of the run what the workspace of the role kept that git
// ignores in the commit of the run, and discards the rest of the old one. The versioned files are
// those of the commit: the result of the run never depends on the bench, only its time.
func (br *benchRun) restore(ctx context.Context, d core.Demand, workspace string) {
	if br == nil || !br.container {
		return
	}
	defer os.RemoveAll(br.work)
	tree, err := gitops.Run(ctx, d.Workspace, "", "", nil, "ls-tree", "-rz", d.CandidateSHA)
	if err == nil {
		br.tracked = map[string]string{}
		for _, entry := range strings.Split(string(tree), "\x00") {
			meta, name, ok := strings.Cut(entry, "\t")
			if f := strings.Fields(meta); ok && len(f) == 3 && f[1] == "blob" {
				br.tracked[name] = f[2]
			}
		}
		br.before = statTracked(workspace, br.tracked)
	}
	info, statErr := os.Lstat(br.work)
	switch {
	case statErr != nil || !info.IsDir():
		br.benchWhy = core.BenchFirst
		if br.prev != nil && br.prev.Entries > 0 {
			br.benchWhy = core.BenchInterrupted
			if br.prev.BenchLost != "" {
				br.benchWhy = br.prev.BenchLost
			}
		}
		return
	case err != nil:
		br.benchWhy = core.BenchDiscarded
		return
	}
	kept, err := restoreIgnored(ctx, br.work, workspace, br.tracked)
	if err != nil {
		slog.Warn("bancada do papel não restaurada", "demanda", d.ID, "papel", br.role, "erro", err)
		br.benchWhy = core.BenchDiscarded
		return
	}
	br.kept, br.warm, br.benchWhy = kept, true, core.BenchRestored
}

// restoreIgnored moves from old to fresh the entries git ignores in fresh (whose .git is the
// controller's), level by level: a folder ignored as a whole goes as one entry. The versioned
// files, .git and the folder of evidence of the gates stay behind.
func restoreIgnored(ctx context.Context, old, fresh string, tracked map[string]string) ([]string, error) {
	dirs := map[string]bool{}
	for name := range tracked {
		for p := filepath.ToSlash(filepath.Dir(name)); p != "."; p = filepath.ToSlash(filepath.Dir(p)) {
			dirs[p] = true
		}
	}
	kept := []string{}
	level := []string{""}
	for depth := 0; len(level) > 0 && depth < 64; depth++ {
		var candidates []string
		isDir := map[string]bool{}
		next := []string{}
		for _, dir := range level {
			entries, err := os.ReadDir(filepath.Join(old, filepath.FromSlash(dir)))
			if err != nil {
				continue
			}
			for _, entry := range entries {
				rel := entry.Name()
				if dir != "" {
					rel = dir + "/" + rel
				}
				if rel == ".git" || rel == core.EvidenceDir {
					continue
				}
				if _, ok := tracked[rel]; ok {
					continue
				}
				if entry.IsDir() && dirs[rel] {
					next = append(next, rel)
					continue
				}
				candidates = append(candidates, rel)
				isDir[rel] = entry.IsDir()
			}
		}
		if len(candidates) > 0 {
			ignored, err := checkIgnored(ctx, fresh, candidates, isDir)
			if err != nil {
				return kept, err
			}
			for _, rel := range candidates {
				if !ignored[rel] {
					// A folder git does not ignore as a whole may hold what it ignores (out/*.o).
					if isDir[rel] {
						next = append(next, rel)
					}
					continue
				}
				to := filepath.Join(fresh, filepath.FromSlash(rel))
				if _, err := os.Lstat(to); err == nil {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
					return kept, err
				}
				if err := os.Rename(filepath.Join(old, filepath.FromSlash(rel)), to); err != nil {
					return kept, err
				}
				kept = append(kept, rel)
			}
		}
		level = next
	}
	return kept, nil
}

// checkIgnored asks git, in the fresh snapshot, which paths it ignores. A path of the folder of
// evidence goes with them: it is always ignored (gitops.Exclude), so git ends with success.
func checkIgnored(ctx context.Context, dir string, paths []string, isDir map[string]bool) (map[string]bool, error) {
	var in bytes.Buffer
	in.WriteString(core.EvidenceDir + "/\x00")
	for _, p := range paths {
		in.WriteString(p)
		if isDir[p] {
			in.WriteString("/")
		}
		in.WriteString("\x00")
	}
	out, err := gitops.Run(ctx, dir, "", "", in.Bytes(), "check-ignore", "--no-index", "-z", "--stdin")
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for _, p := range strings.Split(string(out), "\x00") {
		ignored[strings.TrimSuffix(p, "/")] = true
	}
	return ignored, nil
}

func statTracked(dir string, tracked map[string]string) map[string]fileStat {
	stats := make(map[string]fileStat, len(tracked))
	for name := range tracked {
		if info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name))); err == nil && info.Mode().IsRegular() {
			stats[name] = fileStat{info.Size(), info.ModTime()}
		}
	}
	return stats
}

// request gives the run the folders of its role: the conversation, the notes and, in a container,
// the cache, with the entries restored from the bench.
func (br *benchRun) request(req *runner.Request) {
	if br == nil {
		return
	}
	req.Session, req.Progress, req.Cache = br.session, br.notes, br.cache
	if br.resume {
		req.SessionMode = runner.SessionContinue
	}
}

// sectionHashes are the hashes of the parts of the whole prompt.
func sectionHashes(d core.Demand, stage core.Stage, analysis *core.Report, sections []runner.Section) map[string]string {
	hashes := map[string]string{runner.BaseSection: runner.SectionHash(runner.StablePrompt(d, stage, analysis))}
	for _, s := range sections {
		if s.Name != runner.BaseSection && s.Name != "history" {
			hashes[s.Name] = runner.SectionHash(s.Text)
		}
	}
	return hashes
}

// prompts are the prompt of the run and, for a conversation that goes on, the whole prompt the
// adapter falls back to when it cannot. A new conversation of a role that had one gets the notes of
// passage.
func (e *Engine) prompts(ctx context.Context, br *benchRun, d core.Demand, stage core.Stage, analysis *core.Report, sections []runner.Section, history []core.Run, recovery string) (prompt, full string, patch []byte) {
	for _, s := range sections {
		full += s.Text
	}
	if recovery != "" {
		full += "\n\nRECUPERAÇÃO DE TRABALHO\n" + recovery + "\n"
	}
	if br == nil {
		return full, "", nil
	}
	br.sections = sectionHashes(d, stage, analysis, sections)
	if !br.resume {
		return full + runner.HandoffSection(runner.HandoffInput{Demand: d, Stage: stage, Reason: br.reason, Runs: history}), "", nil
	}
	var last core.Run
	interrupted := false
	for _, r := range history {
		if r.ID == br.rs.LastRunID {
			last = r
		}
	}
	if last.ID == "" {
		// The run the role went on from is gone from the record: the conversation starts again.
		br.resume, br.reason = false, core.SessionLost
		os.RemoveAll(br.session)
		os.MkdirAll(br.session, 0700)
		br.rs = &core.RoleSession{AgentID: br.rs.AgentID, Harness: br.rs.Harness, Number: br.rs.Number + 1, Reason: br.reason, StartedAt: core.Now()}
		d.Bench.Roles[br.role] = br.rs
		return full + runner.HandoffSection(runner.HandoffInput{Demand: d, Stage: stage, Reason: br.reason, Runs: history}), "", nil
	}
	for _, r := range history {
		if r.ID != last.ID && core.RoleOf(r.Stage) == br.role && r.Status != "running" && earlier(last.StartedAt, r.StartedAt) && r.Report == nil {
			interrupted = true
		}
	}
	in := runner.ReturnInput{Demand: d, Stage: stage, Entry: br.rs.Entries + 1, Last: last, Interrupted: interrupted, Runs: history, Warm: br.warm, Recovery: recovery}
	if !br.warm && br.benchWhy != "" && br.container {
		in.Cold = strings.ToLower(core.BenchReasons[br.benchWhy])
	} else if !br.container {
		// A VM keeps the workspace while it is the same VM; a new one receives the bench (decision 91).
		in.Warm = br.warm
		if !in.Warm {
			in.Cold = strings.ToLower(core.BenchReasons[br.benchWhy])
		}
	}
	for _, s := range sections {
		switch {
		case s.Name == runner.BaseSection:
			if br.rs.Sections[runner.BaseSection] != br.sections[runner.BaseSection] {
				in.BaseChanged = stage == last.Stage
				in.Changed = append([]runner.Section{s}, in.Changed...)
			}
		case s.Name == "history" || strings.TrimSpace(s.Text) == "":
		case br.rs.Sections[s.Name] != br.sections[s.Name]:
			in.Changed = append(in.Changed, s)
		}
	}
	from := runner.LastCommit(last)
	if from != "" && from != d.CandidateSHA {
		if stat, err := gitops.Run(ctx, d.Workspace, "", "", nil, "diff", "--stat=200", from, d.CandidateSHA); err == nil {
			in.Stat = string(stat)
			if diff, err := gitops.Run(ctx, d.Workspace, "", "", nil, "diff", "--binary", from, d.CandidateSHA); err == nil && len(diff) <= 8<<20 {
				patch, in.Patch = diff, true
			}
		}
	}
	return runner.ReturnPrompt(in), full + runner.HandoffSection(runner.HandoffInput{Demand: d, Stage: stage, Reason: core.SessionLost, Runs: history}), patch
}

// closeBench records how the run used the session of its role, after the harness: the
// conversation loses the credentials and is masked like the log, and the session of the role
// counts the entry. delivered: the run has a report.
func (e *Engine) closeBench(d *core.Demand, br *benchRun, r *core.Run, res runner.Result, delivered bool, secrets []string) {
	if br == nil {
		return
	}
	if err := runner.CleanSession(br.session); err != nil {
		slog.Warn("credencial na sessão do papel", "demanda", d.ID, "erro", err)
	}
	if err := runner.MaskSession(br.session, secrets); err != nil {
		slog.Warn("máscara da sessão do papel", "demanda", d.ID, "erro", err)
	}
	rs := br.rs
	if vb := res.VMBench; vb != nil && !br.container {
		e.closeVMBench(d, br, r, vb)
	}
	info := res.Session
	worked := info != nil && info.Worked && (!d.Product.Windows() || res.SessionSaved)
	if worked {
		if info.Fallback == core.SessionLost {
			// The conversation of the role could not be resumed: the adapter started another, with
			// the whole prompt, and it worked.
			if rs.Entries > 0 {
				rs.Number++
			}
			rs.Entries, rs.Reason, rs.Sections, rs.StartedAt = 0, core.SessionLost, nil, core.Now()
			r.Session.Mode, r.Session.Reason, r.Session.Number = core.SessionNew, core.SessionLost, rs.Number
		}
		rs.Entries++
		rs.HarnessID = info.HarnessID
		r.Session.Entry, r.Session.HarnessID, r.Session.ContextTokens, r.Session.Compactions = rs.Entries, info.HarnessID, info.ContextTokens, info.Compactions
	}
	rs.Bytes = runner.SessionBytes(br.session)
	rs.UpdatedAt = core.Now()
	r.Session.Bytes = rs.Bytes
	// The last entry is the last one that delivered; before the first delivery, the last one that
	// worked, so that the next entry goes on with the conversation (a development whose first entry
	// was refused or ran out of time) instead of starting another.
	if worked && (delivered || rs.LastRunID == "") {
		rs.LastRunID, rs.LastStage, rs.LastSHA, rs.LastAt = r.ID, r.Stage, r.InputSHA, r.StartedAt
		rs.Sections = br.sections
	}
	d.Bench.Roles[br.role] = rs
	e.Store.Event(d.ID, "session_"+r.Session.Mode, sessionEventText(*r.Session))
}

// closeVMBench records how the workspace of the run came in the VM, as the runner saw it (it may
// differ from what was planned: the VM was replaced, or the seed failed), and what became of the
// bench of the VM of the demand.
func (e *Engine) closeVMBench(d *core.Demand, br *benchRun, r *core.Run, vb *runner.VMBench) {
	why := vb.Reason
	switch {
	case vb.SeedFailed:
		why = core.BenchDiscarded
	case why == core.BenchVMNew:
		why = br.vmCold(*d)
	}
	s := r.Session
	s.Bench, s.BenchReason = core.BenchCold, why
	if why == core.BenchVMKept || why == core.BenchVMRestored {
		s.Bench = core.BenchWarm
	}
	s.BenchFiles, s.BenchBytes, s.BenchSkipped, s.BenchSeedMS = vb.Files, vb.Bytes, vb.Skipped, vb.Extract.Milliseconds()
	switch {
	case vb.SeedFailed:
		d.Bench.VMLost = core.BenchDiscarded
		e.Store.Event(d.ID, "bench_vm_seed_failed", "A bancada da demanda não pôde ser restaurada na VM nova ("+vb.Why+"): a etapa seguiu com a VM fria, a bancada foi descartada e essa VM serve só esta etapa.")
	case vb.Discarded:
		d.Bench.VMLost = core.BenchDiscarded
		e.Store.Event(d.ID, "bench_vm_discarded", "A bancada da VM da demanda não pôde ser guardada depois da etapa e foi descartada; a etapa vale. A próxima VM nova começa fria.")
	case vb.Saved:
		d.Bench.VMLost = ""
	}
	if vb.Skipped > 0 {
		e.Store.Event(d.ID, "bench_vm_skipped", fmt.Sprintf("A bancada da demanda deixou %d arquivo(s) fora da VM nova: o Windows não aceita o nome ou o caminho, ou são links. Os nomes estão no log da rodada.", vb.Skipped))
	}
}

// sessionEventText is the event of the session of a run.
func sessionEventText(s core.RunSession) string {
	text := fmt.Sprintf("%s: conversa do papel retomada (conversa %d, entrada %d)", core.RoleNames[s.Role], s.Number, s.Entry)
	if s.Mode == core.SessionNew {
		text = fmt.Sprintf("%s: conversa nova do papel (conversa %d: %s)", core.RoleNames[s.Role], s.Number, core.SessionReasons[s.Reason])
	}
	switch s.Bench {
	case core.BenchWarm:
		text += "; bancada quente"
	case core.BenchCold:
		text += "; bancada fria (" + core.BenchReasons[s.BenchReason] + ")"
	}
	return text + "."
}

// keepWorkspace gives the workspace of the run back to the bench of the role, with the stamps of
// the files the agent did not change; over the ceiling of disk of the demand it is discarded.
func (e *Engine) keepWorkspace(d *core.Demand, br *benchRun, workspace string, s core.Settings) {
	if br != nil && br.vm != "" {
		e.keepVMBench(d, s)
		return
	}
	if br == nil || !br.container {
		return
	}
	if _, err := os.Lstat(workspace); err != nil {
		return
	}
	rs := br.rs
	total := dirBytes(workspace) + dirBytes(runner.BenchDir(e.Root, d.ID))
	if total > s.BenchBytes() {
		// Over the ceiling: the workspaces and caches of the roles go, the conversations and notes stay.
		for _, role := range core.Roles {
			dir := runner.RoleDir(e.Root, d.ID, role)
			os.RemoveAll(filepath.Join(dir, "workspace"))
			os.RemoveAll(filepath.Join(dir, "cache"))
			os.Remove(filepath.Join(dir, benchStamps))
			if other := d.Bench.Roles[role]; other != nil {
				other.BenchLost = core.BenchTrimmed
			}
		}
		rs.BenchLost = core.BenchTrimmed
		d.Bench.TrimmedAt = core.Now()
		d.Bench.Bytes = dirBytes(runner.BenchDir(e.Root, d.ID))
		e.Store.Event(d.ID, "bench_trimmed", fmt.Sprintf("A bancada da demanda passou do teto de %d GB: os workspaces e caches dos papéis foram descartados; as conversas e as notas ficam.", s.BenchBytes()>>30))
		return
	}
	stamps := map[string]gitops.Stamp{}
	for name, blob := range br.tracked {
		was, ok := br.before[name]
		info, err := os.Lstat(filepath.Join(workspace, filepath.FromSlash(name)))
		if ok && err == nil && info.Mode().IsRegular() && info.Size() == was.size && info.ModTime().Equal(was.mod) {
			stamps[name] = gitops.Stamp{Blob: blob, Unix: was.mod.Unix()}
		}
	}
	os.RemoveAll(br.work)
	if err := os.Rename(workspace, br.work); err != nil {
		slog.Warn("workspace do papel não guardado", "demanda", d.ID, "erro", err)
		rs.BenchLost = core.BenchDiscarded
		return
	}
	if b, err := json.Marshal(stamps); err == nil {
		os.WriteFile(filepath.Join(br.dir, benchStamps), b, 0600)
	}
	rs.BenchLost = ""
	d.Bench.Bytes = dirBytes(runner.BenchDir(e.Root, d.ID))
}

// keepVMBench applies the ceiling of disk of the demand to the bench of its VM, after the jobs of the
// step: over it, the bench of the VM is discarded and the next new VM starts cold; the conversations
// and the notes stay. The VM in use keeps its workspace: the bench no longer follows it.
func (e *Engine) keepVMBench(d *core.Demand, s core.Settings) {
	total := dirBytes(runner.BenchDir(e.Root, d.ID))
	if total > s.BenchBytes() {
		vm := runner.VMBenchDir(e.Root, d.ID)
		for _, name := range []string{"mirror", runner.VMBenchStamps, "workspace"} {
			os.RemoveAll(filepath.Join(vm, name))
		}
		d.Bench.VMLost, d.Bench.TrimmedAt = core.BenchTrimmed, core.Now()
		total = dirBytes(runner.BenchDir(e.Root, d.ID))
		e.Store.Event(d.ID, "bench_trimmed", fmt.Sprintf("A bancada da demanda passou do teto de %d GB: a saída de compilação guardada da VM foi descartada e a próxima VM nova começa fria; as conversas e as notas ficam.", s.BenchBytes()>>30))
	}
	d.Bench.Bytes = total
}

func dirBytes(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(p string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// removeBench removes the bench of a demand: the conversations, the notes, the workspaces and the
// caches of its roles. The next entry of each role starts a new conversation (reason "removed").
func (e *Engine) removeBench(d *core.Demand, why string) bool {
	dir := runner.BenchDir(e.Root, d.ID)
	_, err := os.Lstat(dir)
	exists := err == nil
	if exists {
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("bancada não removida", "demanda", d.ID, "erro", err)
			return false
		}
	}
	if d.Bench == nil || (d.Bench.Roles == nil && d.Bench.RemovedAt != "") {
		return exists
	}
	d.Bench.Roles, d.Bench.Bytes, d.Bench.RemovedAt, d.Bench.RemovedWhy = nil, 0, core.Now(), why
	return true
}

// saveBench writes the bench of a demand as the demand is now: it reads the demand again right
// before writing and changes only Bench (and UpdatedAt when touched), so that whatever another
// writer saved while the folders were being removed, which can take long, is kept. Called with the
// engine lock; nothing when the demand is gone.
func (e *Engine) saveBench(id string, bench *core.Bench, touched bool) error {
	var current core.Demand
	if err := e.Store.Get("demand", id, &current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	current.Bench = bench
	if touched {
		current.UpdatedAt = core.Now()
	}
	return e.Store.Put("demand", id, current)
}

// benchEnded reports whether a demand no longer needs its bench.
func benchEnded(d core.Demand) bool { return core.Finished(d) || d.Status == core.GivenUp }

// sweepBenches removes the benches of the demands that ended, that stayed idle past the limit or
// that no longer exist, and the credentials a run cut short left in a conversation. It runs with
// the engine lock, at the start and from time to time.
func (e *Engine) sweepBenches(now time.Time) {
	entries, err := os.ReadDir(filepath.Join(e.Root, benchesDir))
	if err != nil {
		return
	}
	idle := e.settings().BenchIdle()
	for _, entry := range entries {
		id := entry.Name()
		if _, running := e.active[id]; running {
			continue
		}
		var d core.Demand
		if err := e.Store.Get("demand", id, &d); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				os.RemoveAll(filepath.Join(e.Root, benchesDir, id))
			}
			continue
		}
		why := ""
		switch {
		case benchEnded(d):
			why = "demanda encerrada"
		case d.Status != "running" && benchIdle(e.Root, d, now) > idle:
			why = fmt.Sprintf("bancada sem uso há mais de %d dias", int(idle.Hours()/24))
		}
		if why == "" {
			for _, role := range core.Roles {
				runner.CleanSession(filepath.Join(runner.RoleDir(e.Root, id, role), "session"))
			}
			continue
		}
		if e.removeBench(&d, why) {
			if e.benchRemoved != nil {
				e.benchRemoved(id)
			}
			if err := e.saveBench(d.ID, d.Bench, false); err != nil {
				slog.Error("persistência da bancada", "id", d.ID, "erro", err)
				continue
			}
			if !benchEnded(d) {
				e.Store.Event(d.ID, "bench_removed", "Bancada removida: "+why+". A próxima entrada de cada papel começa uma conversa nova.")
			}
		}
	}
}

// benchIdle is how long the bench of a demand has had no entry.
func benchIdle(root string, d core.Demand, now time.Time) time.Duration {
	var last time.Time
	if d.Bench != nil {
		for _, rs := range d.Bench.Roles {
			if t, err := time.Parse(time.RFC3339Nano, rs.UpdatedAt); err == nil && t.After(last) {
				last = t
			}
		}
	}
	if last.IsZero() {
		if info, err := os.Stat(runner.BenchDir(root, d.ID)); err == nil {
			last = info.ModTime()
		}
	}
	if last.IsZero() {
		return 0
	}
	return now.Sub(last)
}

// sweepEvery is how often the round of the queue sweeps the benches.
var sweepEvery = 10 * time.Minute

func (e *Engine) benchTick(now time.Time) {
	if now.Sub(e.benchSwept) < sweepEvery {
		return
	}
	e.benchSwept = now
	e.sweepBenches(now)
}

// ResetBench removes the bench of a demand that is not running, at the request of a person: its
// roles start new conversations, with notes of passage, and new workspaces.
func (e *Engine) ResetBench(id, actor string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, running := e.active[id]; running {
		return errors.New("a demanda está em execução: espere a etapa terminar para recomeçar as sessões e a bancada")
	}
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return err
	}
	if d.Status == "running" {
		return errors.New("a demanda está em execução: espere a etapa terminar para recomeçar as sessões e a bancada")
	}
	if !e.removeBench(&d, "recomeçada por "+actor) {
		return errors.New("a demanda não tem sessões nem bancada para recomeçar")
	}
	if e.benchRemoved != nil {
		e.benchRemoved(id)
	}
	if err := e.saveBench(d.ID, d.Bench, true); err != nil {
		return err
	}
	e.Store.Event(d.ID, "bench_reset", "Sessões dos papéis e bancada recomeçadas por "+actor+": a próxima entrada de cada papel começa uma conversa nova, com notas de passagem.")
	return nil
}

// RoleSessions lists the sessions of the roles of a demand for the panel, in the order of the roles.
func RoleSessions(d core.Demand) []map[string]any {
	out := []map[string]any{}
	if d.Bench == nil {
		return out
	}
	for _, role := range core.Roles {
		rs := d.Bench.Roles[role]
		if rs == nil {
			continue
		}
		out = append(out, map[string]any{"role": role, "role_name": core.RoleNames[role], "agent_id": rs.AgentID, "harness": rs.Harness, "number": rs.Number, "entries": rs.Entries, "bytes": rs.Bytes, "harness_id": rs.HarnessID, "updated_at": rs.UpdatedAt, "bench_lost": rs.BenchLost})
	}
	return out
}
