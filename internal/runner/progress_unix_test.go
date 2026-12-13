//go:build unix

package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestProgressWritableByRunnerUID(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root to reproduce the controller with uid 1000 runner")
	}
	root, err := os.MkdirTemp("", "praxis-progress-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	if err = os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "progress")
	if err = PrepareProgress(dir, nil); err != nil {
		t.Fatal(err)
	}
	if err = accessible(dir); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", `printf 'working notes' > "$1/andamento.md" && printf 'unfinished patch' > "$1/parcial.patch"`, "sh", dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 1000, Gid: 1000}}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("uid 1000 could not write: %v %s", err, out)
	}
	for _, name := range []string{"andamento.md", "parcial.patch"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || len(data) == 0 {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestProgressAccessibilityNeverChownsLinkTarget(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root")
	}
	root := t.TempDir()
	outside := filepath.Join(root, "target")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "progress")
	os.Mkdir(dir, 0700)
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(outside)
	if err := accessible(dir); err == nil {
		t.Fatal("link accepted")
	}
	after, _ := os.Stat(outside)
	if before.Sys().(*syscall.Stat_t).Uid != after.Sys().(*syscall.Stat_t).Uid {
		t.Fatal("link target owner changed")
	}
}
