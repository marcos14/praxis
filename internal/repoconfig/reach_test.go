package repoconfig

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The guidance of the product about its reach (decision 117) is the file alcance.md of the folder,
// read from the commit as the rest; a folder without it has none.
func TestReadsTheReachOfTheProduct(t *testing.T) {
	dir, sha := repo(t)
	c, err := Read(context.Background(), dir, sha, true)
	if err != nil || c.Reach != "" {
		t.Fatal(err, c.Reach)
	}
	os.WriteFile(filepath.Join(dir, core.ConfigDir, core.ReachFile), []byte("\nFica fora: nota de serviço e certificado digital.\n\n"), 0600)
	sha = commit(t, dir, "alcance")
	os.WriteFile(filepath.Join(dir, core.ConfigDir, core.ReachFile), []byte("NÃO COMMITADO"), 0600)
	if c, err = Read(context.Background(), dir, sha, true); err != nil || c.Reach != "Fica fora: nota de serviço e certificado digital." || len(c.Warnings) != 0 {
		t.Fatalf("%v %q %v", err, c.Reach, c.Warnings)
	}
}
