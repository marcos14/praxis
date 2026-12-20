package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

// The conversation kept for the role is masked like the log: the values of the run leave it, and
// every line of JSON stays valid JSON. A line the mask does not change is kept byte for byte.
func TestMaskSessionKeepsTheConversationValid(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "claude", "projects"), 0700)
	conv := filepath.Join(dir, "claude", "projects", "conversa.jsonl")
	lines := []string{
		`{"type":"user","message":{"content":"rode o teste com a senha valor-do-teste-42"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"ok \"aspas\" \\ e valor-do-teste-42 e access_token=abc123def456"}]},"n":12345678901234567890}`,
		`{"type":"assistant","message":{"content":"nada a mascarar"},"usage":{"input_tokens":3}}`,
		`texto que não é JSON com valor-do-teste-42`,
	}
	os.WriteFile(conv, []byte(strings.Join(lines, "\n")+"\n"), 0600)
	os.WriteFile(filepath.Join(dir, "session-id"), []byte("5f0c2b1e-0000-4000-8000-000000000001"), 0600)
	if err := MaskSession(dir, []string{"valor-do-teste-42", "abc"}); err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(mustRead(t, conv), "\n"), "\n")
	// Only exact values: the generic pattern of keys of the log (access_token=...) is not applied to
	// a conversation (TestMaskSessionKeepsWhatTheProviderVerifies).
	if len(got) != 4 || strings.Contains(strings.Join(got, "\n"), "valor-do-teste-42") || got[1] != strings.Replace(lines[1], "valor-do-teste-42", "[REDACTED]", 1) {
		t.Fatal(got)
	}
	for _, line := range got[:3] {
		if !json.Valid([]byte(line)) {
			t.Fatal("invalid JSON after the mask:", line)
		}
	}
	// The unchanged lines are the same bytes.
	if !strings.Contains(got[1], "12345678901234567890") || got[2] != lines[2] {
		t.Fatal(got)
	}
	// The same floor as the log: a value of up to 4 characters is not masked.
	if !strings.Contains(got[1], "ok") {
		t.Fatal(got[1])
	}
	if mustRead(t, filepath.Join(dir, "session-id")) != "5f0c2b1e-0000-4000-8000-000000000001" {
		t.Fatal("the id of the conversation changed")
	}
}

// The conversation keeps what the provider verifies (seen in production: a Codex conversation whose
// encrypted reasoning the mask changed was refused by the server, "encrypted content ... could not
// be verified"). Only exact values are masked, never a generic pattern, and never inside a block the
// provider verifies; every other byte of a line stays.
func TestMaskSessionKeepsWhatTheProviderVerifies(t *testing.T) {
	dir := t.TempDir()
	secret := "valor-exato-do-teste-77"
	// Base64 url-safe with what the generic pattern of keys would take (sk- and 16 characters), and
	// the exact secret, inside the encrypted and signed blocks.
	cipher := "gAAAAABn0Sk-AbCdEfGhIjKlMnOpQr_st-uv" + secret + "WxYz012=="
	// The cause: the mask of the log takes a chance "Sk-" and 16 characters of base64 as a key.
	if security.Redact("gAAAAABn0Sk-AbCdEfGhIjKlMnOpQr_st-uvWxYz012==") == "gAAAAABn0Sk-AbCdEfGhIjKlMnOpQr_st-uvWxYz012==" {
		t.Fatal("the generic pattern no longer matches: the test no longer shows the cause")
	}
	rollout := []string{
		`{"timestamp":"2026-12-20T10:00:00.000Z","type":"session_meta","payload":{"id":"0193","cwd":"/workspace"}}`,
		`{"timestamp":"2026-12-20T10:00:01.000Z","type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"vi ` + secret + `"}],"content":null,"encrypted_content":"` + cipher + `"}}`,
		`{"timestamp":"2026-12-20T10:00:02.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"a senha é ` + secret + ` e a chave sk-abcdefghijklmnopqrstu fica"}]}}`,
		`{"timestamp":"2026-12-20T10:00:03.000Z","type":"compacted","payload":{"message":"resumo","replacement_history":[{"type":"compaction","encrypted_content":"` + cipher + `"}]}}`,
		`{"timestamp":"2026-12-20T10:00:04.000Z","type":"event_msg","payload":{"type":"agent_reasoning","text":"Sk-ABCDEFGHIJKLMNOPQRSTUVWX sem segredo"}}`,
	}
	claude := []string{
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"pensei em ` + secret + `","signature":"EqoBCkYIBxgCKkA` + cipher + `"},{"type":"redacted_thinking","data":"` + cipher + `"},{"type":"text","text":"usei ` + secret + `"}]},"uuid":"u1"}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"saída com ` + secret + ` <tag> & \u00e7"}]}}`,
	}
	write := func(rel string, lines []string) string {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0700)
		os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0600)
		return p
	}
	rolloutFile := write("codex/sessions/2026/12/20/rollout-2026-12-20T10-00-00-0193.jsonl", rollout)
	claudeFile := write("claude/projects/-workspace/5f0c2b1e.jsonl", claude)
	if err := MaskSession(dir, []string{secret, "curto"}); err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(mustRead(t, rolloutFile), "\n"), "\n")
	// The reasoning (with its summary), the compaction and a line with no exact secret: byte for byte.
	for _, i := range []int{0, 1, 3, 4} {
		if got[i] != rollout[i] {
			t.Errorf("line %d changed:\n%s\n%s", i, rollout[i], got[i])
		}
	}
	want := strings.Replace(rollout[2], secret, "[REDACTED]", 1)
	if got[2] != want {
		t.Errorf("the exact value outside the blocks:\n%s\n%s", want, got[2])
	}
	gotClaude := strings.Split(strings.TrimSuffix(mustRead(t, claudeFile), "\n"), "\n")
	// The thinking block and the redacted one stay; the text beside them is masked in place.
	wantClaude := strings.Replace(claude[0], "usei "+secret, "usei [REDACTED]", 1)
	if gotClaude[0] != wantClaude {
		t.Errorf("claude:\n%s\n%s", wantClaude, gotClaude[0])
	}
	if !strings.Contains(gotClaude[0], `"thinking":"pensei em `+secret+`","signature":"EqoBCkYIBxgCKkA`+cipher+`"`) {
		t.Error("the signed thinking changed")
	}
	if !strings.Contains(gotClaude[1], "[REDACTED]") || strings.Contains(gotClaude[1], secret) || !strings.Contains(gotClaude[1], "<tag> &") {
		t.Errorf("tool result: %s", gotClaude[1])
	}
	for _, line := range append(got, gotClaude...) {
		if !json.Valid([]byte(line)) {
			t.Fatal("invalid JSON after the mask:", line)
		}
	}
}

// A secret with a character JSON escapes and one Go escapes and the harnesses do not (<, >, &) is
// found as the harness wrote it: JSON.stringify leaves a"b<c&d\e as a\"b<c&d\\e.
func TestMaskSessionFindsASecretAsTheHarnessEscapedIt(t *testing.T) {
	dir := t.TempDir()
	secret := `a"b<c&d\e`
	conv := filepath.Join(dir, "codex", "sessions", "rollout.jsonl")
	os.MkdirAll(filepath.Dir(conv), 0700)
	line := `{"type":"response_item","payload":{"type":"message","content":[{"type":"output_text","text":"senha a\"b<c&d\\e aqui"}]}}`
	os.WriteFile(conv, []byte(line+"\n"), 0600)
	if err := MaskSession(dir, []string{secret}); err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSuffix(mustRead(t, conv), "\n")
	want := `{"type":"response_item","payload":{"type":"message","content":[{"type":"output_text","text":"senha [REDACTED] aqui"}]}}`
	if got != want || !json.Valid([]byte(got)) {
		t.Fatalf("\n%s\n%s", want, got)
	}
}

// The size of a session is the size of its conversations: the caches Codex downloads into its home
// (plugins, lists of tools) and the configuration of Claude Code do not count toward the ceiling.
func TestSessionBytesCountsOnlyTheConversation(t *testing.T) {
	dir := t.TempDir()
	write := func(rel string, size int) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0700)
		os.WriteFile(p, []byte(strings.Repeat("x", size)), 0600)
	}
	write("claude/projects/-workspace/5f0c2b1e.jsonl", 500)
	write("claude/projects/-workspace/5f0c2b1e/subagents/agent-1.jsonl", 70)
	write("claude/.claude.json", 1800)
	write("claude/policy-limits.json", 40)
	write("codex/sessions/2026/12/20/rollout-2026-12-20T10-00-00-0001.jsonl", 300)
	write("codex/archived_sessions/rollout-2026-12-19T09-00-00-0002.jsonl", 20)
	write("codex/plugins/cache/modelos/modelo.docx", 36000)
	write("codex/cache/codex_apps_tools/ferramentas.json", 2500)
	write("codex/history.jsonl", 9)
	write("codex/state_5.sqlite", 4000)
	write(".anterior/claude/projects/-workspace/anterior.jsonl", 6)
	write(".anterior/codex/plugins/cache/outro.docx", 5000)
	write("session-id", 36)
	if got := SessionBytes(dir); got != 500+70+300+20+6 {
		t.Fatal(got)
	}
	if SessionBytes(filepath.Join(dir, "nenhuma")) != 0 {
		t.Fatal("a missing folder has no conversation")
	}
}

// The mask reaches every text file where the conversation of a harness or its traces can be, and
// skips the caches the harness downloads: they are read at no entry.
func TestMaskSessionSkipsTheCachesOfTheHarness(t *testing.T) {
	dir := t.TempDir()
	secret := "valor-do-teste-42"
	files := map[string]bool{ // path: masked
		"codex/sessions/2026/12/20/rollout-1.jsonl":    true,
		"codex/history.jsonl":                          true,
		"codex/log/codex-tui.log":                      true,
		"claude/projects/-workspace/5f0c2b1e.jsonl":    true,
		"claude/.claude.json":                          true,
		"claude/shell-snapshots/snapshot.sh":           true,
		".anterior/codex/sessions/rollout-0.jsonl":     true,
		"codex/plugins/cache/modelos/leia.txt":         false,
		"codex/cache/codex_apps_tools/ferramenta.json": false,
		".anterior/codex/plugins/cache/x.txt":          false,
	}
	for rel := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0700)
		os.WriteFile(p, []byte(`{"text":"`+secret+`"}`+"\n"), 0600)
	}
	if err := MaskSession(dir, []string{secret}); err != nil {
		t.Fatal(err)
	}
	for rel, masked := range files {
		if has := strings.Contains(mustRead(t, filepath.Join(dir, filepath.FromSlash(rel))), secret); has == masked {
			t.Errorf("%s: masked %v, want %v", rel, !has, masked)
		}
	}
}

// A credential never stays in the folder of a conversation.
func TestCleanSessionRemovesCredentials(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"codex/auth.json", "claude/.credentials.json", ".anterior/codex/auth.json", "codex/sessions/x.jsonl"} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0700)
		os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600)
	}
	if err := CleanSession(dir); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"codex/auth.json", "claude/.credentials.json", ".anterior/codex/auth.json"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatal(gone, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "codex/sessions/x.jsonl")); err != nil {
		t.Fatal("the conversation went with the credential")
	}
}

// What the adapter says of the session is read and removed: it is never an artifact.
func TestReadSessionInfo(t *testing.T) {
	out := t.TempDir()
	os.WriteFile(filepath.Join(out, sessionInfoFile), []byte(`{"mode":"resumed","harness_id":"5f0c2b1e-xyz","context_tokens":1200,"compactions":1}`), 0600)
	info := readSessionInfo(out)
	if info == nil || info.Mode != "resumed" || info.HarnessID != "5f0c2b1e" || info.ContextTokens != 1200 || info.Compactions != 1 {
		t.Fatalf("%+v", info)
	}
	if _, err := os.Stat(filepath.Join(out, sessionInfoFile)); !os.IsNotExist(err) {
		t.Fatal("the file stayed in the output")
	}
	os.WriteFile(filepath.Join(out, sessionInfoFile), []byte(`{"mode":"outro"}`), 0600)
	if readSessionInfo(out) != nil {
		t.Fatal("invalid mode accepted")
	}
}

func returnDemand() core.Demand {
	return core.Demand{ID: "d1", Title: "Soma", Description: "Somar negativos", Stage: core.Testing, Iteration: 2, CandidateSHA: "bbbbbbbbbbbbbbbbbbbb",
		Product: core.Product{TestPatterns: []string{"**/*.test.*"}},
		FindingsLedger: []core.Finding{
			{ID: "QA-01", Title: "Saldo", Criterion: "O saldo não fica negativo.", Kind: "defect", State: "corrected"},
			{ID: "HML-02", Title: "Tela", Criterion: "A tela mostra o total.", Kind: "defect", State: "open"},
		}}
}

// The prompt of return of the tester: what changed, the answer of the developer to each finding it
// opened, the focus on the diff and the reminder of the report; not the request again.
func TestReturnPromptOfTheTester(t *testing.T) {
	d := returnDemand()
	last := core.Run{ID: "r2", Stage: core.Testing, Iteration: 1, InputSHA: "aaaaaaaaaaaaaaaaaaaa", StartedAt: "2026-12-20T10:00:00Z",
		Report: &core.Report{Verdict: "changes_requested", FindingDetails: []core.Finding{{ID: "QA-01", Criterion: "O saldo não fica negativo.", Kind: "defect", State: "open"}}}}
	dev := core.Run{ID: "r3", Stage: core.Development, Iteration: 2, InputSHA: "aaaaaaaaaaaaaaaaaaaa", OutputSHA: "bbbbbbbbbbbbbbbbbbbb", StartedAt: "2026-12-20T10:10:00Z", Status: "passed",
		Report: &core.Report{Verdict: "passed", Summary: "Corrigi o saldo.", FindingDetails: []core.Finding{{ID: "QA-01", State: "corrected", Justification: "Arredondei antes de comparar.", Evidence: "node --test"}}}}
	text := ReturnPrompt(ReturnInput{Demand: d, Stage: core.Testing, Entry: 2, Last: last, Runs: []core.Run{last, dev}, Stat: " saldo.cjs | 2 +-\n", Patch: true, Warm: true})
	for _, want := range []string{"VOLTA À DEMANDA: Testes, 2ª entrada desta conversa", "AMBIENTE DESTA ENTRADA", "ficou como você deixou", "O QUE MUDOU DESDE A SUA ÚLTIMA ENTRADA", "aaaaaaaaaaaa", "bbbbbbbbbbbb", "saldo.cjs", "/input/volta.patch",
		"RESPOSTA A CADA ACHADO QUE VOCÊ ABRIU", "QA-01", "Arredondei antes de comparar.", "não o reabra com outro nome",
		"HML-02", "FOCO DESTA ENTRADA", "reproduzir nesta entrada e ele estiver no que o diff mudou", "[OBSERVAÇÃO]", "LEMBRETE DO PARECER", "**/*.test.*", "Corrigi o saldo."} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"Somar negativos", "O PEDIDO OU AS REGRAS"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("%q in:\n%s", unwanted, text)
		}
	}
}

// The developer that goes from the analysis to the development receives the whole development, and
// a cold workspace says why.
func TestReturnPromptOfTheDeveloperAfterTheAnalysis(t *testing.T) {
	d := returnDemand()
	d.Stage, d.FindingsLedger = core.Development, nil
	last := core.Run{ID: "r1", Stage: core.Analysis, Iteration: 1, InputSHA: "bbbbbbbbbbbbbbbbbbbb", StartedAt: "2026-12-20T09:00:00Z", Report: &core.Report{Verdict: "passed"}}
	base := Section{Name: BaseSection, Text: "\nINSTRUÇÕES DO DESENVOLVIMENTO\n"}
	text := ReturnPrompt(ReturnInput{Demand: d, Stage: core.Development, Entry: 2, Last: last, Runs: []core.Run{last}, Changed: []Section{base}, Cold: "primeira entrada do papel"})
	for _, want := range []string{"A ANÁLISE FOI APROVADA: SUA ETAPA AGORA É DESENVOLVIMENTO", "INSTRUÇÕES DO DESENVOLVIMENTO", "refeito do zero (primeira entrada do papel)", "não refaça a análise", "O código não mudou"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

// A new conversation of a role that had one receives the notes of passage: what the role delivered
// and the findings it opened, from the record of the controller.
func TestHandoffSection(t *testing.T) {
	d := returnDemand()
	runs := []core.Run{
		{ID: "r1", Stage: core.Testing, Iteration: 1, InputSHA: "aaaaaaaaaaaaaaaaaaaa", StartedAt: "2026-12-20T10:00:00Z", Report: &core.Report{Verdict: "changes_requested", Summary: "Saldo negativo.", FindingDetails: []core.Finding{{ID: "QA-01"}}}},
		{ID: "r0", Stage: core.Development, Iteration: 1, StartedAt: "2026-12-20T09:00:00Z", Report: &core.Report{Verdict: "passed", Summary: "Fiz a soma."}},
	}
	text := HandoffSection(HandoffInput{Demand: d, Stage: core.Testing, Reason: core.SessionCeilingEntries, Runs: runs})
	for _, want := range []string{"NOTAS DE PASSAGEM", "teto de entradas", "O QUE ESTE PAPEL JÁ ENTREGOU", "Saldo negativo.", "QA-01", "NOTAS DO SEU PAPEL"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Fiz a soma.") {
		t.Fatal("the notes of another role:", text)
	}
	if HandoffSection(HandoffInput{Demand: d, Stage: core.Review, Runs: runs}) != "" {
		t.Fatal("notes of passage for a role that delivered nothing")
	}
}

// The hash of the request and the rules of a stage does not change with what changes at every entry.
func TestStablePromptIgnoresWhatChangesAtEveryEntry(t *testing.T) {
	d := returnDemand()
	d.Stage = core.Testing
	first := SectionHash(StablePrompt(d, core.Testing, nil))
	d.CandidateSHA, d.Iteration = "cccccccccccccccccccc", 3
	d.Feedback = []string{"corrija"}
	d.FindingsLedger = append(d.FindingsLedger, core.Finding{ID: "QA-03", Kind: "defect", State: "open"})
	if SectionHash(StablePrompt(d, core.Testing, nil)) != first {
		t.Fatal("the stable prompt changed with the commit or the findings")
	}
	d.Description = "Outro pedido"
	if SectionHash(StablePrompt(d, core.Testing, nil)) == first {
		t.Fatal("a new request did not change the stable prompt")
	}
}
