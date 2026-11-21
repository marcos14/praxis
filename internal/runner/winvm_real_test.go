package runner

import (
	"context"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Runs one product check against an image, to validate a gate command before registering
// the product. The directory is used in place as the gate workspace:
//
//	ORCH_WINVM_TEST=1 ORCH_VM_IMAGES_DIR=D:/Windows_vm ORCH_VM_TEST_IMAGE=<imagem>
//	ORCH_VM_CHECK_DIR=<pasta do código> ORCH_VM_CHECK_FILE=<arquivo com o comando>
//	go test -v ./internal/runner -run TestWindowsVMCheck -count=1 -timeout 30m
func TestWindowsVMCheck(t *testing.T) {
	dir, file := os.Getenv("ORCH_VM_CHECK_DIR"), os.Getenv("ORCH_VM_CHECK_FILE")
	if os.Getenv("ORCH_WINVM_TEST") != "1" || dir == "" || file == "" {
		t.Skip("explicit Windows VM check; needs a prepared image, a directory and a command file")
	}
	command, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("", "orch-winvm-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	w := &WinVM{Root: root, Instance: "test" + core.ID()[:8], ImagesDir: os.Getenv("ORCH_VM_IMAGES_DIR"), Image: "dockurr/windows", User: "Docker", Password: "admin"}
	defer w.Recover(context.Background())
	gates := filepath.Join(root, "runs", "r1", "gates")
	if err = os.MkdirAll(filepath.Dir(gates), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.CopyFS(gates, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	demand := core.Demand{Product: core.Product{Platform: "windows", VMImage: os.Getenv("ORCH_VM_TEST_IMAGE")}}
	res, err := w.Check(context.Background(), demand, gates, core.Check{Name: "check", Kind: "build", TimeoutSeconds: 1200, Command: string(command)})
	t.Logf("%d ms\n%s", res.DurationMS, res.Output)
	if err != nil || !res.Passed {
		t.Fatal(err)
	}
}

// Boots real disposable VMs. Requires Docker with KVM and a prepared image:
//
//	ORCH_WINVM_TEST=1 ORCH_VM_IMAGES_DIR=D:/Windows_vm ORCH_VM_TEST_IMAGE=<imagem>
//	go test -v ./internal/runner -run TestWindowsVMReal -count=1 -timeout 30m
func TestWindowsVMReal(t *testing.T) {
	if os.Getenv("ORCH_WINVM_TEST") != "1" {
		t.Skip("explicit Windows VM integration test; needs a prepared image")
	}
	root, err := os.MkdirTemp("", "orch-winvm-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	w := &WinVM{Root: root, Instance: "test" + core.ID()[:8], ImagesDir: os.Getenv("ORCH_VM_IMAGES_DIR"), Image: "dockurr/windows", User: "Docker", Password: "admin"}
	defer w.Recover(context.Background())
	demand := core.Demand{Product: core.Product{Platform: "windows", VMImage: os.Getenv("ORCH_VM_TEST_IMAGE")}}
	gates := filepath.Join(root, "runs", "r1", "gates")
	os.MkdirAll(filepath.Join(gates, "src"), 0700)
	os.WriteFile(filepath.Join(gates, "src", "entrada.txt"), []byte("conteudo-do-snapshot\r\n"), 0600)

	check := core.Check{Name: "toolchain", Kind: "build", TimeoutSeconds: 300, Command: "type src\\entrada.txt\nnode --version\ngit --version\necho gerado-na-vm> saida.txt\nver"}
	res, err := w.Check(context.Background(), demand, gates, check)
	t.Logf("%d ms\n%s", res.DurationMS, res.Output)
	if err != nil || !res.Passed {
		t.Fatal(err)
	}
	for _, want := range []string{"conteudo-do-snapshot", "git version", "Windows"} {
		if !strings.Contains(res.Output, want) {
			t.Fatal("output misses " + want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(gates, "saida.txt")); !strings.Contains(string(b), "gerado-na-vm") {
		t.Fatal("file created in the VM did not return to the workspace")
	}

	// A new VM starts from the image: nothing from the previous gate survives in the guest.
	res, err = w.Check(context.Background(), demand, gates, core.Check{Name: "fresh", Kind: "build", TimeoutSeconds: 300, Command: "if exist C:\\w\\marcador.txt exit /b 7\necho x> C:\\w\\marcador.txt\ntype saida.txt\nexit /b 3"})
	t.Logf("%d ms\n%s", res.DurationMS, res.Output)
	if err == nil || res.Passed || !strings.Contains(res.Output, "gerado-na-vm") || !strings.Contains(err.Error(), "3") {
		t.Fatal("failing gate must fail with its own exit status", err)
	}

	// The adapter must reach the harness CLIs inside the guest. An invalid key is refused
	// by the provider, which proves the launch without consuming any account.
	for _, harness := range []string{"claude", "codex"} {
		workspace := filepath.Join(root, "runs", harness, "workspace")
		os.MkdirAll(workspace, 0700)
		if out, err := exec.Command("git", "init", workspace).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
		r := Request{Demand: demand, Run: core.Run{ID: harness, Stage: core.Analysis}, Agent: core.Agent{Harness: harness, AuthMode: "api_key"}, Credential: "sk-invalid-key-for-launch-test", Workspace: workspace, Prompt: "Responda apenas com o parecer."}
		_, err = w.Execute(context.Background(), r)
		log, _ := os.ReadFile(filepath.Join(root, "runs", harness, "run.log"))
		t.Logf("%s: %v\n%s", harness, err, log)
		if err == nil {
			t.Fatal("invalid credential produced a report")
		}
		for _, broken := range []string{"não está instalado", "ENOENT", "EINVAL", "Cannot find module", "Falha ao copiar", "reparse point", "trusted directory"} {
			if strings.Contains(err.Error()+string(log), broken) {
				t.Fatal(harness + " was not launched: " + broken)
			}
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "vms")); len(entries) != 0 {
		t.Fatal("VM disk survived", entries)
	}
}
