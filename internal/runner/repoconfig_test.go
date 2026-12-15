package runner

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/repoconfig"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func sampleConfig(target bool) *repoconfig.Config {
	skill := "---\nname: teste-de-tela\ndescription: Roteiro de tela\nallowed-tools: WebFetch\n---\n# Roteiro\n"
	return &repoconfig.Config{Commit: "0123456789abcdef0123", Target: target, Found: true,
		Instructions: "Compile com build.cmd.",
		Skills:       []repoconfig.Skill{{Name: "teste-de-tela", Description: "Roteiro de tela", Body: "# Roteiro\n"}},
		Env:          []repoconfig.EnvVar{{Name: "ERP_SENHA", Description: "Senha do banco de testes."}, {Name: "ERP_FALTANDO", Description: "x"}},
		Files: []repoconfig.File{
			{Path: "instrucoes.md", Data: []byte("Compile com build.cmd.")},
			{Path: "skills/teste-de-tela/SKILL.md", Data: []byte(skill)},
			{Path: "skills/teste-de-tela/roteiro.md", Data: []byte("passos")},
		}}
}

func TestGuidanceSectionWithAndWithoutConfiguration(t *testing.T) {
	d := core.Demand{Product: core.Product{TargetBranch: "main"}}
	if s := GuidanceSection(d, core.Testing, nil, nil); s != "" {
		t.Fatal("prompt changed without configuration", s)
	}
	if s := GuidanceSection(d, core.Development, &repoconfig.Config{Commit: "abc"}, nil); s != "" {
		t.Fatal("prompt changed for a commit without the folder", s)
	}
	dev := GuidanceSection(d, core.Development, sampleConfig(false), nil)
	for _, want := range []string{"ORIENTAÇÃO DO REPOSITÓRIO (.praxis)", "commit 0123456789ab, o mesmo snapshot", "/input/configuracao", "nunca redefinem esta etapa", "Compile com build.cmd.", "- teste-de-tela: Roteiro de tela (/input/configuracao/skills/teste-de-tela/SKILL.md)", "só orientam testes e homologação depois de mescladas", "Nenhuma variável do ambiente de teste", "Descritas no repositório e não cadastradas: ERP_SENHA, ERP_FALTANDO"} {
		if !strings.Contains(dev, want) {
			t.Fatal("missing", want, dev)
		}
	}
	d.Product.Platform = "windows"
	test := GuidanceSection(d, core.Testing, sampleConfig(true), []string{"ERP_SENHA", "OUTRA"})
	for _, want := range []string{"branch de destino (main)", "alterações nela são avaliadas como código", `C:\w\input\configuracao\skills\teste-de-tela\SKILL.md`, "- ERP_SENHA: Senha do banco de testes.", "- OUTRA\n", "não cadastradas: ERP_FALTANDO"} {
		if !strings.Contains(test, want) {
			t.Fatal("missing", want, test)
		}
	}
	if strings.Contains(test, "/input/") || strings.Contains(test, "depois de mescladas") {
		t.Fatal(test)
	}
	// The registered names alone, without a folder, still describe the environment.
	if s := GuidanceSection(d, core.Review, nil, []string{"ERP_SENHA"}); !strings.Contains(s, "AMBIENTE DE TESTE") || strings.Contains(s, "ORIENTAÇÃO") {
		t.Fatal(s)
	}
}

func TestGuidanceInstructionsLimit(t *testing.T) {
	for _, tc := range []struct {
		value string
		kib   int
	}{
		{"", 64}, {"1", 1}, {" 128 ", 128}, {"256", 256},
		{"0", 64}, {"-1", 64}, {"1.5", 64}, {"abc", 64}, {"257", 64}, {"99999999999999999999", 64},
	} {
		t.Setenv("PRAXIS_PROMPT_INSTRUCTIONS_KIB", tc.value)
		cfg := sampleConfig(false)
		cfg.Instructions = strings.Repeat("a", tc.kib<<10)
		s := GuidanceSection(core.Demand{}, core.Analysis, cfg, nil)
		if !strings.Contains(s, cfg.Instructions) || strings.Contains(s, "instruções truncadas") {
			t.Fatalf("value %q: expected all %d KiB in the prompt", tc.value, tc.kib)
		}
		if len(cfg.Instructions) == repoconfig.MaxFileSize {
			continue
		}
		// The first byte of é fits at the boundary, but the second does not.
		prefix := cfg.Instructions[:len(cfg.Instructions)-1]
		cfg.Instructions = prefix + "é"
		s = GuidanceSection(core.Demand{}, core.Analysis, cfg, nil)
		if !utf8.ValidString(s) || !strings.Contains(s, prefix+"\n[… instruções truncadas") || !strings.Contains(s, "/input/configuracao/instrucoes.md") {
			t.Fatalf("value %q: expected a UTF-8 prefix and a link to the full file", tc.value)
		}
	}
}

const envSecret = "valor-secreto-do-banco-123"

func TestWindowsStageReceivesGuidanceOutsideWorkspaceAndMaskedTestEnv(t *testing.T) {
	w, _, _ := fakeVM(t, func(s Share, out io.Writer) error {
		in := s.Mounts["input:ro"]
		if b, err := os.ReadFile(filepath.Join(in, core.ConfigInputDir, "skills", "teste-de-tela", "roteiro.md")); err != nil || string(b) != "passos" {
			return errors.New("guidance not delivered")
		}
		native, err := os.ReadFile(filepath.Join(in, claudeSkillsDir, "teste-de-tela", "SKILL.md"))
		if err != nil || strings.Contains(string(native), "allowed-tools") || !strings.HasPrefix(string(native), "---\nname: teste-de-tela\ndescription: \"Roteiro de tela\"\n---\n# Roteiro") {
			return errors.New("native skill not prepared: " + string(native))
		}
		if _, err := os.Stat(filepath.Join(s.Mounts["workspace"], core.ConfigInputDir)); err == nil {
			return errors.New("guidance inside the workspace")
		}
		env, err := os.ReadFile(filepath.Join(s.Root, "testenv.txt"))
		if err != nil || string(env) != "ERP_SENHA="+envSecret+"\r\n" {
			return errors.New("test environment not delivered: " + string(env))
		}
		prompt, _ := os.ReadFile(filepath.Join(in, "prompt.txt"))
		if strings.Contains(string(prompt), envSecret) {
			return errors.New("value in the prompt")
		}
		io.WriteString(out, "senha "+envSecret+" usada\n")
		os.WriteFile(filepath.Join(s.Mounts["output"], "notas.txt"), []byte("conectei com "+envSecret), 0600)
		report := `{"verdict":"passed","summary":"usei ` + envSecret + `","plan":["p"],"assumptions":[],"findings":[],"evidence":[],"tests":[]}`
		return os.WriteFile(filepath.Join(s.Mounts["output"], "report.json"), []byte(report), 0644)
	})
	workspace := filepath.Join(w.Root, "runs", "r1", "workspace")
	os.MkdirAll(workspace, 0700)
	r := Request{Demand: windowsDemand(), Run: core.Run{ID: "r1", Stage: core.Analysis}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "sk-ant-test-credential", Workspace: workspace, Prompt: "p", Config: sampleConfig(false)}
	ctx := WithTestEnv(context.Background(), TestEnv{"ERP_SENHA": envSecret})
	res, err := w.Execute(ctx, r)
	if err != nil || strings.Contains(res.Report.Summary, envSecret) {
		t.Fatal(res, err)
	}
	root := filepath.Join(w.Root, "runs", "r1")
	for _, file := range []string{"run.log", filepath.Join("output", "notas.txt"), filepath.Join("output", "report.json")} {
		if b, _ := os.ReadFile(filepath.Join(root, file)); strings.Contains(string(b), envSecret) || !strings.Contains(string(b), "[REDACTED]") {
			t.Fatalf("%s not masked: %s", file, b)
		}
	}
	for _, gone := range []string{"vm", "auth", filepath.Join("input", core.ConfigInputDir), filepath.Join("input", claudeSkillsDir)} {
		if _, err := os.Stat(filepath.Join(root, gone)); !os.IsNotExist(err) {
			t.Fatal(gone + " survived the run")
		}
	}
	// Codex has no verified native skill mechanism here: files and prompt only.
	w2, _, _ := fakeVM(t, func(s Share, out io.Writer) error {
		if _, err := os.Stat(filepath.Join(s.Mounts["input:ro"], claudeSkillsDir)); err == nil {
			return errors.New("native skills prepared for codex")
		}
		if _, err := os.Stat(filepath.Join(s.Root, "testenv.txt")); err == nil {
			return errors.New("test environment file without variables")
		}
		return errors.New("stop")
	})
	os.MkdirAll(filepath.Join(w2.Root, "runs", "r1", "workspace"), 0700)
	r.Agent.Harness, r.Workspace = "codex", filepath.Join(w2.Root, "runs", "r1", "workspace")
	if _, err := w2.Execute(context.Background(), r); err == nil || !strings.Contains(err.Error(), "stop") {
		t.Fatal(err)
	}
}

func TestWindowsGateReceivesMaskedTestEnv(t *testing.T) {
	w, _, _ := fakeVM(t, func(s Share, out io.Writer) error {
		if b, _ := os.ReadFile(filepath.Join(s.Root, "testenv.txt")); string(b) != "ERP_SENHA="+envSecret+"\r\n" {
			return errors.New("test environment not delivered")
		}
		io.WriteString(out, "conectando com "+envSecret+"\n")
		return nil
	})
	gates := filepath.Join(w.Root, "runs", "r1", "gates")
	os.MkdirAll(gates, 0700)
	live := &Recent{}
	ctx := WithTestEnv(context.Background(), TestEnv{"ERP_SENHA": envSecret})
	res, err := w.Check(ctx, windowsDemand(), gates, core.Check{Name: "ui", Command: "x", TimeoutSeconds: 60}, live)
	if err != nil || strings.Contains(res.Output, envSecret) || strings.Contains(strings.Join(live.Lines(), "\n"), envSecret) || !strings.Contains(res.Output, "[REDACTED]") {
		t.Fatal(res.Output, live.Lines(), err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(gates)); len(entries) != 1 {
		t.Fatal("control directory with the test environment survived the gate", entries)
	}
	// The VM job loads the file whole-line into its own environment, before the work starts.
	for _, script := range [][]byte{executeScript, checkScript} {
		s := string(script)
		load := strings.Index(s, `if exist %S%\testenv.txt for /f "usebackq delims=" %%L in ("%S%\testenv.txt") do set "%%L"`)
		if load < 0 || load > strings.Index(s, `cd /d C:\w\workspace`) {
			t.Fatal(s)
		}
		// The product's setup runs with the variables loaded and before the work; its failure
		// ends the job.
		setup := strings.Index(s, `if exist %S%\setup.cmd (call %S%\setup.cmd || (echo Falha no comando de preparo da VM do produto. & exit /b 93))`)
		if setup < load || setup > strings.Index(s, "set RC=%ERRORLEVEL%") {
			t.Fatal(s)
		}
	}
}

// fakeDocker puts a docker command first on PATH that records its arguments and the value
// of ERP_SENHA in its environment, one JSON line per call, and succeeds.
func fakeDocker(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls.jsonl")
	script := `require('fs').appendFileSync(process.env.FAKE_DOCKER_CALLS, JSON.stringify({args: process.argv.slice(2), env: process.env.ERP_SENHA || ''}) + '\n');`
	os.WriteFile(filepath.Join(dir, "docker.js"), []byte(script), 0600)
	if runtime.GOOS == "windows" {
		os.WriteFile(filepath.Join(dir, "docker.cmd"), []byte("@\""+node+"\" \"%~dp0docker.js\" %*\r\n"), 0700)
	} else {
		os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nexec node \"$(dirname \"$0\")/docker.js\" \"$@\"\n"), 0700)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_DOCKER_CALLS", calls)
	t.Setenv("ERP_SENHA", "")
	return calls
}

func TestDockerGatePassesTestEnvByNameOnly(t *testing.T) {
	calls := fakeDocker(t)
	d := &Docker{Root: t.TempDir(), Instance: "test"}
	workspace := filepath.Join(d.Root, "runs", "r1", "gates")
	os.MkdirAll(workspace, 0700)
	ctx := WithTestEnv(context.Background(), TestEnv{"ERP_SENHA": envSecret})
	if _, err := d.Check(ctx, core.Demand{Product: core.Product{RunnerImage: "img"}}, workspace, core.Check{Name: "t", Command: "true", TimeoutSeconds: 60}, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(calls)
	var create struct {
		Args []string `json:"args"`
		Env  string   `json:"env"`
	}
	json.Unmarshal([]byte(strings.Split(string(b), "\n")[0]), &create)
	joined := strings.Join(create.Args, " ")
	if len(create.Args) == 0 || create.Args[0] != "create" || !strings.Contains(joined, "--env ERP_SENHA ") {
		t.Fatal(string(b))
	}
	if strings.Contains(joined, envSecret) || create.Env != envSecret {
		t.Fatalf("value must reach docker by environment only: %s", b)
	}
}

// The VM job's loading line, run by the real cmd on Windows: values with characters that
// cmd treats specially arrive intact.
func TestGuestScriptLoadsTestEnvVerbatim(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("cmd only")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	env := TestEnv{"A_PCT": "50%PATH%x", "B_META": `a&b|c<d>e^f"g!h`, "C_EQ": "=começa=com=igual", "D_SPACE": " espaço ", "E_SEMI": ";x"}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "testenv.txt"), env.guestFile(), 0600)
	var load string
	for _, line := range strings.Split(string(executeScript), "\r\n") {
		if strings.Contains(line, "testenv.txt") {
			load = line
		}
	}
	script := "@echo off\r\nchcp 65001 >nul\r\nset S=" + dir + "\r\n" + load + "\r\n\"" + node + "\" -e \"const o={};for(const k of ['A_PCT','B_META','C_EQ','D_SPACE','E_SEMI'])o[k]=process.env[k];console.log(JSON.stringify(o))\"\r\n"
	os.WriteFile(filepath.Join(dir, "job.cmd"), []byte(script), 0600)
	out, err := exec.Command("cmd", "/c", filepath.Join(dir, "job.cmd")).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	var got map[string]string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err, string(out))
	}
	for k, v := range env {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q", k, got[k], v)
		}
	}
}
