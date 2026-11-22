package gitops

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The snapshot is extracted while git writes the archive: every file arrives intact, large
// ones included, the call returns (git's trailing padding is consumed) and an unknown commit
// is an error, not an empty snapshot.
func TestSnapshotStreamsTheArchive(t *testing.T) {
	ctx, repo := context.Background(), t.TempDir()
	if _, err := Run(ctx, repo, "", "", nil, "init", "--initial-branch=main"); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 3<<20)
	rand.Read(big)
	files := map[string][]byte{"grande.bin": big, "vazio.txt": {}}
	for i := 0; i < 300; i++ {
		files[fmt.Sprintf("src/modulo%03d/unit.pas", i)] = []byte(fmt.Sprintf("unit U%d;\r\n", i))
	}
	for name, content := range files {
		file := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, content, 0666); err != nil {
			t.Fatal(err)
		}
	}
	// Bytes are committed as they are, whatever the autocrlf of the machine.
	if _, err := Run(ctx, repo, "", "", nil, "-c", "core.autocrlf=false", "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, repo, "", "", nil, "commit", "-m", "inicial"); err != nil {
		t.Fatal(err)
	}
	sha, err := Head(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "snapshot")
	head, err := Snapshot(ctx, repo, sha, dest)
	if err != nil || head == "" || head == sha {
		t.Fatal(head, err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("file differs in the snapshot:", name, err)
		}
	}
	if _, err = Snapshot(ctx, repo, "0000000000000000000000000000000000000000", filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("unknown commit accepted")
	}
}
