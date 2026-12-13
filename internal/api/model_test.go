package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/llm/llmtest"
)

// The test of the model sends one minimal request to the fake server and says who answered, how
// fast and for how much; a failure comes with its plain reason and never the key; with no model the
// route says how to configure one.
func TestModelTestRoute(t *testing.T) {
	ts, _ := apiFixture(t)
	code, body := req(t, ts, "POST", "/coordinator/model/test", "admin", "{}", nil)
	if code != 409 || !strings.Contains(body, "nenhum modelo configurado: defina PRAXIS_OPENROUTER_API_KEY e PRAXIS_OPENROUTER_MODEL") {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"model_configured":false`) || !strings.Contains(body, "Nenhum configurado") {
		t.Fatal(body)
	}

	srv := llmtest.New(t)
	var eng *engine.Engine
	ts, _ = apiFixtureWith(t, func(e *engine.Engine) {
		eng = e
		c, err := llm.New(srv.Config())
		if err != nil {
			t.Fatal(err)
		}
		e.LLM = c
	})
	if code, _ := req(t, ts, "POST", "/coordinator/model/test", "viewer", "{}", nil); code != 403 {
		t.Fatal("viewer tested the model:", code)
	}
	if code, _ := req(t, ts, "POST", "/coordinator/model/test", "", "{}", nil); code != 401 {
		t.Fatal(code)
	}
	if len(srv.Requests()) != 0 {
		t.Fatal(srv.Requests())
	}

	srv.Add(llmtest.Text("ok").From("z-ai/glm-5.3", "Fireworks").WithUsage(llm.Usage{PromptTokens: 12, CompletionTokens: 3, Cost: 0.00004}))
	code, body = req(t, ts, "POST", "/coordinator/model/test", "admin", "{}", nil)
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); code != 200 || err != nil {
		t.Fatal(code, body)
	}
	if out["ok"] != true || out["model"] != "z-ai/glm-5.3" || out["provider"] != "Fireworks" || out["prompt_tokens"] != float64(12) || out["completion_tokens"] != float64(3) || out["cost"] != 0.00004 || out["answer"] != "ok" || out["error"] != nil {
		t.Fatal(body)
	}
	if _, ok := out["ms"].(float64); !ok {
		t.Fatal(body)
	}
	got := srv.Last()
	if len(got.Messages) != 1 || got.Messages[0].Content != "Responda apenas: ok" || got.Tools != nil || got.MaxTokens != 512 || got.ResponseFormat != nil || !got.Provider.RequireParameters {
		t.Fatalf("%+v", got)
	}

	// A failure of the provider: 200 with ok false and the plain reason, never the key.
	for _, c := range []struct {
		step   llmtest.Step
		reason string
	}{
		{llmtest.Fail(402, "Insufficient credits for key "+llmtest.Key), "os créditos da OpenRouter acabaram"},
		{llmtest.Fail(400, "bad request with "+llmtest.Key), "a OpenRouter recusou o pedido (modelo ou parâmetros inválidos): bad request with [REDACTED]"},
		{llmtest.Fail(503, "No endpoints found matching your data policy"), "nenhum provedor do modelo aceita os parâmetros pedidos"},
	} {
		srv.Add(c.step)
		code, body = req(t, ts, "POST", "/coordinator/model/test", "admin", "{}", nil)
		out = map[string]any{}
		json.Unmarshal([]byte(body), &out)
		if code != 200 || out["ok"] != false || !strings.HasPrefix(out["error"].(string), c.reason) || out["model"] != llmtest.Model || strings.Contains(body, llmtest.Key) {
			t.Fatal(code, body)
		}
	}

	// The health of the page says the model is configured and answers the stops (phase B2), without
	// the key.
	_, body = req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"model_configured":true`) || !strings.Contains(body, `"name":"`+llmtest.Model+`"`) || !strings.Contains(body, "analisa as paradas") || strings.Contains(body, llmtest.Key) {
		t.Fatal(body)
	}
	// The test counts in the spend of the day, apart from the analyses: only the requests answered.
	use := eng.ModelUseToday().Of(engine.ModelForTest)
	if use.Requests != 1 || use.Analyses != 0 {
		t.Fatalf("%+v", use)
	}
}

// The settings of the model of the coordinator: validated, kept when absent and by PUT /settings, in
// the event of the save; an answer of the model says so on the page of the demand and in the list, and
// the agreement splits the cases by who answered.
func TestCoordinatorModelSettings(t *testing.T) {
	ts, s := apiFixture(t)
	for _, x := range []struct{ body, want string }{
		{`{"mode":"shadow","answerer":"outro"}`, "use model ou agents"},
		{`{"mode":"shadow","model_daily_cost":2000}`, "de 0 a 1000 dólares"},
		{`{"mode":"shadow","model_daily_cost":-1}`, "de 0 a 1000 dólares"},
	} {
		if code, body := req(t, ts, "PUT", "/coordinator", "admin", x.body, nil); code != 400 || !strings.Contains(body, x.want) {
			t.Fatal(x.body, code, body)
		}
	}
	code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow","answerer":"agents","model_acts":true,"model_daily_cost":2.5}`, nil)
	if code != 200 || !strings.Contains(body, `"answerer":"agents"`) || !strings.Contains(body, `"model_acts":true`) || !strings.Contains(body, `"model_daily_cost":2.5`) {
		t.Fatal(code, body)
	}
	events, _ := s.Events("", 0)
	if last := events[len(events)-1]; !strings.Contains(last.Message, "quem responde as paradas: as contas de agente; o modelo pode agir com autorização; teto de gasto do modelo: US$ 2,50 por dia") {
		t.Fatal(last.Message)
	}
	// Absent, the saved ones stay; the form of the resources does not know them either.
	req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil)
	req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15}`, nil)
	_, body = req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"answerer":"agents"`) || !strings.Contains(body, `"model_acts":true`) || !strings.Contains(body, `"model_daily_cost":2.5`) || !strings.Contains(body, `"model_configured":false`) {
		t.Fatal(body)
	}
	req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow","answerer":"model","model_acts":false,"model_daily_cost":0}`, nil)
	if _, body = req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"answerer":"model"`) || !strings.Contains(body, `"model_daily_cost":0,`) {
		t.Fatal(body)
	}

	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	agreed := true
	c.Answerer, c.ModelRun = core.AnswererModel, &core.CoordModelRun{Model: "z-ai/glm-5.3", Providers: []string{"Fireworks"}, Requests: 3, MS: 4200}
	c.Outcome = &core.CoordinationOutcome{DecidedBy: "admin", Via: core.ViaScreen, Agreed: &agreed, Action: c.Answer.Recommendation.Action}
	s.Put(core.CoordinationKind, c.ID, c)
	_, body = req(t, ts, "GET", "/coordinator", "admin", "", nil)
	var out struct {
		Agreement []map[string]any
		Recent    []map[string]any
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Agreement) != 1 || out.Agreement[0]["cases"] != float64(1) || out.Agreement[0]["model_cases"] != float64(1) || out.Agreement[0]["model_percent"] != float64(100) || out.Agreement[0]["agent_cases"] != float64(0) {
		t.Fatalf("%v", out.Agreement)
	}
	if len(out.Recent) != 1 || out.Recent[0]["answered"] != "Analisado pelo modelo z-ai/glm-5.3 em 4 s" {
		t.Fatalf("%v", out.Recent)
	}
	if _, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); !strings.Contains(body, `"answered":"Analisado pelo modelo z-ai/glm-5.3 em 4 s"`) {
		t.Fatal(body)
	}
}

// The ceiling of the analyses of code the model commissions: validated, kept when absent and by PUT
// /settings, in the event of the save; an answer that used one says by which account, and its question
// and answer can be read on the page of the demand.
func TestCoordinatorCodeAnalysis(t *testing.T) {
	ts, s := apiFixture(t)
	if _, body := req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"code_per_hour":6`) || !strings.Contains(body, `"code_per_hour_max":60`) || !strings.Contains(body, `"code_per_hour_default":6`) {
		t.Fatal(body)
	}
	for _, body := range []string{`{"mode":"shadow","code_per_hour":61}`, `{"mode":"shadow","code_per_hour":-1}`} {
		if code, out := req(t, ts, "PUT", "/coordinator", "admin", body, nil); code != 400 || !strings.Contains(out, "análises de código por hora: informe de 0 a 60") {
			t.Fatal(body, code, out)
		}
	}
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow","code_per_hour":3}`, nil); code != 200 || !strings.Contains(body, `"code_per_hour":3`) {
		t.Fatal(code, body)
	}
	events, _ := s.Events("", 0)
	if last := events[len(events)-1]; !strings.Contains(last.Message, "análise de código pedida pelo modelo: até 3 por hora") {
		t.Fatal(last.Message)
	}
	req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil)
	req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15}`, nil)
	if _, body := req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"code_per_hour":3`) {
		t.Fatal(body)
	}
	req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow","code_per_hour":0}`, nil)
	events, _ = s.Events("", 0)
	if _, body := req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"code_per_hour":0,`) || !strings.Contains(events[len(events)-1].Message, "análise de código pedida pelo modelo: desligada") {
		t.Fatal(body)
	}

	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	c.Answerer, c.ModelRun, c.RunID = core.AnswererModel, &core.CoordModelRun{Model: "z-ai/glm-5.3", Requests: 4, MS: 95000}, "run-modelo"
	c.Code = []core.CodeAnalysis{
		// An earlier try of the analysis does not count.
		{Question: "Pergunta de uma tentativa anterior sobre o código.", Status: core.CodeDone, ModelRunID: "run-antigo", Agent: "Conta X", Answer: &core.CodeAnswer{Answer: "antiga", Confidence: "low"}},
		{Question: "Onde o total do pedido é calculado?", Status: core.CodeDone, ModelRunID: "run-modelo", Agent: "Conta C",
			Answer: &core.CodeAnswer{Answer: "Na gravação do pedido, item a item.", Evidence: []string{"pedido.go:12 — soma os itens"}, Confidence: "high"}},
	}
	s.Put(core.CoordinationKind, c.ID, c)
	const answered = "Analisado pelo modelo z-ai/glm-5.3 em 95 s, com análise de código por Conta C"
	_, body := req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"answered":"`+answered+`"`) {
		t.Fatal(body)
	}
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	if !strings.Contains(body, `"answered":"`+answered+`"`) || !strings.Contains(body, `"code":{"question":"Onde o total do pedido é calculado?","account":"Conta C","answer":"Na gravação do pedido, item a item.","evidence":["pedido.go:12 — soma os itens"],"confidence":"Confiança alta"}`) || strings.Contains(body, "antiga") {
		t.Fatal(body)
	}
}
