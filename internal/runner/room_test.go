package runner

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestTemplateTellsWhatAVMNeeds(t *testing.T) {
	n := templateNeed("# Delphi\r\nVERSION=11\r\nRAM_SIZE=6G\r\nCPU_CORES=4\r\nDISK_SIZE=64G\r\n")
	if n.Memory != 6<<30 || n.Cores != 4 || n.Disk != vmDisk {
		t.Fatal(n)
	}
	if n = templateNeed("RAM_SIZE=4096M\nCPU_CORES=x\n"); n.Memory != 4<<30 || n.Cores != defaultVMCores {
		t.Fatal(n)
	}
	if n = templateNeed("RAM_SIZE=muito\n"); n.Memory != defaultVMMemory {
		t.Fatal(n)
	}
}

// The guard of the server is asked before a VM boots, with what the image needs; a demand
// that already has its VM, or that a booted one waits for, needs no room. A VM that only
// waits is never booted without room.
func TestVMBootsOnlyWithRoomInTheServer(t *testing.T) {
	k := keptVM(t)
	k.ImagesDir = "/imagens"
	k.ReadTemplate = func(context.Context, string) (string, error) { return "RAM_SIZE=6G\nCPU_CORES=4\n", nil }
	full := true
	var asked []Need
	k.Admit = func(n Need, reserve bool) error {
		asked = append(asked, n)
		if full {
			return fmt.Errorf("%w: memória", ErrNoResources)
		}
		return nil
	}
	k.Waiting, k.MaxVMs = 1, 3
	k.Warm([]string{"win11-delphi"})
	if err := k.Room("d1", "win11-delphi"); !errors.Is(err, ErrNoResources) {
		t.Fatal(err)
	}
	k.mu.Lock()
	boots := len(k.boots)
	k.mu.Unlock()
	if boots != 0 || len(asked) == 0 || asked[0].Memory != 6<<30+vmOverhead || asked[0].Cores != 4 {
		t.Fatalf("boots %d asked %v", boots, asked)
	}
	// With room the waiting VM boots, and the demand has where to work whatever the server says.
	full = false
	k.Warm([]string{"win11-delphi"})
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return len(k.boots) == 1 })
	full = true
	if err := k.Room("d1", "win11-delphi"); err != nil {
		t.Fatal(err)
	}
	if err := k.Room("d1", "outra-imagem"); !errors.Is(err, ErrNoResources) {
		t.Fatal(err)
	}
}
