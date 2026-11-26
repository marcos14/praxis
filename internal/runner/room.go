package runner

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ErrNoResources marks a VM that was not booted because the server would be left without
// the reserve of memory, processor or disk: nothing failed, the work waits and tries again.
var ErrNoResources = errors.New("servidor sem recursos para mais uma VM")

// Need is what one more VM takes from the server.
type Need struct {
	Memory uint64 // bytes: the RAM of the image plus what QEMU uses around it
	Cores  int
	Disk   uint64 // bytes its disposable disk is expected to grow
}

// Roomer is an executor that can tell, before a demand is handed to an agent, whether its
// machine exists or can be booted now.
type Roomer interface {
	// Room returns nil when the demand already has a machine, one waits for it or the server
	// has resources to boot one; otherwise an ErrNoResources that says what is missing.
	Room(demandID, image string) error
}

func (x *Router) Room(demandID, image string) error {
	if r, ok := x.Windows.(Roomer); ok {
		return r.Room(demandID, image)
	}
	return nil
}

const (
	// What dockurr/windows gives a VM whose image does not say.
	defaultVMMemory = 4 << 30
	defaultVMCores  = 2
	// QEMU, the display and the share use this much beyond the RAM of the guest.
	vmOverhead = 512 << 20
	// The disposable disk of a VM with the repository of a large product and its build output.
	vmDisk = 8 << 30
)

type imageNeed struct {
	need Need
	read time.Time
	ok   bool
}

// need tells what a VM of the image takes: RAM_SIZE and CPU_CORES of its template.env. The
// controller may not see the folder of images (it is a path of the Docker host), so the file
// is read through a container, and remembered.
func (w *WinVM) need(ctx context.Context, image string) Need {
	w.nmu.Lock()
	defer w.nmu.Unlock()
	if c, ok := w.needs[image]; ok && time.Since(c.read) < map[bool]time.Duration{true: 10 * time.Minute, false: time.Minute}[c.ok] {
		return c.need
	}
	n := Need{Memory: defaultVMMemory, Cores: defaultVMCores, Disk: vmDisk}
	read := w.ReadTemplate
	if read == nil {
		read = w.readTemplate
	}
	text, err := read(ctx, image)
	if err == nil {
		n = templateNeed(text)
	}
	n.Memory += vmOverhead
	if w.needs == nil {
		w.needs = map[string]imageNeed{}
	}
	w.needs[image] = imageNeed{need: n, read: time.Now(), ok: err == nil}
	return n
}

func (w *WinVM) readTemplate(ctx context.Context, image string) (string, error) {
	if w.ImagesDir == "" || strings.ContainsAny(w.ImagesDir, ",\r\n") || image == "" || strings.ContainsAny(image, `/\`) || strings.HasPrefix(image, ".") {
		return "", errors.New("imagem de VM sem template legível")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--mount", "type=bind,source="+w.ImagesDir+",target=/images,readonly", "alpine", "cat", "/images/"+image+"/template.env").Output()
	return string(out), err
}

// templateNeed reads RAM_SIZE (such as 6G or 4096M) and CPU_CORES; what is missing or
// unreadable keeps the default of the VM container.
func templateNeed(text string) Need {
	n := Need{Memory: defaultVMMemory, Cores: defaultVMCores, Disk: vmDisk}
	for _, line := range strings.Split(text, "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		value = strings.TrimSpace(value)
		switch key {
		case "RAM_SIZE":
			unit := uint64(1)
			switch {
			case strings.HasSuffix(strings.ToUpper(value), "G"):
				unit = 1 << 30
			case strings.HasSuffix(strings.ToUpper(value), "M"):
				unit = 1 << 20
			}
			if v, err := strconv.ParseUint(strings.TrimRight(value, "GgMm"), 10, 64); err == nil && v > 0 && unit > 1 {
				n.Memory = v * unit
			}
		case "CPU_CORES":
			if v, err := strconv.Atoi(value); err == nil && v > 0 {
				n.Cores = v
			}
		}
	}
	return n
}

// fits asks the guard of the server (Admit) whether one more VM of the image may boot;
// reserve also counts it as booting. Without a guard every VM fits.
func (w *WinVM) fits(ctx context.Context, image string, reserve bool) error {
	if w.Admit == nil {
		return nil
	}
	return w.Admit(w.need(ctx, image), reserve)
}

// Room: see Roomer. A demand that already has its VM, or that a booted one waits for, needs
// no resources that are not already in use.
func (w *WinVM) Room(demandID, image string) error {
	if w.Admit == nil {
		return nil
	}
	if w.kept() {
		w.pmu.Lock()
		for _, v := range w.pool {
			if v.image != image || v.doomed || v.busy {
				continue
			}
			if _, err := v.state(); err == nil && (v.demand == demandID || v.demand == "") {
				w.pmu.Unlock()
				return nil
			}
		}
		w.pmu.Unlock()
	}
	return w.fits(context.Background(), image, false)
}

// SetMaxVMs changes the limit of VMs kept at once while the controller runs.
func (w *WinVM) SetMaxVMs(n int) {
	w.pmu.Lock()
	w.MaxVMs = n
	w.pmu.Unlock()
}
