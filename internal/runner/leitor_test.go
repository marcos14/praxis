package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The reader goes whole to the input of a deep triage with the internet, without its own tests.
func TestStageReader(t *testing.T) {
	in := t.TempDir()
	if err := stageReader(in, Request{DeepTriage: true, WebSearch: true}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"leitor.mjs", "pdf.ps1"} {
		if info, err := os.Stat(filepath.Join(in, ReaderDir, name)); err != nil || info.Size() == 0 {
			t.Fatal("missing from the delivered reader: " + name)
		}
	}
	if _, err := os.Stat(filepath.Join(in, ReaderDir, "tests")); !os.IsNotExist(err) {
		t.Fatal("the reader's own tests were delivered")
	}
	for _, r := range []Request{{DeepTriage: true}, {WebSearch: true}, {}} {
		other := t.TempDir()
		if err := stageReader(other, r); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(other, ReaderDir)); !os.IsNotExist(err) {
			t.Fatalf("delivered to %+v", r)
		}
	}
	if got := readerCommand(core.Product{Platform: "windows"}); got != `node C:\w\input\leitor\leitor.mjs` {
		t.Fatal(got)
	}
	if got := readerCommand(core.Product{}); got != "node /input/leitor/leitor.mjs" {
		t.Fatal(got)
	}
}

// The reader's own tests (a local site, with the browser of the image when there is one) run with node.
func TestReaderScripts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := filepath.Join("..", "..", "deploy", "leitor")
	if out, err := exec.Command(node, "--check", filepath.Join(dir, "leitor.mjs")).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := exec.Command(node, "--test", filepath.Join(dir, "tests", "leitor.test.mjs")).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
