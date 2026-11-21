package engine

import (
	"github.com/junsoft/orquestrador-harness/internal/core"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The evidence of a gate becomes artifacts of the run, and its summary reaches the gate
// output once, even when the tool already printed it (with CRLF, as Windows does).
func TestKeepEvidenceListsFilesAndSummary(t *testing.T) {
	root := t.TempDir()
	gates, output := filepath.Join(root, "gates"), filepath.Join(root, "output")
	src := filepath.Join(gates, core.EvidenceDir)
	os.MkdirAll(src, 0700)
	os.WriteFile(filepath.Join(src, "resumo.txt"), []byte("== Resumo do robô\r\nResultado: APROVADO\r\n"), 0600)
	os.WriteFile(filepath.Join(src, "xunit.xml"), []byte("<testsuite/>"), 0600)

	printed := core.CheckResult{Name: "navegacao", Output: "...\r\n== Resumo do robô\r\nResultado: APROVADO\r\n"}
	keepEvidence(&printed, gates, output, 1)
	if len(printed.Artifacts) != 2 || strings.Count(printed.Output, "Resultado: APROVADO") != 1 {
		t.Fatal(printed)
	}

	os.MkdirAll(src, 0700)
	os.WriteFile(filepath.Join(src, "resumo.txt"), []byte("Resultado: REPROVADO"), 0600)
	silent := core.CheckResult{Name: "outra", Output: "saída da ferramenta"}
	keepEvidence(&silent, gates, output, 2)
	if !strings.Contains(silent.Output, "--- resumo das evidências ---\nResultado: REPROVADO") || silent.Artifacts[0] != "gates/02-outra/resumo.txt" {
		t.Fatal(silent)
	}

	none := core.CheckResult{Name: "build", Output: "ok"}
	keepEvidence(&none, gates, output, 3)
	if none.Artifacts != nil || none.Output != "ok" {
		t.Fatal(none)
	}
}
