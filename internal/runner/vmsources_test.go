package runner

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// sourcesIn plays fontes.ps1 "in" in the guest of a kept VM: C:\w\fontes is made to hold exactly
// the list, a "S" source replaced whole by its parts, a "K" source kept (missing: failure). A source
// of compilation goes to its folder under C:\w (the third field), and the folder of one the VM no
// longer has there is removed.
func (k *keptTest) sourcesIn(vm, job string) int {
	k.mu.Lock()
	root, extracted, fail := k.fontes[vm], k.extracted[vm], k.failSource
	k.mu.Unlock()
	record := func(s string) {
		k.mu.Lock()
		k.sourceJobs[vm] = append(k.sourceJobs[vm], s)
		k.mu.Unlock()
	}
	if _, err := os.Stat(filepath.Join(job, sourcesScript)); err != nil {
		if _, err := os.Stat(filepath.Join(job, sourcesList)); err == nil {
			k.t.Error("list of sources without the script")
		}
		record("-")
		return 0
	}
	failed := func(slug string) int {
		os.WriteFile(filepath.Join(job, sourcesFailed), []byte(slug), 0600)
		os.WriteFile(filepath.Join(job, "session.out"), []byte("Falha ao preparar a fonte de consulta "+slug+" na VM: a extracao falhou\r\n"), 0600)
		record("falha " + slug)
		return sourcesExit
	}
	lines := sourceLines(k.t, job)
	consult, kept := map[string]bool{}, map[string]string{}
	for _, l := range lines {
		if l[2] == "" {
			consult[l[1]] = true
		}
		if l[0] == "K" {
			kept[l[1]] = k.guestFolder(vm, l)
		}
	}
	k.mu.Lock()
	for slug, dir := range k.where[vm] {
		if kept[slug] != dir {
			os.RemoveAll(dir)
			delete(k.where[vm], slug)
			delete(extracted, slug)
		}
	}
	k.mu.Unlock()
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if !consult[e.Name()] {
			os.RemoveAll(filepath.Join(root, e.Name()))
			k.mu.Lock()
			if _, elsewhere := k.where[vm][e.Name()]; !elsewhere {
				delete(extracted, e.Name())
			}
			k.mu.Unlock()
		}
	}
	var sent []string
	for _, l := range lines {
		slug, dir := l[1], k.guestFolder(vm, l)
		parts, _ := filepath.Glob(filepath.Join(job, "fonte."+slug+".*.tar"))
		if l[0] == "K" {
			k.mu.Lock()
			_, had := extracted[slug]
			k.mu.Unlock()
			if len(parts) > 0 {
				k.t.Errorf("source %s kept and sent", slug)
			}
			if _, err := os.Stat(dir); err != nil || !had {
				return failed(slug)
			}
			continue
		}
		if fail != nil && fail(vm, slug) {
			return failed(slug)
		}
		os.RemoveAll(dir)
		os.MkdirAll(dir, 0755)
		if len(parts) != workspaceParts {
			k.t.Errorf("source %s: %d parts", slug, len(parts))
		}
		for _, part := range parts {
			untar(k.t, part, dir)
			os.Remove(part)
		}
		k.mu.Lock()
		extracted[slug] = inventory(dir)
		if l[2] != "" {
			k.where[vm][slug] = dir
		}
		k.mu.Unlock()
		sent = append(sent, slug)
		os.WriteFile(filepath.Join(job, fmt.Sprintf(sourceReady, slug)), []byte("1"), 0600)
	}
	os.WriteFile(filepath.Join(job, sourcesReady), []byte("1"), 0600)
	sort.Strings(sent)
	record(strings.Join(sent, " "))
	return 0
}

// guestFolder is the folder of the VM that plays where the guest puts the source of a line.
func (k *keptTest) guestFolder(vm string, l [3]string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if l[2] == "" {
		return filepath.Join(k.fontes[vm], l[1])
	}
	return filepath.Join(filepath.Dir(k.fontes[vm]), filepath.FromSlash(strings.ReplaceAll(l[2], `\`, "/")))
}

// sourcesCheck plays fontes.ps1 "check" at the end of a job of a kept VM.
func (k *keptTest) sourcesCheck(vm, job string) {
	if _, err := os.Stat(filepath.Join(job, sourcesVerify)); err != nil {
		return
	}
	k.mu.Lock()
	extracted := k.extracted[vm]
	k.mu.Unlock()
	var answer strings.Builder
	for _, l := range sourceLines(k.t, job) {
		state := "changed"
		k.mu.Lock()
		before, ok := extracted[l[1]]
		k.mu.Unlock()
		if ok && inventory(k.guestFolder(vm, l)) == before {
			state = "ok"
		}
		fmt.Fprintf(&answer, "%s\t%s\r\n", l[1], state)
	}
	os.WriteFile(filepath.Join(job, sourcesChecked), []byte(answer.String()), 0600)
}

// sourceLines reads the list of sources of a job: S or K, the slug and, for a source of
// compilation, its folder under C:\w (empty for one of consultation).
func sourceLines(t *testing.T, share string) [][3]string {
	raw, err := os.ReadFile(filepath.Join(share, sourcesList))
	if err != nil {
		t.Error("script of the sources without the list")
		return nil
	}
	var out [][3]string
	for _, line := range strings.Split(string(raw), "\r\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if (len(f) != 2 && len(f) != 3) || (f[0] != "S" && f[0] != "K") {
			t.Errorf("bad line in the list of sources: %q", line)
			continue
		}
		l := [3]string{f[0], f[1]}
		if len(f) == 3 {
			l[2] = f[2]
		}
		out = append(out, l)
	}
	return out
}

func untar(t *testing.T, file, dest string) {
	f, err := os.Open(file)
	if err != nil {
		t.Error(err)
		return
	}
	defer f.Close()
	r := tar.NewReader(f)
	for {
		h, err := r.Next()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Error(err)
			return
		}
		to := filepath.Join(dest, filepath.FromSlash(h.Name))
		if h.Typeflag == tar.TypeDir {
			os.MkdirAll(to, 0755)
			continue
		}
		os.MkdirAll(filepath.Dir(to), 0755)
		out, _ := os.Create(to)
		io.Copy(out, r)
		out.Close()
		os.Chtimes(to, h.ModTime, h.ModTime)
	}
}

// inventory is what a folder holds: names, sizes and contents.
func inventory(dir string) string {
	var lines []string
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if e.IsDir() {
			lines = append(lines, filepath.ToSlash(rel)+"/")
			return nil
		}
		b, _ := os.ReadFile(p)
		info, _ := e.Info()
		lines = append(lines, fmt.Sprintf("%s\t%x\t%d", filepath.ToSlash(rel), sha256.Sum256(b), info.ModTime().UnixNano()))
		return nil
	})
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// sourceCopy makes a shared extracted copy of a source, as gitops.Git.SourceCopy leaves it.
func sourceCopy(t *testing.T, slug, commit string, files map[string]string) SourceCopy {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "fontes", slug+"-"+commit)
	for name, content := range files {
		put(t, dir, name, content)
	}
	return SourceCopy{DemandSource: core.DemandSource{ProductID: "p-" + slug, Slug: slug, Name: strings.ToUpper(slug), RepoURL: "https://example.com/" + slug + ".git", Branch: "main", Commit: commit, Purpose: "consulta"}, Dir: dir}
}

// The parts of a source come from its shared copy in a stream, with every file and folder (names
// with accents and spaces included), and nothing is written in the copy.
func TestPackSourceForTheVM(t *testing.T) {
	src := sourceCopy(t, "erp", "c1", map[string]string{
		"módulo fiscal/cálculo do imposto.pas": "unit Imposto;\r\n",
		"leia me.txt":                          "olá",
		"vazio.txt":                            "",
	})
	// A large file goes through the parts without being held in memory.
	big := filepath.Join(src.Dir, "dados", "grande.bin")
	os.MkdirAll(filepath.Dir(big), 0755)
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	block := make([]byte, 1<<20)
	for i := range block {
		block[i] = byte(i * 7)
	}
	for i := 0; i < 48; i++ {
		f.Write(block)
	}
	f.Close()
	before := inventory(src.Dir)
	share := t.TempDir()
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	sent, err := writeSources(context.Background(), share, stageSources([]SourceCopy{src}), nil, false)
	runtime.ReadMemStats(&m1)
	if err != nil {
		t.Fatal(err)
	}
	if grew := m1.TotalAlloc - m0.TotalAlloc; grew > 16<<20 {
		t.Fatalf("packing allocated %d MB for a 48 MB file", grew>>20)
	}
	if len(sent) != 1 || sent[0].kept || sent[0].sent.files != 4 || sent[0].sent.bytes != int64(48<<20+len("unit Imposto;\r\n")+len("olá")) {
		t.Fatalf("%+v", sent)
	}
	if inventory(src.Dir) != before {
		t.Fatal("the shared copy changed")
	}
	if b, _ := os.ReadFile(filepath.Join(share, sourcesList)); string(b) != "S\terp\r\n" {
		t.Fatalf("list %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(share, sourcesScript)); !strings.Contains(string(b), "\r\n") || !strings.Contains(string(b), "rd /s /q") {
		t.Fatal("script of the sources missing or without CRLF")
	}
	if _, err := os.Stat(filepath.Join(share, sourcesVerify)); err == nil {
		t.Fatal("a new VM checks nothing at the end")
	}
	// What the guest extracts is the copy, byte for byte, with the times.
	guest := t.TempDir()
	parts, _ := filepath.Glob(filepath.Join(share, "fonte.erp.*.tar"))
	if len(parts) != workspaceParts {
		t.Fatal(parts)
	}
	for _, p := range parts {
		untar(t, p, guest)
	}
	if inventory(guest) != before {
		t.Fatalf("extracted copy differs:\n%s\n---\n%s", inventory(guest), before)
	}
	// A copy that cannot be read fails with the slug and leaves no part behind.
	share = t.TempDir()
	gone := sourceCopy(t, "api", "c1", nil)
	gone.Dir = filepath.Join(gone.Dir, "nao-existe")
	if _, err := writeSources(context.Background(), share, stageSources([]SourceCopy{src, gone}), nil, false); err == nil || !strings.Contains(err.Error(), "fonte de consulta api") {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(share, "fonte.api.*")); len(left) != 0 {
		t.Fatal(left)
	}
	// A slug that is not a slug never names a file of the share or a folder of the guest.
	bad := src
	bad.Slug = `..\x`
	if _, err := writeSources(context.Background(), t.TempDir(), stageSources([]SourceCopy{bad}), nil, false); err == nil {
		t.Fatal("invalid slug accepted")
	}
	// Nothing to hold and nothing to remove: nothing is written.
	share = t.TempDir()
	if sent, err := writeSources(context.Background(), share, nil, nil, true); sent != nil || err != nil {
		t.Fatal(sent, err)
	}
	if entries, _ := os.ReadDir(share); len(entries) != 0 {
		t.Fatal(entries)
	}
}

// The job of a stage puts the sources in place after the workspace and before anything else,
// failing with its own exit status; a kept VM checks them at the end. Gates run the same lines,
// which do nothing without the script.
func TestGuestScriptsHandleTheSources(t *testing.T) {
	in := `if exist %S%\fontes.ps1 (powershell -NoProfile -ExecutionPolicy Bypass -File %S%\fontes.ps1 in || (echo Falha ao preparar as fontes de consulta na VM. & exit /b 94))`
	check := `if exist %S%\fontes.verify powershell -NoProfile -ExecutionPolicy Bypass -File %S%\fontes.ps1 check`
	for name, script := range map[string]string{"stage": string(executeScript), "gate": string(checkScript), "gates": string(gatesScript)} {
		at, ready, robo, agent, done, back := strings.Index(script, in), strings.Index(script, workspaceMark), strings.Index(script, `robocopy %S%\robo`), strings.Index(script, "node %S%\\adapter.mjs"), strings.Index(script, workspaceDone), strings.Index(script, check)
		if at < 0 || back < 0 || at < ready || at > robo || back < done || !strings.HasSuffix(script[back:], "exit /b %RC%\r\n") {
			t.Fatalf("%s:\n%s", name, script)
		}
		if name == "stage" && agent < at {
			t.Fatal("the agent starts before the sources")
		}
	}
	// The sources live beside the workspace, never in it: the delivery of the workspace walks only it.
	if !strings.HasPrefix(sourcesGuest, `C:\w\`) || strings.HasPrefix(sourcesGuest, `C:\w\workspace`) || !strings.Contains(workspacePS1, `$ws = 'C:\w\workspace'`) {
		t.Fatal(sourcesGuest)
	}
	for _, want := range []string{"fontes.estado", "fontes.check", "fontes.falha", "fonte.' + $slug + '.ready'", "fontes.ready", "$part.Delete()", "ReparsePoint"} {
		if !strings.Contains(sourcesPS1, want) {
			t.Fatalf("fontes.ps1 misses %q", want)
		}
	}
	for i, r := range sourcesPS1 {
		if r > 127 {
			t.Fatalf("fontes.ps1 must be ASCII (Windows PowerShell reads it as ANSI): %q at %d", r, i)
		}
	}
	// The delivery of the workspace never goes into a link to a folder (decision 108): it walks the
	// folders itself, and a search of all the folders at once, which follows a junction, is not used.
	if strings.Contains(workspacePS1, "AllDirectories") || !strings.Contains(workspacePS1, "$current.EnumerateFileSystemInfos()") ||
		!strings.Contains(workspacePS1, "if ($file.Attributes -band [IO.FileAttributes]::ReparsePoint) { continue }\n            if ($file.Attributes -band [IO.FileAttributes]::Directory) { $todo.Push($file.FullName); continue }") {
		t.Fatal("workspace.ps1 must walk the folders without going into a link")
	}
	for i, r := range workspacePS1 {
		if r > 127 {
			t.Fatalf("workspace.ps1 must be ASCII (Windows PowerShell reads it as ANSI): %q at %d", r, i)
		}
	}
	// Windows PowerShell 5.1 loses the exit code of a quick process of Start-Process: in a real
	// VM a workspace of small parts failed with code 90. Both scripts start tar through .NET.
	for name, script := range map[string]string{"fontes.ps1": sourcesPS1, "workspace.ps1": workspacePS1} {
		if strings.Contains(script, "Start-Process tar") || !strings.Contains(script, "[Diagnostics.Process]::Start($info)") {
			t.Fatalf("%s must start tar through .NET, not Start-Process", name)
		}
	}
}

// A VM that is not kept (PRAXIS_VM_REUSE=off, channel ssh) receives every source of the stage in
// each job, as parts in the share of the run; the shared copy is never shared with the VM; a
// gate receives none.
func TestWindowsStageReceivesSources(t *testing.T) {
	erp := sourceCopy(t, "erp", "c1", map[string]string{"regras/imposto.pas": "unit Imposto;"})
	api := sourceCopy(t, "api", "c9", map[string]string{"contrato.json": "{}"})
	before := inventory(erp.Dir)
	var list string
	var parts []string
	mode := "stage"
	w, _, _ := fakeVM(t, func(s Share, out io.Writer) error {
		for _, source := range s.Mounts {
			if strings.Contains(source, "fontes") {
				return errors.New("shared copy mounted in the VM: " + source)
			}
		}
		b, _ := os.ReadFile(filepath.Join(s.Root, sourcesList))
		list = string(b)
		parts, _ = filepath.Glob(filepath.Join(s.Root, "fonte.*.tar"))
		_, script := os.Stat(filepath.Join(s.Root, sourcesScript))
		switch {
		case mode == "gate" && script == nil:
			return errors.New("gate received the script of the sources")
		case mode == "gate":
			return nil
		case script != nil:
			return script
		case mode == "fail":
			os.WriteFile(filepath.Join(s.Root, sourcesFailed), []byte("api"), 0600)
			io.WriteString(out, "Falha ao preparar a fonte de consulta api na VM: disco cheio\n")
			return &exitError{sourcesExit}
		}
		report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[],"tests":[]}`
		return os.WriteFile(filepath.Join(s.Mounts["output"], "report.json"), []byte(report), 0644)
	})
	workspace := filepath.Join(w.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	d := windowsDemand()
	r := Request{Demand: d, Run: core.Run{ID: "r1", Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "x", Workspace: workspace, Prompt: "p", Sources: []SourceCopy{erp, api}}
	if res, err := w.Execute(context.Background(), r); err != nil || res.Report.Verdict != "passed" {
		t.Fatal(res, err)
	}
	if list != "S\terp\r\nS\tapi\r\n" || len(parts) != 2*workspaceParts {
		t.Fatalf("list %q, parts %v", list, parts)
	}
	if log, _ := os.ReadFile(filepath.Join(w.Root, "runs", "r1", "run.log")); !strings.Contains(string(log), `[Praxis] Fontes de consulta na VM (C:\w\fontes): erp enviada (1 arquivos`) {
		t.Fatalf("run.log: %s", log)
	}
	if _, err := os.Stat(filepath.Join(w.Root, "runs", "r1", "vm")); !os.IsNotExist(err) {
		t.Fatal("the share of the run survived it, with the parts")
	}
	if inventory(erp.Dir) != before {
		t.Fatal("the shared copy changed")
	}
	// The next stage boots another VM: everything goes again.
	r.Run.ID = "r2"
	if _, err := w.Execute(context.Background(), r); err != nil || list != "S\terp\r\nS\tapi\r\n" {
		t.Fatal(list, err)
	}
	// A source the guest could not put in place fails the stage, naming it.
	mode = "fail"
	r.Run.ID = "r3"
	if _, err := w.Execute(context.Background(), r); err == nil || !strings.Contains(err.Error(), "fonte de consulta api não foi entregue na VM") || !strings.Contains(err.Error(), "disco cheio") {
		t.Fatal(err)
	}
	// A gate receives no source.
	mode, list, parts = "gate", "none", nil
	gates := filepath.Join(w.Root, "runs", "r4", "gates")
	os.MkdirAll(gates, 0700)
	if res, err := w.Check(context.Background(), d, gates, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 60}, nil); err != nil || !res.Passed {
		t.Fatal(res, err)
	}
	if list != "" || len(parts) != 0 {
		t.Fatal("gate received sources", list, parts)
	}
}

// A kept VM receives each source once: the next jobs keep it while its key is the same; a new
// commit replaces the folder of the source whole; an included source is sent, a source the demand
// no longer has is removed; a source the job changed is sent again; a new VM receives everything.
// A gate keeps the sources of the VM and checks them. Nothing of the sources reaches the workspace.
func TestKeptVMReceivesEachSourceOnce(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	erp1 := sourceCopy(t, "erp", "c1", map[string]string{"regras/imposto.pas": "v1", "só na v1.txt": "x"})
	erp2 := sourceCopy(t, "erp", "c2", map[string]string{"regras/imposto.pas": "v2"})
	api := sourceCopy(t, "api", "a1", map[string]string{"contrato.json": "{}"})
	chat := sourceCopy(t, "chat", "h1", map[string]string{"mensagens/olá.txt": "oi"})
	if gitops.SourceKey(erp1.DemandSource) == gitops.SourceKey(erp2.DemandSource) {
		t.Fatal("same key for two commits")
	}
	report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[{"criterion":"c","action":"a","result":"r","artifact":""}],"tests":[{"name":"t","command":"c","status":"passed"}]}`
	n := 0
	stage := func(sources []SourceCopy, act func(vm, ws string)) (Result, error) {
		t.Helper()
		n++
		k.act = func(vm, job, ws string) int {
			if act != nil {
				act(vm, ws)
			}
			os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(report), 0644)
			return 0
		}
		req := Request{Demand: d, Run: core.Run{ID: fmt.Sprintf("r%d", n), Stage: core.Testing}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "x", Prompt: "p", Workspace: k.snapshot(d), Sources: sources}
		res, err := k.Execute(context.Background(), req)
		for _, f := range []string{"regras/imposto.pas", "contrato.json", "fontes", "erp"} {
			if _, e := os.Stat(filepath.Join(req.Workspace, filepath.FromSlash(f))); e == nil {
				t.Errorf("%s reached the workspace", f)
			}
		}
		return res, err
	}
	must := func(res Result, err error) {
		t.Helper()
		if err != nil || res.Report.Verdict != "passed" {
			t.Fatal(res, err)
		}
	}
	jobs := func() string {
		k.mu.Lock()
		defer k.mu.Unlock()
		var all []string
		for _, vm := range k.boots {
			all = append(all, strings.Join(k.sourceJobs[vm], "|"))
		}
		return strings.Join(all, " // ")
	}
	folder := func(slug string) string {
		k.mu.Lock()
		defer k.mu.Unlock()
		return filepath.Join(k.fontes[k.boots[len(k.boots)-1]], slug)
	}
	// First stage: a new VM receives both.
	must(stage([]SourceCopy{erp1, api}, nil))
	// A gate keeps them and sends nothing; the next stage, same commits, receives nothing.
	k.check(d, k.snapshot(d))
	must(stage([]SourceCopy{erp1, api}, nil))
	if got := jobs(); got != "api erp||" {
		t.Fatal(got)
	}
	if log, _ := os.ReadFile(filepath.Join(k.Root, "runs", "r2", "run.log")); !strings.Contains(string(log), "erp já estava na VM, no mesmo commit; api já estava na VM") {
		t.Fatalf("run.log: %s", log)
	}
	// "Atualizar fontes": erp at a new commit replaces its folder whole.
	must(stage([]SourceCopy{erp2, api}, nil))
	if got := jobs(); got != "api erp|||erp" {
		t.Fatal(got)
	}
	if b, _ := os.ReadFile(filepath.Join(folder("erp"), "regras", "imposto.pas")); string(b) != "v2" {
		t.Fatalf("erp in the VM: %q", b)
	}
	if _, err := os.Stat(filepath.Join(folder("erp"), "só na v1.txt")); err == nil {
		t.Fatal("file of the old commit mixed with the new one")
	}
	// "Incluir fonte" and a source the demand no longer has: chat goes, api leaves the VM.
	must(stage([]SourceCopy{erp2, chat}, nil))
	if got := jobs(); got != "api erp|||erp|chat" {
		t.Fatal(got)
	}
	if _, err := os.Stat(folder("api")); err == nil {
		t.Fatal("removed source still in the VM")
	}
	// The stage writes in a source: it does not come back, and the next job sends the source again.
	must(stage([]SourceCopy{erp2, chat}, func(vm, ws string) {
		os.WriteFile(filepath.Join(folder("erp"), "regras", "imposto.pas"), []byte("alterado pelo agente"), 0644)
	}))
	must(stage([]SourceCopy{erp2, chat}, nil))
	if got := jobs(); got != "api erp|||erp|chat||erp" {
		t.Fatal(got)
	}
	if b, _ := os.ReadFile(filepath.Join(folder("erp"), "regras", "imposto.pas")); string(b) != "v2" {
		t.Fatalf("changed source not put back: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(erp2.Dir, "regras", "imposto.pas")); string(b) != "v2" {
		t.Fatal("the shared copy changed")
	}
	// A stage without sources takes them out of the VM.
	must(stage(nil, nil))
	if entries, _ := os.ReadDir(filepath.Dir(folder("erp"))); len(entries) != 0 || !strings.HasSuffix(jobs(), "||erp|") {
		t.Fatal(entries, jobs())
	}
	// The VM of the demand goes: the new one receives everything.
	k.Release(d.ID)
	must(stage([]SourceCopy{erp2, chat}, nil))
	if len(k.boots) != 2 || !strings.HasSuffix(jobs(), " // chat erp") {
		t.Fatal(k.boots, jobs())
	}
}

// A kept VM that cannot take a source again gives the stage to a new VM, which receives everything;
// on a new VM the same failure is the error of the stage, naming the source.
func TestKeptVMThatCannotTakeASourceGivesItsJobToANewOne(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	erp1 := sourceCopy(t, "erp", "c1", map[string]string{"a.pas": "1"})
	erp2 := sourceCopy(t, "erp", "c2", map[string]string{"a.pas": "2"})
	report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[{"criterion":"c","action":"a","result":"r","artifact":""}],"tests":[{"name":"t","command":"c","status":"passed"}]}`
	k.act = func(_, job, _ string) int {
		os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(report), 0644)
		return 0
	}
	n := 0
	stage := func(s SourceCopy) (string, error) {
		n++
		req := Request{Demand: d, Run: core.Run{ID: fmt.Sprintf("r%d", n), Stage: core.Testing}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "x", Prompt: "p", Workspace: k.snapshot(d), Sources: []SourceCopy{s}}
		_, err := k.Execute(context.Background(), req)
		log, _ := os.ReadFile(filepath.Join(k.Root, "runs", req.Run.ID, "run.log"))
		return string(log), err
	}
	if _, err := stage(erp1); err != nil {
		t.Fatal(err)
	}
	first := k.boots[0]
	k.failSource = func(vm, slug string) bool { return vm == first }
	log, err := stage(erp2)
	if err != nil || len(k.boots) != 2 || !strings.Contains(log, "não recebeu as fontes de consulta; a etapa recomeça numa VM nova") {
		t.Fatal(k.boots, err, log)
	}
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.dropped[first] })
	if got := k.sourceJobs[k.boots[1]]; len(got) != 1 || got[0] != "erp" {
		t.Fatal(got)
	}
	// A new VM that fails the same way: the stage fails, with the source in the error.
	k.Release(d.ID)
	k.failSource = func(string, string) bool { return true }
	_, err = stage(erp2)
	if err == nil || !strings.Contains(err.Error(), "fonte de consulta erp não foi entregue na VM") || len(k.boots) != 3 {
		t.Fatal(k.boots, err)
	}
	// The VM that failed is not trusted with anything.
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return k.dropped[k.boots[2]] })
	// The recovery after a restart leaves no part of a source in the shares.
	k.failSource = nil
	if _, err := stage(erp2); err != nil {
		t.Fatal(err)
	}
	left := func() (found []string) {
		filepath.WalkDir(k.Root, func(p string, e fs.DirEntry, err error) error {
			if err == nil && strings.HasPrefix(e.Name(), "fonte") {
				found = append(found, p)
			}
			return nil
		})
		return found
	}
	if found := left(); len(found) != 0 {
		t.Fatal("parts of a source left in a share:", found)
	}
	// The VM of the demand waits for its next job; the recovery after a restart removes its share.
	if err := k.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(k.Root, "pool")); !os.IsNotExist(err) || len(left()) != 0 {
		t.Fatal("shares survived the recovery")
	}
}

// buildCopy is a source of compilation at path, as the engine delivers it.
func buildCopy(t *testing.T, slug, commit, path string, files map[string]string) SourceCopy {
	t.Helper()
	s := sourceCopy(t, slug, commit, files)
	s.Use, s.Path = core.SourceBuild, path
	return s
}

// Phase 4, a VM per job: a source of compilation goes to its folder under C:\w (the third field of
// the list) in the stage and also in the gate, which receives none of consultation; a path the
// registration would refuse is refused at the delivery, before any VM boots.
func TestWindowsBuildSourceReachesStageAndGate(t *testing.T) {
	erp := sourceCopy(t, "erp", "c1", map[string]string{"regras/imposto.pas": "unit Imposto;"})
	lib := buildCopy(t, "lib", "l1", "../lib-comum", map[string]string{"src/Comum.pas": "unit Comum;"})
	var list string
	var parts []string
	mode := "stage"
	w, _, _ := fakeVM(t, func(s Share, out io.Writer) error {
		b, _ := os.ReadFile(filepath.Join(s.Root, sourcesList))
		list = string(b)
		parts, _ = filepath.Glob(filepath.Join(s.Root, "fonte.*.tar"))
		if mode == "fail" {
			os.WriteFile(filepath.Join(s.Root, sourcesFailed), []byte("lib"), 0600)
			io.WriteString(out, "Falha ao preparar a fonte de consulta lib na VM: pasta em uso ou protegida: C:\\w\\lib-comum\n")
			return &exitError{sourcesExit}
		}
		if mode == "gate" {
			return nil
		}
		report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[],"tests":[]}`
		return os.WriteFile(filepath.Join(s.Mounts["output"], "report.json"), []byte(report), 0644)
	})
	launches := 0
	launch := w.Launch
	w.Launch = func(ctx context.Context, name, image string, share Share) (Guest, func(), error) {
		launches++
		return launch(ctx, name, image, share)
	}
	workspace := filepath.Join(w.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	d := windowsDemand()
	r := Request{Demand: d, Run: core.Run{ID: "r1", Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "x", Workspace: workspace, Prompt: "p", Sources: []SourceCopy{erp, lib}}
	if res, err := w.Execute(context.Background(), r); err != nil || res.Report.Verdict != "passed" {
		t.Fatal(res, err)
	}
	if list != "S\terp\r\nS\tlib\tlib-comum\r\n" || len(parts) != 2*workspaceParts {
		t.Fatalf("list %q, parts %v", list, parts)
	}
	if log, _ := os.ReadFile(filepath.Join(w.Root, "runs", "r1", "run.log")); !strings.Contains(string(log), `lib enviada para C:\w\lib-comum (1 arquivos`) {
		t.Fatalf("run.log: %s", log)
	}
	// The gate receives the source of compilation, at the same folder, and nothing else.
	mode = "gate"
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	ctx := WithBuildSources(context.Background(), r.Sources)
	res, err := w.Check(ctx, d, gates, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 60}, nil)
	if err != nil || !res.Passed || list != "S\tlib\tlib-comum\r\n" || len(parts) != workspaceParts || !strings.Contains(res.Output, `lib enviada para C:\w\lib-comum`) {
		t.Fatal(res, err, list, parts)
	}
	// The guest could not put it in place: the gate fails naming it.
	mode = "fail"
	if res, err := w.Check(ctx, d, gates, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 60}, nil); err == nil || res.Passed || !strings.Contains(err.Error(), "fonte de consulta lib não foi entregue na VM") {
		t.Fatal(res, err)
	}
	// A path refused at the delivery: nothing boots.
	before := launches
	for _, bad := range []string{"../fontes", "../workspace/lib", "../../lib", `C:\lib`} {
		wrong := lib
		wrong.Path = bad
		r.Run.ID = "r9"
		if _, err := w.Execute(context.Background(), Request{Demand: d, Run: core.Run{ID: "r9", Stage: core.Testing}, Agent: r.Agent, Credential: "x", Workspace: workspace, Prompt: "p", Sources: []SourceCopy{wrong}}); err == nil || !strings.Contains(err.Error(), "na entrega") {
			t.Fatal(bad, err)
		}
		if _, err := w.Check(WithBuildSources(context.Background(), []SourceCopy{wrong}), d, gates, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 60}, nil); err == nil || !strings.Contains(err.Error(), "na entrega") {
			t.Fatal(bad, err)
		}
	}
	two := buildCopy(t, "lib2", "l1", "../LIB-comum/x", nil)
	if _, err := w.Check(WithBuildSources(context.Background(), []SourceCopy{lib, two}), d, gates, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 60}, nil); err == nil || !strings.Contains(err.Error(), "uma dentro da outra") {
		t.Fatal(err)
	}
	if launches != before {
		t.Fatal("a VM booted for a refused path")
	}
}

// The gates of a round share a VM: the source of compilation goes once, before the first gate,
// and a failure to put it in place loses the session (the gates are then run one VM each).
func TestGateSessionReceivesBuildSourceOnce(t *testing.T) {
	lib := buildCopy(t, "lib", "l1", "../libs/comum", map[string]string{"Comum.pas": "unit Comum;"})
	erp := sourceCopy(t, "erp", "c1", map[string]string{"a.pas": "a"})
	guest := &loopGuest{t: t, codes: map[int]string{1: "0", 2: "0"}}
	launches, lists := 0, []string{}
	w := &WinVM{Root: t.TempDir(), Instance: "test", Channel: ChannelSession}
	w.Launch = func(_ context.Context, name, image string, share Share) (Guest, func(), error) {
		launches++
		guest.share = share
		b, _ := os.ReadFile(filepath.Join(share.Root, sourcesList))
		parts, _ := filepath.Glob(filepath.Join(share.Root, "fonte.lib.*.tar"))
		lists = append(lists, fmt.Sprintf("%s|%d", b, len(parts)))
		return guest, func() {}, nil
	}
	workspace := filepath.Join(t.TempDir(), "gates")
	put(t, workspace, "src/unit.pas", "unit U;")
	demand := windowsDemand()
	demand.Product.Checks = []core.Check{{Name: "Compilar", Command: "build.cmd", TimeoutSeconds: 30}, {Name: "Testes", Command: "test.cmd", TimeoutSeconds: 30}}
	ctx := WithBuildSources(context.Background(), []SourceCopy{erp, lib})
	session, err := w.OpenGates(ctx, demand, workspace)
	if err != nil || session == nil {
		t.Fatal(session, err)
	}
	for _, c := range demand.Product.Checks {
		if res, err := session.Check(ctx, c, nil); err != nil || !res.Passed {
			t.Fatal(res, err)
		}
	}
	session.Close()
	if launches != 1 || strings.Join(lists, " ") != "S\tlib\tlibs\\comum\r\n|"+strconv.Itoa(workspaceParts) {
		t.Fatal(launches, lists)
	}
}

// Phase 4, a kept VM: a source of compilation goes once to its folder under C:\w and stays while
// its key and its path are the same, for stages and gates alike; a gate on a VM that does not have
// it sends it (and only it); a gate that changes it makes the next job send it again; a new path
// moves it (the old folder goes); a job without it removes its folder. Nothing of it reaches the
// workspace.
func TestKeptVMReceivesBuildSourceOnce(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	erp := sourceCopy(t, "erp", "c1", map[string]string{"regras/imposto.pas": "v1"})
	lib := buildCopy(t, "lib", "l1", "../lib-comum", map[string]string{"src/Comum.pas": "unit Comum;"})
	moved := lib
	moved.Path = "../libs/comum"
	report := `{"verdict":"passed","summary":"ok","plan":["p"],"assumptions":[],"findings":[],"evidence":[{"criterion":"c","action":"a","result":"r","artifact":""}],"tests":[{"name":"t","command":"c","status":"passed"}]}`
	n := 0
	var touch func(vm string)
	k.act = func(vm, job, ws string) int {
		if touch != nil {
			touch(vm)
			touch = nil
		}
		os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(report), 0644)
		return 0
	}
	noLeak := func(ws string) {
		t.Helper()
		for _, f := range []string{"src/Comum.pas", "Comum.pas", "lib-comum", "regras"} {
			if _, e := os.Stat(filepath.Join(ws, filepath.FromSlash(f))); e == nil {
				t.Errorf("%s reached the workspace", f)
			}
		}
	}
	stage := func(sources ...SourceCopy) {
		t.Helper()
		n++
		req := Request{Demand: d, Run: core.Run{ID: fmt.Sprintf("r%d", n), Stage: core.Testing}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "x", Prompt: "p", Workspace: k.snapshot(d), Sources: sources}
		if res, err := k.Execute(context.Background(), req); err != nil || res.Report.Verdict != "passed" {
			t.Fatal(res, err)
		}
		noLeak(req.Workspace)
	}
	gate := func(sources ...SourceCopy) string {
		t.Helper()
		ws := k.snapshot(d)
		res, err := k.Check(WithBuildSources(context.Background(), sources), d, ws, core.Check{Name: "build", Command: "msbuild", TimeoutSeconds: 30}, nil)
		if err != nil || !res.Passed {
			t.Fatal(res.Output, err)
		}
		noLeak(ws)
		return res.Output
	}
	jobs := func() string {
		k.mu.Lock()
		defer k.mu.Unlock()
		var all []string
		for _, vm := range k.boots {
			all = append(all, strings.Join(k.sourceJobs[vm], "|"))
		}
		return strings.Join(all, " // ")
	}
	guestDir := func(rel string) string {
		k.mu.Lock()
		defer k.mu.Unlock()
		return filepath.Join(filepath.Dir(k.fontes[k.boots[len(k.boots)-1]]), filepath.FromSlash(rel))
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(guestDir(rel))
		return string(b)
	}
	// The stage receives both, each where it belongs.
	stage(erp, lib)
	if read("lib-comum/src/Comum.pas") != "unit Comum;" || read("fontes/erp/regras/imposto.pas") != "v1" {
		t.Fatal("sources not in place")
	}
	if _, err := os.Stat(guestDir("fontes/lib")); err == nil {
		t.Fatal("source of compilation also in C:\\w\\fontes")
	}
	// The gate keeps both: nothing is sent, and it says so.
	if out := gate(erp, lib); !strings.Contains(out, "lib já estava na VM, no mesmo commit") {
		t.Fatal(out)
	}
	if got := jobs(); got != "erp lib|" {
		t.Fatal(got)
	}
	// A new VM: the gate sends only the source of compilation.
	k.Release(d.ID)
	gate(erp, lib)
	if got := jobs(); !strings.HasSuffix(got, " // lib") || read("lib-comum/src/Comum.pas") != "unit Comum;" {
		t.Fatal(got)
	}
	if _, err := os.Stat(guestDir("fontes/erp")); err == nil {
		t.Fatal("gate received a source of consultation")
	}
	// The next stage sends erp and keeps lib; the next gate changes lib, so the stage after it
	// receives lib again, as in the commit.
	stage(erp, lib)
	touch = func(vm string) { os.WriteFile(guestDir("lib-comum/src/Comum.pas"), []byte("alterado"), 0644) }
	gate(erp, lib)
	stage(erp, lib)
	if got := jobs(); !strings.HasSuffix(got, " // lib|erp||lib") || read("lib-comum/src/Comum.pas") != "unit Comum;" {
		t.Fatal(got, read("lib-comum/src/Comum.pas"))
	}
	// A new path moves it: the old folder goes.
	stage(erp, moved)
	if got := jobs(); !strings.HasSuffix(got, "|lib") || read("libs/comum/src/Comum.pas") != "unit Comum;" {
		t.Fatal(got)
	}
	if _, err := os.Stat(guestDir("lib-comum")); err == nil {
		t.Fatal("old folder of the source of compilation left in the VM")
	}
	// A job without it removes its folder.
	stage(erp)
	if _, err := os.Stat(guestDir("libs/comum")); err == nil {
		t.Fatal("source of compilation left in the VM")
	}
	if b, _ := os.ReadFile(filepath.Join(lib.Dir, "src", "Comum.pas")); string(b) != "unit Comum;" {
		t.Fatal("the shared copy changed")
	}
}
