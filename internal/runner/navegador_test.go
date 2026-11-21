package runner

import (
	"github.com/junsoft/orquestrador-harness/internal/core"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteNavegadorDeliversTheToolWithoutItsTests(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "navegador")
	if err := writeNavegador(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"navegar.mjs", "plataforma.config.cjs", "configuracao.cjs", "relator.cjs", "resumo.cjs", "conferir.cjs", "ponte.cjs", "GUIA.md"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Size() == 0 {
			t.Fatal("missing from the delivered tool: " + name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "tests")); !os.IsNotExist(err) {
		t.Fatal("the tool's own tests were delivered")
	}
	// The prompt points to the guide of the delivered tool.
	if !strings.Contains(navegadorNote, navegadorMount+"/GUIA.md") || !strings.Contains(navegadorNote, "navegar executar") {
		t.Fatal(navegadorNote)
	}
}

func TestWebProductHasANavigationGate(t *testing.T) {
	if webProduct(core.Product{Checks: []core.Check{{Kind: "unit"}}}) || !webProduct(core.Product{Checks: []core.Check{{Kind: "unit"}, {Kind: "browser"}}}) {
		t.Fatal("web product detection")
	}
}

// The tool's own tests (configuration merge, summary format, screenshot limit) run with node.
func TestNavegadorScripts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(node, "--test", filepath.Join("..", "..", "deploy", "navegador", "tests", "navegador.test.cjs")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, script := range []string{"navegar.mjs", "plataforma.config.cjs", "ponte.cjs", "conferir.cjs"} {
		if out, err := exec.Command(node, "--check", filepath.Join("..", "..", "deploy", "navegador", script)).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", script, err, out)
		}
	}
}
