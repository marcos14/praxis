package gitops

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func checkpointFixture(t *testing.T) (*CheckpointBase, string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	ws := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(ws, 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "--initial-branch=main"}, {"commit", "--allow-empty", "-m", "base"}} {
		if _, err := Run(ctx, ws, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	b, err := NewCheckpointBase(ctx, ws, filepath.Join(dir, "private"))
	if err != nil {
		t.Fatal(err)
	}
	return b, ws
}

func TestCheckpointIgnoresAgentGitAndRestoresOnlyWorktree(t *testing.T) {
	b, ws := checkpointFixture(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(ws, "change.txt"), []byte("unfinished work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// The harness can even replace .git completely: checkpoint commands never read it.
	if err := os.RemoveAll(filepath.Join(ws, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".git"), []byte("gitdir: /untrusted\n"), 0600); err != nil {
		t.Fatal(err)
	}
	patch, n, err := b.Capture(ctx, ws, nil)
	if err != nil || n != 1 {
		t.Fatalf("capture: %d %v", n, err)
	}
	if err = os.Remove(filepath.Join(ws, "change.txt")); err != nil {
		t.Fatal(err)
	}
	if err = b.Restore(ctx, ws, patch, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "change.txt")); string(got) != "unfinished work\n" {
		t.Fatal(string(got))
	}
}

func TestCheckpointRejectsUnsafeContent(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		secrets       []string
	}{
		{"known secret", "unfinished credential-value\n", []string{"credential-value"}},
		{"generic secret", "sk-abcdefghijklmnopqrstuvwx\n", nil},
		{"binary secret", "binary\x00credential-value\x00", []string{"credential-value"}},
		{"short secret", "x=abcd\n", []string{"abcd"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, ws := checkpointFixture(t)
			os.WriteFile(filepath.Join(ws, "change.dat"), []byte(tc.content), 0600)
			if _, _, err := b.Capture(context.Background(), ws, tc.secrets); err == nil {
				t.Fatal("secret accepted")
			}
		})
	}
	t.Run("symlink", func(t *testing.T) {
		b, ws := checkpointFixture(t)
		if err := os.Symlink(t.TempDir(), filepath.Join(ws, "link")); err != nil {
			t.Skip(err)
		}
		if _, _, err := b.Capture(context.Background(), ws, nil); err == nil {
			t.Fatal("link accepted")
		}
	})
	t.Run("oversized source", func(t *testing.T) {
		b, ws := checkpointFixture(t)
		os.WriteFile(filepath.Join(ws, "large"), bytes.Repeat([]byte("a"), CheckpointBytes+1), 0600)
		if _, _, err := b.Capture(context.Background(), ws, nil); err == nil {
			t.Fatal("oversized file accepted")
		}
	})
	t.Run("encoded filename secret", func(t *testing.T) {
		b, ws := checkpointFixture(t)
		secret := "senha-seção"
		if err := os.WriteFile(filepath.Join(ws, secret+".txt"), []byte("ordinary content\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := b.Capture(context.Background(), ws, []string{secret}); err == nil || !strings.Contains(err.Error(), "segredo") {
			t.Fatal("escaped filename secret accepted", err)
		}
	})
	for _, name := range []string{"../outside", "/outside", "a/../../outside", ".git/config", "A/.GIT/config", "C:/file", `a\file`} {
		if checkpointPath(name) {
			t.Errorf("path accepted: %s", name)
		}
	}
}

func TestCheckpointRejectsBadPatchBeforeApplying(t *testing.T) {
	b, _ := checkpointFixture(t)
	for _, patch := range []string{
		"diff --git a/a b/a\nGIT binary patch\nliteral 20971520\n\nliteral 1\n",
		"diff --git a/a b/a\nGIT binary patch\ndelta 8\n",
		"diff --git a/../outside b/../outside\nnew file mode 100644\n--- /dev/null\n+++ b/../outside\n@@ -0,0 +1 @@\n+outside\n",
		"diff --git a/missing b/missing\n--- a/missing\n+++ b/missing\n@@ -1 +1 @@\n-wrong base\n+new\n",
	} {
		if _, err := b.Validate(context.Background(), []byte(patch), nil); err == nil {
			t.Fatalf("patch accepted: %s", patch)
		}
	}
}

func TestCheckpointBinaryLiteralRoundTrip(t *testing.T) {
	b, ws := checkpointFixture(t)
	data := []byte("unapproved\x00binary\x01content")
	os.WriteFile(filepath.Join(ws, "new.bin"), data, 0600)
	patch, n, err := b.Capture(context.Background(), ws, nil)
	if err != nil || n != 1 || !strings.Contains(string(patch), "GIT binary patch") {
		t.Fatalf("%d %v %s", n, err, patch)
	}
	os.Remove(filepath.Join(ws, "new.bin"))
	if err = b.Restore(context.Background(), ws, patch, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "new.bin")); !bytes.Equal(got, data) {
		t.Fatal("binary changed")
	}
}

func TestCheckpointWindowsLongPathRoundTrip(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Git must support paths longer than MAX_PATH")
	}
	b, ws := checkpointFixture(t)
	// Exceed MAX_PATH even relative to the workspace, with components that
	// remain individually valid on Windows filesystems.
	rel := strings.Repeat("long-checkpoint-directory-component/", 9) + "source.pas"
	file := filepath.Join(ws, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	content := []byte("unit LongCheckpoint;\n")
	if err := os.WriteFile(file, content, 0600); err != nil {
		t.Fatal(err)
	}
	patch, files, err := b.Capture(context.Background(), ws, nil)
	if err != nil || files != 1 {
		t.Fatalf("long path capture: %d files, %v", files, err)
	}
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err = b.Restore(context.Background(), ws, patch, nil); err != nil {
		t.Fatal("long path restore:", err)
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, content) {
		t.Fatalf("long path content changed: %v", err)
	}
}

func TestCheckpointRejectsAggregateBinaryExpansionBeforeMaterializing(t *testing.T) {
	b, ws := checkpointFixture(t)
	ctx := context.Background()
	data := bytes.Repeat([]byte{0, 'x'}, (11<<20)/2)
	for _, name := range []string{"a.bin", "b.bin"} {
		if err := os.WriteFile(filepath.Join(ws, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Run(ctx, ws, "", "", nil, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	patch, err := Run(ctx, ws, "", "", nil, "diff", "--cached", "--binary")
	if err != nil {
		t.Fatal(err)
	}
	if len(patch) >= CheckpointBytes || bytes.Count(patch, []byte("literal 11534336")) != 2 {
		t.Fatal("fixture is not two small compressed literals")
	}
	blob, err := Run(ctx, ws, "", "", nil, "rev-parse", ":a.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Validate(ctx, patch, nil); err == nil || !strings.Contains(err.Error(), "conteúdo binário excede limite") {
		t.Fatal("not rejected by expansion preflight:", err)
	}
	if _, err = b.run(ctx, "", nil, 32, "cat-file", "-e", strings.TrimSpace(string(blob))); err == nil {
		t.Fatal("oversized blob materialized before refusal")
	}
}

// The work a checkpoint brings back is the stage's to edit: git apply writes it as the controller
// (root on Linux) with its umask, and the stage runs as uid 1000. A link in the workspace (an
// installed dependency the bench kept) is not followed.
func TestCheckpointRestoresWorkTheStageCanEdit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are POSIX")
	}
	b, ws := checkpointFixture(t)
	ctx := context.Background()
	os.MkdirAll(filepath.Join(ws, "nova"), 0700)
	os.WriteFile(filepath.Join(ws, "nova", "arquivo.txt"), []byte("unfinished work\n"), 0600)
	os.WriteFile(filepath.Join(ws, ".gitignore"), []byte("node_modules/\n"), 0600)
	patch, _, err := b.Capture(ctx, ws, nil)
	if err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(ws, "nova"))
	os.Remove(filepath.Join(ws, ".gitignore"))
	outside := filepath.Join(t.TempDir(), "fora.txt")
	os.WriteFile(outside, []byte("x"), 0600)
	os.MkdirAll(filepath.Join(ws, "node_modules"), 0700)
	os.Symlink(outside, filepath.Join(ws, "node_modules", "link"))
	old := syscallUmask(0o022)
	defer syscallUmask(old)
	if err = b.Restore(ctx, ws, patch, nil); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{"nova": 0o777, "nova/arquivo.txt": 0o666, ".gitignore": 0o666} {
		info, err := os.Stat(filepath.Join(ws, filepath.FromSlash(name)))
		if err != nil || info.Mode().Perm()&want != want {
			t.Fatalf("%s: %v %v", name, info.Mode(), err)
		}
	}
	if info, _ := os.Stat(outside); info.Mode().Perm() != 0o600 {
		t.Fatal("the link was followed:", info.Mode())
	}
}
