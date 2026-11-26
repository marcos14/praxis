package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// realVM is the executor of the explicit VM tests. PRAXIS_VM_TEST_CHANNEL picks the channel
// (ssh when empty).
func realVM(t *testing.T) (*WinVM, string) {
	t.Helper()
	root, err := os.MkdirTemp("", "praxis-winvm-")
	if err != nil {
		t.Fatal(err)
	}
	w := &WinVM{Root: root, Instance: "test" + core.ID()[:8], ImagesDir: os.Getenv("PRAXIS_VM_IMAGES_DIR"), Image: "dockurr/windows", User: "Docker", Password: "admin", Channel: os.Getenv("PRAXIS_VM_TEST_CHANNEL")}
	t.Cleanup(func() {
		w.Recover(context.Background())
		os.RemoveAll(root)
	})
	return w, root
}

// Runs one product check against an image, to validate a gate command before registering
// the product. A copy of the directory is the gate workspace; the evidence the gate leaves
// (robo executar, for instance) is kept in PRAXIS_VM_TEST_EVIDENCE when set:
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=<imagem>
//	PRAXIS_VM_CHECK_DIR=<pasta do código> PRAXIS_VM_CHECK_FILE=<arquivo com o comando>
//	[PRAXIS_VM_TEST_CHANNEL=session] [PRAXIS_VM_TEST_EVIDENCE=<pasta>]
//	go test -v ./internal/runner -run TestWindowsVMCheck -count=1 -timeout 30m
func TestWindowsVMCheck(t *testing.T) {
	dir, file := os.Getenv("PRAXIS_VM_CHECK_DIR"), os.Getenv("PRAXIS_VM_CHECK_FILE")
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" || dir == "" || file == "" {
		t.Skip("explicit Windows VM check; needs a prepared image, a directory and a command file")
	}
	command, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	w, root := realVM(t)
	gates := filepath.Join(root, "runs", "r1", "gates")
	if err = os.MkdirAll(filepath.Dir(gates), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.CopyFS(gates, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	demand := core.Demand{Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	// PRAXIS_VM_TEST_ENV="NOME=valor;OUTRA=valor" delivers test environment secrets to the
	// gate; their values must reach the command and never appear in its stored output.
	ctx, env := context.Background(), TestEnv{}
	for _, pair := range strings.Split(os.Getenv("PRAXIS_VM_TEST_ENV"), ";") {
		if name, value, ok := strings.Cut(pair, "="); ok {
			env[name] = value
		}
	}
	if len(env) > 0 {
		ctx = WithTestEnv(ctx, env)
	}
	res, err := w.Check(ctx, demand, gates, core.Check{Name: "check", Kind: "build", TimeoutSeconds: 1200, Command: string(command)}, nil)
	t.Logf("%d ms\n%s", res.DurationMS, res.Output)
	keepTestEvidence(t, gates, res)
	if err != nil || !res.Passed {
		t.Fatal(err)
	}
	for name, value := range env {
		if strings.Contains(res.Output, value) {
			t.Fatal("test environment value leaked in the gate output: " + name)
		}
	}
	leftovers, _ := filepath.Glob(filepath.Join(root, "runs", "r1", "vm*", "testenv.txt"))
	if len(leftovers) > 0 {
		t.Fatal("test environment file survived the gate", leftovers)
	}
}

// keepTestEvidence copies the gate evidence and output to PRAXIS_VM_TEST_EVIDENCE, for a person
// to look at the screenshots and reports of a real run.
func keepTestEvidence(t *testing.T, gates string, res core.CheckResult) {
	keep := os.Getenv("PRAXIS_VM_TEST_EVIDENCE")
	if keep == "" {
		return
	}
	output := filepath.Join(t.TempDir(), "output")
	files, _, err := CollectEvidence(gates, output, 1, res.Name)
	if err == nil && len(files) > 0 {
		os.RemoveAll(keep)
		err = os.CopyFS(keep, os.DirFS(filepath.Join(output, "gates")))
	}
	if err == nil {
		os.MkdirAll(keep, 0700)
		err = os.WriteFile(filepath.Join(keep, "saida-do-gate.txt"), []byte(res.Output), 0600)
	}
	t.Logf("evidências guardadas em %s (%d arquivos): %v", keep, len(files), err)
}

// Boots real disposable VMs. Requires Docker with KVM and a prepared image:
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=<imagem>
//	[PRAXIS_VM_TEST_CHANNEL=session]
//	go test -v ./internal/runner -run TestWindowsVMReal -count=1 -timeout 30m
func TestWindowsVMReal(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs a prepared image")
	}
	w, root := realVM(t)
	t.Logf("channel %q, image %s", w.Channel, os.Getenv("PRAXIS_VM_TEST_IMAGE"))
	demand := core.Demand{Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	gates := filepath.Join(root, "runs", "r1", "gates")
	os.MkdirAll(filepath.Join(gates, "src"), 0700)
	os.WriteFile(filepath.Join(gates, "src", "entrada.txt"), []byte("conteudo-do-snapshot\r\n"), 0600)

	check := core.Check{Name: "toolchain", Kind: "build", TimeoutSeconds: 300, Command: "type src\\entrada.txt\nnode --version\ngit --version\necho gerado-na-vm> saida.txt\nver"}
	res, err := w.Check(context.Background(), demand, gates, check, nil)
	t.Logf("%d ms\n%s", res.DurationMS, res.Output)
	if err != nil || !res.Passed {
		t.Fatal(err)
	}
	for _, want := range []string{"conteudo-do-snapshot", "git version", "Windows"} {
		if !strings.Contains(res.Output, want) {
			t.Fatal("output misses " + want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(gates, "saida.txt")); !strings.Contains(string(b), "gerado-na-vm") {
		t.Fatal("file created in the VM did not return to the workspace")
	}

	// A new VM starts from the image: nothing from the previous gate survives in the guest.
	res, err = w.Check(context.Background(), demand, gates, core.Check{Name: "fresh", Kind: "build", TimeoutSeconds: 300, Command: "if exist C:\\w\\marcador.txt exit /b 7\necho x> C:\\w\\marcador.txt\ntype saida.txt\nexit /b 3"}, nil)
	t.Logf("%d ms\n%s", res.DurationMS, res.Output)
	if err == nil || res.Passed || !strings.Contains(res.Output, "gerado-na-vm") || !strings.Contains(err.Error(), "3") {
		t.Fatal("failing gate must fail with its own exit status", err)
	}

	// The time limit of the command ends the VM.
	start := time.Now()
	res, err = w.Check(context.Background(), demand, gates, core.Check{Name: "slow", Kind: "build", TimeoutSeconds: 20, Command: "echo inicio\nping -n 300 127.0.0.1 >nul\necho nunca"}, nil)
	t.Logf("timeout: %v after %s\n%s", err, time.Since(start).Round(time.Second), res.Output)
	if !errors.Is(err, context.DeadlineExceeded) || res.Passed || strings.Contains(res.Output, "nunca") {
		t.Fatal("time limit not enforced", err)
	}
	if out, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=praxis.instance="+w.Instance).Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatal("VM container survived the time limit: " + string(out))
	}

	// The adapter must reach the harness CLIs inside the guest. An invalid key is refused
	// by the provider, which proves the launch without consuming any account.
	for _, harness := range []string{"claude", "codex"} {
		workspace := filepath.Join(root, "runs", harness, "workspace")
		os.MkdirAll(workspace, 0700)
		if out, err := exec.Command("git", "init", workspace).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
		r := Request{Demand: demand, Run: core.Run{ID: harness, Stage: core.Analysis}, Agent: core.Agent{Harness: harness, AuthMode: "api_key"}, Credential: "sk-invalid-key-for-launch-test", Workspace: workspace, Prompt: "Responda apenas com o parecer."}
		start := time.Now()
		_, err = w.Execute(context.Background(), r)
		log, _ := os.ReadFile(filepath.Join(root, "runs", harness, "run.log"))
		activity, _ := os.ReadFile(filepath.Join(root, "runs", harness, "activity.jsonl"))
		t.Logf("%s (%s): %v\n%s\n%s", harness, time.Since(start).Round(time.Second), err, log, activity)
		if err == nil {
			t.Fatal("invalid credential produced a report")
		}
		for _, broken := range []string{"não está instalado", "ENOENT", "EINVAL", "Cannot find module", "Falha ao copiar", "reparse point", "trusted directory"} {
			if strings.Contains(err.Error()+string(log), broken) {
				t.Fatal(harness + " was not launched: " + broken)
			}
		}
		if strings.Contains(string(log), "sk-invalid-key-for-launch-test") {
			t.Fatal("credential in run.log")
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "vms")); len(entries) != 0 {
		t.Fatal("VM disk survived", entries)
	}
}

// desktopScript opens a window, waits for it to be shown and saves a screenshot.
const desktopScript = `Add-Type -AssemblyName System.Windows.Forms, System.Drawing
"sessao=" + (Get-Process -Id $PID).SessionId
Start-Process notepad.exe
$w = $null
for ($i = 0; $i -lt 40 -and -not $w; $i++) {
  Start-Sleep -Milliseconds 500
  $w = Get-Process notepad -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } | Select-Object -First 1
}
"janela=" + $w.MainWindowTitle
Start-Sleep -Seconds 1
$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
$bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
$bmp.Save((Join-Path (Get-Location) 'tela.png'), [System.Drawing.Imaging.ImageFormat]::Png)
"tela=" + $b.Width + "x" + $b.Height
Stop-Process -Name notepad -ErrorAction SilentlyContinue
if (-not $w) { exit 5 }
`

// The session channel runs gates on the desktop. Also measures how fast output arrives.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run TestWindowsVMDesktop -count=1 -timeout 30m
func TestWindowsVMDesktop(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs an image with the session agent")
	}
	w, root := realVM(t)
	w.Channel = ChannelSession
	demand := core.Demand{Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	gates := filepath.Join(root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	os.WriteFile(filepath.Join(gates, "tela.ps1"), []byte(desktopScript), 0600)
	command := strings.Join([]string{
		"powershell -NoProfile -ExecutionPolicy Bypass -File tela.ps1 || exit /b 1",
		`python -c "import sys, robot, PIL; from PIL import ImageGrab; ImageGrab.grab().save('tela-pillow.png'); print('python', sys.version.split()[0], 'robot', robot.__version__, 'pillow', PIL.__version__)" || exit /b 2`,
		// One line every 3 s, stamped with the guest clock, to see it arrive while the gate runs.
		`powershell -NoProfile -Command "for ($i = 1; $i -le 6; $i++) { 'tick ' + [DateTime]::UtcNow.ToString('o'); Start-Sleep -Seconds 3 }"`,
		"echo erro-no-stderr 1>&2",
	}, "\n")
	live := &timedLines{}
	start := time.Now()
	res, err := w.Check(context.Background(), demand, gates, core.Check{Name: "desktop", Kind: "test", TimeoutSeconds: 300, Command: command}, live)
	end := time.Now()
	t.Logf("%d ms\n%s", res.DurationMS, res.Output)
	if err != nil || !res.Passed {
		t.Fatal(err)
	}
	for _, want := range []string{"sessao=1", "janela=", "tela=", "python 3.", "robot ", "erro-no-stderr"} {
		if !strings.Contains(res.Output, want) {
			t.Fatal("output misses " + want)
		}
	}
	if strings.Contains(res.Output, "janela=\r") {
		t.Fatal("the window was not shown")
	}
	for _, name := range []string{"tela.png", "tela-pillow.png"} {
		f, err := os.Open(filepath.Join(gates, name))
		if err != nil {
			t.Fatal("screenshot did not return: " + name)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		colors := distinctColors(img)
		t.Logf("%s: %dx%d, %d cores", name, img.Bounds().Dx(), img.Bounds().Dy(), colors)
		if img.Bounds().Dx() < 800 || colors < 50 {
			t.Fatal("blank screenshot: " + name)
		}
		if keep := os.Getenv("PRAXIS_VM_TEST_SHOTS"); keep != "" {
			b, _ := os.ReadFile(filepath.Join(gates, name))
			os.WriteFile(filepath.Join(keep, name), b, 0600)
		}
	}
	// Latency: arrival on the controller minus the guest clock of each line (includes any
	// clock difference), and the spacing of arrivals, which shows lines come as produced.
	var delays []time.Duration
	var arrivals []time.Time
	live.mu.Lock()
	for i, line := range live.lines {
		if stamp, ok := strings.CutPrefix(strings.TrimSpace(line), "tick "); ok {
			if guest, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
				delays = append(delays, live.at[i].Sub(guest))
				arrivals = append(arrivals, live.at[i])
			}
		}
	}
	live.mu.Unlock()
	if len(delays) != 6 {
		t.Fatalf("%d tick lines arrived", len(delays))
	}
	gaps := []string{}
	for i := 1; i < len(arrivals); i++ {
		gaps = append(gaps, arrivals[i].Sub(arrivals[i-1]).Round(100*time.Millisecond).String())
	}
	sorted := append([]time.Duration{}, delays...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	// The guest clock may be off by whole hours (time zone of the emulated RTC): discount them.
	zone := sorted[0].Round(time.Hour)
	t.Logf("gate %s; atraso por linha (chegada - relógio do convidado, descontadas %s de fuso): mín %s, mediana %s, máx %s; intervalos entre chegadas %v; primeira linha %s antes do fim",
		end.Sub(start).Round(time.Second), zone, (sorted[0] - zone).Round(10*time.Millisecond), (sorted[len(sorted)/2] - zone).Round(10*time.Millisecond), (sorted[len(sorted)-1] - zone).Round(10*time.Millisecond), gaps, end.Sub(arrivals[0]).Round(time.Second))
	if end.Sub(arrivals[0]) < 10*time.Second {
		t.Fatal("output was not streamed while the gate ran")
	}
}

func distinctColors(img image.Image) int {
	seen := map[[3]uint32]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 4 {
		for x := b.Min.X; x < b.Max.X; x += 4 {
			r, g, bl, _ := img.At(x, y).RGBA()
			seen[[3]uint32{r >> 8, g >> 8, bl >> 8}] = true
		}
	}
	return len(seen)
}

// An image without the session agent fails with that diagnosis, not with a bare timeout:
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_OLD_IMAGE=<imagem sem agente>
//	go test -v ./internal/runner -run TestWindowsVMSessionWithoutAgent -count=1 -timeout 30m
func TestWindowsVMSessionWithoutAgent(t *testing.T) {
	old := os.Getenv("PRAXIS_VM_TEST_OLD_IMAGE")
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" || old == "" {
		t.Skip("explicit Windows VM integration test; needs an image without the session agent")
	}
	w, root := realVM(t)
	w.Channel = ChannelSession
	gates := filepath.Join(root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	res, err := w.Check(context.Background(), core.Demand{Product: core.Product{Platform: "windows", VMImage: old}}, gates, core.Check{Name: "x", TimeoutSeconds: 60, Command: "ver"}, nil)
	t.Logf("%d ms: %v\n%s", res.DurationMS, err, res.Output)
	if err == nil || !strings.Contains(err.Error(), "não tem o agente de sessão") || !strings.Contains(err.Error(), "diagnóstico da VM por SSH na saída") {
		t.Fatal(err)
	}
	// The diagnostic shows the desktop session and that the agent's task does not exist.
	if !strings.Contains(res.Output, "== query session") || !strings.Contains(res.Output, "Docker") || !strings.Contains(res.Output, "== tarefa do agente de sessao") {
		t.Fatal("SSH diagnostic missing")
	}
}

// heartbeatScript reports, from inside the gate, the heartbeat process (CPU and memory it
// used so far) and the windows on the desktop: the heartbeat must not open any.
const heartbeatScript = `$hb = Get-CimInstance Win32_Process -Filter "Name='cmd.exe'" | Where-Object { $_.CommandLine -like '*alive.cmd*' }
foreach ($c in $hb) {
  $p = Get-Process -Id $c.ProcessId
  "batimento: pid " + $c.ProcessId + ", CPU " + [int]$p.TotalProcessorTime.TotalMilliseconds + " ms em " + [int]((Get-Date) - $p.StartTime).TotalSeconds + " s, memoria " + [int]($p.WorkingSet64 / 1KB) + " KB, linha: " + $c.CommandLine
}
Get-Process | Where-Object { $_.MainWindowHandle -ne 0 } | ForEach-Object { "janela: " + $_.ProcessName + " - " + $_.MainWindowTitle }
if (-not $hb) { "batimento: processo nao encontrado"; exit 3 }
`

// timedSession records when the session job stopped being followed: the hang detection.
type timedSession struct {
	*fileGuest
	ended *time.Time
}

func (g timedSession) Run(ctx context.Context, command string, out io.Writer) error {
	err := g.fileGuest.Run(ctx, command, out)
	*g.ended = time.Now()
	return err
}

// beats follows session.alive in the control directories below dir, as the controller does,
// and returns the host times at which it changed until stop is closed.
func beats(dir string, stop <-chan struct{}) <-chan []time.Time {
	result := make(chan []time.Time, 1)
	go func() {
		var at []time.Time
		last := ""
		for {
			files, _ := filepath.Glob(filepath.Join(dir, "vm-*", "session.alive"))
			for _, f := range files {
				if b, err := os.ReadFile(f); err == nil && strings.TrimSpace(string(b)) != "" && string(b) != last {
					last = string(b)
					at = append(at, time.Now())
				}
			}
			select {
			case <-stop:
				result <- at
				return
			case <-time.After(250 * time.Millisecond):
			}
		}
	}()
	return result
}

func gaps(at []time.Time) (median, longest time.Duration) {
	var d []time.Duration
	for i := 1; i < len(at); i++ {
		d = append(d, at[i].Sub(at[i-1]))
	}
	if len(d) == 0 {
		return 0, 0
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	return d[len(d)/2], d[len(d)-1]
}

// The heartbeat of the session channel: a gate silent for longer than the hang limit is not
// interrupted, and a guest frozen with docker pause during a gate is declared hung within the
// limit (one minute here), with its diagnostic, and its VM removed.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=delphi12-v2
//	go test -v ./internal/runner -run TestWindowsVMHeartbeat -count=1 -timeout 40m
func TestWindowsVMHeartbeat(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs an image with the session agent")
	}
	w, root := realVM(t)
	w.Channel = ChannelSession
	w.Hang = time.Minute
	filter := "label=praxis.instance=" + w.Instance
	t.Cleanup(func() {
		ids, _ := exec.Command("docker", "ps", "-aq", "--filter", filter).Output()
		for _, id := range strings.Fields(string(ids)) {
			exec.Command("docker", "rm", "-f", id).Run()
		}
	})
	var ended time.Time
	w.Launch = func(ctx context.Context, name, image string, share Share) (Guest, func(), error) {
		g, cleanup, err := w.launch(ctx, name, image, share)
		if f, ok := g.(*fileGuest); ok {
			return timedSession{f, &ended}, cleanup, err
		}
		return g, cleanup, err
	}
	demand := core.Demand{Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	runs := filepath.Join(root, "runs", "r1")
	gates := filepath.Join(runs, "gates")
	os.MkdirAll(gates, 0700)
	os.WriteFile(filepath.Join(gates, "batimento.ps1"), []byte(heartbeatScript), 0600)

	// 1. No output for 2.5 times the limit, then the heartbeat as seen from inside the guest.
	stop := make(chan struct{})
	seen := beats(runs, stop)
	silent := strings.Join([]string{
		"ping -n 151 127.0.0.1 >nul",
		`type %S%\session.alive`,
		"powershell -NoProfile -ExecutionPolicy Bypass -File batimento.ps1",
	}, "\n")
	start := time.Now()
	res, err := w.Check(context.Background(), demand, gates, core.Check{Name: "silencioso", Kind: "build", TimeoutSeconds: 900, Command: silent}, nil)
	close(stop)
	at := <-seen
	median, longest := gaps(at)
	t.Logf("gate silencioso: %v em %s; %d mudanças do sinal vistas pelo host, intervalo mediano %s, maior %s\n%s", err, time.Since(start).Round(time.Second), len(at), median.Round(100*time.Millisecond), longest.Round(100*time.Millisecond), res.Output)
	if err != nil || !res.Passed || !strings.Contains(res.Output, "batimento: pid") {
		t.Fatal("silent gate with a live heartbeat was interrupted", err)
	}
	if strings.Contains(res.Output, "janela: cmd") {
		t.Fatal("the heartbeat opened a window")
	}
	if longest > 30*time.Second || len(at) < 20 {
		t.Fatal("irregular heartbeat")
	}

	// 2. The guest freezes during a gate: docker pause stops everything in the VM container.
	// Under Docker Desktop/WSL2 the cgroup freezer may time out on the KVM threads of QEMU
	// (the guest still stops); then QEMU itself gets SIGSTOP, which freezes only the guest.
	// The freeze is timed from the start of the attempt.
	stop = make(chan struct{})
	seen = beats(runs, stop)
	type freezeAttempt struct {
		at  time.Time
		how string
	}
	paused := make(chan freezeAttempt, 1)
	go func() {
		defer close(paused)
		for range 900 {
			time.Sleep(time.Second)
			// Pause once the heartbeat counted a few beats.
			files, _ := filepath.Glob(filepath.Join(runs, "vm-*", "session.alive"))
			if len(files) == 0 {
				continue
			}
			b, _ := os.ReadFile(files[0])
			if n, err := strconv.Atoi(strings.Fields(string(b) + " 0")[0]); err != nil || n < 3 {
				continue
			}
			ids, _ := exec.Command("docker", "ps", "-q", "--filter", filter).Output()
			if id := strings.TrimSpace(string(ids)); id != "" {
				attempt := freezeAttempt{time.Now(), "docker pause"}
				if out, err := exec.Command("docker", "pause", id).CombinedOutput(); err != nil {
					t.Logf("docker pause falhou após %s: %v %s", time.Since(attempt.at).Round(time.Second), err, out)
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					out, err = exec.CommandContext(ctx, "docker", "exec", id, "sh", "-c", "kill -STOP $(pidof qemu-system-x86_64)").CombinedOutput()
					cancel()
					attempt.how = fmt.Sprintf("docker pause falhou; SIGSTOP no QEMU: %v %s", err, out)
				}
				paused <- attempt
				return
			}
		}
	}()
	freeze := "echo inicio\nping -n 900 127.0.0.1 >nul\necho nunca"
	res, err = w.Check(context.Background(), demand, gates, core.Check{Name: "congelado", Kind: "build", TimeoutSeconds: 1200, Command: freeze}, nil)
	returned := time.Now()
	close(stop)
	at = <-seen
	attempt, ok := <-paused
	if !ok {
		t.Fatal("the VM was not frozen", err)
	}
	lastBeat := at[len(at)-1]
	t.Logf("congelamento (%s): %v\ntentativa -> detecção %s (último sinal %s antes da tentativa); último sinal -> detecção %s; detecção -> fim (diagnóstico e remoção) %s\n%s",
		attempt.how, err, ended.Sub(attempt.at).Round(time.Second), attempt.at.Sub(lastBeat).Round(100*time.Millisecond), ended.Sub(lastBeat).Round(time.Second), returned.Sub(ended).Round(time.Second), res.Output)
	if !errors.Is(err, ErrVMHung) || errors.Is(err, context.DeadlineExceeded) || !strings.HasPrefix(err.Error(), "VM travada: sem sinal de vida há 1 min") {
		t.Fatal("frozen VM not declared hung", err)
	}
	if ended.Sub(lastBeat) > w.Hang+5*time.Second || returned.Sub(attempt.at) > w.Hang+4*time.Minute {
		t.Fatal("hang detected too late")
	}
	if !strings.Contains(res.Output, "== container da VM visto pelo host") || strings.Contains(res.Output, "nunca") {
		t.Fatal("diagnostic misses the host view")
	}
	if attempt.how == "docker pause" && !strings.Contains(res.Output, "pausado=true") {
		t.Fatal("host view does not show the pause")
	}
	if out, _ := exec.Command("docker", "ps", "-aq", "--filter", filter).Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatal("frozen VM container survived: " + string(out))
	}
}

// robotGate compiles the fixture program (testdata/robo/app) with dcc32, runs the unit tests
// of the robot core and the fixture suite (testdata/robo/testes) through the robo command.
const robotGate = `call "C:\Program Files (x86)\Embarcadero\Studio\23.0\bin\rsvars.bat"
cd app
dcc32 -B -Q -NSSystem;Winapi;Vcl;Vcl.Imaging;Data -E. Exemplo.dpr
if errorlevel 1 exit /b 11
cd ..
python -m unittest discover -s "%PRAXIS_ROBO%\tests"
if errorlevel 1 exit /b 12
call robo inspecionar --abrir app\Exemplo.exe
call robo executar testes`

// The interface robot drives a real Delphi program on the desktop of a VM, as a gate of kind
// "browser": real mouse and keyboard, list reading, a Windows message box and a Delphi message
// form, tabs, and a case that fails on purpose. Its evidence must come back as artifacts and
// its progress must arrive while it runs.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=delphi12-session
//	[PRAXIS_VM_TEST_EVIDENCE=<pasta para guardar prints e relatórios>]
//	go test -v ./internal/runner -run TestWindowsVMRobo -count=1 -timeout 40m
func TestWindowsVMRobo(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs an image with Delphi and the session agent")
	}
	w, root := realVM(t)
	w.Channel = ChannelSession
	demand := core.Demand{Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	gates := filepath.Join(root, "runs", "r1", "gates")
	if err := os.CopyFS(gates, os.DirFS(filepath.Join("testdata", "robo"))); err != nil {
		t.Fatal(err)
	}
	live := &timedLines{}
	start := time.Now()
	res, err := w.Check(context.Background(), demand, gates, core.Check{Name: "navegacao", Kind: "browser", TimeoutSeconds: 1800, Command: robotGate}, live)
	end := time.Now()
	t.Logf("%s: %v\n%s", end.Sub(start).Round(time.Second), err, res.Output)
	output := filepath.Join(root, "runs", "r1", "output")
	files, summary, cerr := CollectEvidence(gates, output, 1, res.Name)
	if keep := os.Getenv("PRAXIS_VM_TEST_EVIDENCE"); keep != "" {
		os.RemoveAll(keep)
		os.CopyFS(keep, os.DirFS(filepath.Join(output, "gates")))
		os.WriteFile(filepath.Join(keep, "saida-do-gate.txt"), []byte(res.Output), 0600)
	}
	if cerr != nil {
		t.Fatal(cerr)
	}
	t.Logf("%d evidências: %v", len(files), files)

	// The gate fails because of the deliberate case, and only because of it.
	if err == nil || res.Passed {
		t.Fatal("the failing case did not fail the gate")
	}
	for _, want := range []string{"Exemplo.exe", "JANELA TFormPrincipal", "EditNome", "REPROVADO - 7 caso(s): 6 aprovado(s), 1 com falha",
		"Caso propositalmente falho", "[robo] -> Caso: Incluir clientes pela tela", "[robo]    ok     Preencher Campo    Nome    Maria Silva"} {
		if !strings.Contains(res.Output, want) {
			t.Fatal("gate output misses " + want)
		}
	}
	if !strings.Contains(summary, "REPROVADO") || !strings.Contains(summary, "print: prints/") {
		t.Fatal("evidence summary", summary)
	}
	var s struct {
		Casos   struct{ Total, Aprovados, Falhas int }
		Detalhe []struct {
			Caso, Situacao string
			Prints         []string
		} `json:"casos_detalhe"`
	}
	b, err := os.ReadFile(filepath.Join(output, "gates", "01-navegacao", "resumo.json"))
	if err != nil || json.Unmarshal(b, &s) != nil {
		t.Fatal("resumo.json", err)
	}
	if s.Casos.Total != 7 || s.Casos.Aprovados != 6 || s.Casos.Falhas != 1 {
		t.Fatalf("%+v", s.Casos)
	}
	var shot string
	for _, c := range s.Detalhe {
		if c.Situacao == "reprovado" && c.Caso == "Caso propositalmente falho" && len(c.Prints) > 0 {
			shot = c.Prints[len(c.Prints)-1]
		}
	}
	if !strings.Contains(shot, "FALHA") {
		t.Fatal("the failure has no screenshot", s.Detalhe)
	}
	f, err := os.Open(filepath.Join(output, "gates", "01-navegacao", filepath.FromSlash(shot)))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil || img.Bounds().Dx() < 800 || distinctColors(img) < 50 {
		t.Fatal("blank failure screenshot", err)
	}
	for _, want := range []string{"xunit.xml", "log.html", "report.html", "output.xml", "resumo.txt", "inspecao_TFormPrincipal.txt"} {
		if !strings.Contains(strings.Join(files, ","), "gates/01-navegacao/"+want) {
			t.Fatal("artifact missing: " + want)
		}
	}
	if x, _ := os.ReadFile(filepath.Join(output, "gates", "01-navegacao", "xunit.xml")); !strings.Contains(string(x), `failures="1"`) {
		t.Fatal("xunit does not report the failure")
	}
	// Progress arrives while the suite runs, not at the end.
	live.mu.Lock()
	defer live.mu.Unlock()
	for i, line := range live.lines {
		if strings.Contains(line, "[robo] -> Caso: Incluir clientes pela tela") {
			t.Logf("primeiro caso chegou %s antes do fim do gate", end.Sub(live.at[i]).Round(time.Second))
			if end.Sub(live.at[i]) < 10*time.Second {
				t.Fatal("progress was not streamed")
			}
			return
		}
	}
	t.Fatal("no live progress")
}

// lookSources is the setup command of the stages of the source tests: it runs in the job right
// after fontes.ps1 and before the agent, and tells what the guest holds in C:\w\fontes and
// whether a part of a source is still in the share.
const lookSources = `echo == fontes na VM
if exist C:\w\fontes (dir /b C:\w\fontes) else (echo sem C:\w\fontes)
for /d %%F in (C:\w\fontes\*) do for /f %%N in ('dir /s /b /a-d "%%F" ^| find /c /v ""') do echo FONTE %%~nxF: %%N arquivos
if exist %S%\fonte.*.tar (echo PARTES NO COMPARTILHAMENTO) else (echo SEM PARTES NO COMPARTILHAMENTO)
if exist "C:\w\fontes\erp\leia me.txt" for /f "usebackq delims=" %%L in ("C:\w\fontes\erp\leia me.txt") do echo LEIAME=%%L
if exist C:\w\fontes\erp\regras\r000.pas for /f "usebackq delims=" %%L in ("C:\w\fontes\erp\regras\r000.pas") do echo R000=%%L
if exist C:\w\fontes\erp\antigo.txt echo ANTIGO PRESENTE
if exist "C:\w\fontes\erp\módulo fiscal\cálculo do imposto.pas" echo ACENTO PRESENTE`

// sourceStage runs one stage of the source tests in w: the agent is launched with an invalid key,
// which ends it without consuming any account; the stage still delivers its workspace, so a kept
// VM stays. setup runs before the agent (lookSources). Nothing of a source may come back with
// the workspace. Returns run.log.
func sourceStage(t *testing.T, w *WinVM, root string, demand core.Demand, id, setup string, sources ...SourceCopy) string {
	t.Helper()
	workspace := filepath.Join(root, "runs", id, "workspace")
	gitInit(t, workspace)
	os.WriteFile(filepath.Join(workspace, "programa.pas"), []byte("program Exemplo;\r\n"), 0600)
	if setup != "" {
		demand.Product.SetupCommand = setup + "\nexit /b 0"
	}
	r := Request{Demand: demand, Run: core.Run{ID: id, Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "api_key"}, Credential: "sk-invalid-key-for-launch-test", Workspace: workspace, Prompt: `Liste C:\w\fontes e responda apenas com o parecer.`, Sources: sources}
	start := time.Now()
	_, err := w.Execute(context.Background(), r)
	b, _ := os.ReadFile(filepath.Join(root, "runs", id, "run.log"))
	log := string(b)
	t.Logf("%s (%s): %v\n%s", id, time.Since(start).Round(time.Second), err, log)
	if strings.Contains(log, "Falha ao preparar") || strings.Contains(fmt.Sprint(err), "fonte de consulta") {
		t.Fatal(id + ": source not delivered")
	}
	if strings.Contains(log, "recomeça numa VM nova") {
		t.Fatal(id + ": the kept VM was replaced")
	}
	filepath.WalkDir(workspace, func(p string, d os.DirEntry, err error) error {
		if err == nil && (d.Name() == "regras" || d.Name() == "leia me.txt" || d.Name() == "contrato" || d.Name() == "fontes") {
			t.Fatal(id + ": a source came back with the workspace: " + p)
		}
		return nil
	})
	return log
}

// gitInit makes dir a repository, as the snapshot of a stage or gate is: a kept VM asks git
// which of the files it holds are ignored.
func gitInit(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(dir, 0700)
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
}

func mustContain(t *testing.T, what, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Fatalf("%s: misses %q", what, w)
		}
	}
}

func mustNotContain(t *testing.T, what, text string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(text, w) {
			t.Fatalf("%s: has %q", what, w)
		}
	}
}

func removeTestVMs(t *testing.T, w *WinVM) {
	t.Cleanup(func() {
		ids, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=praxis.instance="+w.Instance).Output()
		for _, id := range strings.Fields(string(ids)) {
			exec.Command("docker", "rm", "-f", id).Run()
		}
	})
}

// Sources of consultation in a real kept VM (decision 31, phase 3), one demand, one VM, the
// whole cycle: the first stage receives the source in C:\w\fontes\<slug> and the parts leave the
// share; a gate and the second stage keep it; a stage that changes it makes the next one receive
// it again as in the commit; a new commit replaces the folder whole (a file of the old commit
// goes); a source included later arrives; a source the demand no longer has leaves the VM.
// Nothing of C:\w\fontes comes back with any workspace.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run '^TestWindowsVMSources$' -count=1 -timeout 60m
func TestWindowsVMSources(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs an image with the session agent")
	}
	w, root := realVM(t)
	w.Channel, w.Reuse = ChannelSession, true
	removeTestVMs(t, w)
	files := map[string]string{"módulo fiscal/cálculo do imposto.pas": "unit Imposto;\r\n", "leia me.txt": "original", "antigo.txt": "só no commit c1"}
	for i := 0; i < 300; i++ {
		files[fmt.Sprintf("regras/r%03d.pas", i)] = strings.Repeat("x", i*37)
	}
	erp := sourceCopy(t, "erp", "c1", files)
	delete(files, "antigo.txt")
	files["regras/r000.pas"] = "mudou"
	erp2 := sourceCopy(t, "erp", "c2", files)
	api := sourceCopy(t, "api", "c1", map[string]string{"contrato/pedido.json": `{"versao": 1}`})
	demand := core.Demand{ID: "fontes-" + core.ID()[:8], Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	defer w.Release(demand.ID)

	// a, h: the source arrives whole, with accents and spaces, and its parts leave the share.
	log := sourceStage(t, w, root, demand, "r1", lookSources, erp)
	mustContain(t, "r1", log, "erp enviada (303 arquivos", `Fonte de consulta erp: 303 arquivos em C:\w\fontes\erp`, "FONTE erp: 303 arquivos", "SEM PARTES NO COMPARTILHAMENTO", "LEIAME=original", "ACENTO PRESENTE", "ANTIGO PRESENTE", "Conferencia das fontes de consulta: 1 fonte(s)")

	// A gate of the kept VM keeps the source and sees it.
	gates := filepath.Join(root, "runs", "g1", "gates")
	gitInit(t, gates)
	res, err := w.Check(context.Background(), demand, gates, core.Check{Name: "fontes", Kind: "build", TimeoutSeconds: 300, Command: `dir /b C:\w\fontes` + "\n" + `if not exist "C:\w\fontes\erp\leia me.txt" exit /b 5`}, nil)
	t.Logf("g1 (%d ms): %v\n%s", res.DurationMS, err, res.Output)
	if err != nil || !res.Passed {
		t.Fatal("the gate of the kept VM does not see the source", err)
	}

	// b: the second stage does not receive it again; f: this one changes it.
	log = sourceStage(t, w, root, demand, "r2", lookSources+"\r\n"+`>"C:\w\fontes\erp\leia me.txt" echo alterado-pelo-trabalho`, erp)
	mustContain(t, "r2", log, "erp já estava na VM", "FONTE erp: 303 arquivos", "LEIAME=original", "Fonte de consulta erp alterada nesta VM")
	mustNotContain(t, "r2", log, "Fonte de consulta erp: 303", "erp enviada")

	// f: the changed source is sent again, as in the commit.
	log = sourceStage(t, w, root, demand, "r3", lookSources, erp)
	mustContain(t, "r3", log, "erp enviada (303 arquivos", "LEIAME=original", "SEM PARTES NO COMPARTILHAMENTO")

	// c: a new commit replaces the folder whole; d: a source included later arrives.
	log = sourceStage(t, w, root, demand, "r4", lookSources, erp2, api)
	mustContain(t, "r4", log, "erp enviada (302 arquivos", "api enviada (1 arquivos", "FONTE erp: 302 arquivos", "FONTE api: 1 arquivos", "R000=mudou", "SEM PARTES NO COMPARTILHAMENTO")
	mustNotContain(t, "r4", log, "ANTIGO PRESENTE")

	// e: the source the demand no longer has leaves the VM; the other one stays.
	log = sourceStage(t, w, root, demand, "r5", lookSources, api)
	mustContain(t, "r5", log, "erp retirada da VM", "api já estava na VM", "FONTE api: 1 arquivos")
	mustNotContain(t, "r5", log, "FONTE erp", "LEIAME=", "api enviada")
}

// Without a kept VM every stage boots its own and receives every source, under both channels:
// ssh (session 0) and session (the desktop). PRAXIS_VM_TEST_CHANNEL picks one; empty runs both.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run TestWindowsVMSourcesOneJobVM -count=1 -timeout 60m
func TestWindowsVMSourcesOneJobVM(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs a prepared image")
	}
	channels := []string{ChannelSSH, ChannelSession}
	if c := os.Getenv("PRAXIS_VM_TEST_CHANNEL"); c != "" {
		channels = []string{c}
	}
	for _, channel := range channels {
		t.Run(channel, func(t *testing.T) {
			t.Parallel()
			w, root := realVM(t)
			w.Channel = channel
			removeTestVMs(t, w)
			erp := sourceCopy(t, "erp", "c1", map[string]string{"módulo fiscal/cálculo do imposto.pas": "unit Imposto;\r\n", "leia me.txt": "original", "regras/r001.pas": "regra"})
			demand := core.Demand{ID: "fontes-" + core.ID()[:8], Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
			log := sourceStage(t, w, root, demand, "r1", lookSources, erp)
			mustContain(t, channel, log, "erp enviada (3 arquivos", `Fonte de consulta erp: 3 arquivos em C:\w\fontes\erp`, "FONTE erp: 3 arquivos", "SEM PARTES NO COMPARTILHAMENTO", "LEIAME=original", "ACENTO PRESENTE")
			if entries, _ := os.ReadDir(filepath.Join(root, "runs", "r1", "vm")); len(entries) != 0 {
				t.Fatal("the control folder of the stage survived", entries)
			}
		})
	}
}

// bigSource is a synthetic repository of n small files in a deep tree, like a large ERP.
func bigSource(t *testing.T, n int) SourceCopy {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "fontes", "grande-c1")
	line := "    Resultado := Resultado + Valor * Aliquota; // regra fiscal sintética\r\n"
	for i := 0; i < n; i++ {
		name := filepath.Join(dir, fmt.Sprintf("modulo%02d", i%12), fmt.Sprintf("sub%02d", i/12%9), fmt.Sprintf("area%02d", i/108%7), fmt.Sprintf("nivel%02d", i/756%6), fmt.Sprintf("unidade%05d.pas", i))
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(fmt.Sprintf("unit U%05d;\r\n", i)+strings.Repeat(line, 1+i%40)), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return SourceCopy{DemandSource: core.DemandSource{ProductID: "p-grande", Slug: "grande", Name: "Grande", RepoURL: "https://example.com/grande.git", Branch: "main", Commit: "c1", Purpose: "consulta"}, Dir: dir}
}

// The cost of a large source in a kept VM: how long it takes to build the parts on the
// controller and to extract them in the guest, and how long the check at the end of each job
// takes (the guest prints both; the phases of the job are in the log of the controller). The
// second stage keeps the source and only checks it. PRAXIS_VM_TEST_FILES: how many files
// (50000 when empty).
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run TestWindowsVMLargeSource -count=1 -timeout 60m
func TestWindowsVMLargeSource(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs an image with the session agent")
	}
	n := 50000
	if v, err := strconv.Atoi(os.Getenv("PRAXIS_VM_TEST_FILES")); err == nil && v > 0 {
		n = v
	}
	w, root := realVM(t)
	w.Channel, w.Reuse = ChannelSession, true
	removeTestVMs(t, w)
	start := time.Now()
	big := bigSource(t, n)
	t.Logf("fonte sintética de %d arquivos gerada em %s", n, time.Since(start).Round(time.Second))
	demand := core.Demand{ID: "fontes-" + core.ID()[:8], Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	defer w.Release(demand.ID)
	log := sourceStage(t, w, root, demand, "r1", "", big)
	mustContain(t, "r1", log, fmt.Sprintf("grande enviada (%d arquivos", n), fmt.Sprintf("Fonte de consulta grande: %d arquivos", n), "Conferencia das fontes de consulta: 1 fonte(s)")
	log = sourceStage(t, w, root, demand, "r2", "", big)
	mustContain(t, "r2", log, "grande já estava na VM", "Conferencia das fontes de consulta: 1 fonte(s)")
	mustNotContain(t, "r2", log, "alterada nesta VM")

	// Where the time of the extraction goes, for a person to read: one folder of the source,
	// extracted by one tar from the share and from the local disk, and the antivirus state.
	gates := filepath.Join(root, "runs", "g1", "gates")
	gitInit(t, gates)
	os.WriteFile(filepath.Join(gates, "onde.ps1"), crlf(extractionCost), 0600)
	res, err := w.Check(context.Background(), demand, gates, core.Check{Name: "onde", Kind: "build", TimeoutSeconds: 1800, Command: "powershell -NoProfile -ExecutionPolicy Bypass -File onde.ps1"}, nil)
	t.Logf("onde vai o tempo (%d ms): %v\n%s", res.DurationMS, err, res.Output)
}

// extractionCost times one folder of the large source (modulo00, about 4 thousand files): a tar
// of it on the local disk, the copy of that tar to the share, and its extraction by one tar
// from the share and from the local disk.
const extractionCost = `$ErrorActionPreference = 'Continue'
"processadores=" + [Environment]::ProcessorCount
try { $m = Get-MpComputerStatus; "antivirus: tempo real=" + $m.RealTimeProtectionEnabled + ", servico=" + $m.AMServiceEnabled } catch { "antivirus: " + $_.Exception.Message }
$base = 'C:\w\onde'
if (Test-Path $base) { cmd /c rd /s /q $base }
[void][IO.Directory]::CreateDirectory($base)
function Time([string]$what, [scriptblock]$do) { $w = [Diagnostics.Stopwatch]::StartNew(); & $do; $what + ': ' + [Math]::Round($w.Elapsed.TotalSeconds, 1) + ' s (codigo ' + $LASTEXITCODE + ')' }
Time 'tar local da pasta modulo00' { & tar.exe -cf "$base\m.tar" -C C:\w\fontes\grande modulo00 }
Time 'copia do tar para o compartilhamento' { cmd /c copy /y "$base\m.tar" "%S%\m.tar" }
[void][IO.Directory]::CreateDirectory("$base\a"); [void][IO.Directory]::CreateDirectory("$base\b")
Time 'extracao lendo do compartilhamento' { & tar.exe -xf "$env:S\m.tar" -C "$base\a" }
Time 'extracao lendo do disco local' { & tar.exe -xf "$base\m.tar" -C "$base\b" }
"arquivos: " + @(Get-ChildItem "$base\a" -Recurse -File).Count + " e " + @(Get-ChildItem "$base\b" -Recurse -File).Count
Remove-Item -LiteralPath "$env:S\m.tar" -Force
cmd /c rd /s /q $base
`

// extractionRace runs, inside a gate, the "in" of a copy of workspace.ps1 many times on small
// parts (four tiny ones: each tar ends at once) and a few times on 4 parts of 2000 files, in a
// folder of its own, and counts the runs that ended with a code other than 0. Prints the
// median time of each.
const extractionRace = `param([int]$runs = 200)
$ErrorActionPreference = 'Continue'
$base = 'C:\w\corrida'
$ws = 'C:\w\workspace\zz-corrida'
if (Test-Path $base) { cmd /c rd /s /q $base }
$script = Join-Path (Get-Location) 'corrida-workspace.ps1'
function Make-Parts([string]$share, [int]$files) {
    $src = Join-Path $share 'src'
    for ($p = 0; $p -lt 4; $p++) {
        $d = Join-Path $src ('zz-corrida\p' + $p)
        [void][IO.Directory]::CreateDirectory($d)
        for ($i = 0; $i -lt $files; $i++) { [IO.File]::WriteAllText((Join-Path $d ('a' + $i + '.txt')), ('parte ' + $p + ' arquivo ' + $i)) }
        & tar.exe -cf (Join-Path $share ('workspace.' + $p + '.tar')) -C $src ('zz-corrida/p' + $p)
    }
    cmd /c rd /s /q $src
    Copy-Item -LiteralPath $script -Destination (Join-Path $share 'workspace.ps1')
}
function Run-Extractions([string]$name, [string]$share, [int]$runs, [int]$expected) {
    $failed = 0
    $times = New-Object System.Collections.Generic.List[double]
    for ($i = 1; $i -le $runs; $i++) {
        if (Test-Path $ws) { cmd /c rd /s /q $ws }
        $watch = [Diagnostics.Stopwatch]::StartNew()
        $said = & powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $share 'workspace.ps1') in 2>&1
        $code = $LASTEXITCODE
        $times.Add($watch.Elapsed.TotalMilliseconds)
        $count = @(Get-ChildItem -LiteralPath $ws -Recurse -File -ErrorAction SilentlyContinue).Count
        if ($code -ne 0 -or $count -ne $expected) {
            $failed++
            if ($failed -le 5) { 'FALHA ' + $name + ' ' + $i + ': codigo ' + $code + ', ' + $count + ' arquivos: ' + (($said | ForEach-Object { "$_" }) -join ' | ') }
        }
    }
    $times.Sort()
    'CORRIDA ' + $name + ': ' + $failed + ' falhas em ' + $runs + ' extracoes; mediana ' + [Math]::Round($times[[int]($times.Count / 2)]) + ' ms'
}
Make-Parts (Join-Path $base 'pequenas') 1
Run-Extractions 'pequenas' (Join-Path $base 'pequenas') $runs 4
Make-Parts (Join-Path $base 'medias') 2000
Run-Extractions 'medias' (Join-Path $base 'medias') 5 8000
if (Test-Path $ws) { cmd /c rd /s /q $ws }
cmd /c rd /s /q $base
`

// The extraction of the workspace in a real VM (item 4 of the validation of decision 31, phase 3):
// Windows PowerShell 5.1 loses the exit code of a process of Start-Process that ends before its
// handle is read, which would make a workspace of tiny parts fail with "Falha ao extrair o
// workspace" (code 90). First workspace.ps1 itself, many times in one gate; then the real path,
// gates of a kept VM whose workspace changes a few small files each time (more than one part).
// PRAXIS_VM_TEST_RUNS: extractions in the gate (200 when empty); a tenth of them are gates.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run TestWindowsVMWorkspaceExtraction -count=1 -timeout 60m
func TestWindowsVMWorkspaceExtraction(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs an image with the session agent")
	}
	runs := 200
	if v, err := strconv.Atoi(os.Getenv("PRAXIS_VM_TEST_RUNS")); err == nil && v > 0 {
		runs = v
	}
	w, root := realVM(t)
	w.Channel, w.Reuse = ChannelSession, true
	removeTestVMs(t, w)
	demand := core.Demand{ID: "corrida-" + core.ID()[:8], Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	defer w.Release(demand.ID)
	gates := filepath.Join(root, "runs", "g", "gates")
	gitInit(t, gates)
	os.WriteFile(filepath.Join(gates, "corrida.ps1"), crlf(extractionRace), 0600)
	os.WriteFile(filepath.Join(gates, "corrida-workspace.ps1"), crlf(workspacePS1), 0600)
	// Ballast: with parts of thousands of files, the extraction of this gate's own workspace does
	// not end before its handle is read, whatever workspace.ps1 this controller has.
	for i := 0; i < 8000; i++ {
		put(t, gates, fmt.Sprintf("lastro/%d/%d.txt", i%40, i), strings.Repeat("l", 512))
	}
	res, err := w.Check(context.Background(), demand, gates, core.Check{Name: "corrida", Kind: "build", TimeoutSeconds: 3600, Command: "powershell -NoProfile -ExecutionPolicy Bypass -File corrida.ps1 -runs " + strconv.Itoa(runs)}, nil)
	t.Logf("workspace.ps1 no convidado (%s): %v\n%s", time.Duration(res.DurationMS)*time.Millisecond, err, res.Output)
	if err != nil || !res.Passed {
		t.Fatal(err)
	}
	mustContain(t, "corrida", res.Output, "CORRIDA pequenas: 0 falhas", "CORRIDA medias: 0 falhas")

	// The real path: each gate sends only the 8 files that changed, in more than one part.
	failed := 0
	for i := 1; i <= max(runs/10, 1); i++ {
		for f := 0; f < 8; f++ {
			os.WriteFile(filepath.Join(gates, fmt.Sprintf("pequeno%d.txt", f)), []byte(fmt.Sprintf("rodada %d arquivo %d", i, f)), 0600)
		}
		res, err := w.Check(context.Background(), demand, gates, core.Check{Name: "pequeno", Kind: "build", TimeoutSeconds: 300, Command: "type pequeno0.txt"}, nil)
		if err != nil || !res.Passed || strings.Contains(res.Output, "Falha ao extrair") || strings.Contains(res.Output, "recomeça numa VM nova") {
			failed++
			t.Logf("gate %d (%d ms): %v\n%s", i, res.DurationMS, err, res.Output)
			if failed >= 3 {
				break
			}
			continue
		}
		t.Logf("gate %d: %d ms", i, res.DurationMS)
	}
	if failed > 0 {
		t.Fatalf("%d gates of the kept VM failed to take a small workspace", failed)
	}
}

// lookBuild is the setup command of the stages of the test of sources of compilation: it runs in
// the job right after fontes.ps1, in C:\w\workspace, and tells where the source is, what the
// project reads from its path, whether the folder is a link and whether a part is left in the share.
const lookBuild = `echo == compilacao na VM
if exist C:\w\lib-comum (echo LIB PRESENTE) else (echo LIB AUSENTE)
if exist C:\w\libs\comum\src\Comum.pas echo LIBS PRESENTE
if exist ..\lib-comum\src\Comum.pas for /f "usebackq delims=" %%L in ("..\lib-comum\src\Comum.pas") do echo COMUM=%%L
if exist C:\w\fontes\lib echo LIB EM FONTES
if exist C:\w\fontes\erp echo ERP EM FONTES
for /f %%N in ('dir /s /b /a-d C:\w\lib-comum 2^>nul ^| find /c /v ""') do echo LIB: %%N arquivos
fsutil reparsepoint query C:\w\lib-comum >nul 2>&1 && echo LIB E LINK
if exist C:\w\alvo\alvo.txt echo ALVO INTACTO
if exist %S%\fonte.*.tar (echo PARTES NO COMPARTILHAMENTO) else (echo SEM PARTES NO COMPARTILHAMENTO)`

// buildGate runs one gate of the test of sources of compilation in w, with the sources of
// compilation of the demand in the context, and returns its output. Nothing of a source may come
// back with the workspace of the gate.
func buildGate(t *testing.T, w *WinVM, root string, demand core.Demand, id, command string, sources ...SourceCopy) string {
	t.Helper()
	gates := filepath.Join(root, "runs", id, "gates")
	gitInit(t, gates)
	start := time.Now()
	res, err := w.Check(WithBuildSources(context.Background(), sources), demand, gates, core.Check{Name: id, Kind: "build", TimeoutSeconds: 900, Command: command}, nil)
	t.Logf("%s (%s): %v\n%s", id, time.Since(start).Round(time.Second), err, res.Output)
	if err != nil || !res.Passed {
		t.Fatal(id + ": gate failed")
	}
	noBuildSource(t, id, gates)
	return res.Output
}

// noBuildSource fails when a file of the source of compilation came back with a workspace.
func noBuildSource(t *testing.T, id, workspace string) {
	t.Helper()
	filepath.WalkDir(workspace, func(p string, d os.DirEntry, err error) error {
		if err == nil && (d.Name() == "Comum.pas" || d.Name() == "lib-comum" || d.Name() == "módulo único.pas") {
			t.Fatal(id + ": the source of compilation came back with the workspace: " + p)
		}
		return nil
	})
}

// Sources of compilation in real VMs (decision 31, phase 4). A kept VM: the stage receives the
// source at C:\w\lib-comum, where ..\lib-comum of the workspace leads, and not in C:\w\fontes; a
// gate of the same VM keeps it; a gate that turns the folder into a junction makes the next stage
// receive it again, without following the junction; a new path moves it; a new VM receives it in
// its first gate, without the sources of consultation. The gates of a round in one VM receive it
// once. Nothing of it comes back with a workspace.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=D:/Windows_vm PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run '^TestWindowsVMBuildSource$' -count=1 -timeout 60m
func TestWindowsVMBuildSource(t *testing.T) {
	if os.Getenv("PRAXIS_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs an image with the session agent")
	}
	w, root := realVM(t)
	w.Channel, w.Reuse = ChannelSession, true
	removeTestVMs(t, w)
	files := map[string]string{"src/Comum.pas": "unit Comum;\r\n", "src/módulo único.pas": "unit Unico;\r\n"}
	for i := 0; i < 50; i++ {
		files[fmt.Sprintf("src/comp/c%02d.pas", i)] = strings.Repeat("y", i*41)
	}
	lib := buildCopy(t, "lib", "l1", "../lib-comum", files)
	moved := lib
	moved.Path = "../libs/comum"
	erp := sourceCopy(t, "erp", "c1", map[string]string{"leia me.txt": "original"})
	demand := core.Demand{ID: "compilacao-" + core.ID()[:8], Product: core.Product{Platform: "windows", VMImage: os.Getenv("PRAXIS_VM_TEST_IMAGE")}}
	defer w.Release(demand.ID)
	readLib := `type ..\lib-comum\src\Comum.pas` + "\n" + `if exist C:\w\fontes\lib exit /b 5` + "\n" + `echo gravado>..\lib-comum\gravado-pelo-gate.txt` + "\n" + `del ..\lib-comum\gravado-pelo-gate.txt`

	// The stage: the source of compilation where the project expects it, the one of consultation
	// in C:\w\fontes, the parts gone from the share.
	log := sourceStage(t, w, root, demand, "r1", lookBuild, erp, lib)
	mustContain(t, "r1", log, `lib enviada para C:\w\lib-comum (52 arquivos`, `Fonte de consulta lib: 52 arquivos em C:\w\lib-comum`, "LIB PRESENTE", "COMUM=unit Comum;", "ERP EM FONTES", "LIB: 52 arquivos", "SEM PARTES NO COMPARTILHAMENTO", "Conferencia das fontes de consulta: 2 fonte(s)")
	mustNotContain(t, "r1", log, "LIB EM FONTES", "LIB E LINK")
	noBuildSource(t, "r1", filepath.Join(root, "runs", "r1", "workspace"))

	// A gate of the kept VM keeps it, reads it through ..\lib-comum, and the write it makes and
	// undoes leaves the folder as extracted.
	out := buildGate(t, w, root, demand, "g1", readLib, erp, lib)
	mustContain(t, "g1", out, "lib já estava na VM, no mesmo commit", "unit Comum;")
	mustNotContain(t, "g1", out, "lib enviada")

	// A gate that turns the folder into a junction to another folder: the next stage removes the
	// junction (the target stays) and receives the source again, as a real folder.
	buildGate(t, w, root, demand, "g2", `mkdir C:\w\alvo 2>nul`+"\n"+`echo alvo>C:\w\alvo\alvo.txt`+"\n"+`rd /s /q C:\w\lib-comum`+"\n"+`mklink /J C:\w\lib-comum C:\w\alvo`, erp, lib)
	log = sourceStage(t, w, root, demand, "r2", lookBuild, erp, lib)
	mustContain(t, "r2", log, `lib enviada para C:\w\lib-comum (52 arquivos`, "erp já estava na VM", "COMUM=unit Comum;", "LIB: 52 arquivos", "ALVO INTACTO")
	mustNotContain(t, "r2", log, "LIB E LINK")

	// A new path: the source moves, the old folder goes.
	log = sourceStage(t, w, root, demand, "r3", lookBuild, erp, moved)
	mustContain(t, "r3", log, `lib enviada para C:\w\libs\comum (52 arquivos`, "LIB AUSENTE", "LIBS PRESENTE", "erp já estava na VM")

	// A new VM: its first job is a gate, which receives the source of compilation and nothing else.
	w.Release(demand.ID)
	out = buildGate(t, w, root, demand, "g3", `type ..\libs\comum\src\Comum.pas`+"\n"+`if exist C:\w\fontes\erp exit /b 6`, erp, moved)
	mustContain(t, "g3", out, `lib enviada para C:\w\libs\comum (52 arquivos`, "unit Comum;")
	mustNotContain(t, "g3", out, "erp")

	// The gates of a round in one VM (no kept VM): the source goes once, before the first gate.
	round, roundRoot := realVM(t)
	round.Channel = ChannelSession
	removeTestVMs(t, round)
	gates := filepath.Join(roundRoot, "runs", "s1", "gates")
	gitInit(t, gates)
	d := demand
	d.Product.Checks = []core.Check{
		{Name: "primeira", Kind: "build", TimeoutSeconds: 900, Command: readLib + "\n" + `if exist %S%\fonte.*.tar exit /b 8`},
		{Name: "segunda", Kind: "unit", TimeoutSeconds: 900, Command: readLib + "\n" + `dir /b C:\w\fontes.estado`},
	}
	ctx := WithBuildSources(context.Background(), []SourceCopy{erp, lib})
	start := time.Now()
	session, err := round.OpenGates(ctx, d, gates)
	if err != nil || session == nil {
		t.Fatal(session, err)
	}
	defer session.Close()
	for _, c := range d.Product.Checks {
		res, err := session.Check(ctx, c, nil)
		t.Logf("sessão %s (%s desde a abertura): %v\n%s", c.Name, time.Since(start).Round(time.Second), err, res.Output)
		if err != nil || !res.Passed || !strings.Contains(res.Output, "unit Comum;") {
			t.Fatal(c.Name + ": gate of the round without the source of compilation")
		}
		if c.Name == "segunda" {
			mustContain(t, "segunda", res.Output, "lib.dest", "lib.txt")
			mustNotContain(t, "segunda", res.Output, "erp")
		}
	}
	noBuildSource(t, "s1", gates)
}
