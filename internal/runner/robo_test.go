package runner

import (
	"context"
	"errors"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every boot receives the interface robot from the controller (not from the image), with
// the command on the PATH and the evidence folder of the gate in ORCH_EVIDENCE.
func TestWindowsVMReceivesTheRobot(t *testing.T) {
	w, _, _ := fakeVM(t, func(s Share, out io.Writer) error {
		cmd, err := os.ReadFile(filepath.Join(s.Root, "robo", "robo.cmd"))
		if err != nil || !strings.Contains(string(cmd), "\r\n") || strings.Contains(strings.ReplaceAll(string(cmd), "\r\n", ""), "\n") {
			return errors.New("robo.cmd missing or without CRLF")
		}
		for _, f := range []string{"robo.py", "GUIA.md", "README.md", "uirobot/__init__.py", "uirobot/library.py", "uirobot/drivers/vcl.py", "tests/test_core.py"} {
			if _, err := os.Stat(filepath.Join(s.Root, "robo", filepath.FromSlash(f))); err != nil {
				return err
			}
		}
		return nil
	})
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	if res, err := w.Check(context.Background(), windowsDemand(), gates, core.Check{Name: "ui", Kind: "browser", Command: "robo executar testes", TimeoutSeconds: 60}, nil); err != nil || !res.Passed {
		t.Fatal(res, err)
	}
	for script, evidence := range map[string]string{string(checkScript): `C:\w\workspace\` + core.EvidenceDir, string(executeScript): `C:\w\out\robo`} {
		for _, want := range []string{`robocopy %S%\robo C:\w\robo /MIR`, `set "PATH=C:\w\robo;%PATH%"`, `set "ORCH_ROBO=C:\w\robo"`, `set "ORCH_EVIDENCE=` + evidence + `"`} {
			if !strings.Contains(script, want) {
				t.Fatal("missing", want, script)
			}
		}
	}
}

func TestCollectEvidenceMovesGateFilesToArtifacts(t *testing.T) {
	root := t.TempDir()
	workspace, output := filepath.Join(root, "gates"), filepath.Join(root, "output")
	if files, summary, err := CollectEvidence(workspace, output, 1, "nada"); files != nil || summary != "" || err != nil {
		t.Fatal("a gate without evidence has no artifacts", files, summary, err)
	}
	src := filepath.Join(workspace, core.EvidenceDir)
	os.MkdirAll(filepath.Join(src, "prints"), 0700)
	os.MkdirAll(filepath.Join(src, "execucao-2"), 0700)
	for name, body := range map[string]string{"xunit.xml": "<testsuite/>", "log.html": "<html/>", "resumo.txt": "== Resumo do robô\r\nResultado: REPROVADO\r\n", "prints/001_FALHA.png": "png", "execucao-2/resumo.txt": "Resultado: APROVADO"} {
		os.WriteFile(filepath.Join(src, filepath.FromSlash(name)), []byte(body), 0600)
	}
	linked := os.Symlink(filepath.Join(root, "segredo"), filepath.Join(src, "link")) == nil
	files, summary, err := CollectEvidence(workspace, output, 2, "Navegação / telas")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(files, ",")
	for _, want := range []string{"gates/02-Navega-o-telas/xunit.xml", "gates/02-Navega-o-telas/prints/001_FALHA.png", "gates/02-Navega-o-telas/execucao-2/resumo.txt"} {
		if !strings.Contains(got, want) {
			t.Fatal("missing", want, got)
		}
	}
	if strings.Contains(got, "link") {
		t.Fatal("a link left by the gate became an artifact")
	}
	if !strings.Contains(summary, "REPROVADO") || !strings.Contains(summary, "APROVADO") {
		t.Fatal(summary)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("the evidence folder stayed in the gate workspace")
	}
	if linked {
		if _, err := os.Lstat(filepath.Join(output, "gates", "02-Navega-o-telas", "link")); !os.IsNotExist(err) {
			t.Fatal("link kept")
		}
	}
}
