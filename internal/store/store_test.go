package store

import (
	"errors"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"path/filepath"
	"sync"
	"testing"
)

func TestIdempotencyUnderConcurrentRequests(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var wg sync.WaitGroup
	ids := make(chan string, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, _, err := s.CreateDemand(core.Demand{ID: core.ID(), CreatedAt: core.Now()}, "same-key", "same-body")
			if err != nil {
				t.Error(err)
				return
			}
			ids <- d.ID
		}()
	}
	wg.Wait()
	close(ids)
	first := ""
	for id := range ids {
		if first != "" && id != first {
			t.Fatal("duplicated demand")
		}
		first = id
	}
	_, _, err = s.CreateDemand(core.Demand{ID: core.ID()}, "same-key", "different-body")
	if !errors.Is(err, ErrIdempotency) {
		t.Fatal("body mismatch accepted")
	}
	ds, _ := List[core.Demand](s, "demand")
	if len(ds) != 1 {
		t.Fatal(len(ds))
	}
}
