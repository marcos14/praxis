package engine

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/llm/llmtest"
)

// A ref that is not a number is a mention when it is exactly the ref of a demand the person may read:
// letters and a hyphen, the case ignored, the longest ref first ("#QA-20" is not "#QA-2"), never a
// longer token ("#QA-21"), never a demand the person may not read.
func TestChatRefMentions(t *testing.T) {
	c, _ := chatModelFixture(t)
	qa2 := chatOtherDemand(t, c, "QA-2", "Conferir a exportação")
	qa20 := chatOtherDemand(t, c, "QA-20", "Conferir o relatório")
	hidden := chatOtherDemand(t, c, "SEC-1", "Demanda de outro time")
	c.e.CanRead = func(owner string, d core.Demand) bool { return d.ID != hidden.ID }
	ids := func(ds []core.Demand) []string {
		out := []string{}
		for _, d := range ds {
			out = append(out, d.ID)
		}
		return out
	}
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"Retome a #QA-2, por favor.", []string{qa2.ID}},
		{"e a #qa-2?", []string{qa2.ID}},
		{"Só a #QA-20.", []string{qa20.ID}},
		{"#QA-20 e #QA-2 e #QA-2 de novo", []string{qa20.ID, qa2.ID}},
		{"A #QA-21, a #QA-2b, a #QA-2-b e a #QA-2.1 não existem", []string{}},
		{"Veja a #SEC-1 e a #NADA-9", []string{}},
		{"A demanda #1886 e a QA-2 sem cerquilha", []string{c.d.ID}},
	} {
		if got := ids(c.e.ChatRefMentions("ana", tc.text)); strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("%q: %v, want %v", tc.text, got, tc.want)
		}
	}
}

// In a turn, the scope of executar_acao and the demands listed in the first message take the refs of
// any form; a ref of a demand the person may not read is refused as one that does not exist.
func TestChatModelRefMentionsInTheTurn(t *testing.T) {
	c, srv := chatModelFixture(t)
	qa2 := chatOtherDemand(t, c, "QA-2", "Conferir a exportação")
	qa20 := chatOtherDemand(t, c, "QA-20", "Conferir o relatório")
	hidden := chatOtherDemand(t, c, "SEC-1", "Demanda de outro time")
	c.e.CanRead = func(owner string, d core.Demand) bool { return d.ID != hidden.ID }
	srv.Add(append([]llmtest.Step{
		llmtest.Calls(
			llmtest.Call("m1", chatRunToolName, `{"acao":"resume","demanda":"#QA-2"}`),
			llmtest.Call("m2", chatRunToolName, `{"acao":"resume","demanda":"#QA-20"}`),
			llmtest.Call("m3", chatRunToolName, `{"acao":"resume","demanda":"#SEC-1"}`),
			llmtest.Call("m4", chatRunToolName, `{"acao":"resume","demanda":"#NADA-9"}`)),
	}, answer("Retomei a #QA-2.")...)...)
	_, done := c.turn(t, "", "Retome a #qa-2 e veja a #SEC-1, por favor.")
	if got := result(t, srv, "m1"); got["feito"] == nil {
		t.Fatal(got)
	}
	if got := core.JSON(result(t, srv, "m2")); !strings.Contains(got, "não é a desta conversa nem foi citada") {
		t.Fatal(got)
	}
	hiddenErr, noneErr := core.JSON(result(t, srv, "m3")), core.JSON(result(t, srv, "m4"))
	if strings.ReplaceAll(hiddenErr, "SEC-1", "X") != strings.ReplaceAll(noneErr, "NADA-9", "X") || !strings.Contains(hiddenErr, "não foi encontrada") ||
		strings.Contains(hiddenErr, hidden.Title) {
		t.Fatalf("the refusal tells a hidden demand from none:\n%s\n%s", hiddenErr, noneErr)
	}
	if d := load(t, c.e, qa2.ID); d.Status == "failed" {
		t.Fatalf("not resumed: %+v", d)
	}
	for _, d := range []core.Demand{qa20, hidden} {
		if load(t, c.e, d.ID).Status != "failed" {
			t.Fatalf("%s changed", d.Ref)
		}
	}
	if len(done.Ran) != 1 || done.Ran[0].DemandID != qa2.ID {
		t.Fatalf("%+v", done.Ran)
	}
	brief := srv.Requests()[0].Messages[1].Content
	if !strings.Contains(brief, "DEMANDAS QUE A PESSOA CITOU NESTA PERGUNTA\n- #QA-2 · Conferir a exportação") || strings.Contains(brief, "#QA-20 ·") ||
		strings.Contains(brief, "outro time") || strings.Contains(brief, hidden.ID) {
		t.Fatal(brief)
	}
}

// finalFacts is the last message of the final request of the turn: the facts of the turn and the
// instruction to write.
func finalFacts(t *testing.T, srv *llmtest.Server) string {
	t.Helper()
	reqs := srv.Requests()
	for i, r := range reqs[:len(reqs)-1] {
		for _, m := range r.Messages {
			if strings.Contains(m.Content, "FATOS DESTA RESPOSTA") {
				t.Fatalf("request %d already has the facts", i+1)
			}
		}
	}
	last := reqs[len(reqs)-1]
	m := last.Messages[len(last.Messages)-1]
	if m.Role != llm.RoleUser || !last.Stream || !strings.HasPrefix(m.Content, "FATOS DESTA RESPOSTA (escritos pelo controlador, não pelo modelo)\n") ||
		!strings.Contains(m.Content, `REGRA: só diga que executou uma ação se ela estiver em "Ações executadas"`) || !strings.Contains(m.Content, "Agora escreva a resposta para Ana") {
		t.Fatal(m.Content)
	}
	return m.Content
}

// The final request carries the facts of the turn as the controller knows them, in each case: nothing
// happened, an action ran, actions were refused, a card goes with the answer.
func TestChatModelFactsOfTheTurn(t *testing.T) {
	cases := []struct {
		name     string
		calls    []llmtest.Step
		question string
		want     []string
	}{
		{"nothing", nil, "Por que parou?", []string{
			"- Ações executadas agora, no nome de Ana: nenhuma.\n",
			"- Ações recusadas (nada foi feito): nenhuma.\n",
			"- Botões de ação que vão junto com a resposta: nenhum.\n",
			"- Análise do código por uma conta de agente: não foi pedida.\n",
			"Quando as duas listas estiverem vazias, não diga que fez nem que deixou um botão: diga à pessoa como fazer pela tela"}},
		{"ran", []llmtest.Step{llmtest.Calls(llmtest.Call("f1", chatRunToolName, `{"acao":"resume"}`))}, "Retome esta demanda.", []string{
			"- Ações executadas agora, no nome de Ana:\n  - Retomar a demanda #1886: Feito: ",
			"- Ações recusadas (nada foi feito): nenhuma.\n",
			"- Botões de ação que vão junto com a resposta: nenhum.\n"}},
		{"refused", []llmtest.Step{llmtest.Calls(llmtest.Call("f1", chatRunToolName, `{"acao":"pause"}`), llmtest.Call("f2", chatRunToolName, `{"acao":"more_cycles"}`),
			llmtest.Call("f3", chatSuggestToolName, `{"acao":"cancel"}`))}, "Pause esta demanda.", []string{
			"- Ações executadas agora, no nome de Ana: nenhuma.\n",
			"  - executar “Pausar” na demanda #1886: só uma demanda na fila ou em execução pode ser pausada\n",
			"  - executar “Permitir mais ciclos”: argumentos de executar_acao: acao deve ser um de: resume, apply_limits, refresh_sources, pause\n",
			"  - sugerir “Cancelar a demanda”: argumentos de sugerir_acao: ",
			"- Botões de ação que vão junto com a resposta: nenhum.\n"}},
		{"card", []llmtest.Step{llmtest.Calls(llmtest.Call("f1", chatSuggestToolName, `{"acao":"apply_limits"}`))}, "O que eu faço?", []string{
			"- Ações executadas agora, no nome de Ana: nenhuma.\n",
			"- Ações recusadas (nada foi feito): nenhuma.\n",
			"- Botões de ação que vão junto com a resposta:\n  - “Aplicar os limites do cadastro” na demanda #1886 (um botão que a pessoa confere e confirma; nada foi executado)\n"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, srv := chatModelFixture(t)
			srv.Add(append(tc.calls, answer("Pronto.")...)...)
			_, done := c.turn(t, c.d.ID, tc.question)
			if done.Status != core.TurnDone {
				t.Fatalf("%+v", done)
			}
			facts := finalFacts(t, srv)
			for _, want := range tc.want {
				if !strings.Contains(facts, want) {
					t.Fatalf("%q not in\n%s", want, facts)
				}
			}
		})
	}
}

// The providers excluded (PRAXIS_OPENROUTER_IGNORE_PROVIDERS) are on the line of the model and in the
// health; without them the line is as before.
func TestCoordinatorHealthIgnoredProviders(t *testing.T) {
	e, _, _, _, _ := fixture(t)
	cfg := llmtest.New(t).Config()
	cfg.BaseURL, cfg.IgnoreProviders = "https://openrouter.ai/api/v1", []string{"chutes", "novita"}
	c, err := llm.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.LLM = c
	h := e.CoordinatorHealth()
	if h.Model == nil || strings.Join(h.Model.IgnoreProviders, ",") != "chutes,novita" ||
		!strings.Contains(h.ModelText, " · sem retenção de dados · sem os provedores: chutes, novita · analisa as paradas") {
		t.Fatalf("%+v", h)
	}
}
