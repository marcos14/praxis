package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/marcos14/praxis/deploy"
	"github.com/marcos14/praxis/internal/core"
)

// GateReuseContract must change when execution, collection, masking or snapshot
// semantics relevant to the hermetic round change. The mounted toolkit is hashed
// separately because it can change without a new runner image.
const GateReuseContract = "hermetic-round-v3-observation-v1"

// GateReuseExecutor proves the execution environment and binds the returned
// context to that exact image. Unsupported executors execute normally.
type GateReuseExecutor interface {
	PrepareGateReuse(context.Context, core.Demand) (context.Context, string, error)
}

type hermeticGateKey struct{}
type hermeticGate struct {
	image   string
	offline bool
	runtime string
}

func (x *Router) PrepareGateReuse(ctx context.Context, d core.Demand) (context.Context, string, error) {
	if r, ok := x.pick(d.Product).(GateReuseExecutor); ok {
		return r.PrepareGateReuse(ctx, d)
	}
	return ctx, "", errors.New("executor sem identidade hermética verificável")
}

var imageIDPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func (d *Docker) PrepareGateReuse(parent context.Context, demand core.Demand) (context.Context, string, error) {
	if why := core.GateReuseIneligible(demand.Product); why != "" {
		return parent, "", errors.New(why)
	}
	if len(TestEnvFrom(parent)) != 0 || len(BuildSourcesFrom(parent)) != 0 {
		return parent, "", errors.New("entradas externas ao snapshot e à imagem impedem reuso")
	}
	return d.prepareObservation(parent, demand, true)
}

// ObservationExecutor pins the actual image before execution, including for a
// candidate later compared to a baseline. Identity never inspects secret values.
type ObservationExecutor interface {
	PrepareObservation(context.Context, core.Demand, bool) (context.Context, string, string, error)
}

func (x *Router) PrepareObservation(ctx context.Context, d core.Demand, offline bool) (context.Context, string, string, error) {
	if r, ok := x.pick(d.Product).(ObservationExecutor); ok {
		return r.PrepareObservation(ctx, d, offline)
	}
	return ctx, "", "", errors.New("executor sem identidade observável de ambiente")
}

func (d *Docker) PrepareObservation(parent context.Context, demand core.Demand, offline bool) (context.Context, string, string, error) {
	ctx, runtime, err := d.prepareObservation(parent, demand, offline)
	image := ""
	if h, ok := ctx.Value(hermeticGateKey{}).(hermeticGate); ok {
		image = h.image
	}
	return ctx, runtime, image, err
}

func (d *Docker) prepareObservation(parent context.Context, demand core.Demand, offline bool) (context.Context, string, error) {
	if h, ok := parent.Value(hermeticGateKey{}).(hermeticGate); ok && h.image != "" && h.runtime != "" {
		h.offline = h.offline || offline
		return context.WithValue(parent, hermeticGateKey{}, h), h.runtime, nil
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	// Never inspect Config.Env: image credentials must not enter a cache key or log.
	image, err := exec.CommandContext(ctx, "docker", "image", "inspect", "--format", "{{.Id}}|{{.Os}}|{{.Architecture}}|{{json (index .Config \"Volumes\")}}", demand.Product.RunnerImage).Output()
	if err != nil {
		return parent, "", errors.New("identidade real da imagem indisponível; execução normal")
	}
	parts := strings.Split(strings.TrimSpace(string(image)), "|")
	if len(parts) != 4 || !imageIDPattern.MatchString(parts[0]) || parts[1] != "linux" || parts[2] == "" || (parts[3] != "null" && parts[3] != "{}") {
		return parent, "", errors.New("imagem sem identidade Linux completa ou com volumes implícitos")
	}
	host, err := exec.CommandContext(ctx, "docker", "info", "--format", "{{.ServerVersion}}|{{.OSType}}|{{.Architecture}}|{{.KernelVersion}}|{{.Driver}}|{{.ID}}|{{.NCPU}}").Output()
	fields := strings.Split(strings.TrimSpace(string(host)), "|")
	if err != nil || len(fields) != 7 || fields[1] != "linux" {
		return parent, "", errors.New("identidade do ambiente Docker indisponível; execução normal")
	}
	for _, f := range fields {
		if strings.TrimSpace(f) == "" || strings.ContainsAny(f, "\r\n") {
			return parent, "", errors.New("identidade do ambiente Docker incompleta")
		}
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00", GateReuseContract, runtime.GOOS, runtime.GOARCH, image, host)
	err = fs.WalkDir(deploy.Navegador, "navegador", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		b, err := deploy.Navegador.ReadFile(path)
		if err == nil {
			fmt.Fprintf(h, "%s\x00%d\x00", path, len(b))
			h.Write(b)
		}
		return err
	})
	if err != nil {
		return parent, "", errors.New("identidade das ferramentas da plataforma indisponível")
	}
	runtime := hex.EncodeToString(h.Sum(nil))
	return context.WithValue(parent, hermeticGateKey{}, hermeticGate{image: parts[0], offline: offline, runtime: runtime}), runtime, nil
}

func gateImage(ctx context.Context, image string, labels []string) (string, []string) {
	if h, ok := ctx.Value(hermeticGateKey{}).(hermeticGate); ok {
		if h.offline {
			labels = append(labels, "--network=none")
		}
		return h.image, labels
	}
	return image, labels
}
