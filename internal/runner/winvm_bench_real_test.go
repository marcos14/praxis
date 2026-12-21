package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// The bench of a demand across the swap of its VM (decision 91), in real Windows VMs, with the fake
// harness in the guest (no account is used). At most two VMs at a time, of an instance of the test,
// removed by name at the end.

// benchVM is a kept VM executor of the test, with at most two VMs.
func benchVM(t *testing.T) (*WinVM, string) {
	t.Helper()
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs an image with the session agent")
	}
	w, root := realVM(t)
	w.Channel, w.Reuse, w.MaxVMs = ChannelSession, true, 2
	t.Cleanup(func() { removeMine(t, w) })
	return w, root
}

// removeMine removes the containers of the VMs of this test, by name, and checks none is left.
func removeMine(t *testing.T, w *WinVM) {
	prefix := "praxis-" + w.Instance + "-"
	names := func() []string {
		out, _ := exec.Command("docker", "ps", "-a", "--format", "{{.Names}}").Output()
		var mine []string
		for _, name := range strings.Fields(string(out)) {
			if strings.HasPrefix(name, prefix) {
				mine = append(mine, name)
			}
		}
		return mine
	}
	// A container the pool is stopping may take a while to go.
	for i := 0; i < 30 && len(names()) > 0; i++ {
		for _, name := range names() {
			exec.Command("docker", "rm", "-f", name).Run()
		}
		time.Sleep(2 * time.Second)
	}
	if left := names(); len(left) > 0 {
		t.Errorf("VMs of the test left: %v", left)
	}
}

// waitGone waits for the VMs of the test the pool dropped to be removed, so a new one never makes
// three.
func waitGone(t *testing.T, w *WinVM, keep int) {
	t.Helper()
	prefix := "praxis-" + w.Instance + "-"
	for i := 0; i < 120; i++ {
		out, _ := exec.Command("docker", "ps", "-a", "--format", "{{.Names}}").Output()
		n := 0
		for _, name := range strings.Fields(string(out)) {
			if strings.HasPrefix(name, prefix) {
				n++
			}
		}
		if n <= keep {
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("the VM released did not go")
}

const fakeClaudeShim = "@ECHO off\r\nSET dp0=%~dp0\r\nnode \"%dp0%\\fake.mjs\" %*\r\n"

// benchRepo is the product of the test: versioned sources, the fake harness in ferramentas (a
// claude command the adapter finds first in the PATH of the job), the scripts of the gates and the
// ignore rules of build output.
func benchRepo(t *testing.T, sources int) (core.Demand, string) {
	t.Helper()
	repo := t.TempDir()
	put := func(name, body string) {
		p := filepath.Join(repo, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0755)
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put(".gitignore", "out/\n*.dcu\n")
	for i := 0; i < sources; i++ {
		put(fmt.Sprintf("src/u%03d.pas", i), fmt.Sprintf("unit u%03d;\r\ninterface\r\nimplementation\r\nend.\r\n", i))
	}
	fake, err := os.ReadFile(filepath.Join("testdata", "fake-harness.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	fixture, _ := os.ReadFile(filepath.Join("testdata", "claude-stream.jsonl"))
	put("ferramentas/fake.mjs", string(fake))
	put("ferramentas/claude.cmd", fakeClaudeShim)
	put("ferramentas/claude-stream.jsonl", string(fixture))
	put("gera.ps1", generateScript)
	put("confere.ps1", verifyScript)
	put("perfil.ps1", profileScript)
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "base")
	sha := git("rev-parse", "HEAD")
	d := core.Demand{ID: "bancada-" + core.ID()[:8], Workspace: repo, BaseSHA: sha, CandidateSHA: sha, Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE"),
		SetupCommand: "set \"PATH=C:\\w\\workspace\\ferramentas;%PATH%\"\r\nset \"PRAXIS_FAKE_FIXTURE=C:\\w\\workspace\\ferramentas\\claude-stream.jsonl\"\r\nexit /b 0"}}
	return d, repo
}

// generateScript is the "build" of the test: n files of 2 MB of random bytes as ignored output, and
// the time the VM gives a versioned source.
const generateScript = `param([int]$n = 250)
$out = 'C:\w\workspace\out\bin'
New-Item -ItemType Directory -Force -Path $out | Out-Null
$r = New-Object Random 7
$b = New-Object byte[] (2MB)
$clock = [Diagnostics.Stopwatch]::StartNew()
for ($i = 0; $i -lt $n; $i++) { $r.NextBytes($b); [IO.File]::WriteAllBytes((Join-Path $out ('u' + $i + '.dcu')), $b) }
'GERADO=' + $n + ' em ' + $clock.ElapsedMilliseconds + ' ms'
$epoch = New-Object DateTime 1970, 1, 1, 0, 0, 0, ([DateTimeKind]::Utc)
'FONTE=' + [long][Math]::Floor(((Get-Item 'C:\w\workspace\src\u001.pas').LastWriteTimeUtc - $epoch).TotalSeconds)
`

// verifyScript tells what the workspace of a new VM holds.
const verifyScript = `$out = 'C:\w\workspace\out\bin'
$files = @(Get-ChildItem -LiteralPath $out -File -ErrorAction SilentlyContinue)
'SAIDA=' + $files.Count + ' ' + ($files | Measure-Object -Property Length -Sum).Sum
if (Test-Path -LiteralPath (Join-Path $out 'u7.dcu')) { 'HASH=' + (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $out 'u7.dcu')).Hash.ToLower() }
$epoch = New-Object DateTime 1970, 1, 1, 0, 0, 0, ([DateTimeKind]::Utc)
'FONTE=' + [long][Math]::Floor(((Get-Item 'C:\w\workspace\src\u001.pas').LastWriteTimeUtc - $epoch).TotalSeconds)
'CONTEUDO=' + (Get-Content -LiteralPath 'C:\w\workspace\src\u001.pas' -TotalCount 1)
foreach ($name in @('aux.dcu', 'link.dcu', 'nota.txt')) { if (Test-Path -LiteralPath (Join-Path 'C:\w\workspace' $name)) { 'PRESENTE=' + $name } }
`

// profileScript is the build of a project that reaches its output through a junction (saida ->
// saida-perfis\padrao) and refuses a real folder where the junction goes, when the output of the
// profile is already there: n files of 64 KB written through the junction.
const profileScript = `param([int]$n = 20)
$ws = 'C:\w\workspace'
$link = Join-Path $ws 'saida'
$target = Join-Path (Join-Path $ws 'saida-perfis') 'padrao'
$item = Get-Item -LiteralPath $link -Force -ErrorAction SilentlyContinue
if (-not $item) { 'ANTES=ausente' } elseif ($item.LinkType -eq 'Junction') { 'ANTES=juncao' } else { 'ANTES=pasta' }
if ($item -and $item.LinkType -ne 'Junction' -and (Test-Path -LiteralPath $target)) { 'ERRO=pasta real onde o projeto guarda a juncao'; exit 1 }
if (-not (Test-Path -LiteralPath $target)) { New-Item -ItemType Directory -Force -Path $target | Out-Null }
'JA=' + @(Get-ChildItem -LiteralPath $target -File -Filter '*.dcu').Count
if (-not $item) { New-Item -ItemType Junction -Path $link -Target $target | Out-Null }
$b = New-Object byte[] (64KB)
$r = New-Object Random 7
for ($i = 0; $i -lt $n; $i++) { $r.NextBytes($b); [IO.File]::WriteAllBytes((Join-Path $link ('p' + $i + '.dcu')), $b) }
'PELA_JUNCAO=' + @(Get-ChildItem -LiteralPath $link -File -Filter '*.dcu').Count
`

// benchSnapshot is what the engine does before a job: the times of the VM of the demand or, when it
// has none, of the bench, and the build output ignored.
func benchSnapshot(t *testing.T, w *WinVM, d core.Demand, dest string) string {
	t.Helper()
	stamps := w.Stamps(d.ID)
	if stamps == nil {
		if raw, err := os.ReadFile(filepath.Join(VMBenchDir(w.Root, d.ID), VMBenchStamps)); err == nil {
			json.Unmarshal(raw, &stamps)
		}
	}
	if _, err := gitops.Snapshot(context.Background(), d.Workspace, d.BaseSHA, d.CandidateSHA, dest, stamps); err != nil {
		t.Fatal(err)
	}
	if err := gitops.Exclude(dest, append([]string{core.EvidenceDir + "/"}, gitops.WindowsBuildOutput...)); err != nil {
		t.Fatal(err)
	}
	return dest
}

// benchStage runs a stage with the fake harness in the guest.
func benchStage(t *testing.T, w *WinVM, root string, d core.Demand, id, session, mode string) Result {
	t.Helper()
	ctx := WithVMBench(context.Background())
	r := Request{Demand: d, Run: core.Run{ID: id, Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "api_key"}, Credential: "sk-fixture-not-a-key", Workspace: benchSnapshot(t, w, d, filepath.Join(root, "runs", id, "workspace")),
		Prompt: "Etapa do teste.", Session: session, SessionMode: mode, PromptFull: "Etapa do teste, prompt completo."}
	start := time.Now()
	res, err := w.Execute(ctx, r)
	log, _ := os.ReadFile(filepath.Join(root, "runs", id, "run.log"))
	t.Logf("%s (%s): %v %+v\n%s", id, time.Since(start).Round(time.Second), err, res.VMBench, log)
	if strings.Contains(string(log), "recomeça numa VM nova") || strings.Contains(string(log), "Falha ao") {
		t.Fatal(id + ": the job did not run as a job of the kept VM")
	}
	return res
}

func benchGate(t *testing.T, w *WinVM, root string, d core.Demand, id, command string) (string, time.Duration) {
	t.Helper()
	start := time.Now()
	res, err := w.Check(WithVMBench(context.Background()), d, benchSnapshot(t, w, d, filepath.Join(root, "runs", id, "gates")), core.Check{Name: id, Kind: "build", TimeoutSeconds: 1800, Command: command}, nil)
	took := time.Since(start)
	t.Logf("%s (%s): %v\n%s", id, took.Round(time.Second), err, res.Output)
	if err != nil || !res.Passed {
		t.Fatal(id + ": gate failed")
	}
	return res.Output, took
}

func field(t *testing.T, output, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^` + name + `=(.*?)\r?$`).FindStringSubmatch(output)
	if m == nil {
		t.Fatalf("%s not in the output", name)
	}
	return m[1]
}

// The bench of the demand survives the swap of the VM: the build output of the first VM (about
// 500 MB) reaches the new one with its content and times, and the versioned files with the times
// the first VM had; the bench never brings a file of the commit, a link or a name Windows refuses,
// and the job does not fail for them. Measures the seed.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=/srv/praxis/imagens PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run TestWindowsVMBenchSurvivesSwap -count=1 -timeout 60m
func TestWindowsVMBenchSurvivesSwap(t *testing.T) {
	w, root := benchVM(t)
	n := 250
	if v, err := strconv.Atoi(os.Getenv("PRAXIS_VM_TEST_BENCH_FILES")); err == nil && v > 0 {
		n = v
	}
	d, _ := benchRepo(t, 200)
	defer w.Release(d.ID)
	bench := VMBenchDir(root, d.ID)
	os.MkdirAll(bench, 0700)
	// The stage gives the versioned files their blobs (the times of the VM go to stamps.json); the
	// gate builds.
	benchStage(t, w, root, d, "etapa-1", "", "")
	out, built := benchGate(t, w, root, d, "compila", "powershell -NoProfile -ExecutionPolicy Bypass -File gera.ps1 -n "+strconv.Itoa(n))
	before := field(t, out, "FONTE")
	work := filepath.Join(bench, vmBenchWork)
	var count int
	var size int64
	filepath.Walk(work, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			count++
			size += info.Size()
		}
		return nil
	})
	if count != n || size != int64(n)<<21 {
		t.Fatalf("bench after the build: %d files, %d bytes", count, size)
	}
	b, _ := os.ReadFile(filepath.Join(work, "out", "bin", "u7.dcu"))
	sum := sha256.Sum256(b)
	var stamps map[string]gitops.Stamp
	raw, _ := os.ReadFile(filepath.Join(bench, VMBenchStamps))
	if json.Unmarshal(raw, &stamps); stamps["src/u001.pas"].Blob == "" || strconv.FormatInt(stamps["src/u001.pas"].Unix, 10) != before {
		t.Fatalf("stamps of the VM: %v, the VM said %s", stamps["src/u001.pas"], before)
	}
	// What the new VM must not receive.
	outside := filepath.Join(t.TempDir(), "fora.dcu")
	os.WriteFile(outside, []byte("fora"), 0644)
	for name, body := range map[string]string{"src/u001.pas": "unit falsa;", "aux.dcu": "reservado", "nome:invalido.dcu": "x", "nota.txt": "nao ignorado", "out/" + strings.Repeat("x", 250) + ".dcu": "longo"} {
		p := filepath.Join(work, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0755)
		os.WriteFile(p, []byte(body), 0644)
	}
	os.Symlink(outside, filepath.Join(work, "link.dcu"))

	// The VM is replaced.
	w.Release(d.ID)
	waitGone(t, w, 0)
	out, seeded := benchGate(t, w, root, d, "confere", "powershell -NoProfile -ExecutionPolicy Bypass -File confere.ps1")
	if got := field(t, out, "SAIDA"); got != fmt.Sprintf("%d %d", n, int64(n)<<21) {
		t.Fatal("output in the new VM:", got)
	}
	if got := field(t, out, "HASH"); got != hex.EncodeToString(sum[:]) {
		t.Fatal("content of the output in the new VM:", got)
	}
	if got := field(t, out, "FONTE"); got != before {
		t.Fatalf("the versioned file lost the time of the VM before: %s, was %s", got, before)
	}
	if got := field(t, out, "CONTEUDO"); got != "unit u001;" {
		t.Fatal("a versioned file came from the bench:", got)
	}
	if strings.Contains(out, "PRESENTE=") {
		t.Fatal("the new VM received what it must not")
	}
	mustContain(t, "confere", out, "restaurada na VM nova", "deixou 4 arquivo(s) fora da VM nova", "aux.dcu", "link ou arquivo especial")
	pack := regexp.MustCompile(`empacotados em ([^)]+)\)`).FindStringSubmatch(out)
	extract := regexp.MustCompile(`(?m)restaurada na VM nova em (\S+)\.\r?$`).FindStringSubmatch(out)
	last := func(m []string) string {
		if len(m) < 2 {
			return "?"
		}
		return m[len(m)-1]
	}
	t.Logf("MEDIDA: %d arquivos, %d MB; gate que gerou %s; empacotar %s; extrair na VM %s; gate na VM nova com a semente %s", n, (int64(n)<<21)>>20, built.Round(time.Second), last(pack), last(extract), seeded.Round(time.Second))
	if m, _ := os.ReadFile(filepath.Join(bench, vmBenchMirror)); !strings.HasPrefix(string(m), "praxis-"+w.Instance+"-vm-pool-") {
		t.Fatalf("the bench does not follow the new VM: %q", m)
	}
	if b, _ := os.ReadFile(outside); string(b) != "fora" {
		t.Fatal("the link was followed")
	}
}

// The delivery of a real VM does not go into a junction (decision 108): the build output a project
// reaches through one reaches the bench once, where it really is, and the new VM receives it there,
// with no real folder where the project keeps its junction, so its build runs (before, the bench
// gave the new VM both folders and the build of the project refused them).
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=/srv/praxis/imagens PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run TestWindowsVMBenchDoesNotFollowAJunction -count=1 -timeout 60m
func TestWindowsVMBenchDoesNotFollowAJunction(t *testing.T) {
	w, root := benchVM(t)
	d, _ := benchRepo(t, 20)
	defer w.Release(d.ID)
	bench := VMBenchDir(root, d.ID)
	os.MkdirAll(bench, 0700)
	work := filepath.Join(bench, vmBenchWork)
	const build = "powershell -NoProfile -ExecutionPolicy Bypass -File perfil.ps1 -n "
	held := func(when string) {
		t.Helper()
		var names []string
		filepath.Walk(work, func(p string, info os.FileInfo, err error) error {
			if err == nil && info.Mode().IsRegular() {
				rel, _ := filepath.Rel(work, p)
				names = append(names, filepath.ToSlash(rel))
			}
			return nil
		})
		if len(names) != 20 {
			t.Fatalf("%s: the bench holds %d files: %v", when, len(names), names)
		}
		for _, name := range names {
			if !strings.HasPrefix(name, "saida-perfis/padrao/") {
				t.Fatalf("%s: the bench holds %s", when, name)
			}
		}
		if _, err := os.Lstat(filepath.Join(work, "saida")); err == nil {
			t.Fatalf("%s: the bench holds what is behind the junction as a real folder", when)
		}
		if !benchCurrent(bench) {
			t.Fatalf("%s: the bench has no format", when)
		}
	}
	benchStage(t, w, root, d, "etapa-1", "", "")
	out, _ := benchGate(t, w, root, d, "compila", build+"20")
	if field(t, out, "ANTES") != "ausente" || field(t, out, "PELA_JUNCAO") != "20" {
		t.Fatal("the build of the first VM:", out)
	}
	held("after the build")
	// The same VM, with the junction in place: nothing comes through it.
	out, _ = benchGate(t, w, root, d, "compila-2", build+"0")
	if field(t, out, "ANTES") != "juncao" || field(t, out, "JA") != "20" {
		t.Fatal("the second build of the first VM:", out)
	}
	held("after the second build")

	// The VM is replaced: the output is where it really is, and the build makes its junction again.
	w.Release(d.ID)
	waitGone(t, w, 0)
	out, _ = benchGate(t, w, root, d, "confere", build+"0")
	if field(t, out, "ANTES") != "ausente" || field(t, out, "JA") != "20" || field(t, out, "PELA_JUNCAO") != "20" {
		t.Fatal("the build of the new VM:", out)
	}
	mustContain(t, "confere", out, "restaurada na VM nova")
	held("after the build of the new VM")
}

// The conversation of a role survives the swap of the VM (decision 89 in a VM): the development
// starts a conversation in the first VM, the tests run in the same VM with their own conversation,
// which never sees the one of the development, and the development goes on with its conversation in
// the new VM, resumed (the fake harness records each turn in the folder of the conversation).
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=/srv/praxis/imagens PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run TestWindowsVMRoleSessionSurvivesSwap -count=1 -timeout 60m
func TestWindowsVMRoleSessionSurvivesSwap(t *testing.T) {
	w, root := benchVM(t)
	d, _ := benchRepo(t, 20)
	defer w.Release(d.ID)
	os.MkdirAll(VMBenchDir(root, d.ID), 0700)
	dev, qa := filepath.Join(root, "benches", d.ID, "dev", "session"), filepath.Join(root, "benches", d.ID, "qa", "session")
	turns := func(dir string) []string {
		b, _ := os.ReadFile(filepath.Join(dir, "claude", "fake-conversation.jsonl"))
		return strings.Fields(strings.ReplaceAll(strings.TrimSpace(string(b)), " ", "_"))
	}
	res := benchStage(t, w, root, d, "dev-1", dev, "")
	if !res.SessionSaved || len(turns(dev)) != 1 || !strings.Contains(turns(dev)[0], `"resuming":false`) {
		t.Fatal("the conversation of the development did not come back:", res.SessionSaved, turns(dev))
	}
	id, _ := os.ReadFile(filepath.Join(dev, "session-id"))
	res = benchStage(t, w, root, d, "qa-1", qa, "")
	if !res.SessionSaved || len(turns(qa)) != 1 || res.VMBench.Reason != core.BenchVMKept {
		t.Fatal("the tests did not run with a conversation of their own in the same VM:", res.SessionSaved, turns(qa), res.VMBench)
	}
	if other, _ := os.ReadFile(filepath.Join(qa, "session-id")); len(id) == 0 || string(other) == string(id) {
		t.Fatal("the tests found the conversation of the development")
	}
	w.Release(d.ID)
	waitGone(t, w, 0)
	res = benchStage(t, w, root, d, "dev-2", dev, SessionContinue)
	got := turns(dev)
	if !res.SessionSaved || len(got) != 2 || !strings.Contains(got[1], `"resuming":true`) || res.VMBench.Reason == core.BenchVMKept {
		t.Fatal("the conversation of the development did not go on in the new VM:", res.SessionSaved, got, res.VMBench)
	}
	if again, _ := os.ReadFile(filepath.Join(dev, "session-id")); string(again) != string(id) {
		t.Fatalf("another conversation: %q, was %q", again, id)
	}
}
