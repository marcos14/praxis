package runner

import (
	"context"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/deploy"
	"github.com/marcos14/praxis/internal/core"
	"golang.org/x/crypto/ssh"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Guest is the command channel into a booted Windows VM.
type Guest interface {
	Run(ctx context.Context, command string, out io.Writer) error
	Close() error
}

// Share is what the guest sees as \\host.lan\Data: Root, plus host directories
// mounted below it. A ":ro" suffix on the name makes that directory read-only.
type Share struct {
	Root   string
	Mounts map[string]string
	Labels []string // docker arguments from UseLabels
}

// WinVM runs stages and gates inside a disposable Windows VM (dockurr/windows): a
// copy-on-write disk over a prepared image, discarded with the VM. With Reuse the VM serves
// all the jobs of one demand (pool.go); without it, every job boots its own, so no session
// or build output survives between stages. A credential never stays in either.
type WinVM struct {
	Root, HostRoot, Instance string
	ImagesDir                string // prepared images, as seen by the Docker daemon
	Image                    string // container image that hosts QEMU
	Network                  string // Docker network shared with the controller; empty publishes SSH on loopback
	User, Password           string
	Boot                     time.Duration
	// Hang is how long the heartbeat of a session job may stay unchanged before the VM is
	// declared hung (PRAXIS_VM_HANG_MINUTES); zero means defaultHang.
	Hang    time.Duration
	Screens *ScreenHub // VMs in progress, watchable from the panel (screen.go); nil: none
	// DiskCache is the QEMU cache mode of the VM disk. The disk is thrown away with the VM,
	// so by default nothing is flushed to the host ("unsafe"): extracting the workspace,
	// booting and building write far less often. "none" restores direct I/O.
	DiskCache string
	// IsolatedGates gives each gate a VM of its own instead of one VM for the round (gates.go).
	IsolatedGates bool
	// Channel is how the command reaches the guest: ChannelSSH (default) or ChannelSession.
	Channel string
	// Reuse keeps one VM for all the jobs of a demand instead of one VM per job (pool.go);
	// only under ChannelSession. Waiting is how many VMs of each image in use wait already
	// booted; Idle, how long the VM of a demand waits for its next job (zero: defaultIdle);
	// MaxVMs, the limit of VMs kept at once, working or not (zero: none).
	Reuse   bool
	Waiting int
	Idle    time.Duration
	MaxVMs  int
	// Admit is the guard of the server (room.go): asked before every boot whether the
	// memory, the processor and the disk hold one more VM, keeping the reserve; with reserve
	// it also counts the VM as booting. nil: no guard. ReadTemplate replaces, in tests, the
	// reading of the template.env of an image.
	Admit        func(need Need, reserve bool) error
	ReadTemplate func(ctx context.Context, image string) (string, error)
	nmu          sync.Mutex
	needs        map[string]imageNeed
	// Launch boots a VM and returns its command channel. Tests replace it.
	Launch func(ctx context.Context, name, image string, share Share) (Guest, func(), error)
	mu     sync.Mutex
	pmu    sync.Mutex // the kept VMs
	pool   map[string]*poolVM
	wanted []string             // images of the products in use (Warm)
	failed map[string]time.Time // last failed boot of a waiting VM, by image
}

const (
	// ChannelSSH runs the command over SSH, in session 0: windows are never shown.
	ChannelSSH = "ssh"
	// ChannelSession runs the command on the desktop of the user logged on at boot. The
	// session agent of the image (deploy/windows/runner/session-agent.cmd) picks up the job
	// that the controller wrote to the share before the boot; output and exit status come
	// back as files. No SSH is involved.
	ChannelSession = "session"
	// sessionProtocol is the oldest session agent this controller works with.
	sessionProtocol = 1
)

// defaultHang is the default limit for a session job without heartbeat. The heartbeat is
// written every 5 s; the margin covers a guest starved by a loaded host and a slow share.
const defaultHang = 5 * time.Minute

// ErrVMHung marks a VM whose session job stopped giving signs of life (frozen guest): a
// failure of the infrastructure, not of the work, which the engine retries once on a new VM.
var ErrVMHung = errors.New("VM travada")

const guestShare = `\\host.lan\Data`

// The image keeps the installation settings it was created with; a different
// VERSION or LANGUAGE makes the container reinstall Windows instead of booting.
const vmEntry = `set -e
img="/images/$PRAXIS_IMAGE"
[ -f "$img/storage/data.qcow2" ] || { echo "imagem de VM nao encontrada: $PRAXIS_IMAGE"; exit 64; }
if [ -f "$img/template.env" ]; then
  tr -d '\r' < "$img/template.env" | grep -E '^[A-Z][A-Z0-9_]*=[A-Za-z0-9._-]*$' > /tmp/template.env || true
  set -a; . /tmp/template.env; set +a
fi
# Samba keeps for the guest a lease on the listing of the shared folder and does not break it
# when the controller writes there from this side: a running VM would not see a new job.
smbd=$(command -v smbd || true)
if [ -n "$smbd" ] && [ "$smbd" != /usr/local/sbin/smbd ]; then
  printf '#!/bin/sh\nexec %s --option="smb3 directory leases=no" "$@"\n' "$smbd" > /usr/local/sbin/smbd && chmod +x /usr/local/sbin/smbd
fi
cp "$img"/storage/windows.* /storage/
qemu-img create -q -f qcow2 -b "$img/storage/data.qcow2" -F qcow2 /storage/data.qcow2
exec /usr/bin/tini -s /run/entry.sh`

const guestCopy = ` /R:2 /W:2 /NFL /NDL /NJH /NJS /NP >nul`

// quietBrowser stops, once in the life of a VM, the self-update of the browser of the machine.
// The image updates its browser by itself minutes after it starts and again every hour, in every
// VM at the same minute: while the new version is installed, and for some ten minutes around it,
// pages do not open (net::ERR_ABORTED) or the browser hangs, in the middle of the job that needed
// them. The VM is disposable and works with the browser its image has. The installer that already
// runs is left to finish: ended halfway, it would leave the machine without a browser. Nothing
// here fails the job.
const browserQuiet = `C:\w\navegador.quieto`

var quietBrowser = []string{
	`if not exist ` + browserQuiet + ` powershell -NoProfile -ExecutionPolicy Bypass -Command "$ErrorActionPreference = 'SilentlyContinue'; Get-ScheduledTask -TaskName 'MicrosoftEdgeUpdate*' | Disable-ScheduledTask | Out-Null; 'edgeupdate', 'edgeupdatem' | ForEach-Object { Stop-Service $_ -Force; Set-Service $_ -StartupType Disabled }; Get-Process MicrosoftEdgeUpdate | Stop-Process -Force" >nul 2>&1`,
	`if not exist ` + browserQuiet + ` copy /y nul ` + browserQuiet + ` >nul`,
}

// guestScript wraps a job: workspace in and out, and the interface robot (deploy/robo) on
// the PATH as the robo command. evidence is the folder robo writes to by default (PRAXIS_EVIDENCE).
func guestScript(evidence, body string) []byte {
	lines := []string{
		"@echo off",
		"chcp 65001 >nul",
		// A VM that serves several jobs (pool.go) gives each one its folder of the share.
		"if not defined S set S=" + guestShare,
		// The workspace travels as one file each way (workspace.go): copying a large
		// repository file by file through the share takes many minutes, and much longer with
		// several VMs at once. Without the archive (older controller data) it is mirrored.
		`if not exist C:\w\workspace mkdir C:\w\workspace`,
		quietBrowser[0],
		quietBrowser[1],
		`if exist %S%\` + workspaceScript + ` (powershell -NoProfile -ExecutionPolicy Bypass -File %S%\` + workspaceScript + ` in || (echo Falha ao extrair o workspace na VM. & exit /b 90)) else (robocopy %S%\workspace C:\w\workspace /MIR` + guestCopy + ` & if errorlevel 8 (echo Falha ao copiar o workspace para a VM. & exit /b 90))`,
		`copy /y nul %S%\` + workspaceMark + ` >nul`,
		// The sources of consultation, outside the workspace (vmsources.go); only a job that has
		// them (or a kept VM that must drop them) has the script. A job never runs without them.
		`if exist %S%\` + sourcesScript + ` (powershell -NoProfile -ExecutionPolicy Bypass -File %S%\` + sourcesScript + ` in || (echo Falha ao preparar as fontes de consulta na VM. & exit /b ` + strconv.Itoa(sourcesExit) + `))`,
		`robocopy %S%\robo C:\w\robo /MIR` + guestCopy,
		"if errorlevel 8 (echo Falha ao copiar o robo de testes para a VM. & exit /b 92)",
		`set "PRAXIS_ROBO=C:\w\robo"`,
		`set "PATH=C:\w\robo;%PATH%"`,
		`set "PRAXIS_EVIDENCE=` + evidence + `"`,
		// The product's test environment (TestEnv.guestFile), read whole-line so values keep
		// leading "=" and special characters; FOR values are not expanded again by cmd.
		`if exist %S%\testenv.txt for /f "usebackq delims=" %%L in ("%S%\testenv.txt") do set "%%L"`,
		`cd /d C:\w\workspace`,
		// The product's setup (Product.SetupCommand): network credentials and drive mappings
		// the build needs, in this same session and with the test environment loaded.
		`if exist %S%\setup.cmd (call %S%\setup.cmd || (echo Falha no comando de preparo da VM do produto. & exit /b 93))`,
		body,
		"set RC=%ERRORLEVEL%",
		"cd /d C:\\",
		// The archive gets its final name only when complete: the controller never reads half of it.
		`copy /y nul %S%\` + workspaceDone + ` >nul`,
		// Only what changed is delivered; when that fails, everything, as one tar.
		`if exist %S%\` + workspaceScript + ` (powershell -NoProfile -ExecutionPolicy Bypass -File %S%\` + workspaceScript + ` out || (tar -cf %S%\` + workspaceOut + `.tmp -C C:\w\workspace . && move /y %S%\` + workspaceOut + `.tmp %S%\` + workspaceOut + ` >nul)) else (robocopy C:\w\workspace %S%\workspace /MIR` + guestCopy + `)`,
		"if errorlevel 8 (echo Falha ao devolver o workspace da VM. & exit /b 91)",
		`if exist %S%\` + workspaceScript + ` if not exist %S%\` + workspaceDelta + ` if not exist %S%\` + workspaceOut + ` (echo Falha ao devolver o workspace da VM. & exit /b 91)`,
		// A kept VM tells which sources the job left as they were extracted; the others go again.
		`if exist %S%\` + sourcesVerify + ` powershell -NoProfile -ExecutionPolicy Bypass -File %S%\` + sourcesScript + ` check`,
		"exit /b %RC%",
		"",
	}
	return []byte(strings.Join(lines, "\r\n"))
}

// executeScript is the job of a stage; repairScript, the one that reopens its session in the
// same VM (repair.go): it keeps the output of the stage, whose evidence the report cites.
var executeScript, repairScript = stageScript("input auth out"), stageScript("input auth")

func stageScript(discard string) []byte {
	return guestScript(`C:\w\out\robo`, stageJob(discard))
}

func stageJob(discard string) string {
	return strings.Join([]string{
		// The CLIs refuse to write through the share (reparse point): work on local copies.
		// A VM that served another job still has its folders: nothing of it reaches this one.
		`for %%D in (` + discard + `) do if exist C:\w\%%D rmdir /s /q C:\w\%%D`,
		`robocopy %S%\input C:\w\input /E` + guestCopy,
		`robocopy %S%\auth C:\w\auth /E` + guestCopy,
		`if not exist C:\w\out mkdir C:\w\out`,
		// The report the controller refused is not the one of a reopening.
		`if exist C:\w\out\report.json del /q C:\w\out\report.json`,
		`set PRAXIS_INPUT=C:\w\input`,
		`set PRAXIS_OUT=C:\w\out`,
		`set PRAXIS_AUTH=C:\w\auth`,
		`set PRAXIS_WORKSPACE=C:\w\workspace`,
		// The conversation of the harness (repair.go): the adapter empties it for a new stage. The
		// conversation of a role (decision 89) comes from the job folder and goes back to it: it never
		// stays in the VM, where the next job may be of another role.
		`if exist %S%\session (if exist ` + guestSession + ` rmdir /s /q ` + guestSession + `)`,
		`if exist %S%\session robocopy %S%\session ` + guestSession + ` /E` + guestCopy,
		`if exist %S%\session if errorlevel 8 (echo Falha ao copiar a sessao do papel para a VM. & exit /b 95)`,
		`set PRAXIS_SESSION=` + guestSession,
		// The file with which the controller ends the harness and not the job (stopAgent).
		`if exist %S%\` + agentStop + ` del /q %S%\` + agentStop,
		`set PRAXIS_STOP=%S%\` + agentStop,
		// Always in the root of the share, also for a job of a kept VM: the prompt names the path.
		`if exist ` + guestShare + `\progress set PRAXIS_PROGRESS=` + guestShare + `\progress`,
		`copy /y nul %S%\agent.started >nul`,
		`node %S%\adapter.mjs`,
		"set ARC=%ERRORLEVEL%",
		`copy /y nul %S%\agent.done >nul`,
		`robocopy C:\w\out %S%\output /E` + guestCopy,
		`if exist %S%\session (robocopy ` + guestSession + ` %S%\session /MIR` + guestCopy + ` & if errorlevel 8 (copy /y nul %S%\session.failed >nul))`,
		`if exist %S%\session if exist ` + guestSession + ` rmdir /s /q ` + guestSession,
		`if exist C:\w\auth\codex\auth.json copy /y C:\w\auth\codex\auth.json %S%\auth\codex\auth.json >nul`,
		// The credential does not stay in a VM that goes on to the next job.
		`if exist C:\w\auth rmdir /s /q C:\w\auth`,
		"cmd /c exit %ARC%",
	}, "\r\n")
}

// The evidence folder starts empty: a VM that kept the workspace has the one of the gate before.
var checkScript = guestScript(`C:\w\workspace\`+core.EvidenceDir, "if exist \"%PRAXIS_EVIDENCE%\" rmdir /s /q \"%PRAXIS_EVIDENCE%\"\r\n"+`call %S%\check.cmd`)

// sessionScript is the job of one boot under ChannelSession, called by the session agent
// after it wrote session.ready. It runs the same run.cmd as the SSH channel, with stdout and
// stderr in separate files (redaction works line by line on each stream) and no console
// input, so a prompt fails instead of waiting. session.exit is renamed into place: when it
// exists, it is complete and both outputs are closed. The heartbeat (aliveScript) runs from a
// local copy, so a slow share never ends it, and "start /b" keeps it in this console: no new
// window, nothing that takes the focus from the desktop the job may be driving.
var sessionScript = []byte(strings.Join([]string{
	"@echo off",
	"chcp 65001 >nul",
	"title Praxis",
	"echo Executando o trabalho do Praxis; a saida segue para o controlador.",
	"set S=" + guestShare,
	`cd /d C:\`,
	`if not exist C:\w mkdir C:\w`,
	`copy /y %S%\alive.cmd C:\w\alive.cmd >nul`,
	`start "" /b cmd /d /c C:\w\alive.cmd`,
	`call %S%\run.cmd <nul >%S%\session.out 2>%S%\session.err`,
	`>%S%\session.tmp echo %ERRORLEVEL%`,
	`move /y %S%\session.tmp %S%\session.exit >nul`,
	"",
}, "\r\n"))

// aliveScript is the heartbeat of a session job: a counter rewritten in the share every 5 s,
// with or without output from the job, until the exit status exists. The controller only
// looks for a change between readings, timed by its own clock: the guest clock differs from
// the host's (often by hours) and stops with a frozen guest. Date and time help a person.
var aliveScript = []byte(strings.Join([]string{
	"@echo off",
	"set N=0",
	":beat",
	`if exist %S%\session.exit exit /b 0`,
	"set /a N+=1",
	`(>%S%\session.alive echo %N% %date% %time%) 2>nul`,
	"ping -n 6 127.0.0.1 >nul",
	"goto beat",
	"",
}, "\r\n"))

func (w *WinVM) host(p string) (string, error) {
	return (&Docker{Root: w.Root, HostRoot: w.HostRoot}).host(p)
}

// Docker Desktop ships KVM as a module that is not loaded on its own, and unloads it with the
// engine: its resource saver stops the Linux VM after some minutes without containers (a long
// snapshot between two stages is enough). So the check runs before every VM, never once.
func (w *WinVM) ensureKVM(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	probe := "test -e /dev/kvm || modprobe kvm_amd 2>/dev/null || modprobe kvm_intel 2>/dev/null; test -e /dev/kvm && echo ok"
	out, _ := exec.CommandContext(ctx, "docker", "run", "--rm", "--privileged", "--pid=host", "alpine", "nsenter", "-t", "1", "-m", "--", "sh", "-c", probe).Output()
	if !strings.Contains(string(out), "ok") {
		return errors.New("KVM indisponível no host Docker; verifique a virtualização na BIOS")
	}
	return nil
}

func (w *WinVM) launch(ctx context.Context, name, image string, share Share) (Guest, func(), error) {
	if w.ImagesDir == "" {
		return nil, nil, errors.New("execução Windows não configurada: defina PRAXIS_VM_IMAGES_DIR")
	}
	if strings.ContainsAny(w.ImagesDir, ",\r\n") {
		return nil, nil, errors.New("pasta de imagens de VM contém caracteres não suportados")
	}
	if err := w.ensureKVM(ctx); err != nil {
		return nil, nil, err
	}
	// The last word before a VM takes memory: the server keeps its reserve.
	if err := w.fits(ctx, image, true); err != nil {
		return nil, nil, err
	}
	dir := filepath.Join(w.Root, "vms", name)
	cleanup := func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		exec.CommandContext(c, "docker", "rm", "-f", name).Run()
		os.RemoveAll(dir)
	}
	storage := filepath.Join(dir, "storage")
	if err := os.MkdirAll(storage, 0700); err != nil {
		return nil, nil, err
	}
	args := []string{"run", "-d", "--name", name, "--label", "praxis.instance=" + w.Instance,
		"--device", "/dev/kvm", "--device", "/dev/net/tun", "--cap-add", "NET_ADMIN",
		"--env", "PRAXIS_IMAGE=" + image, "--env", "DISK_FMT=qcow2",
		"--env", "DISK_CACHE=" + w.diskCache(), "--env", "DISK_IO=" + map[bool]string{true: "native", false: "threads"}[w.diskCache() == "none" || w.diskCache() == "directsync"],
		"--mount", "type=bind,source=" + w.ImagesDir + ",target=/images,readonly"}
	args = append(args, share.Labels...)
	if w.Network != "" {
		args = append(args, "--network", w.Network)
	} else {
		args = append(args, "--publish", "127.0.0.1::22", "--publish", "127.0.0.1::"+vncPort)
	}
	binds := [][2]string{{"/storage", storage}, {"/data", share.Root}}
	for sub, source := range share.Mounts {
		if err := os.MkdirAll(filepath.Join(share.Root, strings.TrimSuffix(sub, ":ro")), 0700); err != nil {
			cleanup()
			return nil, nil, err
		}
		binds = append(binds, [2]string{"/data/" + sub, source})
	}
	for _, b := range binds {
		source, err := w.host(b[1])
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		mount := "type=bind,source=" + source + ",target=" + strings.TrimSuffix(b[0], ":ro")
		if strings.HasSuffix(b[0], ":ro") {
			mount += ",readonly"
		}
		args = append(args, "--mount", mount)
	}
	args = append(args, "--entrypoint", "/bin/sh", w.Image, "-c", vmEntry)
	if out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("criação da VM: %s", strings.TrimSpace(string(out)))
	}
	// Under the session channel run waits for the session agent (fileGuest.Ready), so
	// that a VM that does not take the job is still there to be diagnosed.
	var guest Guest = w.sessionGuest(name, share.Root)
	var err error
	if w.Channel != ChannelSession {
		guest, err = w.connect(ctx, name, w.bootLimit())
	}
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return guest, func() { guest.Close(); cleanup() }, nil
}

func (w *WinVM) diskCache() string {
	if w.DiskCache == "" {
		return "unsafe"
	}
	return w.DiskCache
}

func (w *WinVM) bootLimit() time.Duration {
	if w.Boot == 0 {
		return 10 * time.Minute
	}
	return w.Boot
}

// alive fails when the VM container stopped, with the end of its log.
func alive(ctx context.Context, name string) error {
	state, err := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.State.Running}}", name).Output()
	if err == nil && strings.TrimSpace(string(state)) != "true" {
		logs, _ := exec.Command("docker", "logs", "--tail", "20", name).CombinedOutput()
		return fmt.Errorf("VM encerrou: %s", tail(strings.TrimSpace(string(logs)), 1500))
	}
	return nil
}

// sshUp reports whether the guest's SSH server answers with its banner: Windows is up.
// The port itself accepts connections earlier, through the Docker proxy.
func (w *WinVM) sshUp(ctx context.Context, name string) bool {
	address, err := w.address(ctx, name)
	if err != nil {
		return false
	}
	conn, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	banner := make([]byte, 4)
	_, err = io.ReadFull(conn, banner)
	return err == nil && string(banner) == "SSH-"
}

// awaitSession waits for the session agent to take the job (session.ready in the share).
func (w *WinVM) awaitSession(ctx context.Context, name, dir string) error {
	boot := w.bootLimit()
	ctx, cancel := context.WithTimeout(ctx, boot)
	defer cancel()
	var up time.Time
	for {
		if b, err := os.ReadFile(filepath.Join(dir, "session.ready")); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			version := strings.TrimSpace(string(b))
			if v, err := strconv.Atoi(version); err != nil || v < sessionProtocol {
				return fmt.Errorf("agente de sessão da imagem incompatível (protocolo %q; o controlador requer %d ou mais novo): prepare a imagem com o prepare-runner.cmd atual", tail(version, 20), sessionProtocol)
			}
			return nil
		}
		if err := alive(ctx, name); err != nil {
			return err
		}
		if up.IsZero() && w.sshUp(ctx, name) {
			up = time.Now()
		}
		select {
		case <-ctx.Done():
			// Windows answering on SSH without the marker points to an image without the agent.
			// There is no shorter wait for that: with several VMs booting at once the desktop
			// logon alone takes minutes after SSH is up.
			if ctx.Err() == context.DeadlineExceeded && !up.IsZero() {
				return fmt.Errorf("a imagem não tem o agente de sessão: o Windows respondeu há %s, mas o marcador de pronto (session.ready) não apareceu no limite de boot de %s; prepare a imagem com o prepare-runner.cmd atual ou use PRAXIS_VM_CHANNEL=ssh. Se a imagem tem o agente, o servidor está sobrecarregado: reduza as VMs simultâneas", time.Since(up).Round(time.Second), boot)
			}
			if ctx.Err() == context.DeadlineExceeded {
				return fmt.Errorf("o marcador de pronto do agente de sessão (session.ready) não apareceu em %s: a VM não concluiu o boot ou a imagem não tem o agente de sessão", boot)
			}
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// sessionTaskQuery shows the logon task of the session agent. It finds the task by what it
// runs, not by its name: images prepared before the project was renamed carry another name.
const sessionTaskQuery = `powershell -NoProfile -Command "$t = Get-ScheduledTask | Where-Object { $_.Actions.Arguments -like '*session-agent.cmd*' }; if ($t) { $t | ForEach-Object { schtasks /query /tn ($_.TaskPath + $_.TaskName) /v /fo list } } else { 'nenhuma tarefa agendada executa session-agent.cmd' }"`

// diagnosticCommand explains, over SSH, why the session agent did not take the job or
// why the job hangs: sessions, the agent's task and log, the processes of the desktop
// session with their command lines (what the job is running or waiting on) and the share
// as the guest sees it. Window titles of another session are not visible from SSH.
// The longest part comes first: a gate keeps only the end of its output.
var diagnosticCommand = strings.Join([]string{
	"chcp 65001 >nul",
	"echo == processos da sessao 1",
	`powershell -NoProfile -Command "Get-CimInstance Win32_Process -Filter 'SessionId=1' | Sort-Object ProcessId | Format-Table ProcessId,ParentProcessId,Name,CommandLine -AutoSize | Out-String -Stream -Width 300 | ForEach-Object { $_.TrimEnd() }"`,
	"echo == compartilhamento", "dir " + guestShare,
	"echo == tarefa do agente de sessao", sessionTaskQuery,
	"echo == log do agente de sessao", `type C:\OEM\session-agent.log`,
	"echo == query session", "query session",
}, " & ")

// diagnose collects the diagnostic over SSH, best effort and briefly, under its own time
// limit: the run it explains may have used up its own. SSH stays in the images for this
// supervision role even when stages run on the desktop. A frozen guest does not answer, so
// what the Docker host sees of the VM container always follows; the error is SSH's.
func (w *WinVM) diagnose(name string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var out strings.Builder
	guest, err := w.connect(ctx, name, 30*time.Second)
	if err == nil {
		guest.Run(ctx, diagnosticCommand, &limitedWriter{w: &out, n: 48 << 10})
		guest.Close()
	} else {
		fmt.Fprintf(&out, "== SSH sem resposta: %v\r\n", err)
	}
	out.WriteString(hostView(name))
	return out.String(), err
}

// hostView is what the Docker host sees of a VM container, which answers even when the
// guest is frozen: state, CPU and memory (a frozen guest often keeps one core busy) and the
// end of the container log.
func hostView(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var out strings.Builder
	out.WriteString("== container da VM visto pelo host\r\n")
	for _, args := range [][]string{
		{"inspect", "-f", "estado={{.State.Status}} pausado={{.State.Paused}} iniciado={{.State.StartedAt}}", name},
		{"stats", "--no-stream", "--format", "cpu={{.CPUPerc}} memoria={{.MemUsage}} ({{.MemPerc}}) processos={{.PIDs}}", name},
		{"logs", "--tail", "15", name},
	} {
		b, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if text := strings.TrimSpace(string(b)); text != "" {
			out.WriteString(tail(text, 3000) + "\r\n")
		} else if err != nil {
			fmt.Fprintf(&out, "docker %s: %v\r\n", args[0], err)
		}
	}
	return out.String()
}

// limitedWriter keeps the first n bytes and discards the rest.
type limitedWriter struct {
	w io.Writer
	n int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if keep := min(len(p), l.n); keep > 0 {
		l.w.Write(p[:keep])
		l.n -= keep
	}
	return len(p), nil
}

// fileGuest follows the job that the session agent runs: it streams session.out and
// session.err as they grow and ends when session.exit appears, or when the heartbeat
// (session.alive) stays unchanged for longer than hang.
type fileGuest struct {
	dir      string
	hang     time.Duration
	ready    func(context.Context) error // waits for the session agent to take the job
	alive    func(context.Context) error
	diagnose func() (string, error)
}

func (w *WinVM) sessionGuest(name, dir string) *fileGuest {
	hang := w.Hang
	if hang == 0 {
		hang = defaultHang
	}
	return &fileGuest{
		dir:      dir,
		hang:     hang,
		ready:    func(ctx context.Context) error { return w.awaitSession(ctx, name, dir) },
		alive:    func(ctx context.Context) error { return alive(ctx, name) },
		diagnose: func() (string, error) { return w.diagnose(name) },
	}
}

func (g *fileGuest) Close() error                    { return nil }
func (g *fileGuest) Ready(ctx context.Context) error { return g.ready(ctx) }
func (g *fileGuest) Diagnose() (string, error)       { return g.diagnose() }

// exitError is a job that ended with a non-zero exit status: no diagnostic is needed.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("processo terminou com código %d", e.code) }

// roughly writes a duration in whole minutes, or seconds below one minute.
func roughly(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}

// Run ignores command: under the session channel the job was written before the boot.
func (g *fileGuest) Run(ctx context.Context, _ string, out io.Writer) error {
	stdout, stderr := splitOutput(out)
	outputs := []*growingFile{{path: filepath.Join(g.dir, "session.out"), w: stdout}, {path: filepath.Join(g.dir, "session.err"), w: stderr}}
	defer func() {
		for _, f := range outputs {
			f.close()
		}
	}()
	// Run starts once the agent took the job; the first heartbeat follows within seconds.
	beat, beatAt := "", time.Now()
	for tick := 1; ; tick++ {
		// Read the exit status first: once it exists, both outputs are complete.
		status, statusErr := os.ReadFile(filepath.Join(g.dir, "session.exit"))
		for _, f := range outputs {
			f.copy()
		}
		if statusErr == nil {
			code, err := strconv.Atoi(strings.TrimSpace(string(status)))
			if err != nil {
				return fmt.Errorf("código de saída ilegível: %q", tail(string(status), 20))
			}
			if code != 0 {
				return &exitError{code}
			}
			return nil
		}
		// A change counts, never the time written in it (guest clock). An empty read is a
		// write in progress.
		if b, err := os.ReadFile(filepath.Join(g.dir, "session.alive")); err == nil && strings.TrimSpace(string(b)) != "" && string(b) != beat {
			beat, beatAt = string(b), time.Now()
		}
		if idle := time.Since(beatAt); idle > g.hang {
			return fmt.Errorf("%w: sem sinal de vida há %s", ErrVMHung, roughly(idle))
		}
		if tick%5 == 0 {
			if err := g.alive(ctx); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// growingFile copies what was appended to a file since the last call.
type growingFile struct {
	path string
	w    io.Writer
	f    *os.File
}

func (g *growingFile) copy() {
	if g.f == nil {
		f, err := os.Open(g.path)
		if err != nil {
			return // not created yet
		}
		g.f = f
	}
	io.Copy(g.w, g.f)
}

func (g *growingFile) close() {
	if g.f != nil {
		g.f.Close()
	}
}

func (w *WinVM) address(ctx context.Context, name string) (string, error) {
	if w.Network != "" {
		out, err := exec.CommandContext(ctx, "docker", "inspect", "-f", `{{(index .NetworkSettings.Networks "`+w.Network+`").IPAddress}}`, name).Output()
		if ip := strings.TrimSpace(string(out)); err == nil && net.ParseIP(ip) != nil {
			return net.JoinHostPort(ip, "22"), nil
		}
		return "", errors.New("VM sem endereço na rede " + w.Network)
	}
	out, err := exec.CommandContext(ctx, "docker", "port", name, "22/tcp").Output()
	if fields := strings.Fields(string(out)); err == nil && len(fields) > 0 {
		return fields[0], nil
	}
	return "", errors.New("porta SSH da VM não publicada")
}

func (w *WinVM) connect(ctx context.Context, name string, boot time.Duration) (Guest, error) {
	ctx, cancel := context.WithTimeout(ctx, boot)
	defer cancel()
	// Disposable VM reached only through the Docker host: there is no stable host key to pin.
	config := &ssh.ClientConfig{User: w.User, Auth: []ssh.AuthMethod{ssh.Password(w.Password)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second}
	var last error
	for {
		if err := alive(ctx, name); err != nil {
			return nil, err
		}
		if address, err := w.address(ctx, name); err != nil {
			last = err
		} else if conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", address); err != nil {
			last = err
		} else {
			conn.SetDeadline(time.Now().Add(20 * time.Second))
			c, chans, reqs, err := ssh.NewClientConn(conn, address, config)
			if err == nil {
				conn.SetDeadline(time.Time{})
				return &sshGuest{ssh.NewClient(c, chans, reqs)}, nil
			}
			conn.Close()
			last = err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("VM não respondeu por SSH em %s: %v", boot, last)
		case <-time.After(5 * time.Second):
		}
	}
}

type sshGuest struct{ client *ssh.Client }

func (g *sshGuest) Close() error { return g.client.Close() }
func (g *sshGuest) Run(ctx context.Context, command string, out io.Writer) error {
	session, err := g.client.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	// The session copies stdout and stderr concurrently, as they arrive.
	session.Stdout, session.Stderr = splitOutput(out)
	done := make(chan error, 1)
	go func() { done <- session.Run(command) }()
	select {
	case err = <-done:
		return err
	case <-ctx.Done():
		g.client.Close()
		<-done
		return ctx.Err()
	}
}

// run boots a VM for one command. The boot is bounded by Boot; limit bounds only the command.
// The guest's output reaches out as it is produced.
func (w *WinVM) run(ctx context.Context, name, image string, share Share, limit time.Duration, out io.Writer) error {
	if limit == 0 {
		defer watchAgent(ctx, share.Root)()
	}
	launch := w.Launch
	if launch == nil {
		launch = w.launch
	}
	// Only a job file makes the session agent act: under SSH it finds none and ends, and
	// there is no heartbeat.
	if w.Channel == ChannelSession {
		for file, body := range map[string][]byte{"alive.cmd": aliveScript, "session.cmd": sessionScript} {
			if err := os.WriteFile(filepath.Join(share.Root, file), body, 0600); err != nil {
				return err
			}
		}
	}
	started := time.Now()
	guest, cleanup, err := launch(ctx, name, image, share)
	if err != nil {
		return infrastructure(err)
	}
	defer cleanup()
	parent := ctx
	if s, ok := guest.(sessionChannel); ok {
		if err := s.Ready(ctx); err != nil {
			return infrastructure(diagnosed(parent, s, out, err))
		}
	}
	// Where the time of a VM job goes: boot, workspace in, the job itself and workspace out.
	ready := time.Now()
	defer func() {
		at := func(file string) time.Time {
			if info, err := os.Stat(filepath.Join(share.Root, file)); err == nil {
				return info.ModTime()
			}
			return time.Time{}
		}
		// The list of the delivery is written straight to the share; the zip keeps the time of
		// the copy made inside the VM, on the clock and time zone of the guest.
		in, done, back, end := at(workspaceMark), at(workspaceDone), at(workspaceChange), time.Now()
		if back.IsZero() {
			back = at(workspaceOut)
		}
		phases := []any{"vm", name, "boot", ready.Sub(started).Round(time.Second).String()}
		if !in.IsZero() {
			phases = append(phases, "workspace_entrada", in.Sub(ready).Round(time.Second).String())
			sources, placed := sourcePhases(share.Root, in)
			phases = append(phases, sources...)
			if placed.IsZero() {
				placed = in
			}
			if !done.IsZero() {
				phases = append(phases, "trabalho", done.Sub(placed).Round(time.Second).String())
				if !back.IsZero() {
					phases = append(phases, "workspace_saida", back.Sub(done).Round(time.Second).String())
				}
			}
		}
		slog.Info("Fases da VM", append(phases, "total", end.Sub(started).Round(time.Second).String())...)
	}()
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	if limit == 0 {
		StartAgentDeadline(ctx)
	}
	err = guest.Run(ctx, guestShare+`\run.cmd`, out)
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
	// A job that timed out, hung or ended without exit status is diagnosed before the VM goes.
	var exit *exitError
	if s, ok := guest.(sessionChannel); ok && !errors.As(err, &exit) {
		return diagnosed(parent, s, out, err)
	}
	return err
}

// sessionChannel is the guest of ChannelSession: the job starts on its own at boot.
type sessionChannel interface {
	Ready(context.Context) error
	Diagnose() (string, error)
}

// diagnosed writes the diagnostic of a session-channel failure to the output, where it is
// redacted like the job's own output, and points the error to it. A run cancelled by the
// controller is not diagnosed; one whose time limit (of the stage, of the demand) expired is.
// No fallback to running the job over SSH: a stage that silently moved to session 0 would
// break interface tests in a confusing way.
func diagnosed(parent context.Context, s sessionChannel, out io.Writer, err error) error {
	if errors.Is(parent.Err(), context.Canceled) {
		return err
	}
	text, derr := s.Diagnose()
	if text != "" {
		// Some cmd messages keep the OEM code page despite chcp 65001.
		text = strings.ToValidUTF8(text, "?")
		io.WriteString(out, "\n--- diagnóstico da VM (canal de sessão) ---\n"+text+"\n--- fim do diagnóstico ---\n")
	}
	switch {
	case derr == nil:
		return fmt.Errorf("%w (diagnóstico da VM por SSH na saída da execução)", err)
	case text != "":
		return fmt.Errorf("%w (diagnóstico por SSH indisponível: %v; estado do container da VM na saída da execução)", err, derr)
	}
	return fmt.Errorf("%w (diagnóstico por SSH indisponível: %v)", err, derr)
}

func (w *WinVM) Execute(ctx context.Context, r Request) (Result, error) {
	r.resume = false
	return w.execute(ctx, r)
}

// execute runs the stage in a VM, or reopens its session in the VM that ran it (r.resume,
// only a kept one: Repair).
func (w *WinVM) execute(ctx context.Context, r Request) (Result, error) {
	SetPhase(ctx, "preparation")
	r.testEnv = TestEnvFrom(ctx)
	if !r.resume && !r.continues() {
		r.Prompt += windowsSessionNote(w.Channel == ChannelSession)
	}
	root := filepath.Join(w.Root, "runs", r.Run.ID)
	defer os.RemoveAll(filepath.Join(root, "input", core.PrerequisiteSupplementsDir))
	in, out, auth, err := stage(root, r)
	defer os.RemoveAll(auth)
	if err != nil {
		return Result{}, err
	}
	if r.resume {
		// The report the controller refused is not the one of this reopening.
		if err = os.Remove(filepath.Join(out, "report.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Result{}, err
		}
	}
	control := filepath.Join(root, "vm")
	if err = os.MkdirAll(control, 0700); err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(control)
	for name, body := range map[string][]byte{"adapter.mjs": deploy.Adapter, "run.cmd": executeScript} {
		if err = os.WriteFile(filepath.Join(control, name), body, 0600); err != nil {
			return Result{}, err
		}
	}
	if err = writeRobo(control); err != nil {
		return Result{}, err
	}
	if err = writeTestEnv(control, r.testEnv); err != nil {
		return Result{}, err
	}
	if err = writeSetup(control, r.Demand.Product); err != nil {
		return Result{}, err
	}
	share := Share{Root: control, Mounts: map[string]string{"workspace": r.Workspace, "input:ro": in, "output": out, "auth": auth}, Labels: UseLabels(r.Demand.ID, "stage", string(r.Run.Stage), r.Demand.Product.VMImage)}
	if r.Progress != "" {
		share.Mounts["progress"] = r.Progress
	}
	if r.Session != "" && keepsSession(r) && !w.kept() {
		// A VM of one job reaches the folder of the role directly (decision 89).
		if err = os.MkdirAll(r.Session, 0700); err != nil {
			return Result{}, err
		}
		share.Mounts["session"] = r.Session
	}
	open := newRunStream
	if r.resume {
		open = appendRunStream
	}
	stream, err := open(root, r.secrets())
	if err != nil {
		return Result{}, err
	}
	if w.kept() {
		returned, saved := false, false
		var bench VMBench
		r.workspaceReturned, r.sessionSaved, r.vmBench = &returned, &saved, &bench
		err = w.executeKept(ctx, r, in, out, auth, stream)
		SetPhase(ctx, "collection")
		if !returned && err == nil && (r.Run.Stage == core.Development || r.Run.Stage == core.Testing) {
			err = errors.New("VM não entregou workspace completo; parecer não pode aprovar a etapa")
		}
		result, collectErr := collect(root, out, auth, stream, BudgetError(ctx, err), r)
		result.CheckpointPatchOnly = !returned
		result.SessionSaved = saved
		if bench.Reason != "" {
			result.VMBench = &bench
		}
		return result, collectErr
	}
	name := "praxis-" + w.Instance + "-vm-" + r.Run.ID
	defer w.watchScreen(name, ScreenInfo{DemandID: r.Demand.ID, Kind: "stage", RunID: r.Run.ID})()
	if err = sendWorkspace(ctx, control, r.Workspace); err != nil {
		stream.Close()
		return Result{}, err
	}
	// A new VM receives every source of the stage; the building counts in the time of the stage.
	sources := stageSources(r.Sources)
	sent, err := writeSources(ctx, control, sources, nil, false)
	if err != nil {
		stream.Close()
		return Result{}, err
	}
	reportSources(stream, name, sent)
	err = sourceFailure(control, sources, w.run(ctx, name, r.Demand.Product.VMImage, share, 0, stream))
	SetPhase(ctx, "collection")
	collection := ctx
	if err != nil && !environmentStopped(err) {
		err = BeginRecovery(ctx, err)
		var finish context.CancelFunc
		collection, finish = RecoveryContext(ctx)
		defer finish()
	}
	_, deltaErr := os.Lstat(filepath.Join(control, workspaceDelta))
	_, fullErr := os.Lstat(filepath.Join(control, workspaceOut))
	back := returnWorkspaceContext(collection, control, r.Workspace)
	if back != nil && err == nil {
		err = back
	}
	if deltaErr != nil && fullErr != nil && err == nil && (r.Run.Stage == core.Development || r.Run.Stage == core.Testing) {
		err = errors.New("VM não entregou workspace completo; parecer não pode aprovar a etapa")
	}
	result, collectErr := collect(root, out, auth, stream, BudgetError(ctx, err), r)
	result.CheckpointPatchOnly = back != nil || (deltaErr != nil && fullErr != nil)
	_, failed := os.Stat(filepath.Join(control, "session.failed"))
	result.SessionSaved = r.Session != "" && failed != nil
	return result, collectErr
}

func (w *WinVM) Check(ctx context.Context, demand core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	start := time.Now()
	id := core.ID()
	result := core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command}
	if w.kept() {
		stream := NewStream(TestEnvFrom(ctx).Values(), live)
		err := w.checkKept(ctx, demand, workspace, c, stream)
		stream.Close()
		result.Passed = err == nil
		// Some cmd messages keep the OEM code page despite chcp 65001.
		result.Output = strings.ToValidUTF8(stream.Tail(16000), "?")
		result.DurationMS = time.Since(start).Milliseconds()
		if err != nil {
			result.Output += "\n" + err.Error()
		}
		return result, err
	}
	control := filepath.Join(filepath.Dir(workspace), "vm-"+id)
	err := os.MkdirAll(control, 0700)
	if err == nil {
		defer os.RemoveAll(control)
		// The cases a human waived in this check (waived.go): robo leaves them out.
		check, cerr := waivedCmd(c.Command, WaivedCasesFrom(ctx, c.Name), control, "waived.txt")
		err = cerr
		for name, body := range map[string][]byte{"check.cmd": check, "run.cmd": checkScript} {
			if err == nil {
				err = os.WriteFile(filepath.Join(control, name), body, 0600)
			}
		}
		if err == nil {
			err = writeRobo(control)
		}
		if err == nil {
			err = writeTestEnv(control, TestEnvFrom(ctx))
		}
		if err == nil {
			err = writeSetup(control, demand.Product)
		}
		if err == nil {
			err = sendWorkspace(ctx, control, workspace)
		}
	}
	stream := NewStream(TestEnvFrom(ctx).Values(), live)
	// The sources of compilation of the demand, where the project expects them; the VM of this
	// gate is new, so it receives them whole.
	build := stageSources(BuildSourcesFrom(ctx))
	if err == nil {
		var sent []sourceSent
		if sent, err = writeSources(ctx, control, build, nil, false); err == nil {
			reportSources(stream, "praxis-"+w.Instance+"-vm-check-"+id, sent)
		}
	}
	if err != nil {
		err = infrastructure(err)
	}
	if err == nil {
		defer w.watchScreen("praxis-"+w.Instance+"-vm-check-"+id, ScreenInfo{DemandID: demand.ID, Kind: "gate", Gate: c.Name})()
		err = sourceFailure(control, build, w.run(ctx, "praxis-"+w.Instance+"-vm-check-"+id, demand.Product.VMImage, Share{Root: control, Mounts: map[string]string{"workspace": workspace}, Labels: UseLabels(demand.ID, "gate", c.Name, demand.Product.VMImage)}, time.Duration(c.TimeoutSeconds)*time.Second, stream))
		if back := returnWorkspaceContext(ctx, control, workspace); back != nil && err == nil {
			err = infrastructure(back)
		}
	}
	stream.Close()
	result.Passed = err == nil
	result.Output = stream.Tail(16000)
	result.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		result.Output += "\n" + err.Error()
	}
	return result, err
}

// Recover runs after the Docker executor removed this installation's containers.
// Control directories left by an interrupted run go too: under the session channel they
// hold the raw, unredacted guest output.
func (w *WinVM) Recover(context.Context) error {
	for _, pattern := range []string{"vm", "vm-*"} {
		dirs, _ := filepath.Glob(filepath.Join(w.Root, "runs", "*", pattern))
		for _, dir := range dirs {
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
		}
	}
	// The kept VMs went with the containers; their shares hold raw output too.
	w.pmu.Lock()
	w.pool = nil
	w.pmu.Unlock()
	if err := os.RemoveAll(filepath.Join(w.Root, "pool")); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(w.Root, "vms"))
}

// writeTestEnv puts the test environment in the control directory of one VM execution,
// which is removed when it ends (and on recovery); nothing is written without variables.
func writeTestEnv(control string, env TestEnv) error {
	if len(env) == 0 {
		return nil
	}
	return os.WriteFile(filepath.Join(control, "testenv.txt"), env.guestFile(), 0600)
}

// writeSetup puts the product's setup command in the control directory, where the job script
// calls it before the work; nothing is written without a command.
func writeSetup(control string, p core.Product) error {
	if p.SetupCommand == "" {
		return nil
	}
	return os.WriteFile(filepath.Join(control, "setup.cmd"), cmdFile(p.SetupCommand), 0600)
}

// cmdFile is a command of the registration as a .cmd file: no echo and CRLF line ends.
func cmdFile(command string) []byte {
	return []byte("@echo off\r\n" + strings.ReplaceAll(strings.ReplaceAll(command, "\r\n", "\n"), "\n", "\r\n") + "\r\n")
}

// Router sends each product to the executor of its platform.
type Router struct{ Linux, Windows Executor }

func (x *Router) pick(p core.Product) Executor {
	if p.Windows() {
		return x.Windows
	}
	return x.Linux
}
func (x *Router) Execute(ctx context.Context, r Request) (Result, error) {
	return x.pick(r.Demand.Product).Execute(ctx, r)
}
func (x *Router) Check(ctx context.Context, d core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	return x.pick(d.Product).Check(ctx, d, workspace, c, live)
}
func (x *Router) Recover(ctx context.Context) error {
	if err := x.Linux.Recover(ctx); err != nil {
		return err
	}
	return x.Windows.Recover(ctx)
}
