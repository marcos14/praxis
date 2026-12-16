package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// subagentEvents is the activity of an adapter run in a compact form that shows which
// subagent did each action and how many were running: "kind/state/op/name title [subagent] (N)".
func (a adapterRun) subagentEvents(t *testing.T) ([]string, []Activity) {
	t.Helper()
	a.activity(t)
	list, err := ReadActivity(filepath.Join(a.root, "run", "activity.jsonl"), 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range list {
		line := strings.Join([]string{e.Kind, e.State, e.Op, e.Name}, "/") + " " + e.Title
		if e.Subagent != "" {
			line += " [" + e.SubagentTitle + "]"
		}
		if e.Subagents > 0 {
			line += fmt.Sprintf(" (%d)", e.Subagents)
		}
		out = append(out, line)
	}
	return out, list
}

// Subagents of Claude Code: the Agent tool and the parent_tool_use_id of the subagents'
// messages (claude -p stream-json, docs "Follow subagent messages"). Each subagent action is
// tagged with the phase that started it, and the delegation stays open until its result.
func TestAdapterClaudeSubagentActivity(t *testing.T) {
	envFile := filepath.Join(t.TempDir(), "env.json")
	run := runAdapter(t, "claude", "claude-subagents.jsonl", "PRAXIS_FAKE_ENV="+envFile)
	if run.code != 0 {
		t.Fatalf("exit %d\n%s\n%s", run.code, run.stdout, run.stderr)
	}
	// Foreground subagents (a print run drops a background one after 10 idle minutes), no
	// forks of this conversation, no nesting, and their text in the stream.
	if env := mustRead(t, envFile); env != `{"CLAUDE_CODE_DISABLE_BACKGROUND_TASKS":"1","CLAUDE_CODE_EFFORT_LEVEL":"high","CLAUDE_CODE_FORK_SUBAGENT":"0","CLAUDE_CODE_FORWARD_SUBAGENT_TEXT":"1","CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH":"1"}` {
		t.Fatal(env)
	}
	// The Agent tool is allowed in dontAsk mode next to the tools the subagents need.
	if i := slices.Index(run.args, "--allowedTools"); i < 0 || !strings.Contains(run.args[i+1], ",Agent") || !strings.Contains(run.args[i+1], "Read,Edit,Write,Bash") || !slices.Contains(run.args, "dontAsk") {
		t.Fatal("claude flags:", run.args)
	}
	events, list := run.subagentEvents(t)
	expectEvents(t, events, []string{
		"info/// Sessão Claude Code iniciada · claude-opus-5-5",
		"text/// O plano tem duas fases independentes; vou delegar cada uma a um subagente.",
		"tool/started//Agent Fase 1 - Dados (1)",
		"tool/started//Agent Fase 2 - Tela (2)",
		"text/// Vou ler o modelo atual. [Fase 1 - Dados] (2)",
		"file/started/read/ src/Livros.Model.pas [Fase 1 - Dados] (2)",
		"file/started/write/ src/Livros.View.pas [Fase 2 - Tela] (2)",
		"file/done/read/ src/Livros.Model.pas [Fase 1 - Dados] (2)",
		"file/done/write/ src/Livros.View.pas [Fase 2 - Tela] (2)",
		"command/started// go test ./... [Fase 1 - Dados] (2)",
		"command/failed// go test ./... [Fase 1 - Dados] (2)",
		"tool/done//Agent Fase 2 - Tela (1)",
		"file/started/edit/ src/Livros.Model.pas [Fase 1 - Dados] (1)",
		"file/done/edit/ src/Livros.Model.pas [Fase 1 - Dados] (1)",
		"tool/done//Agent Fase 1 - Dados",
		"command/started// go test ./...",
		"command/done// go test ./...",
		"result//passed/ Duas fases integradas e testadas.",
	}, run.stdout)
	// The delegation shows the phase prompt while it runs and the subagent's report at the end;
	// the subagent's actions point to the delegation by its ref.
	if list[2].Ref != "toolu_A1" || !strings.Contains(list[2].Detail, "crie a tabela de livros") || list[5].Subagent != "toolu_A1" || list[6].Subagent != "toolu_A2" {
		t.Fatalf("%+v\n%+v\n%+v", list[2], list[5], list[6])
	}
	if !strings.Contains(list[11].Detail, "Fase 2 concluída") || list[11].Ref != "toolu_A2" || list[11].Subagent != "" {
		t.Fatalf("%+v", list[11])
	}
	if list[10].Detail != "--- FAIL: TestLivro\nFAIL\tlivros\t0.1s" {
		t.Fatalf("%+v", list[10])
	}
	report := mustRead(t, filepath.Join(run.out, "report.json"))
	if !strings.Contains(report, "Duas fases integradas e testadas.") {
		t.Fatal(report)
	}
}

func writeFixture(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

// Claude Code before 2.1.63 named the tool Task: it is the same delegation.
func TestAdapterClaudeLegacyTaskTool(t *testing.T) {
	dir := t.TempDir()
	fixture := filepath.Join(dir, "task.jsonl")
	writeFixture(t, fixture, `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_T","name":"Task","input":{"description":"Fase única","prompt":"faça"}}]},"parent_tool_use_id":null}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_U","name":"Bash","input":{"command":"ls"}}]},"parent_tool_use_id":"toolu_T"}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_U","content":"a"}]},"parent_tool_use_id":"toolu_T"}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_T","content":"pronto"}]},"parent_tool_use_id":null}
{"type":"result","subtype":"success","is_error":false,"structured_output":{"verdict":"passed","summary":"ok"}}
`)
	run := runAdapter(t, "claude", "claude-stream.jsonl", "PRAXIS_FAKE_FIXTURE="+fixture)
	events, _ := run.subagentEvents(t)
	expectEvents(t, events, []string{
		"tool/started//Agent Fase única (1)",
		"command/started// ls [Fase única] (1)",
		"command/done// ls [Fase única] (1)",
		"tool/done//Agent Fase única",
		"result//passed/ ok",
	}, run.stdout)
}

// Subagents of Codex: exec --json shows only the collaboration calls of the stage agent
// (collab_tool_call items, codex-rs/exec/src/exec_events.rs): spawn_agent opens a delegation
// named by the first line of its prompt, and the state that wait or close_agent reports ends it.
func TestAdapterCodexSubagentActivity(t *testing.T) {
	run := runAdapter(t, "codex", "codex-subagents.jsonl")
	if run.code != 0 {
		t.Fatalf("exit %d\n%s\n%s", run.code, run.stdout, run.stderr)
	}
	if !slices.Contains(run.args, "features.multi_agent=true") {
		t.Fatal("codex flags:", run.args)
	}
	events, list := run.subagentEvents(t)
	expectEvents(t, events, []string{
		"info/// Sessão Codex iniciada",
		"text/// O plano tem duas fases; vou delegar cada uma a um subagente.",
		"tool/started//Agent Fase 1 - Dados (1)",
		"tool/started//Agent subagente (2)",
		"tool/started//Agent Fase 2 - Tela: formulário de cadastro em src/Livros.View.pas. (2)",
		"info/// nova instrução: Use o mesmo padrão de nomes da fase 1. [Fase 2 - Tela: formulário de cadastro em src/Livros.View.pas.] (2)",
		"tool/done//Agent Fase 1 - Dados (1)",
		"tool/failed//Agent Fase 2 - Tela: formulário de cadastro em src/Livros.View.pas.",
		"command/started// go test ./...",
		"command/done// go test ./...",
		"result//passed/ Compilou e os testes passaram.",
	}, run.stdout)
	if list[6].Ref != "item_1" || list[6].Detail != "Fase 1 concluída: tabela e teste criados; go test ./... passou." || list[7].Ref != "item_2" || list[7].Detail != "Não encontrei src/Livros.View.pas." {
		t.Fatalf("%+v\n%+v", list[6], list[7])
	}
}

// The subagent fields are stored like the others: redacted, one line, limited; the count is
// never negative.
func TestStreamKeepsSubagentFields(t *testing.T) {
	root := t.TempDir()
	s, err := newRunStream(root, []string{"segredo-do-teste"})
	if err != nil {
		t.Fatal(err)
	}
	s.Write([]byte(ActivityPrefix + `{"kind":"command","title":"ls","subagent":"toolu_1","subagent_title":"Fase 1\n com segredo-do-teste","subagents":2}` + "\n"))
	s.Write([]byte(ActivityPrefix + `{"kind":"info","title":"x","subagents":-3}` + "\n"))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	list, _ := ReadActivity(filepath.Join(root, "activity.jsonl"), 0, 10)
	if len(list) != 2 || list[0].Subagent != "toolu_1" || list[0].SubagentTitle != "Fase 1 com [REDACTED]" || list[0].Subagents != 2 || list[1].Subagents != 0 {
		t.Fatalf("%+v", list)
	}
	if raw := mustRead(t, filepath.Join(root, "activity.jsonl")); strings.Contains(raw, "segredo") || strings.Count(raw, `"subagents"`) != 1 {
		t.Fatal(raw)
	}
}
