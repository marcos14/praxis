package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyNamesStopTheStart(t *testing.T) {
	root := t.TempDir()
	if err := legacy(root, []string{"PATH=x", "PRAXIS_ADDR=127.0.0.1:1", "ORCHARD=1"}); err != nil {
		t.Fatalf("instalação nova recusada: %v", err)
	}
	err := legacy(root, []string{"PATH=x", "Orch_Master_Key=segredo"})
	if err == nil || !strings.Contains(err.Error(), "PRAXIS_MASTER_KEY") || strings.Contains(err.Error(), "segredo") {
		t.Fatalf("variável antiga: %v", err)
	}
	old := filepath.Join(root, "orquestrador.db")
	if err := os.WriteFile(old, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := legacy(root, nil); err == nil || !strings.Contains(err.Error(), "praxis.db") {
		t.Fatalf("banco antigo sem o novo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "praxis.db"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := legacy(root, nil); err != nil {
		t.Fatalf("banco novo presente: %v", err)
	}
}
