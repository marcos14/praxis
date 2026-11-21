package runner

import (
	"context"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Request struct {
	Demand     core.Demand
	Run        core.Run
	Agent      core.Agent
	Credential string
	Workspace  string
	Prompt     string
	Patch      []byte
	// Attachment is the demand's support zip (core.AttachmentPath), extracted read-only
	// into input/anexos; empty when the demand has none.
	Attachment string
}
type Result struct {
	Report              core.Report
	RefreshedCredential string
}
type Executor interface {
	Execute(context.Context, Request) (Result, error)
	// Check runs a product gate. live, when not nil, receives each redacted output
	// line as it is produced.
	Check(ctx context.Context, demand core.Demand, workspace string, check core.Check, live io.Writer) (core.CheckResult, error)
	Recover(context.Context) error
}
type Docker struct{ Root, HostRoot, Instance string }

func (d *Docker) host(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(d.Root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("montagem fora da pasta de dados")
	}
	if d.HostRoot != "" {
		p = strings.TrimRight(d.HostRoot, "/\\") + "/" + filepath.ToSlash(rel)
	}
	if strings.ContainsAny(p, ",\r\n") {
		return "", errors.New("caminho de montagem contém caracteres não suportados")
	}
	return p, nil
}

func accessible(dir string) error {
	return filepath.Walk(dir, func(p string, i os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if runtime.GOOS != "windows" {
			return os.Chown(p, 1000, 1000)
		}
		return nil
	})
}
func (d *Docker) container(ctx context.Context, name, image string, mounts map[string]string, env []string, args []string, input string, out io.Writer) error {
	create := []string{"create", "--name", name, "--label", "orquestrador.instance=" + d.Instance, "--init", "--user", "1000:1000", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=256", "--memory=4g", "--cpus=2", "--read-only", "--tmpfs", "/tmp:rw,nosuid,size=1g", "--tmpfs", "/home/agent:rw,nosuid,uid=1000,gid=1000,mode=0700,size=512m", "--workdir", "/workspace", "-i", "--env", "HOME=/home/agent", "--env", "GIT_CONFIG_COUNT=1", "--env", "GIT_CONFIG_KEY_0=safe.directory", "--env", "GIT_CONFIG_VALUE_0=/workspace"}
	for target, source := range mounts {
		host, err := d.host(source)
		if err != nil {
			return err
		}
		mount := "type=bind,source=" + host + ",target=" + strings.TrimSuffix(target, ":ro")
		if strings.HasSuffix(target, ":ro") {
			mount += ",readonly"
		}
		create = append(create, "--mount", mount)
	}
	for _, e := range env {
		create = append(create, "--env", e)
	}
	create = append(create, "--entrypoint", args[0], image)
	create = append(create, args[1:]...)
	cmd := exec.CommandContext(ctx, "docker", create...)
	created, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("criação do container: %s", strings.TrimSpace(string(created)))
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec.CommandContext(cleanup, "docker", "rm", "-f", name).Run()
	}()
	cmd = exec.CommandContext(ctx, "docker", "start", "-a", "-i", name)
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout, cmd.Stderr = splitOutput(out)
	err = cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("container terminou com erro: %w", err)
	}
	return nil
}
func (d *Docker) Execute(ctx context.Context, r Request) (Result, error) {
	root := filepath.Join(d.Root, "runs", r.Run.ID)
	in, out, auth, err := stage(root, r)
	defer os.RemoveAll(auth)
	if err != nil {
		return Result{}, err
	}
	for _, p := range []string{in, out, auth} {
		if err := accessible(p); err != nil {
			return Result{}, err
		}
	}
	stream, err := newRunStream(root, security.CredentialValues(r.Credential))
	if err != nil {
		return Result{}, err
	}
	err = d.container(ctx, "oh-"+d.Instance+"-"+r.Run.ID, r.Demand.Product.RunnerImage, map[string]string{"/workspace": r.Workspace, "/input:ro": in, "/out": out, "/auth": auth}, nil, []string{"node", "/opt/orchestrator/adapter.mjs"}, "", stream)
	return collect(root, out, auth, stream, err, r)
}
func (d *Docker) Check(ctx context.Context, demand core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	// Gates receive no run credential: the generic secret patterns still apply. Evidence
	// files go to ORCH_EVIDENCE, which the engine moves to the run's artifacts.
	stream := NewStream(nil, live)
	err := d.container(ctx, "oh-"+d.Instance+"-check-"+core.ID(), demand.Product.RunnerImage, map[string]string{"/workspace": workspace}, []string{"ORCH_EVIDENCE=/workspace/" + core.EvidenceDir}, []string{"/bin/sh", "-lc", c.Command}, "", stream)
	stream.Close()
	r := core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: err == nil, Output: stream.Tail(16000), DurationMS: time.Since(start).Milliseconds()}
	if err != nil {
		r.Output += "\n" + err.Error()
	}
	return r, err
}
func (d *Docker) Recover(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "docker", "ps", "-aq", "--filter", "label=orquestrador.instance="+d.Instance)
	b, err := cmd.Output()
	if err != nil {
		return errors.New("Docker indisponível; verifique o daemon antes de executar demandas")
	}
	for _, id := range strings.Fields(string(b)) {
		if err = exec.CommandContext(ctx, "docker", "rm", "-f", id).Run(); err != nil {
			return err
		}
	}
	return cleanupAuth(d.Root)
}

// A hard controller stop cannot run Execute's defer. Remove abandoned credentials
// only after Recover has stopped every container belonging to this installation.
func cleanupAuth(dataRoot string) error {
	root, err := filepath.Abs(filepath.Join(dataRoot, "runs"))
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		target := filepath.Join(root, entry.Name(), "auth")
		rel, err := filepath.Rel(root, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return errors.New("caminho inválido na limpeza de credenciais")
		}
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	}
	return nil
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
