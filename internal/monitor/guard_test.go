package monitor

import (
	"errors"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/runner"
)

// Before a VM boots the server must be left with its reserve: of memory (counting the VMs
// that were just admitted and did not occupy theirs yet) and of processor.
func TestGuardKeepsTheReserveOfTheServer(t *testing.T) {
	proc := t.TempDir()
	write(t, proc, "meminfo", "MemTotal:       41943040 kB\nMemAvailable:   10485760 kB\n") // 40 GB, 10 GB free
	g := &Guard{M: &Monitor{Proc: proc, Root: "/pasta-que-nao-existe"}, Cores: 8}
	g.SetReserve(10)
	vm := runner.Need{Memory: 4<<30 + 512<<20, Cores: 2}
	// Asking does not reserve: 10 - 4.5 leaves more than the 4 GB of reserve, every time.
	for range 3 {
		if err := g.Admit(vm, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Admit(vm, true); err != nil {
		t.Fatal(err)
	}
	// The VM that is booting still shows as free memory, and counts.
	err := g.Admit(vm, true)
	if !errors.Is(err, runner.ErrNoResources) || !strings.Contains(err.Error(), "memória livre de 10.0 GB") || !strings.Contains(err.Error(), "VMs que estão ligando") || !strings.Contains(err.Error(), "(10%)") {
		t.Fatal(err)
	}
	// Without reserve the same VM fits.
	g.SetReserve(0)
	if err := g.Admit(vm, false); err != nil {
		t.Fatal(err)
	}
	// Processor: 70% in use plus 2 of 8 cores passes the 90% the reserve allows.
	g.SetReserve(10)
	g.pending = nil
	g.M.cpu = 70
	if err := g.Admit(vm, false); !errors.Is(err, runner.ErrNoResources) || !strings.Contains(err.Error(), "processador em 70%") {
		t.Fatal(err)
	}
	g.M.cpu = 60
	if err := g.Admit(vm, false); err != nil {
		t.Fatal(err)
	}
}
