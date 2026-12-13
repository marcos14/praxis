package llm_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/llm/llmtest"
)

func client(t *testing.T, srv *llmtest.Server, change func(*llm.Config)) *llm.Client {
	t.Helper()
	cfg := srv.Config()
	if change != nil {
		change(&cfg)
	}
	c, err := llm.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ask(text string) llm.Request {
	return llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Content: text}}}
}

var tools = []llm.Tool{
	{Name: "ler_demanda", Description: "Lê uma demanda.", Parameters: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`)},
	{Name: "listar_contas", Description: "Lista as contas."},
}

func kindOf(t *testing.T, err error) *llm.Error {
	t.Helper()
	var e *llm.Error
	if !errors.As(err, &e) {
		t.Fatalf("not an *llm.Error: %v", err)
	}
	return e
}

// The body carries the model, the fallbacks, max_tokens, the routing and the reasoning; nothing
// else, and never parallel_tool_calls or max_completion_tokens (the fake server fails the test).
func TestRequestShape(t *testing.T) {
	srv := llmtest.New(t)
	c := client(t, srv, func(c *llm.Config) {
		c.Fallbacks = []string{"outro/modelo", llmtest.Model, "outro/modelo"}
		c.Providers = []string{"fireworks", "wafer"}
		c.ReasoningEffort = "medium"
	})
	srv.Add(llmtest.Text("pronto"))
	r := llm.Request{ToolChoice: llm.ToolChoiceAuto, Tools: tools, Messages: []llm.Message{
		{Role: llm.RoleSystem, Content: "Você coordena."},
		{Role: llm.RoleUser, Content: "Por que parou?"},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "call_1", Name: "ler_demanda", Arguments: `{"id":"D-1"}`}}},
		{Role: llm.RoleTool, ToolCallID: "call_1", Content: `{"status":"failed"}`},
	}}
	if _, err := c.Complete(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	got := srv.Last()
	if got.Model != llmtest.Model || !reflect.DeepEqual(got.Models, []string{llmtest.Model, "outro/modelo"}) || got.MaxTokens != 1024 || got.Reasoning != "medium" || got.Stream {
		t.Fatalf("%+v", got)
	}
	want := llmtest.Provider{RequireParameters: true, DataCollection: "deny", ZDR: true, Only: []string{"fireworks", "wafer"}}
	if !reflect.DeepEqual(got.Provider, want) || !got.HasAuth || !got.Authorized {
		t.Fatalf("%+v", got)
	}
	if got.ToolChoice != "auto" || len(got.Tools) != 2 || got.Tools[0].Name != "ler_demanda" || !strings.Contains(string(got.Tools[1].Parameters), `"type":"object"`) || got.ResponseFormat != nil {
		t.Fatalf("%+v", got)
	}
	if !reflect.DeepEqual(got.Messages, r.Messages) {
		t.Fatalf("%+v", got.Messages)
	}
	// The assistant that asked for a tool has "content": null; the arguments go as a JSON string.
	raw := string(got.Raw)
	if !strings.Contains(raw, `{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"ler_demanda","arguments":"{\"id\":\"D-1\"}"}}]}`) {
		t.Fatal(raw)
	}
	if !strings.Contains(raw, `"tools":[{"type":"function","function":{"name":"ler_demanda","description":"Lê uma demanda."`) {
		t.Fatal(raw)
	}

	// Without fallbacks there is no "models"; without effort no "reasoning"; ZDR off sends no zdr.
	// The final structured request: schema with tool choice none, the tools still listed.
	c = client(t, srv, func(c *llm.Config) { c.ZDR = false })
	srv.Add(llmtest.JSON(map[string]string{"acao": "retomar"}))
	schema := &llm.Schema{Name: "resposta", Schema: json.RawMessage(`{"type":"object","properties":{"acao":{"type":"string"}},"required":["acao"],"additionalProperties":false}`)}
	resp, err := c.Complete(context.Background(), llm.Request{Messages: r.Messages, Tools: tools, ToolChoice: llm.ToolChoiceNone, Output: schema, MaxTokens: 300})
	if err != nil {
		t.Fatal(err)
	}
	var answer map[string]string
	if err := json.Unmarshal([]byte(resp.Message.Content), &answer); err != nil || answer["acao"] != "retomar" {
		t.Fatal(resp.Message.Content, err)
	}
	got = srv.Last()
	for _, f := range []string{"models", "reasoning", "stream"} {
		if _, ok := got.Fields[f]; ok {
			t.Fatalf("%s sent: %s", f, got.Raw)
		}
	}
	if strings.Contains(string(got.Fields["provider"]), "zdr") || got.Provider.DataCollection != "deny" || !got.Provider.RequireParameters || got.MaxTokens != 300 {
		t.Fatal(string(got.Raw))
	}
	if got.ToolChoice != "none" || string(got.ResponseFormat) != `{"type":"json_schema","json_schema":{"name":"resposta","strict":true,"schema":`+string(schema.Schema)+`}}` {
		t.Fatal(string(got.Raw))
	}
	// A schema without tools; a tool choice without tools is not sent.
	srv.Add(llmtest.JSON(map[string]string{"acao": "retomar"}))
	if _, err := c.Complete(context.Background(), llm.Request{Messages: r.Messages[:2], ToolChoice: llm.ToolChoiceNone, Output: schema}); err != nil {
		t.Fatal(err)
	}
	if got = srv.Last(); got.Tools != nil || got.Fields["tool_choice"] != nil || got.ResponseFormat == nil {
		t.Fatal(string(got.Raw))
	}
}

// Tools and an output schema in a request that may call tools are refused before any network call.
func TestRefusesToolsWithSchema(t *testing.T) {
	srv := llmtest.New(t)
	c := srv.Client()
	schema := &llm.Schema{Name: "resposta", Schema: json.RawMessage(`{"type":"object"}`)}
	for _, choice := range []string{"", llm.ToolChoiceAuto} {
		r := ask("oi")
		r.Tools, r.ToolChoice, r.Output = tools, choice, schema
		if _, err := c.Complete(context.Background(), r); !errors.Is(err, llm.ErrToolsWithSchema) {
			t.Fatal(choice, err)
		}
		if _, err := c.Stream(context.Background(), r, nil); !errors.Is(err, llm.ErrToolsWithSchema) {
			t.Fatal(choice, err)
		}
	}
	if n := len(srv.Requests()); n != 0 {
		t.Fatal(n)
	}
	if !strings.Contains(llm.Reason(llm.ErrToolsWithSchema), "ferramentas e formato de resposta juntos") {
		t.Fatal(llm.Reason(llm.ErrToolsWithSchema))
	}
	// Other requests the client refuses by itself.
	bad := []llm.Request{
		{},
		{Messages: []llm.Message{{Role: "developer", Content: "x"}}},
		{Messages: []llm.Message{{Role: llm.RoleTool, Content: "x"}}},
		{Messages: []llm.Message{{Role: llm.RoleUser, Content: "x"}}, Tools: []llm.Tool{{Name: "com espaço"}}},
		{Messages: []llm.Message{{Role: llm.RoleUser, Content: "x"}}, Tools: tools, ToolChoice: "required"},
		{Messages: []llm.Message{{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "c", Name: "x", Arguments: "[1]"}}}}},
	}
	for i, r := range bad {
		if _, err := c.Complete(context.Background(), r); err == nil {
			t.Fatal(i)
		}
	}
	if n := len(srv.Requests()); n != 0 {
		t.Fatal(n)
	}
}

// Reading an answer: content may be null; with tool calls the content is ignored; the arguments are
// a JSON string with an object; usage, cost, model and provider come from the answer.
func TestParsing(t *testing.T) {
	srv := llmtest.New(t)
	c := srv.Client()
	usage := llm.Usage{PromptTokens: 1200, CompletionTokens: 80, ReasoningTokens: 30, CachedTokens: 1024, Cost: 0.000417}
	srv.Add(llmtest.Calls(llmtest.Call("chatcmpl-tool-1", "ler_demanda", `{"id": "QA-1"}`), llmtest.Call("call_2", "listar_contas", "")).
		WithContent("<tool_call>ler_demanda</tool_call>").From("z-ai/glm-5.3", "Fireworks").WithUsage(usage))
	r := ask("oi")
	r.Tools = tools
	resp, err := c.Complete(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	want := []llm.ToolCall{{ID: "chatcmpl-tool-1", Name: "ler_demanda", Arguments: `{"id": "QA-1"}`}, {ID: "call_2", Name: "listar_contas", Arguments: "{}"}}
	if resp.Message.Content != "" || !reflect.DeepEqual(resp.Message.ToolCalls, want) || resp.Message.Role != llm.RoleAssistant || resp.FinishReason != llm.FinishToolCalls {
		t.Fatalf("%+v", resp)
	}
	if resp.Model != "z-ai/glm-5.3" || resp.Provider != "Fireworks" || resp.Usage != usage || resp.Attempts != 1 || resp.ID == "" {
		t.Fatalf("%+v", resp)
	}
	// Null content next to the calls.
	srv.Add(llmtest.Calls(llmtest.Call("c1", "ler_demanda", `{"id":"D"}`)))
	if resp, err = c.Complete(context.Background(), r); err != nil || len(resp.Message.ToolCalls) != 1 || resp.Message.Content != "" {
		t.Fatal(resp, err)
	}
	// Text, with reasoning apart.
	srv.Add(llmtest.Text("A conta voltou.").Think("Vejo a conta."))
	if resp, err = c.Complete(context.Background(), r); err != nil || resp.Message.Content != "A conta voltou." || resp.Reasoning != "Vejo a conta." || resp.Message.ToolCalls != nil {
		t.Fatal(resp, err)
	}
	// Arguments that are not a JSON object are an invalid answer, not retried.
	for _, args := range []string{`{"id":`, `[1,2]`, `"texto"`} {
		srv.Add(llmtest.Calls(llmtest.Call("c1", "ler_demanda", args)))
		before := len(srv.Requests())
		_, err = c.Complete(context.Background(), r)
		if e := kindOf(t, err); e.Kind != llm.KindInvalidResponse || !strings.Contains(e.Reason(), "formato que não dá para ler") || len(srv.Requests()) != before+1 {
			t.Fatal(args, err)
		}
	}
	// The ceiling of tokens ended the answer: reported, not an error, even with no text.
	srv.Add(llmtest.Empty().Ending(llm.FinishLength))
	if resp, err = c.Complete(context.Background(), r); err != nil || !resp.Truncated() {
		t.Fatal(resp, err)
	}
	// A body that is not JSON.
	srv.Add(llmtest.Raw(200, "isto não é JSON"))
	if _, err = c.Complete(context.Background(), r); kindOf(t, err).Kind != llm.KindInvalidResponse {
		t.Fatal(err)
	}
	srv.Add(llmtest.Raw(200, `{"id":"x","choices":[]}`))
	if _, err = c.Complete(context.Background(), r); kindOf(t, err).Kind != llm.KindInvalidResponse {
		t.Fatal(err)
	}
}

// Each failure has its kind, its plain reason, and is tried again or not.
func TestErrorKinds(t *testing.T) {
	var waits []time.Duration
	defer llm.RecordWaits(&waits)()
	cases := []struct {
		name     string
		steps    []llmtest.Step
		kind     llm.Kind
		reason   string
		requests int
	}{
		{"auth", []llmtest.Step{llmtest.Fail(401, "User not found.")}, llm.KindAuth, "a chave da OpenRouter foi recusada", 1},
		{"credits", []llmtest.Step{llmtest.Fail(402, "Insufficient credits")}, llm.KindCredits, "os créditos da OpenRouter acabaram", 1},
		{"forbidden", []llmtest.Step{llmtest.Fail(403, "flagged by moderation")}, llm.KindForbidden, "a OpenRouter negou o pedido (permissão ou moderação): flagged by moderation", 1},
		{"rate limit", []llmtest.Step{llmtest.Fail(429, "slow down").After("7"), llmtest.Fail(429, "slow down").After("7")}, llm.KindRateLimit, "a OpenRouter limitou os pedidos; tente de novo em 7 s", 2},
		{"rate limit without wait", []llmtest.Step{llmtest.Fail(429, "slow down"), llmtest.Fail(429, "slow down")}, llm.KindRateLimit, "tente de novo em instantes", 2},
		{"no provider 503", []llmtest.Step{llmtest.Fail(503, "No endpoints found matching your data policy")}, llm.KindNoProvider, "nenhum provedor do modelo aceita os parâmetros pedidos (ferramentas, schema ou sem retenção de dados)", 1},
		{"no provider 404", []llmtest.Step{llmtest.Fail(404, "No endpoints found that support tool use")}, llm.KindNoProvider, "nenhum provedor do modelo aceita", 1},
		{"model not found", []llmtest.Step{llmtest.Fail(404, "Model not found")}, llm.KindBadRequest, "a OpenRouter recusou o pedido (modelo ou parâmetros inválidos): Model not found", 1},
		{"bad request", []llmtest.Step{llmtest.Fail(400, "invalid schema")}, llm.KindBadRequest, "a OpenRouter recusou o pedido", 1},
		{"context length", []llmtest.Step{llmtest.Fail(400, "This endpoint's maximum context length is 1000 tokens")}, llm.KindBadRequest, "o pedido passou do tamanho que o modelo aceita", 1},
		{"down", []llmtest.Step{llmtest.Fail(502, "provider returned error"), llmtest.Fail(500, "internal")}, llm.KindUnavailable, "fora do ar ou sobrecarregado", 2},
		{"gateway html", []llmtest.Step{llmtest.Raw(502, "<html>Bad Gateway</html>"), llmtest.Raw(503, "upstream connect error")}, llm.KindUnavailable, "fora do ar", 2},
		{"overloaded 503", []llmtest.Step{llmtest.Raw(503, `{"error":{"code":503,"message":"busy","metadata":{"error_type":"provider_overloaded"}}}`), llmtest.Text("ok")}, "", "", 2},
		{"timeout 408", []llmtest.Step{llmtest.Fail(408, "timeout"), llmtest.Fail(524, "edge timeout")}, llm.KindTimeout, "a OpenRouter não respondeu a tempo", 2},
		{"error in 200", []llmtest.Step{llmtest.ErrorIn200(429, "rate"), llmtest.ErrorIn200(502, "down")}, llm.KindUnavailable, "fora do ar", 2},
		{"auth in 200", []llmtest.Step{llmtest.ErrorIn200(401, "User not found.")}, llm.KindAuth, "chave da OpenRouter foi recusada", 1},
		{"error in 200 without code", []llmtest.Step{llmtest.Raw(200, `{"error":{"message":"oops"}}`), llmtest.Text("ok")}, "", "", 2},
		{"error in a choice", []llmtest.Step{llmtest.Raw(200, `{"choices":[{"finish_reason":"error","error":{"code":402,"message":"no credits"}}]}`)}, llm.KindCredits, "créditos", 1},
		{"retried then ok", []llmtest.Step{llmtest.Fail(502, "down"), llmtest.Text("ok")}, "", "", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := llmtest.New(t)
			srv.Add(tc.steps...)
			resp, err := srv.Client().Complete(context.Background(), ask("oi"))
			if n := len(srv.Requests()); n != tc.requests {
				t.Fatalf("%d requests", n)
			}
			if tc.kind == "" {
				if err != nil || resp.Message.Content != "ok" || resp.Attempts != 2 {
					t.Fatal(resp, err)
				}
				return
			}
			e := kindOf(t, err)
			if e.Kind != tc.kind || !strings.Contains(e.Reason(), tc.reason) || llm.Reason(err) != e.Reason() || e.Temporary() != (tc.requests == 2) {
				t.Fatalf("%+v %q", e, e.Reason())
			}
			if !strings.HasPrefix(e.Error(), e.Reason()) || e.Status == 0 {
				t.Fatal(e.Error())
			}
		})
	}
	if llm.Reason(context.Canceled) != "o pedido ao modelo foi cancelado" || llm.Reason(context.DeadlineExceeded) != "a OpenRouter não respondeu a tempo" || llm.Reason(errors.New("x")) == "" || llm.Reason(nil) != "" {
		t.Fatal("reasons")
	}
}

// An empty answer is tried once more, then reported.
func TestEmptyAnswer(t *testing.T) {
	var waits []time.Duration
	defer llm.RecordWaits(&waits)()
	srv := llmtest.New(t)
	c := srv.Client()
	srv.Add(llmtest.Empty(), llmtest.Text("ok"))
	resp, err := c.Complete(context.Background(), ask("oi"))
	if err != nil || resp.Message.Content != "ok" || resp.Attempts != 2 || !reflect.DeepEqual(waits, []time.Duration{5 * time.Millisecond}) {
		t.Fatal(resp, err, waits)
	}
	srv.Add(llmtest.Empty(), llmtest.Text("   ").Ending(llm.FinishStop))
	_, err = c.Complete(context.Background(), ask("oi"))
	if e := kindOf(t, err); e.Kind != llm.KindEmpty || e.Reason() != "o modelo devolveu uma resposta vazia" || len(srv.Requests()) != 4 {
		t.Fatal(err)
	}
}

// The wait before the second attempt is the Retry-After, capped; or the short wait without it.
func TestRetryAfter(t *testing.T) {
	var waits []time.Duration
	defer llm.RecordWaits(&waits)()
	srv := llmtest.New(t)
	srv.Add(llmtest.Fail(429, "x").After("0.02"), llmtest.Text("ok"), llmtest.Fail(429, "x").After("7"), llmtest.Text("ok"), llmtest.Fail(503, "busy").After("1"),
		llmtest.Fail(429, "x").After("60"), llmtest.Text("ok"))
	c := srv.Client()
	for range 3 {
		c.Complete(context.Background(), ask("oi"))
	}
	// The default cap of a configuration with none is 20 s.
	client(t, srv, func(c *llm.Config) { c.MaxRetryAfter = 0 }).Complete(context.Background(), ask("oi"))
	if want := []time.Duration{20 * time.Millisecond, 50 * time.Millisecond, 20 * time.Second}; !reflect.DeepEqual(waits, want) {
		t.Fatal(waits)
	}
	if srv.Pending() != 0 {
		t.Fatal(srv.Pending())
	}
}

// A cancelled context ends the wait between the attempts at once.
func TestContextCancelledDuringWait(t *testing.T) {
	srv := llmtest.New(t)
	srv.Add(llmtest.Fail(502, "down"))
	c := client(t, srv, func(c *llm.Config) { c.RetryWait = 30 * time.Second })
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	_, err := c.Complete(ctx, ask("oi"))
	if !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second || len(srv.Requests()) != 1 {
		t.Fatal(err, time.Since(start))
	}
	// Cancelled during the request itself: the error of the context.
	srv.Add(llmtest.Text("tarde").Wait(3 * time.Second))
	ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err = c.Complete(ctx, ask("oi")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

// The time of one request ends it as a timeout, tried once more.
func TestRequestTimeout(t *testing.T) {
	var waits []time.Duration
	defer llm.RecordWaits(&waits)()
	srv := llmtest.New(t)
	srv.Add(llmtest.Text("tarde").Wait(2*time.Second), llmtest.Text("tarde").Wait(2*time.Second))
	c := client(t, srv, func(c *llm.Config) { c.Timeout = 100 * time.Millisecond })
	_, err := c.Complete(context.Background(), ask("oi"))
	if e := kindOf(t, err); e.Kind != llm.KindTimeout || e.Reason() != "a OpenRouter não respondeu a tempo" || len(srv.Requests()) != 2 {
		t.Fatal(err)
	}
}

// Nobody listening: the network error is "não respondeu", tried once more.
func TestNoServer(t *testing.T) {
	var waits []time.Duration
	defer llm.RecordWaits(&waits)()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	c, err := llm.New(llm.Config{APIKey: llmtest.Key, BaseURL: "http://" + addr + "/api/v1", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Complete(context.Background(), ask("oi"))
	if e := kindOf(t, err); e.Kind != llm.KindUnavailable || e.Reason() != "a OpenRouter não respondeu" || len(waits) != 1 || strings.Contains(e.Error(), llmtest.Key) {
		t.Fatal(err)
	}
}

func collect(deltas *[]llm.Delta) func(llm.Delta) {
	return func(d llm.Delta) { *deltas = append(*deltas, d) }
}

func joined(deltas []llm.Delta, reasoning bool) string {
	var b strings.Builder
	for _, d := range deltas {
		if d.Reasoning == reasoning {
			b.WriteString(d.Text)
		}
	}
	return b.String()
}

// Streaming: arguments in pieces by index, comment lines, reasoning apart from the text, the finish
// reason twice with the usage in the second frame, [DONE].
func TestStream(t *testing.T) {
	var waits []time.Duration
	defer llm.RecordWaits(&waits)()
	srv := llmtest.New(t)
	c := srv.Client()
	usage := llm.Usage{PromptTokens: 900, CompletionTokens: 40, ReasoningTokens: 12, CachedTokens: 512, Cost: 0.0002}
	srv.Add(llmtest.Calls(llmtest.Call("chatcmpl-tool-9", "ler_demanda", `{"id": "QA-1"}`), llmtest.Call("call_b", "listar_contas", `{"ativas": true}`)).
		WithContent("<tool_call>ler_demanda</tool_call>").Think("Preciso ler a demanda.").Pieces(3, true).From("z-ai/glm-5.3", "Wafer").WithUsage(usage))
	r := ask("oi")
	r.Tools = tools
	var deltas []llm.Delta
	resp, err := c.Stream(context.Background(), r, collect(&deltas))
	if err != nil {
		t.Fatal(err)
	}
	want := []llm.ToolCall{{ID: "chatcmpl-tool-9", Name: "ler_demanda", Arguments: `{"id": "QA-1"}`}, {ID: "call_b", Name: "listar_contas", Arguments: `{"ativas": true}`}}
	if !reflect.DeepEqual(resp.Message.ToolCalls, want) || resp.Message.Content != "" || resp.FinishReason != llm.FinishToolCalls {
		t.Fatalf("%+v", resp)
	}
	if resp.Usage != usage || resp.Model != "z-ai/glm-5.3" || resp.Provider != "Wafer" || resp.Reasoning != "Preciso ler a demanda." {
		t.Fatalf("%+v", resp)
	}
	if joined(deltas, true) != "Preciso ler a demanda." || len(deltas) < 3 || !srv.Last().Stream {
		t.Fatalf("%+v", deltas)
	}
	// Text in pieces.
	deltas = nil
	srv.Add(llmtest.Text("A conta coordenadora voltou às 13:00.").Pieces(2, false))
	if resp, err = c.Stream(context.Background(), ask("oi"), collect(&deltas)); err != nil || resp.Message.Content != "A conta coordenadora voltou às 13:00." || joined(deltas, false) != resp.Message.Content || len(deltas) < 10 {
		t.Fatal(resp, err)
	}
	// A failure before any piece was handed over is tried again; the error of the stream (HTTP 200
	// with a top-level error) counts as its status.
	deltas = nil
	srv.Add(llmtest.ErrorIn200(429, "rate limited"), llmtest.Text("ok"))
	if resp, err = c.Stream(context.Background(), ask("oi"), collect(&deltas)); err != nil || resp.Message.Content != "ok" || resp.Attempts != 2 {
		t.Fatal(resp, err)
	}
	// An error in the middle, after text was handed over: not tried again.
	before := len(srv.Requests())
	deltas = nil
	srv.Add(llmtest.Text("um texto comprido o bastante").Pieces(3, false).BreakAfter(3, 502, "provider down"))
	_, err = c.Stream(context.Background(), ask("oi"), collect(&deltas))
	if e := kindOf(t, err); e.Kind != llm.KindUnavailable || len(srv.Requests()) != before+1 || len(deltas) == 0 {
		t.Fatal(err)
	}
	// Cut short (no finish reason, no [DONE]) after text: a temporary error, not tried again.
	before = len(srv.Requests())
	srv.Add(llmtest.Text("um texto comprido").Pieces(3, false).CutAfter(3))
	_, err = c.Stream(context.Background(), ask("oi"), nil)
	if e := kindOf(t, err); e.Kind != llm.KindUnavailable || !e.Temporary() || !strings.Contains(e.Message, "terminou no meio") || len(srv.Requests()) != before+1 {
		t.Fatal(err)
	}
	// Cut short before any text: tried again.
	srv.Add(llmtest.Text("um texto").CutAfter(1), llmtest.Text("ok"))
	if resp, err = c.Stream(context.Background(), ask("oi"), nil); err != nil || resp.Message.Content != "ok" || resp.Attempts != 2 {
		t.Fatal(resp, err)
	}
	// An HTTP error before the stream starts, and an empty streamed answer.
	srv.Add(llmtest.Fail(401, "User not found."))
	if _, err = c.Stream(context.Background(), ask("oi"), nil); kindOf(t, err).Kind != llm.KindAuth {
		t.Fatal(err)
	}
	srv.Add(llmtest.Empty(), llmtest.Empty())
	if _, err = c.Stream(context.Background(), ask("oi"), nil); kindOf(t, err).Kind != llm.KindEmpty {
		t.Fatal(err)
	}
	// Bad arguments assembled from the pieces.
	srv.Add(llmtest.Calls(llmtest.Call("c1", "ler_demanda", `{"id":`)))
	if _, err = c.Stream(context.Background(), r, nil); kindOf(t, err).Kind != llm.KindInvalidResponse {
		t.Fatal(err)
	}
}

// Raw events the fake server does not write: several data lines in one event, a call without index,
// the whole arguments at once, CRLF line ends, and an answer after [DONE] that is never read.
func TestStreamRawEvents(t *testing.T) {
	srv := llmtest.New(t)
	body := ": OPENROUTER PROCESSING\r\n\r\n" +
		`data: {"id":"g","model":"m","provider":"P","choices":[{"delta":{"role":"assistant","content":"Olá, "}}]}` + "\r\n\r\n" +
		`data: {"choices":[{"delta":{"content":"tudo"}}]}` + "\n" +
		"\n" +
		`data: {"choices":[{"delta":{"tool_calls":[{"id":"x1","function":{"name":"ler_demanda","arguments":{"id":"D"}}}]}}]}` + "\n\n" +
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n" +
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"cost":0.5}}` + "\n\n" +
		"data: [DONE]\n\n" +
		`data: {"error":{"code":500,"message":"never read"}}` + "\n\n"
	srv.Add(llmtest.Raw(200, body))
	var deltas []llm.Delta
	resp, err := srv.Client().Stream(context.Background(), ask("oi"), collect(&deltas))
	if err != nil {
		t.Fatal(err)
	}
	if joined(deltas, false) != "Olá, tudo" || resp.Message.Content != "" || len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Arguments != `{"id":"D"}` || resp.Usage.Cost != 0.5 || resp.Provider != "P" {
		t.Fatalf("%+v", resp)
	}
}

// The key never shows in an error, whatever the server or the transport says.
func TestKeyNeverInErrors(t *testing.T) {
	var waits []time.Duration
	defer llm.RecordWaits(&waits)()
	srv := llmtest.New(t)
	c := srv.Client()
	steps := []llmtest.Step{
		llmtest.Fail(400, "invalid key "+llmtest.Key),
		llmtest.Raw(401, "Authorization: Bearer "+llmtest.Key),
		llmtest.Raw(200, "não é JSON "+llmtest.Key),
		llmtest.ErrorIn200(403, "key "+llmtest.Key+" blocked"),
		llmtest.Raw(200, `{"error":{"code":"`+llmtest.Key+`","message":"x","metadata":{"error_type":"`+llmtest.Key+`"}}}`),
		llmtest.Calls(llmtest.Call("c", "ler_demanda", `{"k":`+llmtest.Key)),
	}
	for i, s := range steps {
		srv.Add(s, s)
		_, err := c.Complete(context.Background(), ask("oi"))
		var e *llm.Error
		if err == nil || !errors.As(err, &e) {
			t.Fatal(i, err)
		}
		for _, text := range []string{err.Error(), e.Reason(), llm.Reason(err), e.Message, e.Code, e.Type, fmt.Sprintf("%+v %#v", e, e)} {
			if strings.Contains(text, llmtest.Key) || strings.Contains(text, "llmtest-0000") {
				t.Fatalf("%d: key in %q", i, text)
			}
		}
		for srv.Pending() > 0 {
			c.Complete(context.Background(), ask("oi"))
		}
	}
	// Nor in what describes the configuration.
	cfg := srv.Config()
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("x", "cfg", cfg)
	b, _ := json.Marshal(cfg)
	for _, text := range []string{fmt.Sprint(cfg), fmt.Sprintf("%+v %#v %v", cfg, cfg, &cfg), logged.String(), string(b), fmt.Sprintf("%+v", c.Config())} {
		if strings.Contains(text, llmtest.Key) {
			t.Fatalf("key in %q", text)
		}
	}
	if c.Config().APIKey != "" || c.Config().Model != llmtest.Model {
		t.Fatal(c.Config())
	}
}

// FromEnv: both names (PRAXIS_ first), the defaults, and the errors that name the variable.
func TestFromEnv(t *testing.T) {
	envOf := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	// No key: off, no error, even with other variables.
	if _, ok, err := llm.FromEnv(envOf("PRAXIS_OPENROUTER_MODEL", "a/b")); ok || err != nil {
		t.Fatal(ok, err)
	}
	// The names without the prefix.
	c, ok, err := llm.FromEnv(envOf("OPENROUTER_API_KEY", "sk-or-v1-fora", "OPENROUTER_MODEL", "z-ai/glm-5.3", "OPENROUTER_REASONING_EFFORT", "Medium",
		"OPENROUTER_BASE_URL", "https://openrouter.ai/api/v1/"))
	if !ok || err != nil || c.APIKey != "sk-or-v1-fora" || c.Model != "z-ai/glm-5.3" || c.ReasoningEffort != "medium" || c.BaseURL != llm.DefaultBaseURL || !c.ZDR || c.Host() != "openrouter.ai" {
		t.Fatal(c, ok, err)
	}
	if c.MaxTokens != llm.DefaultMaxTokens || c.Timeout != llm.DefaultTimeout || c.RetryWait != llm.DefaultRetryWait || c.MaxRetryAfter != llm.DefaultMaxRetryAfter || c.Fallbacks != nil || c.Providers != nil {
		t.Fatal(c)
	}
	// PRAXIS_ wins; lists; ZDR off.
	c, ok, err = llm.FromEnv(envOf("PRAXIS_OPENROUTER_API_KEY", "sk-or-v1-dentro", "OPENROUTER_API_KEY", "sk-or-v1-fora", "PRAXIS_OPENROUTER_MODEL", "a/b", "OPENROUTER_MODEL", "c/d",
		"PRAXIS_OPENROUTER_FALLBACK_MODELS", " c/d, ,a/b,e/f,c/d", "OPENROUTER_PROVIDERS", "fireworks, wafer", "PRAXIS_OPENROUTER_ZDR", "não"))
	if !ok || err != nil || c.APIKey != "sk-or-v1-dentro" || c.Model != "a/b" || !reflect.DeepEqual(c.Fallbacks, []string{"c/d", "e/f"}) || !reflect.DeepEqual(c.Providers, []string{"fireworks", "wafer"}) || c.ZDR {
		t.Fatal(c, ok, err)
	}
	if !reflect.DeepEqual(c.Models(), []string{"a/b", "c/d", "e/f"}) || c.BaseURL != llm.DefaultBaseURL {
		t.Fatal(c.Models())
	}
	for _, v := range []string{"0", "false", "OFF", "nao", "NÃO"} {
		if c, _, err := llm.FromEnv(envOf("OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_ZDR", v)); err != nil || c.ZDR {
			t.Fatal(v, err)
		}
	}
	for _, v := range []string{"1", "true", "on", "sim"} {
		if c, _, err := llm.FromEnv(envOf("OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_ZDR", v)); err != nil || !c.ZDR {
			t.Fatal(v, err)
		}
	}
	// Loopback over http is accepted (tests); any other http is not.
	for _, u := range []string{"http://localhost:8080/api/v1", "http://127.0.0.1:9/v1", "http://[::1]:9/v1", "https://proxy.exemplo.test/v1"} {
		if _, ok, err := llm.FromEnv(envOf("OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_BASE_URL", u)); !ok || err != nil {
			t.Fatal(u, err)
		}
	}
	bad := []struct {
		env  []string
		want string
	}{
		{[]string{"OPENROUTER_API_KEY", "k-123456"}, "PRAXIS_OPENROUTER_MODEL (ou OPENROUTER_MODEL) é obrigatória"},
		{[]string{"OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_BASE_URL", "http://openrouter.ai/api/v1"}, "PRAXIS_OPENROUTER_BASE_URL deve usar https"},
		{[]string{"OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_BASE_URL", "http://127.0.0.2/v1"}, "deve usar https"},
		{[]string{"OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_BASE_URL", "https://user:segredo-da-url@openrouter.ai/v1"}, "sem usuário, senha ou parâmetros"},
		{[]string{"OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_BASE_URL", "openrouter.ai"}, "PRAXIS_OPENROUTER_BASE_URL"},
		{[]string{"OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_REASONING_EFFORT", "max"}, "PRAXIS_OPENROUTER_REASONING_EFFORT deve ser low, medium ou high"},
		{[]string{"OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_ZDR", "talvez"}, "PRAXIS_OPENROUTER_ZDR deve ser ligado"},
		{[]string{"OPENROUTER_API_KEY", "k-123 456", "OPENROUTER_MODEL", "a/b"}, "PRAXIS_OPENROUTER_API_KEY tem espaço"},
	}
	for _, b := range bad {
		_, ok, err := llm.FromEnv(envOf(b.env...))
		if ok || err == nil || !strings.Contains(err.Error(), b.want) || strings.Contains(err.Error(), "k-123") || strings.Contains(err.Error(), "segredo-da-url") {
			t.Fatal(b.env, err)
		}
	}
	if names := llm.EnvNames(); len(names) != 16 || names[0] != "PRAXIS_OPENROUTER_API_KEY" || names[1] != "OPENROUTER_API_KEY" {
		t.Fatal(names)
	}
	if !reflect.DeepEqual(llm.KeyEnvNames(), []string{"PRAXIS_OPENROUTER_API_KEY", "OPENROUTER_API_KEY"}) {
		t.Fatal(llm.KeyEnvNames())
	}
	if _, err := llm.New(llm.Config{APIKey: "k-123456", Model: "a/b", BaseURL: "ftp://x"}); err == nil {
		t.Fatal("ftp accepted")
	}
}
