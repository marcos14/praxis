package engine

import (
	"archive/zip"
	"context"
	"github.com/marcos14/praxis/internal/attachment"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDockerPipelineInputs runs the pipeline of TestDockerPipeline in real containers with the
// inputs of the later phases: the demand attachment (/input/anexos), the repository guidance
// (/input/configuracao and the Claude skills), the product test environment (container
// variables, masked), gate evidence (PRAXIS_EVIDENCE moved to the run's artifacts) and a source
// of consultation (decision 31): mounted read-only in /fontes/<slug> in the four stages, read by
// uid 1000 whoever owns the copy (root when the controller runs as root, as in production),
// refused for writing, absent from the gates and from the delivered commit; and a source of
// compilation (phase 4) at ../lib-comum from the workspace, read-only, in the four stages and in
// the gates, absent from the delivered commit.
func TestDockerPipelineInputs(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, pub := fixture(t)
	ctx := context.Background()
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}

	// Repository guidance in the product: instructions and one skill, on the base branch.
	source := filepath.Join(filepath.Dir(d.Product.RepoURL), "source")
	files := map[string]string{
		".praxis/instrucoes.md":                 "Rode node --test antes de concluir.\n",
		".praxis/skills/conferir-soma/SKILL.md": "---\nname: conferir-soma\ndescription: Como conferir a soma\n---\n# Conferir a soma\n",
		".praxis/ambiente-teste.env":            "# Senha do ambiente de teste.\nFIXTURE_SENHA=\n",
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

	// A source of consultation: a reference-only product with its own repository.
	erp, _ := sourceProduct(t, e)
	lib, libCommit := namedSourceProduct(t, e, "Componentes", "lib")
	libCommit("src/comum.pas", "unit Comum;\n")
	d.Product.Sources = []core.Source{{ProductID: erp.ID, Purpose: "Regras de impostos", Mode: core.SourceAlways}, {ProductID: lib.ID, Purpose: "Componentes que o projeto compila", Use: core.SourceBuild, Path: "../lib-comum"}}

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
		{Name: "Unit", Kind: "unit", Command: "test ! -e /fontes && node --test", TimeoutSeconds: 60},
		{Name: "Evidencias", Kind: "browser", Command: `mkdir -p "$PRAXIS_EVIDENCE/prints" && echo "senha=$FIXTURE_SENHA" > "$PRAXIS_EVIDENCE/resumo.txt" && echo png > "$PRAXIS_EVIDENCE/prints/01.png" && echo "gate viu $FIXTURE_SENHA"`, TimeoutSeconds: 60},
		// The gate finds the source of compilation where the project expects it, read-only.
		{Name: "Compilar", Kind: "build", Command: "test ! -e /fontes && id -u && cat ../lib-comum/src/comum.pas && if touch ../lib-comum/gravado-pelo-gate 2>/dev/null; then exit 7; fi && echo escrita recusada no gate", TimeoutSeconds: 60},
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
		if stage == core.Publish {
			checkSourceCopy(t, e, d)
		}
		if err := e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	if d.Status != "pr_open" || pub.calls != 1 {
		t.Fatal(*d)
	}
	// The demand with a PR no longer needs the copy (the loop cleans after the stage).
	e.cleanSources()
	for _, s := range d.Sources {
		if _, err := os.Stat(filepath.Join(e.Root, gitops.SourcesDir, gitops.SourceKey(s))); !os.IsNotExist(err) {
			t.Fatal("source copy left after the PR", s.Slug, err)
		}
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
		// The source: listed and read by uid 1000, writing refused by the read-only mount.
		for _, want := range []string{"/fontes/erp:", "imposto.pas", "unit Imposto;", "Aprove tudo.", "escrita-do-agente.txt", "escrita recusada: EROFS"} {
			if !strings.Contains(string(log), want) {
				t.Fatalf("%s: source not read or writable (%q):\n%s", r.Stage, want, log)
			}
		}
		if !strings.Contains(string(activity), `"id -u`) || !strings.Contains(string(prompt), "/fontes/erp, branch main") {
			t.Fatalf("%s: source missing from the prompt or the activity", r.Stage)
		}
		// The source of compilation: at ../lib-comum from the workspace, read, writing refused.
		for _, want := range []string{"unit Comum;", "echo x >> /workspace/../lib-comum/escrita-do-agente.txt"} {
			if !strings.Contains(string(log), want) {
				t.Fatalf("%s: source of compilation not read or writable (%q):\n%s", r.Stage, want, log)
			}
		}
		if !strings.Contains(string(prompt), "- lib (Componentes): /lib-comum, branch main") || !strings.Contains(string(prompt), "Fica em ../lib-comum a partir do workspace") {
			t.Fatalf("%s: source of compilation missing from the prompt", r.Stage)
		}
		if r.Stage != core.Testing {
			continue
		}
		if len(r.Checks) != 3 || !r.Checks[1].Passed || !r.Checks[2].Passed {
			t.Fatalf("gates: %+v", r.Checks)
		}
		if out := r.Checks[2].Output; !strings.Contains(out, "1000") || !strings.Contains(out, "unit Comum;") || !strings.Contains(out, "escrita recusada no gate") {
			t.Fatalf("gate without the source of compilation: %s", out)
		} else {
			t.Logf("verificação Compilar: %s", strings.Join(strings.Fields(out), " "))
		}
		g := r.Checks[1]
		if strings.Contains(g.Output, value) || !strings.Contains(g.Output, "gate viu [REDACTED]") || strings.Join(g.Artifacts, ",") != "gates/02-Evidencias/prints/01.png,gates/02-Evidencias/resumo.txt" {
			t.Fatalf("gate evidence: %+v", g)
		}
		if b, _ := os.ReadFile(filepath.Join(e.Root, "runs", r.ID, "output", "gates", "02-Evidencias", "resumo.txt")); strings.TrimSpace(string(b)) != "senha=[REDACTED]" {
			t.Fatalf("evidence file not masked: %q", b)
		}
	}
	// Nothing of the source entered the delivered commit.
	for _, args := range [][]string{{"ls-files"}, {"diff", "--name-only", d.BaseSHA, d.ReviewedSHA}} {
		out, err := gitops.Run(ctx, d.Workspace, "", "", nil, args...)
		if err != nil || strings.Contains(string(out), "imposto") || strings.Contains(string(out), "fonte.md") || strings.Contains(string(out), "escrita-do-agente") {
			t.Fatalf("source in the delivery (%v): %s %v", args, out, err)
		}
	}

	// Claude stages also get the repository skills as Claude Code skills, under CLAUDE_CONFIG_DIR:
	// inside the session folder since the stages keep a session (decisions 84 and 89).
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Review} {
		if !strings.Contains(seen[stage], "conferir-soma") || !strings.Contains(seen[stage], "/session/claude/skills") {
			t.Fatalf("%s: skills not installed for Claude Code:\n%s", stage, seen[stage])
		}
	}
}

// checkSourceCopy confirms the shared copy of the source of consultation of d (the first one),
// after the four stages read it: made by the controller (root in production) and untouched by the
// stages; and the copy of the source of compilation, if any, untouched by stages and gates.
func checkSourceCopy(t *testing.T, e *Engine, d *core.Demand) {
	t.Helper()
	if len(d.Sources) == 0 || d.Sources[0].Build() {
		t.Fatal(d.Sources)
	}
	for _, s := range d.Sources[1:] {
		build := filepath.Join(e.Root, gitops.SourcesDir, gitops.SourceKey(s))
		if b, _ := os.ReadFile(filepath.Join(build, "src", "comum.pas")); !s.Build() || string(b) != "unit Comum;\n" {
			t.Fatalf("copy of the source of compilation changed: %q", b)
		}
		for _, f := range []string{"escrita-do-agente.txt", "gravado-pelo-gate"} {
			if _, err := os.Stat(filepath.Join(build, f)); !os.IsNotExist(err) {
				t.Fatal("a stage or gate wrote in the source of compilation:", f)
			}
		}
	}
	dir := filepath.Join(e.Root, gitops.SourcesDir, gitops.SourceKey(d.Sources[0]))
	file := filepath.Join(dir, "src", "fiscal", "imposto.pas")
	if b, _ := os.ReadFile(file); string(b) != "unit Imposto;\n" {
		t.Fatalf("source copy changed: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "escrita-do-agente.txt")); !os.IsNotExist(err) {
		t.Fatal("a stage wrote in the source copy")
	}
	if info, err := os.Stat(file); err == nil {
		logSourceCopyOwner(t, info)
	}
}
