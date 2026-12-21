package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The service of the environment of a demand (decision 101, engine/demandenv.go). It runs in a
// container of its own, on an internal network of the demand (no way out, no other demand in it),
// with a fixed address: the same after a stop, a restart or a new container. The stages and the
// official checks of the demand join that network for their run, and reach the service by the
// address or by the name "ambiente". The controller copies the data, asks Docker for the network
// and the container and runs the command of the product that says the service is ready; it knows
// nothing else of the service.

// EnvUse is the value of the label praxis.use of the container and of the network of an environment.
// Recover leaves them: they outlive a restart of the controller.
const EnvUse = "environment"

// EnvAlias is the name of the service in the network of its demand.
const EnvAlias = "ambiente"

// EnvService is what the engine asks of the environments of the demands. Docker implements it.
type EnvService interface {
	// EnvUp makes the service of s run and be ready: it creates the network and the container when
	// they are missing (Created says so), starts a stopped one and waits for the readiness command.
	EnvUp(ctx context.Context, s EnvSpec) (EnvUpResult, error)
	// EnvStop stops the service of name, keeping its container, network and data: the stop signal,
	// then, after seconds, a kill. The result says how it ended; nil when it was not running.
	EnvStop(ctx context.Context, name string, seconds int) (*core.EnvStop, error)
	// EnvDiscard removes the container of name, keeping its network: the next EnvUp creates it again,
	// with the same address (a restore, decision 102).
	EnvDiscard(ctx context.Context, name string) error
	// EnvRemove removes the container and the network of name; the data are the engine's.
	EnvRemove(ctx context.Context, name string) error
	// EnvList is the containers and networks of environments of this installation.
	EnvList(ctx context.Context) ([]EnvUnit, error)
	// EnvSubnets is every subnet the networks of the Docker host use.
	EnvSubnets(ctx context.Context) ([]string, error)
	// EnvName is the name of the container and of the network of the environment key.
	EnvName(key string) string
}

// EnvSpec is one service to run: Mounts maps a path in the service to a path under the data
// directory, with ":ro" at the end of the target for read-only; Secret are its secret variables.
type EnvSpec struct {
	Name, DemandID, Image string
	Command               []string
	Subnet, Range, IP     string
	Mounts                map[string]string
	Secret                TestEnv
	ReadyCommand          string
	ReadySeconds          int
	MemoryMB, CPUs        int
	// StopSeconds is the time a stop gives the service after the stop signal; Init runs it under the
	// init of Docker, which passes the signal on (decision 102).
	StopSeconds int
	Init        bool
}

type EnvUpResult struct {
	Created, Started bool
}

// EnvUnit is a container or a network of an environment found in Docker.
type EnvUnit struct {
	Name, DemandID string
	Network        bool
	Running        bool
}

type envNetworkKey struct{}
type envVarsKey struct{}

// WithEnvVars gives the containers of the stage and of the checks run with ctx the variables of the
// environment of their demand. They are no secret (the address, the port, what the product
// registered), so they go in the command line of docker, and replace a variable of the test
// environment of the product with the same name.
func WithEnvVars(ctx context.Context, vars map[string]string) context.Context {
	return context.WithValue(ctx, envVarsKey{}, vars)
}

// EnvVarsFrom are the variables WithEnvVars attached, as NAME=value, in order.
func EnvVarsFrom(ctx context.Context) []string {
	vars, _ := ctx.Value(envVarsKey{}).(map[string]string)
	names := TestEnv(vars).Names()
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, name+"="+vars[name])
	}
	return out
}

// WithEnvNetwork makes the containers of the stage and of the checks run with ctx join the network
// of the environment of their demand before they start.
func WithEnvNetwork(ctx context.Context, network string) context.Context {
	return context.WithValue(ctx, envNetworkKey{}, network)
}

// EnvNetworkFrom is the network WithEnvNetwork attached, or "".
func EnvNetworkFrom(ctx context.Context) string {
	n, _ := ctx.Value(envNetworkKey{}).(string)
	return n
}

// joinEnvNetwork connects a created container to the network of the environment of its demand.
func joinEnvNetwork(ctx context.Context, name string, args []string) error {
	network := EnvNetworkFrom(ctx)
	if network == "" {
		return nil
	}
	for _, a := range args {
		if a == "--network=none" {
			return nil
		}
	}
	out, err := exec.CommandContext(ctx, "docker", "network", "connect", network, name).CombinedOutput()
	if err != nil {
		return infrastructure(fmt.Errorf("ligação à rede do ambiente da demanda: %s", strings.TrimSpace(string(out))))
	}
	return nil
}

func (d *Docker) EnvName(key string) string { return "praxis-" + d.Instance + "-amb-" + key }

func (d *Docker) envLabels(demandID, image string) []string {
	return append([]string{"--label", LabelInstance + "=" + d.Instance}, UseLabels(demandID, EnvUse, EnvAlias, image)...)
}

// envExists says whether docker knows the object of kind ("container" or "network") named name, and,
// for a container, whether it is running.
func envExists(ctx context.Context, kind, name string) (exists, running bool, err error) {
	format := "{{.Name}}"
	if kind == "container" {
		format = "{{.State.Running}}"
	}
	out, err := exec.CommandContext(ctx, "docker", kind, "inspect", "--format", format, name).CombinedOutput()
	if err != nil {
		if strings.Contains(strings.ToLower(string(out)), "no such") || strings.Contains(strings.ToLower(string(out)), "not found") {
			return false, false, nil
		}
		return false, false, infrastructure(fmt.Errorf("consulta do ambiente da demanda: %s", strings.TrimSpace(string(out))))
	}
	return true, strings.TrimSpace(string(out)) == "true", nil
}

func (d *Docker) EnvUp(ctx context.Context, s EnvSpec) (EnvUpResult, error) {
	var res EnvUpResult
	exists, _, err := envExists(ctx, "network", s.Name)
	if err != nil {
		return res, err
	}
	if exists {
		// A network of the name with another subnet (left by an earlier generation, or of a record
		// restored from a backup): the service would not get its address in it. The network and the
		// service go and are made again with the address of the record; the data stay in their folder.
		out, err := exec.CommandContext(ctx, "docker", "network", "inspect", "--format", "{{range .IPAM.Config}}{{.Subnet}} {{end}}", s.Name).Output()
		if err != nil {
			return res, infrastructure(errors.New("Docker indisponível para conferir a rede do ambiente da demanda"))
		}
		if subnets := strings.Fields(string(out)); len(subnets) != 1 || subnets[0] != s.Subnet {
			if err := d.EnvRemove(ctx, s.Name); err != nil {
				return res, infrastructure(fmt.Errorf("rede do ambiente da demanda com outra sub-rede (%s, o registro diz %s): %w", strings.Join(subnets, " "), s.Subnet, err))
			}
			exists = false
		}
	}
	if !exists {
		args := append([]string{"network", "create", "--internal", "--subnet", s.Subnet, "--ip-range", s.Range}, d.envLabels(s.DemandID, s.Image)...)
		if out, err := exec.CommandContext(ctx, "docker", append(args, s.Name)...).CombinedOutput(); err != nil {
			return res, infrastructure(fmt.Errorf("criação da rede do ambiente da demanda: %s", strings.TrimSpace(string(out))))
		}
	}
	exists, running, err := envExists(ctx, "container", s.Name)
	if err != nil {
		return res, err
	}
	if !exists {
		if err := d.envCreate(ctx, s); err != nil {
			return res, err
		}
		res.Created = true
	}
	if !running {
		if out, err := exec.CommandContext(ctx, "docker", "start", s.Name).CombinedOutput(); err != nil {
			return res, infrastructure(fmt.Errorf("início do serviço do ambiente da demanda: %s", strings.TrimSpace(string(out))))
		}
		res.Started = true
	}
	return res, envReady(ctx, s)
}

func (d *Docker) envCreate(ctx context.Context, s EnvSpec) error {
	args := []string{"create", "--name", s.Name, "--network", s.Name, "--ip", s.IP, "--network-alias", EnvAlias, "--security-opt=no-new-privileges", "--pids-limit=2048", fmt.Sprintf("--memory=%dm", s.MemoryMB), fmt.Sprintf("--cpus=%d", s.CPUs), "--restart", "no"}
	if s.StopSeconds > 0 {
		// A stop from outside the controller (the daemon going down) gives the same time.
		args = append(args, fmt.Sprintf("--stop-timeout=%d", s.StopSeconds))
	}
	if s.Init {
		args = append(args, "--init")
	}
	args = append(args, d.envLabels(s.DemandID, s.Image)...)
	binds, err := d.mountArgs(s.Mounts)
	if err != nil {
		return err
	}
	args = append(args, binds...)
	for _, name := range s.Secret.Names() {
		args = append(args, "--env", name)
	}
	if len(s.Command) > 0 {
		args = append(args, "--entrypoint", s.Command[0], s.Image)
		args = append(args, s.Command[1:]...)
	} else {
		args = append(args, s.Image)
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	// The values of the service go by name only, from the environment of the docker command.
	if len(s.Secret) > 0 {
		cmd.Env = os.Environ()
		for _, name := range s.Secret.Names() {
			cmd.Env = append(cmd.Env, name+"="+s.Secret[name])
		}
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return infrastructure(fmt.Errorf("criação do serviço do ambiente da demanda: %s", tail(maskValues(string(out), s.Secret), 600)))
	}
	return nil
}

// maskValues masks the values of the service in a text of docker.
func maskValues(text string, secret TestEnv) string {
	for _, v := range secret.Values() {
		if v != "" {
			text = strings.ReplaceAll(text, v, "[REDACTED]")
		}
	}
	return strings.TrimSpace(text)
}

// envReady runs the readiness command of the service until it ends well, up to its time. Without one,
// the service is ready when its container keeps running for two seconds.
func envReady(ctx context.Context, s EnvSpec) error {
	limit := time.Duration(s.ReadySeconds) * time.Second
	deadline := time.Now().Add(limit)
	last := ""
	for {
		if s.ReadyCommand == "" {
			if err := sleepCtx(ctx, 2*time.Second); err != nil {
				return err
			}
			_, running, err := envExists(ctx, "container", s.Name)
			if err != nil {
				return err
			}
			if running {
				return nil
			}
			return &EnvironmentError{Service: true, TimedOut: true, Seconds: s.ReadySeconds, Output: envLogs(s.Name, s.Secret)}
		}
		try, cancel := context.WithTimeout(ctx, max(time.Until(deadline), time.Second))
		out, err := exec.CommandContext(try, "docker", "exec", s.Name, "sh", "-c", s.ReadyCommand).CombinedOutput()
		cancel()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		last = string(out)
		if time.Now().After(deadline) {
			if logs := envLogs(s.Name, s.Secret); logs != "" {
				last = strings.TrimSpace(last) + "\n" + logs
			}
			return &EnvironmentError{Service: true, TimedOut: true, Seconds: s.ReadySeconds, Output: tail(maskValues(last, s.Secret), 1500)}
		}
		if err := sleepCtx(ctx, time.Second); err != nil {
			return err
		}
	}
}

func envLogs(name string, secret TestEnv) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "docker", "logs", "--tail", "20", name).CombinedOutput()
	return tail(maskValues(string(out), secret), 1000)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (d *Docker) EnvStop(ctx context.Context, name string, seconds int) (*core.EnvStop, error) {
	exists, running, err := envExists(ctx, "container", name)
	if err != nil || !exists || !running {
		return nil, err
	}
	if seconds <= 0 {
		seconds = core.DefaultEnvStopSeconds
	}
	start := time.Now()
	if out, err := exec.CommandContext(ctx, "docker", "stop", "-t", fmt.Sprint(seconds), name).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("parada do serviço do ambiente: %s", strings.TrimSpace(string(out)))
	}
	stop := &core.EnvStop{Seconds: seconds, MS: time.Since(start).Milliseconds(), At: core.Now()}
	// How it ended: 137 is the kill after the time (or of the lack of memory, which Docker says apart).
	out, err := exec.CommandContext(ctx, "docker", "inspect", "--format", "{{.State.ExitCode}} {{.State.OOMKilled}}", name).Output()
	if err == nil {
		f := strings.Fields(string(out))
		if len(f) == 2 {
			fmt.Sscan(f[0], &stop.Exit)
			stop.OOM = f[1] == "true"
		}
	}
	stop.Forced = stop.Exit == 137 && !stop.OOM
	return stop, nil
}

func (d *Docker) EnvDiscard(ctx context.Context, name string) error {
	if out, err := exec.CommandContext(ctx, "docker", "rm", "-f", name).CombinedOutput(); err != nil && !strings.Contains(strings.ToLower(string(out)), "no such") {
		return fmt.Errorf("remoção do serviço do ambiente: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func (d *Docker) EnvRemove(ctx context.Context, name string) error {
	if out, err := exec.CommandContext(ctx, "docker", "rm", "-f", name).CombinedOutput(); err != nil && !strings.Contains(strings.ToLower(string(out)), "no such") {
		return fmt.Errorf("remoção do serviço do ambiente: %s", strings.TrimSpace(string(out)))
	}
	// The network goes after its last container: a stage that still runs keeps it a little.
	exists, _, err := envExists(ctx, "network", name)
	if err != nil || !exists {
		return err
	}
	if out, err := exec.CommandContext(ctx, "docker", "network", "rm", name).CombinedOutput(); err != nil {
		return fmt.Errorf("remoção da rede do ambiente: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func (d *Docker) EnvList(ctx context.Context) ([]EnvUnit, error) {
	filters := []string{"--filter", "label=" + LabelInstance + "=" + d.Instance, "--filter", "label=" + LabelUse + "=" + EnvUse}
	format := `{{.Names}}` + "\t" + `{{.Label "` + LabelDemand + `"}}` + "\t" + `{{.State}}`
	out, err := exec.CommandContext(ctx, "docker", append(append([]string{"ps", "-a"}, filters...), "--format", format)...).Output()
	if err != nil {
		return nil, errors.New("Docker indisponível para listar os ambientes das demandas")
	}
	units := []EnvUnit{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 3 && f[0] != "" {
			units = append(units, EnvUnit{Name: f[0], DemandID: f[1], Running: f[2] == "running"})
		}
	}
	format = `{{.Name}}` + "\t" + `{{.Label "` + LabelDemand + `"}}`
	out, err = exec.CommandContext(ctx, "docker", append(append([]string{"network", "ls"}, filters...), "--format", format)...).Output()
	if err != nil {
		return nil, errors.New("Docker indisponível para listar as redes dos ambientes")
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 2 && f[0] != "" {
			units = append(units, EnvUnit{Name: f[0], DemandID: f[1], Network: true})
		}
	}
	return units, nil
}

func (d *Docker) EnvSubnets(ctx context.Context) ([]string, error) {
	ids, err := exec.CommandContext(ctx, "docker", "network", "ls", "-q").Output()
	if err != nil {
		return nil, errors.New("Docker indisponível para consultar as redes")
	}
	if len(bytes.TrimSpace(ids)) == 0 {
		return nil, nil
	}
	out, err := exec.CommandContext(ctx, "docker", append([]string{"network", "inspect", "--format", "{{range .IPAM.Config}}{{.Subnet}} {{end}}"}, strings.Fields(string(ids))...)...).Output()
	if err != nil {
		return nil, errors.New("Docker indisponível para consultar as redes")
	}
	return strings.Fields(string(out)), nil
}

// CopyTree copies src (a folder or a file) to dst, which must not exist, keeping the mode, the owner
// and the times of each entry: the service runs with the user of its image, which must find its data
// as it found them in the reference. Links are copied as links, never followed. A cancelled ctx stops
// the copy; what was copied stays for the caller to remove. It returns the bytes copied.
func CopyTree(ctx context.Context, src, dst string) (int64, error) {
	var total int64
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch mode := info.Mode(); {
		case mode&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if err := os.Symlink(link, target); err != nil {
				return err
			}
		case mode.IsDir():
			if err := os.Mkdir(target, 0o700); err != nil {
				return err
			}
		case mode.IsRegular():
			n, err := copyEnvFile(ctx, p, target)
			total += n
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("a referência tem um item que não é pasta, arquivo nem link: %s", rel)
		}
		return keepAttributes(info, target)
	})
	if err != nil {
		return total, err
	}
	// The times of the folders are set again after their contents changed them.
	err = filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil || !info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		return os.Chtimes(filepath.Join(dst, rel), info.ModTime(), info.ModTime())
	})
	return total, err
}

func copyEnvFile(ctx context.Context, src, dst string) (int64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, ctxReader{ctx, in})
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return n, err
}

// ctxReader stops a copy when its context ends. The file to file copy of io.Copy would not see it.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) > 8<<20 {
		p = p[:8<<20]
	}
	return c.r.Read(p)
}

// keepAttributes gives target the owner, the mode and the times of info.
func keepAttributes(info os.FileInfo, target string) error {
	if uid, gid, ok := owner(info); ok {
		if err := os.Lchown(target, uid, gid); err != nil {
			return fmt.Errorf("o dono de %s não pôde ser mantido na cópia: %w", filepath.Base(target), err)
		}
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	if err := os.Chmod(target, info.Mode().Perm()|info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky)); err != nil {
		return err
	}
	return os.Chtimes(target, info.ModTime(), info.ModTime())
}

// TreeBytes is what path takes on disk (the blocks it holds), and a fingerprint of the paths, the
// sizes, the modes, the owners and the times of its entries: the revision of a reference.
func TreeBytes(path string) (int64, string, error) {
	var total int64
	var print strings.Builder
	err := filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(path, p)
		uid, gid, _ := owner(info)
		total += blocks(info)
		fmt.Fprintf(&print, "%s\x00%d\x00%o\x00%d\x00%d:%d\n", rel, info.Size(), info.Mode(), info.ModTime().UnixNano(), uid, gid)
		return nil
	})
	return total, print.String(), err
}
