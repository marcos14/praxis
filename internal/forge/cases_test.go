package forge

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestPRCaseResultsKeepIncompleteAndRetryFailuresVisible(t *testing.T) {
	result := &core.CaseResults{State: "incomplete", Adapter: "playwright", Reason: "Tempo esgotado", Cases: []core.CaseResult{
		{Name: "Consulta", Status: "passed", Flaky: true, DurationComplete: true, Attempts: []core.CaseAttempt{{Status: "failed"}, {Status: "passed"}}},
		{Name: "Cadastro", Status: "failed", DurationMS: 1500},
		{Name: "Exportação", Status: "not_run"},
		{Name: "Filtro", Status: "not_run"},
	}}
	d := core.Demand{CandidateSHA: "candidate"}
	r := core.Run{ID: "run-cases", Stage: core.Testing, Status: "passed", OutputSHA: "candidate", Checks: []core.CheckResult{{Name: "Navegação", Waived: true, CaseResults: result}}}
	b := Body(d, []core.Run{r})
	for _, text := range []string{"FALHOU, dispensada por decisão humana", "1 passaram, 1 falharam, 2 não executados", "resultado incompleto", "1 instáveis", "3 com medição incompleta", "Tempo esgotado", "Cadastro: falhou", "Mais 1 casos", "execução run-cases", "Identificação insuficiente"} {
		if !strings.Contains(b, text) {
			t.Fatalf("missing %q in %s", text, b)
		}
	}
	if strings.Contains(b, "Consulta: passou") {
		t.Fatal("a flaky pass displaced failed or unexecuted cases")
	}
	result.Cases = result.Cases[:1]
	if b := caseResultsSection(result, "r"); !strings.Contains(b, "2 tentativa(s)") || !strings.Contains(b, "instável entre tentativas") {
		t.Fatal(b)
	}
	d.Description = strings.Repeat("pedido com acentos á\n", 300)
	if b := body(d, []core.Run{r}, azureDescription); len([]rune(b)) > azureDescription || !strings.HasSuffix(b, footer) || !strings.Contains(b, "[…]") {
		t.Fatal("provider limit or footer changed")
	}
}

func TestPRCaseResultsKeepLegacyAndUngranularResults(t *testing.T) {
	if caseResultsSection(nil, "old") != "" {
		t.Fatal("legacy result invented cases")
	}
	b := caseResultsSection(&core.CaseResults{State: "indeterminate", Reason: "ferramenta sem casos"}, "r")
	if !strings.Contains(b, "resultado indeterminado") || !strings.Contains(b, "Nenhum caso individual identificado") || strings.Contains(b, "PASSOU") {
		t.Fatal(b)
	}
	b = caseResultsSection(&core.CaseResults{State: "incomplete", Total: 100, Counts: core.CaseCounts{Passed: 80, Failed: 19, NotRun: 1}, Truncated: true, Cases: []core.CaseResult{{Name: "Falha", Status: "failed"}}}, "proof")
	for _, text := range []string{"80 passaram, 19 falharam, 1 não executados", "Amostra de 1 de 100 casos", "medição incompleta na amostra", "execução proof"} {
		if !strings.Contains(b, text) {
			t.Fatal("sample replaced global totals", text, b)
		}
	}
}
