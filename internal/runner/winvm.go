package runner

import (
	"context"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/deploy"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"golang.org/x/crypto/ssh"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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
}

// WinVM runs stages and gates inside a disposable Windows VM (dockurr/windows).
// Every execution boots a copy-on-write disk over a prepared image and discards it,
// so no session, credential or build output survives between stages.
type WinVM struct {
	Root, HostRoot, Instance string
	ImagesDir                string // prepared images, as seen by the Docker daemon
	Image                    string // container image that hosts QEMU
	Network                  string // Docker network shared with the controller; empty publishes SSH on loopback
	User, Password           string
	Boot                     time.Duration
	// Launch boots a VM and returns its command channel. Tests replace it.
	Launch func(ctx context.Context, name, image string, share Share) (Guest, func(), error)
	mu     sync.Mutex
	kvm    bool
}

const guestShare = `\\host.lan\Data`

// The image keeps the installation settings it was created with; a different
// VERSION or LANGUAGE makes the container reinstall Windows instead of booting.
const vmEntry = `set -e
img="/images/$ORCH_IMAGE"
[ -f "$img/storage/data.qcow2" ] || { echo "imagem de VM nao encontrada: $ORCH_IMAGE"; exit 64; }
if [ -f "$img/template.env" ]; then
  tr -d '\r' < "$img/template.env" | grep -E '^[A-Z][A-Z0-9_]*=[A-Za-z0-9._-]*$' > /tmp/template.env || true
  set -a; . /tmp/template.env; set +a
fi
cp "$img"/storage/windows.* /storage/
qemu-img create -q -f qcow2 -b "$img/storage/data.qcow2" -F qcow2 /storage/data.qcow2
exec /usr/bin/tini -s /run/entry.sh`

const guestCopy = ` /R:2 /W:2 /NFL /NDL /NJH /NJS /NP >nul`

func guestScript(body string) []byte {
	lines := []string{
		"@echo off",
		"chcp 65001 >nul",
		"set S=" + guestShare,
		`robocopy %S%\workspace C:\w\workspace /MIR` + guestCopy,
		"if errorlevel 8 (echo Falha ao copiar o workspace para a VM. & exit /b 90)",
		`cd /d C:\w\workspace`,
		body,
		"set RC=%ERRORLEVEL%",
		"cd /d C:\\",
		`robocopy C:\w\workspace %S%\workspace /MIR` + guestCopy,
		"if errorlevel 8 (echo Falha ao devolver o workspace da VM. & exit /b 91)",
		"exit /b %RC%",
		"",
	}
	return []byte(strings.Join(lines, "\r\n"))
}

var executeScript = guestScript(strings.Join([]string{
	// The CLIs refuse to write through the share (reparse point): work on local copies.
	`robocopy %S%\input C:\w\input /E` + guestCopy,
	`robocopy %S%\auth C:\w\auth /E` + guestCopy,
	`if not exist C:\w\out mkdir C:\w\out`,
	`set ORCH_INPUT=C:\w\input`,
	`set ORCH_OUT=C:\w\out`,
	`set ORCH_AUTH=C:\w\auth`,
	`set ORCH_WORKSPACE=C:\w\workspace`,
	`node %S%\adapter.mjs`,
	"set ARC=%ERRORLEVEL%",
	`robocopy C:\w\out %S%\output /E` + guestCopy,
	`if exist C:\w\auth\codex\auth.json copy /y C:\w\auth\codex\auth.json %S%\auth\codex\auth.json >nul`,
	"cmd /c exit %ARC%",
}, "\r\n"))

var checkScript = guestScript(`call %S%\check.cmd`)

func (w *WinVM) host(p string) (string, error) {
	return (&Docker{Root: w.Root, HostRoot: w.HostRoot}).host(p)
}

// Docker Desktop ships KVM as a module that is not loaded on its own.
func (w *WinVM) ensureKVM(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.kvm {
		return nil
	}
	probe := "test -e /dev/kvm || modprobe kvm_amd 2>/dev/null || modprobe kvm_intel 2>/dev/null; test -e /dev/kvm && echo ok"
	out, _ := exec.CommandContext(ctx, "docker", "run", "--rm", "--privileged", "--pid=host", "alpine", "nsenter", "-t", "1", "-m", "--", "sh", "-c", probe).Output()
	if !strings.Contains(string(out), "ok") {
		return errors.New("KVM indisponível no host Docker; verifique a virtualização na BIOS")
	}
	w.kvm = true
	return nil
}

func (w *WinVM) launch(ctx context.Context, name, image string, share Share) (Guest, func(), error) {
	if w.ImagesDir == "" {
		return nil, nil, errors.New("execução Windows não configurada: defina ORCH_VM_IMAGES_DIR")
	}
	if strings.ContainsAny(w.ImagesDir, ",\r\n") {
		return nil, nil, errors.New("pasta de imagens de VM contém caracteres não suportados")
	}
	if err := w.ensureKVM(ctx); err != nil {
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
	args := []string{"run", "-d", "--name", name, "--label", "orquestrador.instance=" + w.Instance,
		"--device", "/dev/kvm", "--device", "/dev/net/tun", "--cap-add", "NET_ADMIN",
		"--env", "ORCH_IMAGE=" + image, "--env", "DISK_FMT=qcow2",
		"--mount", "type=bind,source=" + w.ImagesDir + ",target=/images,readonly"}
	if w.Network != "" {
		args = append(args, "--network", w.Network)
	} else {
		args = append(args, "--publish", "127.0.0.1::22")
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
	guest, err := w.connect(ctx, name)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return guest, func() { guest.Close(); cleanup() }, nil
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

func (w *WinVM) connect(ctx context.Context, name string) (Guest, error) {
	boot := w.Boot
	if boot == 0 {
		boot = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, boot)
	defer cancel()
	// Disposable VM reached only through the Docker host: there is no stable host key to pin.
	config := &ssh.ClientConfig{User: w.User, Auth: []ssh.AuthMethod{ssh.Password(w.Password)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second}
	var last error
	for {
		state, err := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{.State.Running}}", name).Output()
		if err == nil && strings.TrimSpace(string(state)) != "true" {
			logs, _ := exec.Command("docker", "logs", "--tail", "20", name).CombinedOutput()
			return nil, fmt.Errorf("VM encerrou durante a inicialização: %s", tail(strings.TrimSpace(string(logs)), 1500))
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
	session.Stdout, session.Stderr = out, out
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
func (w *WinVM) run(ctx context.Context, name, image string, share Share, limit time.Duration) (string, error) {
	launch := w.Launch
	if launch == nil {
		launch = w.launch
	}
	guest, cleanup, err := launch(ctx, name, image, share)
	if err != nil {
		return "", err
	}
	defer cleanup()
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	buf := &limitedBuffer{}
	err = guest.Run(ctx, guestShare+`\run.cmd`, buf)
	if ctx.Err() != nil {
		return buf.String(), ctx.Err()
	}
	if err != nil {
		return buf.String(), fmt.Errorf("comando na VM terminou com erro: %w", err)
	}
	return buf.String(), nil
}

func (w *WinVM) Execute(ctx context.Context, r Request) (Result, error) {
	root := filepath.Join(w.Root, "runs", r.Run.ID)
	in, out, auth, err := stage(root, r)
	defer os.RemoveAll(auth)
	if err != nil {
		return Result{}, err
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
	share := Share{Root: control, Mounts: map[string]string{"workspace": r.Workspace, "input:ro": in, "output": out, "auth": auth}}
	log, err := w.run(ctx, "oh-"+w.Instance+"-vm-"+r.Run.ID, r.Demand.Product.VMImage, share, 0)
	return collect(root, out, auth, log, err, r)
}

func (w *WinVM) Check(ctx context.Context, demand core.Demand, workspace string, c core.Check) (core.CheckResult, error) {
	start := time.Now()
	id := core.ID()
	result := core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command}
	control := filepath.Join(filepath.Dir(workspace), "vm-"+id)
	err := os.MkdirAll(control, 0700)
	if err == nil {
		defer os.RemoveAll(control)
		command := "@echo off\r\n" + strings.ReplaceAll(strings.ReplaceAll(c.Command, "\r\n", "\n"), "\n", "\r\n") + "\r\n"
		for name, body := range map[string][]byte{"check.cmd": []byte(command), "run.cmd": checkScript} {
			if err == nil {
				err = os.WriteFile(filepath.Join(control, name), body, 0600)
			}
		}
	}
	var log string
	if err == nil {
		log, err = w.run(ctx, "oh-"+w.Instance+"-vm-check-"+id, demand.Product.VMImage, Share{Root: control, Mounts: map[string]string{"workspace": workspace}}, time.Duration(c.TimeoutSeconds)*time.Second)
	}
	result.Passed = err == nil
	result.Output = security.Redact(tail(log, 16000))
	result.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		result.Output += "\n" + err.Error()
	}
	return result, err
}

// Recover runs after the Docker executor removed this installation's containers.
func (w *WinVM) Recover(context.Context) error {
	return os.RemoveAll(filepath.Join(w.Root, "vms"))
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
func (x *Router) Check(ctx context.Context, d core.Demand, workspace string, c core.Check) (core.CheckResult, error) {
	return x.pick(d.Product).Check(ctx, d, workspace, c)
}
func (x *Router) Recover(ctx context.Context) error {
	if err := x.Linux.Recover(ctx); err != nil {
		return err
	}
	return x.Windows.Recover(ctx)
}
