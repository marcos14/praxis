package runner

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The deep triage of a card (decision 114) in a real Windows VM, with the fake harness in the guest
// (no account is used). It runs as the engine runs it: a run of the stage triage, without the bench,
// with the test environment and the internet. The schema of the dossier reaches the harness whole,
// with the web tools; the adapter reports by name the variable whose value went out in a search,
// and the value is in no log; the report and what the harness informed come back; the session is
// reopened in the same VM for a correction; and the VM is given back at the end.
//
//	PRAXIS_WINVM_TEST=1 PRAXIS_VM_IMAGES_DIR=/srv/praxis/imagens PRAXIS_VM_TEST_IMAGE=<imagem com agente de sessão>
//	go test -v ./internal/runner -run TestWindowsVMDeepTriage -count=1 -timeout 40m
func TestWindowsVMDeepTriage(t *testing.T) {
	w, root := benchVM(t)
	d, repo := benchRepo(t, 3)
	defer w.Release(d.ID)
	const name, secret = "FIXTURE_SEGREDO", "valor-de-teste-12345"

	// What the harness of the guest answers: one search that carries the value, then the report.
	answers := []core.DossierAnswer{}
	for _, topic := range core.DossierTopics {
		answers = append(answers, core.DossierAnswer{Topic: topic, Text: "Resposta de " + topic + ".", Gap: "Fonte do teste.", Sources: []core.DossierSource{}})
	}
	report := map[string]any{"verdict": "passed", "summary": "Parecer da triagem do teste.", "findings": []string{}, "triage": core.TriageReport{
		Alternative: core.Alternative{Exists: core.AlternativeNo}, Grades: []core.AgentGrade{}, Impacted: []core.Impacted{},
		Dossier: &core.Dossier{Answers: answers, Proposal: core.DossierProposal{Discarded: []core.DiscardedOption{}}, Requirements: []string{}, AcceptanceCriteria: []string{}, Routines: []string{}, Risks: []string{},
			Classification: core.DossierClass{Action: core.ClassCancel, Reason: "Teste."}, Nature: core.DossierNature{Kind: core.NatureImprove, Reason: "Teste."},
			Effort: core.DossierEffort{Text: "Sem referência.", References: []string{}}, Questions: []core.ClientQuestion{}, Gaps: []core.DossierGap{}}}}
	session := "5f0c2b1e-0000-4000-8000-0000000000d1"
	lines := []any{
		map[string]any{"type": "system", "subtype": "init", "cwd": "{{WORK}}", "session_id": session, "tools": []string{"Read", "WebSearch", "WebFetch", "StructuredOutput"}, "mcp_servers": []string{}, "model": "modelo-do-teste", "permissionMode": "dontAsk"},
		map[string]any{"type": "assistant", "parent_tool_use_id": nil, "session_id": session, "message": map[string]any{"id": "msg_01", "type": "message", "role": "assistant", "model": "modelo-do-teste", "stop_reason": nil,
			"content": []any{map[string]any{"type": "tool_use", "id": "toolu_01", "name": "WebSearch", "input": map[string]any{"query": "norma " + secret}}}, "usage": map[string]any{"input_tokens": 3, "output_tokens": 9}}},
		map[string]any{"type": "user", "parent_tool_use_id": nil, "session_id": session, "message": map[string]any{"role": "user", "content": []any{map[string]any{"tool_use_id": "toolu_01", "type": "tool_result", "content": "nada"}}}},
		map[string]any{"type": "result", "subtype": "success", "is_error": false, "duration_ms": 1200, "duration_api_ms": 900, "num_turns": 7, "result": `{"verdict":"passed"}`, "stop_reason": "tool_use", "session_id": session,
			"total_cost_usd": 1.25, "usage": map[string]any{"input_tokens": 3, "output_tokens": 9}, "permission_denials": []string{}, "structured_output": report},
	}
	fixture := ""
	for _, l := range lines {
		fixture += core.JSON(l) + "\n"
	}
	if err := os.WriteFile(filepath.Join(repo, "ferramentas", "funda.jsonl"), []byte(fixture), 0644); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("add", "-A")
	git("commit", "-qm", "fixture of the deep triage")
	d.BaseSHA = git("rev-parse", "HEAD")
	d.CandidateSHA = d.BaseSHA
	d.Product.SetupCommand = "set \"PATH=C:\\w\\workspace\\ferramentas;%PATH%\"\r\nset \"PRAXIS_FAKE_FIXTURE=C:\\w\\workspace\\ferramentas\\funda.jsonl\"\r\nset \"PRAXIS_FAKE_ARGS=C:\\w\\out\\args.json\"\r\nset \"PRAXIS_FAKE_CALLS=C:\\w\\out\\calls.jsonl\"\r\nexit /b 0"

	ctx := WithTestEnv(context.Background(), TestEnv{name: secret})
	r := Request{DeepTriage: true, WebSearch: true, Demand: d, Run: core.Run{ID: "funda", Stage: core.Triage, TriageMode: core.TriageDeep}, Agent: core.Agent{Harness: "claude", AuthMode: "api_key"}, Credential: "sk-fixture-not-a-key",
		Workspace: benchSnapshot(t, w, d, filepath.Join(root, "runs", "funda", "workspace")), Prompt: "Triagem funda do teste."}
	logs := func() string {
		log, _ := os.ReadFile(filepath.Join(root, "runs", "funda", "run.log"))
		activity, _ := os.ReadFile(filepath.Join(root, "runs", "funda", "activity.jsonl"))
		return string(log) + string(activity)
	}
	start := time.Now()
	res, err := w.Execute(ctx, r)
	t.Logf("triagem (%s): %v\n%s", time.Since(start).Round(time.Second), err, logs())
	if err != nil {
		t.Fatal("the deep triage did not deliver its report in the VM: ", err)
	}
	if res.Report.Triage == nil || res.Report.Triage.Dossier == nil || len(res.Report.Triage.Dossier.Answers) != len(core.DossierTopics) {
		t.Fatalf("the dossier did not come back whole: %+v", res.Report.Triage)
	}
	if s := res.Session; s == nil || s.Turns != 7 || s.CostUSD == nil || *s.CostUSD != 1.25 || len(s.WebEnv) != 1 || s.WebEnv[0] != name {
		t.Fatalf("what the harness informed, or the variable seen in the search, did not come back: %+v", res.Session)
	}
	if strings.Contains(logs(), secret) {
		t.Fatal("the value of the test environment is in the log of the run")
	}
	out := filepath.Join(root, "runs", "funda", "output")
	var args []string
	if raw, err := os.ReadFile(filepath.Join(out, "args.json")); err != nil || json.Unmarshal(raw, &args) != nil {
		t.Fatal("the arguments of the harness did not come back in the output folder: ", err)
	}
	arg := func(flag string) string {
		for i := range args {
			if args[i] == flag && i+1 < len(args) {
				return args[i+1]
			}
		}
		return ""
	}
	if arg("--json-schema") != DeepTriageSchema {
		t.Fatalf("the schema of the dossier did not reach the harness whole: %d of %d bytes", len(arg("--json-schema")), len(DeepTriageSchema))
	}
	if tools := arg("--allowedTools"); !strings.Contains(tools, "WebSearch") || !strings.Contains(tools, "WebFetch") {
		t.Fatal("the triage has the internet and the harness did not get the web tools: " + tools)
	}

	// The correction of the report reopens the conversation in the same VM.
	start = time.Now()
	res, err = w.Repair(ctx, r, DeepRepairPrompt("answers current: falta ao menos uma captura de tela", 1))
	t.Logf("correção (%s): %v\n%s", time.Since(start).Round(time.Second), err, logs())
	if err != nil || res.Report.Triage == nil || res.Report.Triage.Dossier == nil {
		t.Fatal("the session of the triage was not reopened in the VM: ", err)
	}
	calls, _ := os.ReadFile(filepath.Join(out, "calls.jsonl"))
	if !strings.Contains(string(calls), "--resume") || !strings.Contains(string(calls), "CORREÇÃO DO PARECER DA TRIAGEM") {
		t.Fatalf("the reopening did not resume the conversation with the refusal: %s", calls)
	}

	// The triage has no next stage: its VM is given back, and none is left.
	w.Release(d.ID)
	waitGone(t, w, 0)
}
