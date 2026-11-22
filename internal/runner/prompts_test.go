package runner

import (
	"github.com/junsoft/orquestrador-harness/internal/core"
	"strings"
	"testing"
)

func TestIndependentContexts(t *testing.T) {
	d := core.Demand{Title: "original request", Description: "original specification", Feedback: []string{"developer correction context"}}
	analysis := &core.Report{Summary: "secret implementation rationale", Plan: []string{"my preferred design"}}
	dev := Prompt(d, core.Development, analysis)
	if !strings.Contains(dev, "secret implementation rationale") {
		t.Fatal("developer missed plan")
	}
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		p := Prompt(d, stage, analysis)
		if !strings.Contains(p, "original specification") {
			t.Fatal("missing original")
		}
		for _, leak := range []string{"secret implementation rationale", "my preferred design", "developer correction context"} {
			if strings.Contains(p, leak) {
				t.Fatal("context leaked", stage, leak)
			}
		}
	}
}

func TestPromptDescribesThePlatformOfTheProduct(t *testing.T) {
	d := core.Demand{Title: "t", Description: "d"}
	linux := Prompt(d, core.Review, nil)
	if !strings.Contains(linux, "Você está em /workspace") || !strings.Contains(linux, "/input/change.patch") || strings.Contains(linux, "Windows") {
		t.Fatal(linux)
	}
	d.Product.Platform = "windows"
	windows := Prompt(d, core.Review, nil)
	for _, want := range []string{`C:\w\workspace`, `C:\w\input\change.patch`, `C:\w\out`, "Windows descartável"} {
		if !strings.Contains(windows, want) {
			t.Fatal("missing", want, windows)
		}
	}
	if strings.Contains(windows, "/workspace") || strings.Contains(windows, "/input/") {
		t.Fatal("linux paths in windows prompt")
	}
}

// Only the desktop session can drive screens: the interface robot is presented there, with
// how to call it, where its guide is and where its evidence goes.
func TestWindowsSessionNotePresentsTheRobot(t *testing.T) {
	desktop := windowsSessionNote(true)
	for _, want := range []string{"robo executar", "robo inspecionar", `C:\w\robo\GUIA.md`, `C:\w\out\robo`, "não automação de interface improvisada", "prints"} {
		if !strings.Contains(desktop, want) {
			t.Fatal("missing", want, desktop)
		}
	}
	if strings.Contains(windowsSessionNote(false), "robo") {
		t.Fatal("session 0 cannot drive screens: the robot must not be offered there")
	}
}

// The analysis plans in self-contained phases sized by the real work; the testers never see it.
func TestAnalysisPromptAsksForPhasedPlan(t *testing.T) {
	p := Prompt(core.Demand{Title: "t", Description: "d"}, core.Analysis, nil)
	for _, want := range []string{"PLANO EM FASES", "separação lógica", "Cada item de plan é uma fase autocontida", "Fase N - nome curto", "arquivos e áreas envolvidos", "de quais fases anteriores ela depende", "como verificar que ficou pronta", "uma mudança pequena ou localizada é uma fase única"} {
		if !strings.Contains(p, want) {
			t.Fatal("missing", want, p)
		}
	}
	for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
		if strings.Contains(Prompt(core.Demand{}, stage, nil), "PLANO EM FASES") {
			t.Fatal("phased plan instruction outside the analysis:", stage)
		}
	}
}

// Several phases: one subagent per phase, orchestrated and tested by the developer. One phase
// (or no plan): done directly. The note respects the single desktop of a Windows VM and the
// shared servers and ports of a Linux container, and keeps small rework direct.
func TestDevelopmentPromptOrchestratesPhases(t *testing.T) {
	phases := &core.Report{Plan: []string{"Fase 1 - Dados: tabela nova", "Fase 2 - Tela: formulário; depende da fase 1"}}
	linux := Prompt(core.Demand{Title: "t"}, core.Development, phases)
	for _, want := range []string{"EXECUÇÃO EM FASES", "O plano da análise tem 2 fases", "cada fase em um agente dedicado (subagente)", "apenas o contexto necessário daquela fase", "único responsável pelo resultado", "Fases independentes podem rodar em paralelo", "fases dependentes rodam em ordem", "rode você mesmo as verificações obrigatórias", "íntegro e funcional", "Se o seu ambiente não oferecer subagentes, execute fase a fase você mesmo", "sem cópia isolada nem execução remota", "Fase 2 - Interface", "servidores e portas de teste são compartilhados", "inclusive navegar"} {
		if !strings.Contains(linux, want) {
			t.Fatal("missing", want, linux)
		}
	}
	if strings.Contains(linux, "robo") || strings.Contains(linux, "retrabalho") {
		t.Fatal("windows or rework guidance in a first linux development:", linux)
	}
	// The note comes before the plan it refers to, which still follows complete.
	if i, j := strings.Index(linux, "EXECUÇÃO EM FASES"), strings.Index(linux, "PLANO DA ANÁLISE"); i < 0 || j < i || !strings.Contains(linux[j:], "Fase 2 - Tela") {
		t.Fatal("plan order:", linux)
	}

	windows := Prompt(core.Demand{Product: core.Product{Platform: "windows"}, Feedback: []string{"corrigir o rótulo"}}, core.Development, phases)
	for _, want := range []string{"EXECUÇÃO EM FASES", "única área de trabalho", "testes de tela (robo) rodam um por vez", "Neste retrabalho, faça diretamente as correções pontuais", "CORREÇÕES SOLICITADAS"} {
		if !strings.Contains(windows, want) {
			t.Fatal("missing", want, windows)
		}
	}
	if strings.Contains(windows, "inclusive navegar") {
		t.Fatal("linux guidance in a windows prompt")
	}

	for name, plan := range map[string]*core.Report{"one phase": {Plan: []string{"Fase 1 - Ajuste: trocar o texto do botão"}}, "empty plan": {}} {
		p := Prompt(core.Demand{Title: "t", Feedback: []string{"x"}}, core.Development, plan)
		if !strings.Contains(p, "tem uma fase só: execute-a diretamente, sem delegar a subagentes") || strings.Contains(p, "EXECUÇÃO EM FASES") {
			t.Fatal(name, p)
		}
	}
	if p := Prompt(core.Demand{Title: "t"}, core.Development, nil); strings.Contains(p, "subagente") {
		t.Fatal("no plan, no phase guidance:", p)
	}
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		if p := Prompt(core.Demand{}, stage, phases); strings.Contains(p, "subagente") || strings.Contains(p, "Fase 1") {
			t.Fatal("phase execution reached an independent stage:", stage)
		}
	}
}

// The tester and the reviewer report every material defect at once: the developer only gets the
// summary and the findings, and each rework costs one of the limited cycles.
func TestIndependentStagesAskForAllDefectsAtOnce(t *testing.T) {
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		p := Prompt(core.Demand{Title: "t"}, stage, nil)
		for _, want := range []string{"Não pare no primeiro defeito", "liste em findings todos os defeitos materiais encontrados", "como reproduzir", "somente o resumo e os findings", "quantidade de ciclos de correção da demanda é limitada"} {
			if !strings.Contains(p, want) {
				t.Fatal("missing", stage, want, p)
			}
		}
	}
	for _, stage := range []core.Stage{core.Analysis, core.Development} {
		if strings.Contains(Prompt(core.Demand{Title: "t"}, stage, &core.Report{}), "Não pare no primeiro defeito") {
			t.Fatal("defect list guidance outside the independent stages:", stage)
		}
	}
}
