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
	head, err := Snapshot(ctx, repo, "", sha, dest, nil)
	if err != nil || head == "" || head == sha {
		t.Fatal(head, err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal("file differs in the snapshot:", name, err)
		}
	}
	// No git gc in the background (it would delete loose objects while the stage copies the
	// folder) and an index that stays valid in the copy.
	for key, want := range map[string]string{"gc.auto": "0", "maintenance.auto": "false", "core.checkStat": "minimal"} {
		got, err := Run(ctx, dest, "", "", nil, "config", "--local", key)
		if err != nil || string(bytes.TrimSpace(got)) != want {
			t.Fatalf("snapshot config %s = %q, want %q (%v)", key, got, want, err)
		}
	}
	// The objects arrive packed: a VM copies the folder file by file.
	objects, err := os.ReadDir(filepath.Join(dest, ".git", "objects"))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range objects {
		if o.Name() != "pack" && o.Name() != "info" {
			t.Fatal("loose objects left in the snapshot:", o.Name())
		}
	}
	if out, err := Run(ctx, dest, "", "", nil, "status", "--porcelain"); err != nil || len(out) != 0 {
		t.Fatalf("snapshot not clean after packing: %q %v", out, err)
	}
	if _, err = Snapshot(ctx, repo, "", "0000000000000000000000000000000000000000", filepath.Join(t.TempDir(), "x"), nil); err == nil {
		t.Fatal("unknown commit accepted")
	}
}

// A git of the harness killed with the stage leaves its index.lock in the workspace; the
// delivery is still captured.
func TestChangesIgnoresAStaleIndexLock(t *testing.T) {
	ctx, repo := context.Background(), t.TempDir()
	if _, err := Run(ctx, repo, "", "", nil, "init", "--initial-branch=main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("um\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, repo, "", "", nil, "add", "-A"); err != nil {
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
	head, err := Snapshot(ctx, repo, "", sha, dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "a.txt"), []byte("dois\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, ".git", "index.lock"), nil, 0666); err != nil {
		t.Fatal(err)
	}
	patch, files, err := Changes(ctx, dest, head)
	if err != nil || len(files) != 1 || files[0] != "a.txt" || !bytes.Contains(patch, []byte("+dois")) {
		t.Fatalf("delivery not captured with a stale lock: %q %v %v", patch, files, err)
	}
}

// With a base, the snapshot head has a parent with the files of the base: git diff HEAD~1
// lists what the demand changed (edited, added and removed files) and the folder is clean.
func TestSnapshotKeepsTheBaseAsParent(t *testing.T) {
	ctx, repo := context.Background(), t.TempDir()
	write := func(name, content string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0666); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(message string) string {
		if _, err := Run(ctx, repo, "", "", nil, "-c", "core.autocrlf=false", "add", "-A"); err != nil {
			t.Fatal(err)
		}
		if _, err := Run(ctx, repo, "", "", nil, "commit", "-m", message); err != nil {
			t.Fatal(err)
		}
		sha, err := Head(ctx, repo)
		if err != nil {
			t.Fatal(err)
		}
		return sha
	}
	if _, err := Run(ctx, repo, "", "", nil, "init", "--initial-branch=main"); err != nil {
		t.Fatal(err)
	}
	write("src/a/unit.pas", "unit A;\r\n")
	write("src/b/unit.pas", "unit B;\r\n")
	write("src/c/velho.pas", "unit Velho;\r\n")
	base := commit("base")
	write("src/a/unit.pas", "unit A; // mudou\r\n")
	write("src/d/novo.pas", "unit Novo;\r\n")
	if err := os.Remove(filepath.Join(repo, "src/c/velho.pas")); err != nil {
		t.Fatal(err)
	}
	candidate := commit("demanda")
	dest := filepath.Join(t.TempDir(), "snapshot")
	if _, err := Snapshot(ctx, repo, base, candidate, dest, nil); err != nil {
		t.Fatal(err)
	}
	out, err := Run(ctx, dest, "", "", nil, "diff", "--name-status", "HEAD~1", "HEAD")
	if want := "M\tsrc/a/unit.pas\nD\tsrc/c/velho.pas\nA\tsrc/d/novo.pas\n"; err != nil || string(out) != want {
		t.Fatalf("diff to the base = %q, want %q (%v)", out, want, err)
	}
	if out, err = Run(ctx, dest, "", "", nil, "show", "HEAD~1:src/a/unit.pas"); err != nil || string(out) != "unit A;\r\n" {
		t.Fatalf("base content = %q (%v)", out, err)
	}
	if out, err = Run(ctx, dest, "", "", nil, "status", "--porcelain"); err != nil || len(out) != 0 {
		t.Fatalf("snapshot not clean: %q %v", out, err)
	}
	if out, err = Run(ctx, dest, "", "", nil, "fsck", "--full"); err != nil {
		t.Fatalf("snapshot repository is broken: %s %v", out, err)
	}
	// Without changes there is no parent.
	same := filepath.Join(t.TempDir(), "igual")
	if _, err = Snapshot(ctx, repo, candidate, candidate, same, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = Run(ctx, same, "", "", nil, "rev-parse", "--verify", "HEAD~1"); err == nil {
		t.Fatal("snapshot without changes has a parent")
	}
}

// A versioned file that a .gitignore rule also covers (added with --force in the product) is
// part of the commit and must be part of the snapshot's commit too: the stage changes it, the
// delivery is a modification of it, and the patch applies to the demand's worktree. Rebuilt
// with a plain "git add -A", the snapshot left it out, the change came back as a new file and
// git apply refused it ("already exists in index").
func TestSnapshotKeepsVersionedIgnoredFiles(t *testing.T) {
	ctx, repo := context.Background(), t.TempDir()
	if _, err := Run(ctx, repo, "", "", nil, "init", "--initial-branch=main"); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{".gitignore": "*.json\n", "META-INF/termos.json": "{\"A\":\"a\"}\n", "a.txt": "um\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, filepath.FromSlash(name)), []byte(content), 0666); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Run(ctx, repo, "", "", nil, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, repo, "", "", nil, "add", "--force", "META-INF/termos.json"); err != nil {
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
	head, err := Snapshot(ctx, repo, "", sha, dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := Run(ctx, dest, "", "", nil, "ls-files", "META-INF/termos.json"); err != nil || string(out) != "META-INF/termos.json\n" {
		t.Fatalf("versioned ignored file missing from the snapshot index: %q (%v)", out, err)
	}
	// The stage changes it (and, as an agent may, adds it with --force).
	if err := os.WriteFile(filepath.Join(dest, "META-INF", "termos.json"), []byte("{\"A\":\"a\",\"B\":\"b\"}\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, dest, "", "", nil, "add", "--force", "META-INF/termos.json"); err != nil {
		t.Fatal(err)
	}
	patch, files, err := Changes(ctx, dest, head)
	if err != nil || len(files) != 1 || files[0] != "META-INF/termos.json" || bytes.Contains(patch, []byte("new file")) {
		t.Fatalf("delivery is not a modification of the versioned file: %q %v %v", patch, files, err)
	}
	if _, err := Run(ctx, repo, "", "", patch, "apply", "--index", "--whitespace=nowarn", "-"); err != nil {
		t.Fatalf("patch does not apply to the original repository: %v", err)
	}
}

// Versionable drops the files an ignore rule covers, versioned or not, keeps the others, and
// treats "nothing matched" (check-ignore exits 1) as no file ignored, not as an error.
func TestVersionableDropsIgnoredFiles(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	if _, err := Run(ctx, dir, "", "", nil, "init", "--initial-branch=main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("target/\n"), 0666); err != nil {
		t.Fatal(err)
	}
	got, err := Versionable(ctx, dir, []string{"src/A.java", "lib/target/classes/A.class", "target/x.jar"})
	if err != nil || len(got) != 1 || got[0] != "src/A.java" {
		t.Fatalf("Versionable = %v (%v)", got, err)
	}
	if got, err = Versionable(ctx, dir, []string{"src/A.java"}); err != nil || len(got) != 1 {
		t.Fatalf("nothing ignored = %v (%v)", got, err)
	}
	if got, err = Versionable(ctx, dir, nil); err != nil || len(got) != 0 {
		t.Fatalf("empty = %v (%v)", got, err)
	}
}
