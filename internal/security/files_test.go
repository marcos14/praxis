package security

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArtifactPathsStayInsideEvidenceDirectory(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "screens"), 0700)
	expected := filepath.Join(root, "screens", "result.txt")
	os.WriteFile(expected, []byte("evidence"), 0600)
	p, err := SafeFile(root, "screens/result.txt")
	if err != nil || p != expected {
		t.Fatal(p, err)
	}
	for _, path := range []string{"", ".", "..", "../secret", "screens/../../secret", expected, "screens", "missing", "screens\\result.txt"} {
		if _, err := SafeFile(root, path); err == nil {
			t.Fatalf("unsafe path accepted: %q", path)
		}
	}
}

func TestArtifactLinksCannotReadOutsideEvidenceDirectory(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(outside, []byte("must not be served"), 0600)
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("OS does not permit creating symbolic links")
	}
	if _, err := SafeFile(root, "link"); err == nil {
		t.Fatal("symbolic link accepted")
	}
}
