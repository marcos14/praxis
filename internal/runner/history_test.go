package runner

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestHistoryIsOrderedBoundedAndFocused(t *testing.T) {
	d := core.Demand{Iteration: 2, Feedback: []string{"corrigir X"}}
	if HistorySection(d, core.Analysis, nil) != "" {
		t.Fatal("history without runs")
	}
	runs := []core.Run{
		{Stage: core.Review, Iteration: 1, Harness: "codex", Status: "changes_requested", StartedAt: "2026-11-25T03:00:00Z", Report: &core.Report{Verdict: "changes_requested", Summary: "falta o caso B", Findings: []string{"[DEFEITO] caso B"}}},
		{Stage: core.Development, Iteration: 1, Harness: "claude", Status: "passed", StartedAt: "2026-11-25T01:00:00Z", Report: &core.Report{Verdict: "passed", Summary: "fiz A", Plan: []string{"plano interno"}}},
		{Stage: core.Development, Iteration: 1, Status: "failed", StartedAt: "2026-11-25T00:30:00Z"},
		{Stage: core.Testing, Iteration: 1, Harness: "claude", Status: "changes_requested", StartedAt: "2026-11-25T02:00:00Z", Report: &core.Report{Verdict: "passed", Summary: "testei A"}, Checks: []core.CheckResult{{Name: "build", Passed: false}}},
	}
	h := HistorySection(d, core.Development, runs)
	dev, test, review := strings.Index(h, "fiz A"), strings.Index(h, "testei A"), strings.Index(h, "falta o caso B")
	if dev < 0 || !(dev < test && test < review) {
		t.Fatal(h)
	}
	for _, want := range []string{"as verificações obrigatórias falharam", "Verificação obrigatória \"build\": falhou", "RETRABALHO COM FOCO"} {
		if !strings.Contains(h, want) {
			t.Fatalf("without %q:\n%s", want, h)
		}
	}
	if strings.Contains(h, "plano interno") || strings.Contains(h, "IMPASSE ENTRE ETAPAS") {
		t.Fatal(h)
	}
	// Past the limit, the oldest entries are the ones left out.
	long := []core.Run{}
	for i := 0; i < 40; i++ {
		long = append(long, core.Run{Stage: core.Development, Iteration: i + 1, StartedAt: "2026-11-25T01:00:00Z", Report: &core.Report{Verdict: "passed", Summary: strings.Repeat("x", 1400)}})
	}
	long[39].StartedAt, long[39].Report.Summary = "2026-11-26T01:00:00Z", "a mais recente"
	h = HistorySection(core.Demand{}, core.Review, long)
	if len(h) > historyLimit+6000 || !strings.Contains(h, "a mais recente") || !strings.Contains(h, "mais antiga(s) omitida(s)") || !strings.Contains(h, "HOMOLOGAÇÃO DO FLUXO COMPLETO") {
		t.Fatal(len(h))
	}
}

func TestHistoryRequiresValidContextWithoutRepeatingTheWholeSuite(t *testing.T) {
	runs := []core.Run{{Stage: core.Testing, Iteration: 1, OutputSHA: "candidate", Report: &core.Report{Verdict: "passed", Summary: "Testes do pedido comprovados"}}}
	for stage, wants := range map[core.Stage][]string{
		core.Testing: {"efeitos diretos e indiretos", "comportamento coberto, suas dependências e o contexto não mudaram", "arquivo intocado sozinho não basta", "somente comandos executados nesta rodada", "cadastro e paths"},
		core.Review:  {"fluxo completo, rotinas adjacentes", "juízo independente", "mesmo commit e contexto", "base, arquivos de entrada, configuração ou contexto", "etapa, ciclo, commit e evidência consultada", "mesmo sem gate", "não são transferidos para esta etapa"},
	} {
		h := HistorySection(core.Demand{}, stage, runs)
		for _, want := range wants {
			if !strings.Contains(h, want) {
				t.Fatalf("%s missing %q", stage, want)
			}
		}
		if strings.Contains(h, "não foi tocado não precisa ser refeito") {
			t.Fatal("an untouched file alone does not preserve evidence")
		}
	}
}

func TestProgressSectionNamesTheFolderOfThePlatform(t *testing.T) {
	linux := ProgressSection(core.Demand{}, core.Development)
	if !strings.Contains(linux, "/progress/andamento.md") || !strings.Contains(linux, "parcial.patch") {
		t.Fatal(linux)
	}
	win := ProgressSection(core.Demand{Product: core.Product{Platform: "windows"}}, core.Review)
	if !strings.Contains(win, `\\host.lan\Data\progress\andamento.md`) || strings.Contains(win, "parcial.patch") {
		t.Fatal(win)
	}
}
