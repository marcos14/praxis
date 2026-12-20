package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The conversation kept for the role is masked like the log: the values of the run leave it, and
// every line of JSON stays valid JSON. A line the mask does not change is kept byte for byte.
func TestMaskSessionKeepsTheConversationValid(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "claude", "projects"), 0700)
	conv := filepath.Join(dir, "claude", "projects", "conversa.jsonl")
	lines := []string{
		`{"type":"user","message":{"content":"rode o teste com a senha valor-do-teste-42"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"ok \"aspas\" \\ e access_token=abc123def456"}]},"n":12345678901234567890}`,
		`{"type":"assistant","message":{"content":"nada a mascarar"},"usage":{"input_tokens":3}}`,
		`texto que não é JSON com valor-do-teste-42`,
	}
	os.WriteFile(conv, []byte(strings.Join(lines, "\n")+"\n"), 0600)
	os.WriteFile(filepath.Join(dir, "session-id"), []byte("5f0c2b1e-0000-4000-8000-000000000001"), 0600)
	if err := MaskSession(dir, []string{"valor-do-teste-42", "abc"}); err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(mustRead(t, conv), "\n"), "\n")
	if len(got) != 4 || strings.Contains(strings.Join(got, "\n"), "valor-do-teste-42") || strings.Contains(got[1], "abc123def456") {
		t.Fatal(got)
	}
	for _, line := range got[:3] {
		if !json.Valid([]byte(line)) {
			t.Fatal("invalid JSON after the mask:", line)
		}
	}
	// The big number keeps its digits; the unchanged line is the same bytes.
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
