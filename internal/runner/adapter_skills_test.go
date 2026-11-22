package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skillInput is a stage input with the repository skills prepared for Claude Code.
func skillInput(t *testing.T, harness string, skills bool) string {
	t.Helper()
	in := t.TempDir()
	mode := map[string]string{"claude": "claude_oauth", "codex": "codex_auth_json"}[harness]
	files := map[string]string{
		"request.json": fmt.Sprintf(`{"harness":%q,"model":"","auth_mode":%q,"stage":"testing"}`, harness, mode),
		"schema.json":  ReportSchema,
		"prompt.txt":   "Teste o pedido.",
		"mcp.json":     `{"mcpServers":{}}`,
	}
	if skills {
		files[filepath.Join(claudeSkillsDir, "teste-de-tela", "SKILL.md")] = "---\nname: teste-de-tela\ndescription: \"x\"\n---\n# Roteiro\n"
		files[filepath.Join(claudeSkillsDir, "teste-de-tela", "roteiro.md")] = "passos"
	}
	for name, body := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(in, name)), 0700)
		if err := os.WriteFile(filepath.Join(in, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return in
}

func allowedTools(args []string) string {
	for i, a := range args {
		if a == "--allowedTools" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func TestAdapterOffersRepositorySkillsToClaudeCode(t *testing.T) {
	config := filepath.Join(t.TempDir(), "claude")
	run := runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_INPUT="+skillInput(t, "claude", true), "PRAXIS_CLAUDE_CONFIG_DIR="+config)
	if run.code != 0 {
		t.Fatalf("exit %d\n%s", run.code, run.stderr)
	}
	if b, err := os.ReadFile(filepath.Join(config, "skills", "teste-de-tela", "roteiro.md")); err != nil || string(b) != "passos" {
		t.Fatal("skill not installed under CLAUDE_CONFIG_DIR/skills", err)
	}
	if tools := allowedTools(run.args); !strings.HasSuffix(tools, ",Skill") {
		t.Fatal(tools)
	}

	// Without repository skills nothing is copied and the tool list does not change.
	empty := filepath.Join(t.TempDir(), "claude")
	run = runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_INPUT="+skillInput(t, "claude", false), "PRAXIS_CLAUDE_CONFIG_DIR="+empty)
	if tools := allowedTools(run.args); run.code != 0 || strings.Contains(tools, "Skill") {
		t.Fatal(run.code, tools)
	}
	if _, err := os.Stat(filepath.Join(empty, "skills")); !os.IsNotExist(err) {
		t.Fatal("skills folder created without skills")
	}
}
