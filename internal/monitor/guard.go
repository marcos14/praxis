package monitor

import (
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/marcos14/praxis/internal/runner"
)

// settle is how long a VM that was admitted still counts by the memory it asked for: the
// guest takes that long to occupy it, and until then the server looks freer than it is.
const settle = 3 * time.Minute

// Guard decides whether the server holds one more VM: after it, a share of the memory, of
// the processor and of the disk of the data folder (Reserve, in percent) must stay free.
// It measures the host now, as the resources page does; it limits nothing by itself.
type Guard struct {
	M *Monitor

	mu      sync.Mutex
	reserve int
	pending []admitted
	// Cores replaces the number of processors in tests.
	Cores int
}

type admitted struct {
	at     time.Time
	memory uint64
}

// SetReserve changes the share kept free, in percent of each resource.
func (g *Guard) SetReserve(percent int) {
	g.mu.Lock()
	g.reserve = percent
	g.mu.Unlock()
}

// Admit is runner.WinVM.Admit: nil when the VM fits. With reserve the VM counts as booting
// for the next answers.
func (g *Guard) Admit(need runner.Need, reserve bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	live := g.pending[:0]
	var booting uint64
	for _, p := range g.pending {
		if now.Sub(p.at) < settle {
			live = append(live, p)
			booting += p.memory
		}
	}
	g.pending = live
	share := float64(g.reserve) / 100
	h := Host{}
	memory(g.M.proc(), &h)
	if h.MemTotal > 0 {
		keep := uint64(share * float64(h.MemTotal))
		if h.MemAvailable < booting+need.Memory+keep {
			detail := ""
			if booting > 0 {
				detail = fmt.Sprintf(", %s já contados para VMs que estão ligando", gib(booting))
			}
			return fmt.Errorf("%w: memória livre de %s%s; a VM usa %s e a reserva do servidor é de %s (%d%%)", runner.ErrNoResources, gib(h.MemAvailable), detail, gib(need.Memory), gib(keep), g.reserve)
		}
	}
	cores := g.Cores
	if cores == 0 {
		cores = runtime.NumCPU()
	}
	g.M.mu.Lock()
	used := g.M.cpu
	g.M.mu.Unlock()
	if after := used + 100*float64(need.Cores)/float64(cores); after > 100-float64(g.reserve) {
		return fmt.Errorf("%w: processador em %.0f%% de %d núcleos; com os %d da VM passaria do limite de %d%% (reserva de %d%%)", runner.ErrNoResources, used, cores, need.Cores, 100-g.reserve, g.reserve)
	}
	if total, free := disk(g.M.Root); total > 0 {
		keep := uint64(share * float64(total))
		if free < need.Disk+keep {
			return fmt.Errorf("%w: disco dos dados com %s livres; o disco da VM pede %s e a reserva do servidor é de %s (%d%%)", runner.ErrNoResources, gib(free), gib(need.Disk), gib(keep), g.reserve)
		}
	}
	if reserve {
		g.pending = append(g.pending, admitted{at: now, memory: need.Memory})
	}
	return nil
}

func gib(n uint64) string { return fmt.Sprintf("%.1f GB", float64(n)/(1<<30)) }
