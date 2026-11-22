package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// legacy refuses to start on an installation that still carries the names used before the
// project became Praxis (2026-11-22). Starting anyway would ignore the old variables, the
// master key among them, and open an empty database beside the old one.
func legacy(root string, environ []string) error {
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if up := strings.ToUpper(name); strings.HasPrefix(up, "ORCH_") {
			return fmt.Errorf("variável %s: o prefixo ORCH_ passou a ser PRAXIS_ (use PRAXIS_%s)", name, up[len("ORCH_"):])
		}
	}
	old := filepath.Join(root, "orquestrador.db")
	if _, err := os.Stat(old); err != nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(root, "praxis.db")); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s é o banco de uma instalação anterior: com o controlador parado, renomeie para praxis.db (e os arquivos -wal e -shm, se existirem)", old)
	}
	return nil
}
