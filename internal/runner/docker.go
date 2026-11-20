package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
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
}
type Result struct {
	Report              core.Report
	RefreshedCredential string
}
type Executor interface {
	Execute(context.Context, Request) (Result, error)
	Check(context.Context, core.Demand, string, core.Check) (core.CheckResult, error)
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

type limitedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	left := (4 << 20) - b.b.Len()
	if left > 0 {
		if len(p) > left {
			p = p[:left]
		}
		b.b.Write(p)
	}
	return n, nil
}
func (b *limitedBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }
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
func (d *Docker) container(ctx context.Context, name, image string, mounts map[string]string, args []string, input string) (string, error) {
	create := []string{"create", "--name", name, "--label", "orquestrador.instance=" + d.Instance, "--init", "--user", "1000:1000", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=256", "--memory=4g", "--cpus=2", "--read-only", "--tmpfs", "/tmp:rw,nosuid,size=1g", "--tmpfs", "/home/agent:rw,nosuid,uid=1000,gid=1000,mode=0700,size=512m", "--workdir", "/workspace", "-i", "--env", "HOME=/home/agent", "--env", "GIT_CONFIG_COUNT=1", "--env", "GIT_CONFIG_KEY_0=safe.directory", "--env", "GIT_CONFIG_VALUE_0=/workspace"}
	for target, source := range mounts {
		host, err := d.host(source)
		if err != nil {
			return "", err
		}
		mount := "type=bind,source=" + host + ",target=" + strings.TrimSuffix(target, ":ro")
		if strings.HasSuffix(target, ":ro") {
			mount += ",readonly"
		}
		create = append(create, "--mount", mount)
	}
	create = append(create, "--entrypoint", args[0], image)
	create = append(create, args[1:]...)
	cmd := exec.CommandContext(ctx, "docker", create...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("criação do container: %s", strings.TrimSpace(string(out)))
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec.CommandContext(cleanup, "docker", "rm", "-f", name).Run()
	}()
	cmd = exec.CommandContext(ctx, "docker", "start", "-a", "-i", name)
	cmd.Stdin = strings.NewReader(input)
	buf := &limitedBuffer{}
	cmd.Stdout = buf
	cmd.Stderr = buf
	err = cmd.Run()
	if ctx.Err() != nil {
		return buf.String(), ctx.Err()
	}
	if err != nil {
		return buf.String(), fmt.Errorf("container terminou com erro: %w", err)
	}
	return buf.String(), nil
}
func (d *Docker) Execute(ctx context.Context, r Request) (Result, error) {
	var result Result
	root := filepath.Join(d.Root, "runs", r.Run.ID)
	in := filepath.Join(root, "input")
	out := filepath.Join(root, "output")
	auth := filepath.Join(root, "auth")
	for _, p := range []string{in, out, auth} {
		if err := os.MkdirAll(p, 0700); err != nil {
			return result, err
		}
	}
	defer os.RemoveAll(auth)
	files := map[string][]byte{
		filepath.Join(in, "prompt.txt"):   []byte(r.Prompt),
		filepath.Join(in, "schema.json"):  []byte(ReportSchema),
		filepath.Join(in, "change.patch"): r.Patch,
		filepath.Join(in, "mcp.json"):     []byte(`{"mcpServers":{}}`),
		filepath.Join(in, "request.json"): []byte(core.JSON(map[string]string{"harness": r.Agent.Harness, "model": r.Agent.Model, "auth_mode": r.Agent.AuthMode, "stage": string(r.Run.Stage)})),
	}
	for p, b := range files {
		if err := os.WriteFile(p, b, 0600); err != nil {
			return result, err
		}
	}
	if r.Agent.AuthMode == "codex_auth_json" {
		if err := os.MkdirAll(filepath.Join(auth, "codex"), 0700); err != nil {
			return result, err
		}
		if err := os.WriteFile(filepath.Join(auth, "codex", "auth.json"), []byte(r.Credential), 0600); err != nil {
			return result, err
		}
	} else {
		if err := os.WriteFile(filepath.Join(auth, "credential.json"), []byte(core.JSON(map[string]string{"value": r.Credential})), 0600); err != nil {
			return result, err
		}
	}
	for _, p := range []string{in, out, auth} {
		if err := accessible(p); err != nil {
			return result, err
		}
	}
	log, err := d.container(ctx, "oh-"+d.Instance+"-"+r.Run.ID, r.Demand.Product.RunnerImage, map[string]string{"/workspace": r.Workspace, "/input:ro": in, "/out": out, "/auth": auth}, []string{"node", "/opt/orchestrator/adapter.mjs"}, "")
	secrets := security.CredentialValues(r.Credential)
	if r.Agent.AuthMode == "codex_auth_json" {
		if p, e := security.SafeFile(auth, "codex/auth.json"); e == nil {
			if info, e := os.Stat(p); e == nil && info.Size() <= 1<<20 {
				if b, e := os.ReadFile(p); e == nil && json.Valid(b) {
					result.RefreshedCredential = string(b)
					secrets = append(secrets, security.CredentialValues(string(b))...)
				}
			}
		}
	}
	if e := os.WriteFile(filepath.Join(root, "run.log"), []byte(security.Redact(log, secrets...)), 0600); e != nil {
		return result, e
	}
	if err != nil {
		return result, fmt.Errorf("%w: %s", err, security.Redact(tail(log, 3000), secrets...))
	}
	reportFile, err := security.SafeFile(out, "report.json")
	if err != nil {
		return result, errors.New("parecer ausente ou fora da pasta de artefatos")
	}
	info, err := os.Stat(reportFile)
	if err != nil || info.Size() > 1<<20 {
		return result, errors.New("parecer ausente ou excede limite")
	}
	b, err := os.ReadFile(reportFile)
	if err != nil {
		return result, errors.New("harness não produziu parecer estruturado")
	}
	if len(b) > 1<<20 {
		return result, errors.New("parecer excede limite")
	}
	if err = json.Unmarshal(b, &result.Report); err != nil {
		return result, fmt.Errorf("parecer JSON inválido: %w", err)
	}
	clean := security.Redact(core.JSON(result.Report), secrets...)
	if err = json.Unmarshal([]byte(clean), &result.Report); err != nil {
		return result, errors.New("parecer contém credencial ou formato inválido")
	}
	if err = os.WriteFile(filepath.Join(out, "report.json"), []byte(clean), 0600); err != nil {
		return result, err
	}
	return result, core.ValidateReport(r.Run.Stage, result.Report)
}
func (d *Docker) Check(ctx context.Context, demand core.Demand, workspace string, c core.Check) (core.CheckResult, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.TimeoutSeconds)*time.Second)
	defer cancel()
	log, err := d.container(ctx, "oh-"+d.Instance+"-check-"+core.ID(), demand.Product.RunnerImage, map[string]string{"/workspace": workspace}, []string{"/bin/sh", "-lc", c.Command}, "")
	r := core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: err == nil, Output: security.Redact(tail(log, 16000)), DurationMS: time.Since(start).Milliseconds()}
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
