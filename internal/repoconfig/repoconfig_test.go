package repoconfig

import (
	"context"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/gitops"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repo creates a Git repository with the example folder (testdata/exemplo) committed and
// returns its directory and commit.
func repo(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "--initial-branch=main")
	src := filepath.Join("testdata", "exemplo")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		os.MkdirAll(filepath.Join(dir, filepath.Dir(rel)), 0700)
		return os.WriteFile(filepath.Join(dir, rel), b, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("produto\n"), 0600)
	return dir, commit(t, dir, "exemplo")
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitops.Run(context.Background(), dir, "", "", nil, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func commit(t *testing.T, dir, message string) string {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "--allow-empty", "-m", message)
	return git(t, dir, "rev-parse", "HEAD")
}

func TestReadsTheExampleFolderFromACommit(t *testing.T) {
	dir, sha := repo(t)
	// The workspace is never read: a change that is not committed does not count.
	os.WriteFile(filepath.Join(dir, core.ConfigDir, InstructionsFile), []byte("NÃO COMMITADO"), 0600)
	c, err := Read(context.Background(), dir, sha, true)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Found || !c.Target || c.Commit != sha || len(c.Warnings) != 0 {
		t.Fatalf("%+v", c)
	}
	if !strings.HasPrefix(c.Instructions, "# Instruções do produto Exemplo") || strings.Contains(c.Instructions, "NÃO COMMITADO") {
		t.Fatal(c.Instructions)
	}
	if len(c.Files) != 6 {
		t.Fatal(len(c.Files), c.Files)
	}
	if len(c.Skills) != 2 || c.Skills[0].Name != "consulta-banco" || c.Skills[1].Name != "teste-de-tela" {
		t.Fatalf("%+v", c.Skills)
	}
	// Folded description and quoted/plain values from the frontmatter.
	if c.Skills[0].Description != "Como consultar o banco de testes do Exemplo para conferir o resultado de uma operação feita pela tela." {
		t.Fatalf("%q", c.Skills[0].Description)
	}
	if !strings.HasPrefix(c.Skills[1].Description, "Roteiro para testar uma tela") || !strings.HasPrefix(c.Skills[1].Body, "\n# Teste de tela") && !strings.HasPrefix(c.Skills[1].Body, "# Teste de tela") {
		t.Fatalf("%q %q", c.Skills[1].Description, c.Skills[1].Body)
	}
	want := []EnvVar{{"EXEMPLO_BANCO_SERVIDOR", "Servidor do banco de testes (host:porta)."}, {"EXEMPLO_BANCO_USUARIO", "Usuário e senha do banco de testes."}, {"EXEMPLO_BANCO_SENHA", ""}}
	if len(c.Env) != 3 || c.Env[0] != want[0] || c.Env[1] != want[1] || c.Env[2] != want[2] {
		t.Fatalf("%+v", c.Env)
	}
	g := c.Guidance()
	if g.Commit != sha || !g.Target || !g.Found || g.Files != 6 || strings.Join(g.Skills, ",") != "consulta-banco,teste-de-tela" {
		t.Fatalf("%+v", g)
	}
}

func TestNativeSkillKeepsOnlyNameAndDescription(t *testing.T) {
	s := Skill{Name: "x", Description: `diz "oi": e sai`, Body: "# Corpo\n"}
	got := string(NativeSkill(s))
	if got != "---\nname: x\ndescription: \"diz \\\"oi\\\": e sai\"\n---\n# Corpo\n" {
		t.Fatalf("%q", got)
	}
	meta, body := frontmatter("---\nname: x\nallowed-tools: Bash(*)\nhooks: {}\ndescription: 'é ''isso'''\n---\ncorpo")
	if meta["description"] != "é 'isso'" || body != "corpo" {
		t.Fatalf("%q %q", meta, body)
	}
}

func TestMissingFolderAndSource(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--initial-branch=main")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("x"), 0600)
	// A folder whose name only starts like the configuration folder is not it.
	os.MkdirAll(filepath.Join(dir, core.EvidenceDir), 0700)
	os.WriteFile(filepath.Join(dir, core.EvidenceDir, "a.txt"), []byte("x"), 0600)
	sha := commit(t, dir, "sem pasta")
	c, err := Read(context.Background(), dir, sha, false)
	if err != nil || c.Found || len(c.Files) != 0 || c.Instructions != "" {
		t.Fatalf("%+v %v", c, err)
	}
	if c, err = Read(context.Background(), dir, "", true); err != nil || c.Found {
		t.Fatal("empty commit", c, err)
	}
	d := core.Demand{CandidateSHA: "cand", TargetSHA: "dest"}
	for stage, want := range map[core.Stage]string{core.Analysis: "cand", core.Development: "cand", core.Testing: "dest", core.Review: "dest"} {
		if sha, target := Source(d, stage); sha != want || target != (want == "dest") {
			t.Fatal(stage, sha, target)
		}
	}
}

func TestLimitsLinksAndBinaryInstructions(t *testing.T) {
	dir, _ := repo(t)
	cfg := filepath.Join(dir, core.ConfigDir)
	os.WriteFile(filepath.Join(cfg, "grande.txt"), make([]byte, MaxFileSize+1), 0600)
	os.WriteFile(filepath.Join(cfg, InstructionsFile), []byte("binário\x00"), 0600)
	os.MkdirAll(filepath.Join(cfg, SkillsDir, "Nome_Invalido"), 0700)
	os.WriteFile(filepath.Join(cfg, SkillsDir, "Nome_Invalido", SkillFile), []byte("---\ndescription: x\n---\n"), 0600)
	commit(t, dir, "limites")
	// A versioned link, which the snapshot refuses, is skipped here with a warning.
	link, _ := gitops.Run(context.Background(), dir, "", "", []byte("instrucoes.md"), "hash-object", "-w", "--stdin")
	git(t, dir, "update-index", "--add", "--cacheinfo", "120000,"+strings.TrimSpace(string(link))+","+core.ConfigDir+"/link.md")
	git(t, dir, "commit", "-m", "link")
	sha := git(t, dir, "rev-parse", "HEAD")
	c, err := Read(context.Background(), dir, sha, false)
	if err != nil {
		t.Fatal(err)
	}
	// The six example files and the invalid skill's SKILL.md; the big file and the link are out.
	if len(c.Files) != 7 || len(c.Skills) != 2 || c.Instructions != "" {
		t.Fatal(len(c.Files), c.Skills, c.Instructions)
	}
	warnings := strings.Join(c.Warnings, "\n")
	for _, want := range []string{"grande.txt: excede 256 KB", "link.md: links não são lidos", "instrucoes.md: não é texto UTF-8", "Nome_Invalido/SKILL.md: nome de skill inválido"} {
		if !strings.Contains(warnings, want) {
			t.Fatal("missing warning", want, warnings)
		}
	}
	// Past the number of files, the rest of the folder is left out, never the stage.
	for i := range MaxFiles {
		os.WriteFile(filepath.Join(cfg, fmt.Sprintf("muitos-%03d.txt", i)), []byte("x"), 0600)
	}
	if c, err = Read(context.Background(), dir, commit(t, dir, "muitos"), false); err != nil || len(c.Files) != MaxFiles || !strings.Contains(strings.Join(c.Warnings, "\n"), "passa de 200 arquivos") {
		t.Fatal(len(c.Files), err)
	}
}
