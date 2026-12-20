package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The conversation of a role goes on in the next stage of the role (decision 89): with
// session_mode=continue the adapter resumes the conversation of the folder with the prompt of
// return, and says so in praxis-session.json.
func TestAdapterContinuesTheConversationOfTheRole(t *testing.T) {
	for _, harness := range []string{"claude", "codex"} {
		t.Run(harness, func(t *testing.T) {
			root := t.TempDir()
			session, calls := filepath.Join(root, "session"), filepath.Join(root, "calls.jsonl")
			fixture := map[string]string{"claude": "claude-stream.jsonl", "codex": "codex-exec.jsonl"}[harness]
			first := runAdapterIn(t, root, false, harness, fixture, "PRAXIS_SESSION="+session, "PRAXIS_FAKE_CALLS="+calls)
			if first.code != 0 {
				t.Fatal(first.code, first.stderr)
			}
			if info := sessionInfoOf(t, first); info.Mode != "new" || info.HarnessID == "" || info.Fallback != "" {
				t.Fatalf("%+v", info)
			}
			id := strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id")))
			os.WriteFile(filepath.Join(root, "input", "prompt-full.txt"), []byte("Prompt completo."), 0600)
			again := runAdapterIn(t, root, false, harness, fixture, "PRAXIS_SESSION="+session, "PRAXIS_FAKE_CALLS="+calls, "@session_mode=continue")
			if again.code != 0 {
				t.Fatal(again.code, again.stderr)
			}
			args := strings.Join(again.args, " ")
			if harness == "claude" && !strings.Contains(args, "--resume "+id) || harness == "codex" && !strings.HasPrefix(args, "exec resume") {
				t.Fatal(args)
			}
			info := sessionInfoOf(t, again)
			if info.Mode != "resumed" || info.Fallback != "" || info.HarnessID != id[:8] || !info.Worked {
				t.Fatalf("%+v", info)
			}
			// The conversation of the first entry is the one that went on.
			if conv := conversationLines(t, session, harness); len(conv) != 2 || !strings.Contains(conv[1], `"resuming":true`) {
				t.Fatal(conv)
			}
			// One call: the prompt of return, not the whole prompt.
			if lines := strings.Split(strings.TrimSpace(mustRead(t, calls)), "\n"); len(lines) != 2 || !strings.Contains(lines[1], "Teste o pedido.") {
				t.Fatal(lines)
			}
			events, _ := again.activity(t)
			if len(events) == 0 || !strings.Contains(events[0], "reaberta") {
				t.Fatal(events)
			}
		})
	}
}

// A conversation that cannot be resumed before any work is set aside and a new one is tried with
// the whole prompt. When the new one works, the old one is gone and the run says "lost".
func TestAdapterStartsAnotherConversationWhenTheRoleOneIsLost(t *testing.T) {
	for _, harness := range []string{"claude", "codex"} {
		t.Run(harness, func(t *testing.T) {
			root := t.TempDir()
			session, calls := filepath.Join(root, "session"), filepath.Join(root, "calls.jsonl")
			fixture := map[string]string{"claude": "claude-stream.jsonl", "codex": "codex-exec.jsonl"}[harness]
			if first := runAdapterIn(t, root, false, harness, fixture, "PRAXIS_SESSION="+session); first.code != 0 {
				t.Fatal(first.code, first.stderr)
			}
			old := strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id")))
			os.WriteFile(filepath.Join(root, "input", "prompt-full.txt"), []byte("Prompt completo."), 0600)
			run := runAdapterIn(t, root, false, harness, fixture, "PRAXIS_SESSION="+session, "PRAXIS_FAKE_CALLS="+calls, "@session_mode=continue", "PRAXIS_FAKE_RESUME_EXIT=1")
			if run.code != 0 {
				t.Fatal(run.code, run.stderr)
			}
			info := sessionInfoOf(t, run)
			if info.Mode != "new" || info.Fallback != "lost" || !info.Worked {
				t.Fatalf("%+v", info)
			}
			lines := strings.Split(strings.TrimSpace(mustRead(t, calls)), "\n")
			if len(lines) != 2 || !strings.Contains(lines[0], "Teste o pedido.") || !strings.Contains(lines[1], "Prompt completo.") {
				t.Fatal(lines)
			}
			if _, err := os.Stat(filepath.Join(session, ".anterior")); !os.IsNotExist(err) {
				t.Fatal("the old conversation stayed aside")
			}
			if harness == "claude" {
				if id := strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id"))); id == old || len(id) != 36 {
					t.Fatal("the new conversation kept the old id")
				}
			}
			// Only the new conversation is in the folder.
			if conv := conversationLines(t, session, harness); len(conv) != 1 || !strings.Contains(conv[0], `"resuming":false`) {
				t.Fatal(conv)
			}
			if _, err := os.Stat(filepath.Join(run.out, "report.json")); err != nil {
				t.Fatal("no report from the new conversation")
			}
		})
	}
}

// When the new conversation does no work either, the cause was not the conversation (a refused
// account): the old one comes back untouched and the run ends with the error of the resumption.
func TestAdapterRestoresTheConversationWhenTheNewOneAlsoFails(t *testing.T) {
	for _, harness := range []string{"claude", "codex"} {
		t.Run(harness, func(t *testing.T) {
			root := t.TempDir()
			session := filepath.Join(root, "session")
			fixture := map[string]string{"claude": "claude-stream.jsonl", "codex": "codex-exec.jsonl"}[harness]
			if first := runAdapterIn(t, root, false, harness, fixture, "PRAXIS_SESSION="+session); first.code != 0 {
				t.Fatal(first.code, first.stderr)
			}
			old := strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id")))
			before := conversationLines(t, session, harness)
			os.WriteFile(filepath.Join(root, "input", "prompt-full.txt"), []byte("Prompt completo."), 0600)
			run := runAdapterIn(t, root, false, harness, fixture, "PRAXIS_SESSION="+session, "@session_mode=continue", "PRAXIS_FAKE_RESUME_EXIT=7", "PRAXIS_FAKE_NEW_EXIT=1")
			if run.code != 7 || !strings.Contains(run.stderr, "No conversation found to resume") {
				t.Fatal(run.code, run.stderr)
			}
			// The stderr the controller classifies ends with the error of the resumption.
			if tail := run.stderr[strings.LastIndex(run.stderr, "account refused"):]; !strings.Contains(tail, "No conversation found to resume") {
				t.Fatal(run.stderr)
			}
			if id := strings.TrimSpace(mustRead(t, filepath.Join(session, "session-id"))); id != old {
				t.Fatal("the old conversation did not come back:", id)
			}
			if after := conversationLines(t, session, harness); strings.Join(after, "\n") != strings.Join(before, "\n") {
				t.Fatal(after)
			}
			if _, err := os.Stat(filepath.Join(session, ".anterior")); !os.IsNotExist(err) {
				t.Fatal("the aside folder stayed")
			}
			if info := sessionInfoOf(t, run); info.Mode != "resumed" || info.Fallback != "" || info.HarnessID != old[:8] || info.Worked {
				t.Fatalf("%+v", info)
			}
			events, _ := run.activity(t)
			if all := strings.Join(events, "\n"); !strings.Contains(all, "vale o erro da retomada") || !strings.Contains(all, "terminou com código 7") {
				t.Fatal(all)
			}
		})
	}
}

// A resumption that fails after the agent worked is not retried: the work of the conversation is
// the controller's to judge (a refusal, a timeout), as in any stage.
func TestAdapterDoesNotRetryAResumptionThatWorked(t *testing.T) {
	root := t.TempDir()
	session, calls := filepath.Join(root, "session"), filepath.Join(root, "calls.jsonl")
	if first := runAdapterIn(t, root, false, "claude", "claude-stream.jsonl", "PRAXIS_SESSION="+session); first.code != 0 {
		t.Fatal(first.code, first.stderr)
	}
	os.WriteFile(filepath.Join(root, "input", "prompt-full.txt"), []byte("Prompt completo."), 0600)
	run := runAdapterIn(t, root, false, "claude", "claude-stream.jsonl", "PRAXIS_SESSION="+session, "PRAXIS_FAKE_CALLS="+calls, "@session_mode=continue", "PRAXIS_FAKE_EXIT=1")
	if run.code != 1 {
		t.Fatal(run.code)
	}
	if lines := strings.Split(strings.TrimSpace(mustRead(t, calls)), "\n"); len(lines) != 1 {
		t.Fatal(lines)
	}
}

func sessionInfoOf(t *testing.T, run adapterRun) SessionInfo {
	t.Helper()
	var info SessionInfo
	if err := json.Unmarshal([]byte(mustRead(t, filepath.Join(run.out, sessionInfoFile))), &info); err != nil {
		t.Fatal(err)
	}
	return info
}

func conversationLines(t *testing.T, session, harness string) []string {
	t.Helper()
	home := map[string]string{"claude": "claude", "codex": "codex"}[harness]
	b, err := os.ReadFile(filepath.Join(session, home, "fake-conversation.jsonl"))
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}
