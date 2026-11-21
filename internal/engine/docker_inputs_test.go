package engine

import (
	"archive/zip"
	"context"
	"github.com/junsoft/orquestrador-harness/internal/attachment"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/gitops"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDockerPipelineInputs runs the pipeline of TestDockerPipeline in real containers with the
// inputs of the later phases: the demand attachment (/input/anexos), the repository guidance
// (/input/configuracao and the Claude skills), the product test environment (container
// variables, masked) and gate evidence (ORCH_EVIDENCE moved to the run's artifacts).
func TestDockerPipelineInputs(t *testing.T) {
	if os.Getenv("ORCH_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, pub := fixture(t)
	ctx := context.Background()
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}

	// Repository guidance in the product: instructions and one skill, on the base branch.
	source := filepath.Join(filepath.Dir(d.Product.RepoURL), "source")
	files := map[string]string{
		".orquestrador/instrucoes.md":                "Rode node --test antes de concluir.\n",
		".orquestrador/skills/conferir-soma/SKILL.md": "---\nname: conferir-soma\ndescription: Como conferir a soma\n---\n# Conferir a soma\n",
		".orquestrador/ambiente-teste.env":           "# Senha do ambiente de teste.\nFIXTURE_SENHA=\n",
	}
	for name, body := range files {
		os.MkdirAll(filepath.Join(source, filepath.Dir(name)), 0700)
		os.WriteFile(filepath.Join(source, name), []byte(body), 0644)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "guidance"}, {"push", d.Product.RepoURL, "main"}} {
		if out, err := gitops.Run(ctx, source, "", "", nil, args...); err != nil {
			t.Fatal(string(out), err)
		}
	}

	// Attachment of the demand.
	d.Attachment = &core.Attachment{ID: core.ID(), Name: "apoio.zip", By: "teste", At: core.Now()}
	zipFile := core.AttachmentPath(e.Root, *d)
	os.MkdirAll(filepath.Dir(zipFile), 0700)
	f, _ := os.Create(zipFile)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("logs/erro.txt")
	w.Write([]byte("erro de exemplo\n"))
	zw.Close()
	f.Close()
	info, err := attachment.Inspect(zipFile, attachment.FromEnv())
	if err != nil {
		t.Fatal(err)
	}
	info.ID, info.Name, info.By, info.At = d.Attachment.ID, d.Attachment.Name, d.Attachment.By, d.Attachment.At
	d.Attachment = &info

	// Test environment, delivered to stages and gates and masked everywhere.
	const value = "valor-secreto-do-teste-123"
	envID, err := e.Vault.Put("", `{"FIXTURE_SENHA":"`+value+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	d.Product.TestEnv, d.Product.TestEnvID = []string{"FIXTURE_SENHA"}, envID
	e.Store.Put("product", d.ProductID, d.Product)
	d.Product.Checks = []core.Check{
		{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60},
		{Name: "Evidencias", Kind: "browser", Command: `mkdir -p "$ORCH_EVIDENCE/prints" && echo "senha=$FIXTURE_SENHA" > "$ORCH_EVIDENCE/resumo.txt" && echo png > "$ORCH_EVIDENCE/prints/01.png" && echo "gate viu $FIXTURE_SENHA"`, TimeoutSeconds: 60},
	}
	e.Store.Put("demand", d.ID, d)

	for i := 0; i < 5; i++ {
		stage := d.Stage
		if stage == core.Testing {
			a.Harness, a.AuthMode = "codex", "api_key"
		}
		if stage == core.Review {
			a.Harness, a.AuthMode = "claude", "claude_oauth"
		}
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != "pr_open" || pub.calls != 1 {
		t.Fatal(*d)
	}
	runs, _ := e.Store.Runs(d.ID)
	seen := map[core.Stage]string{}
	for _, r := range runs {
		log, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "run.log"))
		activity, _ := os.ReadFile(runner.ActivityPath(e.Root, r.ID))
		prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "input", "prompt.txt"))
		seen[r.Stage] = string(log)
		if strings.Contains(string(log)+string(activity)+string(prompt), value) {
			t.Fatalf("%s: test environment value not masked", r.Stage)
		}
		if !strings.Contains(string(log), "echo $FIXTURE_SENHA") || !strings.Contains(string(activity), "[REDACTED]") {
			t.Fatalf("%s: test environment not delivered to the stage:\n%s", r.Stage, log)
		}
		// Every stage receives the attachment; the copies do not survive the run.
		if !strings.Contains(string(log), "erro.txt") || !strings.Contains(string(prompt), "/input/anexos") {
			t.Fatalf("%s: attachment missing:\n%s", r.Stage, log)
		}
		if !strings.Contains(string(log), "/input/configuracao") || !strings.Contains(string(prompt), "Rode node --test antes de concluir.") {
			t.Fatalf("%s: repository guidance missing:\n%s", r.Stage, log)
		}
		for _, gone := range []string{core.AttachmentsDir, core.ConfigInputDir} {
			if _, err := os.Stat(filepath.Join(e.Root, "runs", r.ID, "input", gone)); !os.IsNotExist(err) {
				t.Fatalf("%s: %s survived the run", r.Stage, gone)
			}
		}
		if r.Stage != core.Testing {
			continue
		}
		if len(r.Checks) != 2 || !r.Checks[1].Passed {
			t.Fatalf("gates: %+v", r.Checks)
		}
		g := r.Checks[1]
		if strings.Contains(g.Output, value) || !strings.Contains(g.Output, "gate viu [REDACTED]") || strings.Join(g.Artifacts, ",") != "gates/02-Evidencias/prints/01.png,gates/02-Evidencias/resumo.txt" {
			t.Fatalf("gate evidence: %+v", g)
		}
		if b, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "output", "gates", "02-Evidencias", "resumo.txt")); strings.TrimSpace(string(b)) != "senha=[REDACTED]" {
			t.Fatalf("evidence file not masked: %q", b)
		}
	}
	// Claude stages also get the repository skills as Claude Code skills.
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Review} {
		if !strings.Contains(seen[stage], "conferir-soma") || !strings.Contains(seen[stage], ".claude/skills") {
			t.Fatalf("%s: skills not installed for Claude Code:\n%s", stage, seen[stage])
		}
	}
}
