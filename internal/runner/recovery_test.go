package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRecoveryDeletesAbandonedCredentialsAndPreservesEvidence(t *testing.T) {
	root := t.TempDir()
	auth := filepath.Join(root, "runs", "interrupted", "auth", "codex")
	output := filepath.Join(root, "runs", "interrupted", "output")
	os.MkdirAll(auth, 0700)
	os.MkdirAll(output, 0700)
	os.WriteFile(filepath.Join(auth, "auth.json"), []byte("temporary session"), 0600)
	evidence := filepath.Join(output, "evidence.txt")
	os.WriteFile(evidence, []byte("preserve"), 0600)
	unrelated := filepath.Join(root, "auth")
	os.MkdirAll(unrelated, 0700)
	if err := cleanupAuth(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(auth)); !os.IsNotExist(err) {
		t.Fatal("abandoned credential survived recovery")
	}
	for _, p := range []string{evidence, unrelated} {
		if _, err := os.Stat(p); err != nil {
			t.Fatal("recovery deleted unrelated data", p, err)
		}
	}
}
