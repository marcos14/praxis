package monitor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
}

// The snapshot reads the host from /proc, the processor as the busy share between two
// samples, and each container from docker ps and docker stats: the ones of this installation
// carry the demand they serve and the disk of their VM; the others are listed as foreign.
func TestSnapshotMeasuresHostAndContainers(t *testing.T) {
	proc, root := t.TempDir(), t.TempDir()
	write(t, proc, "stat", "cpu  100 0 100 800 0 0 0 0 50 0\ncpu0 1 1 1 1\n")
	write(t, proc, "meminfo", "MemTotal:       8000000 kB\nMemFree: 1 kB\nMemAvailable:   2000000 kB\nSwapTotal: 100 kB\nSwapFree: 40 kB\n")
	write(t, proc, "loadavg", "3.50 2.25 1.00 4/900 123\n")
	write(t, filepath.Join(root, "vms", "praxis-inst-vm-run1", "storage"), "data.qcow2", strings.Repeat("x", 8192))
	var calls [][]string
	m := &Monitor{Root: root, Instance: "inst", Proc: proc, Docker: func(_ context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		if args[0] == "ps" {
			return []byte("praxis-inst-vm-run1\tdockurr/windows\t2026-11-25 00:43:57 +0000 UTC\tinst\tdemand1\tstage\tdelphi12-v3\t\tanalysis\n" +
				"praxis-controller-1\tpraxis-controller:local\t2026-11-25 00:20:51 +0000 UTC\t\t\t\t\tcontroller\t\n" +
				"win-outra\tdockurr/windows\t2026-11-23 22:03:06 +0000 UTC\t\t\t\t\twindows\t\n"), nil
		}
		return []byte("win-outra\t12.50%\t4.1GiB / 27.4GiB\t9\npraxis-inst-vm-run1\t390.12%\t6.08GiB / 27.4GiB\t51\npraxis-controller-1\t0.40%\t95.3MiB / 27.4GiB\t20\n"), nil
	}}
	m.sample()
	write(t, proc, "stat", "cpu  400 0 200 1200 0 0 0 0 50 0\n") // 800 jiffies more, 400 of them idle
	m.sample()
	s := m.Snapshot(context.Background())
	if h := s.Host; h.CPUPercent != 50 || h.MemTotal != 8000000*1024 || h.MemAvailable != 2000000*1024 || h.SwapFree != 40*1024 || h.Load1 != 3.5 || h.Load15 != 1 || h.Cores < 1 {
		t.Fatalf("host = %+v", h)
	}
	if len(s.History) != 1 || s.History[0].CPUPercent != 50 || s.History[0].MemPercent != 75 {
		t.Fatalf("history = %+v", s.History)
	}
	if len(s.Containers) != 3 || s.Note != "" {
		t.Fatalf("containers = %+v, note %q", s.Containers, s.Note)
	}
	vm, other, controller := s.Containers[0], s.Containers[1], s.Containers[2] // by memory
	if vm.Kind != "demand" || vm.DemandID != "demand1" || vm.Use != "stage" || vm.What != "analysis" || vm.Runs != "delphi12-v3" || vm.CPUPercent != 390.12 || vm.Memory != size("6.08GiB") || vm.PIDs != 51 || vm.Disk < 8192 || vm.Since != "2026-11-25T00:43:57Z" {
		t.Fatalf("vm = %+v", vm)
	}
	if other.Kind != "other" || other.Name != "win-outra" || other.DemandID != "" || other.Disk != 0 || controller.Kind != "controller" {
		t.Fatalf("other = %+v, controller = %+v", other, controller)
	}
	// A second reading within the cache window does not call Docker again.
	n := len(calls)
	if m.Snapshot(context.Background()); len(calls) != n {
		t.Fatal("container measurement not cached")
	}
}

// Without Docker the host is still shown, with a note; without /proc the note says so.
func TestSnapshotWithoutDockerOrProc(t *testing.T) {
	proc := t.TempDir()
	write(t, proc, "stat", "cpu  1 0 1 8 0 0 0 0\n")
	write(t, proc, "meminfo", "MemTotal: 1000 kB\nMemAvailable: 500 kB\n")
	fail := func(context.Context, ...string) ([]byte, error) { return nil, errors.New("no docker") }
	s := (&Monitor{Root: t.TempDir(), Proc: proc, Docker: fail}).Snapshot(context.Background())
	if s.Host.MemTotal != 1000*1024 || len(s.Containers) != 0 || !strings.Contains(s.Note, "Docker") {
		t.Fatalf("snapshot = %+v", s)
	}
	s = (&Monitor{Root: t.TempDir(), Proc: filepath.Join(proc, "missing"), Docker: func(context.Context, ...string) ([]byte, error) { return nil, nil }}).Snapshot(context.Background())
	if s.Host.MemTotal != 0 || !strings.Contains(s.Note, "indisponíveis") {
		t.Fatalf("snapshot without /proc = %+v", s)
	}
}

func TestSize(t *testing.T) {
	for in, want := range map[string]uint64{"6GiB": 6 << 30, " 95.5MiB ": uint64(95.5 * (1 << 20)), "512kB": 512000, "0B": 0, "1.5GB": 1500000000, "x": 0, "-3MiB": 0} {
		if got := size(in); got != want {
			t.Errorf("size(%q) = %d, want %d", in, got, want)
		}
	}
}
