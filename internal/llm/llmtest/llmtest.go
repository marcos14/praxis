// Package llmtest is a fake model server for tests: an httptest server that speaks the chat
// completions API of OpenRouter as measured (whole answers and server-sent events), answers from a
// script of steps or from a function of the request, and records every request it gets.
//
// It also enforces the contract of the client: a request with parallel_tool_calls, with
// max_completion_tokens, with a top-level field the client must not send, or with tools and
// response_format together without tool_choice "none" fails the test and gets a 400.
//
//	srv := llmtest.New(t)
//	srv.Add(llmtest.Calls(llmtest.Call("call_1", "ler_demanda", `{"id":"D-1"}`)), llmtest.Text("pronto"))
//	client := srv.Client()
package llmtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/llm"
)

// Key is the key the fake server expects (Server.Key): recognizable, so a test can assert it never
// shows up in an error or a text.
const Key = "sk-or-v1-llmtest-0000-chave-falsa-nao-use-9f3a"

// Model is the model of Server.Config.
const Model = "fake/modelo-de-teste"

// Step is what the server answers to one request. Build it with the functions below (Text, JSON,
// Calls, Fail, Raw, ErrorIn200, Empty) and the methods that change a copy (After, Wait, From, ...).
type Step struct {
	// The answer: Content (nil: "content": null) and/or tool calls, with the finish reason
	// (empty: tool_calls with calls, stop without).
	Content   *string
	ToolCalls []llm.ToolCall
	Finish    string
	Reasoning string
	Usage     llm.Usage
	// Model and Provider of the answer (empty: the model asked for, and "Fake").
	Model    string
	Provider string

	// Status other than 200 answers Body (empty: the OpenRouter error with Message) with that status;
	// RetryAfter is the Retry-After header. With Error200 the status is 200 and the body carries a
	// top-level error with Code and Message (in a stream, the first chunk is that error).
	Status     int
	Message    string
	Body       string
	RetryAfter string
	Error200   bool
	Code       int

	// Delay before answering (it ends early when the client gives up).
	Delay time.Duration

	// Streaming (when the request asks for it): Piece is the size of the fragments of text and
	// arguments (0: 4); Comments adds comment lines; BreakAt sends an error chunk (Code, Message)
	// after that many data frames (0: never); CutAt ends the body after that many data frames, with no
	// finish reason and no [DONE] (0: never).
	Piece    int
	Comments bool
	BreakAt  int
	CutAt    int
}

// Text answers with text.
func Text(s string) Step { return Step{Content: &s} }

// JSON answers with v as JSON content, indented like the measured answers to a schema.
func JSON(v any) Step {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return Text("\n" + string(b) + "\n")
}

// Calls answers with tool calls and "content": null.
func Calls(calls ...llm.ToolCall) Step { return Step{ToolCalls: calls} }

// Call is one tool call for Calls.
func Call(id, name, arguments string) llm.ToolCall {
	return llm.ToolCall{ID: id, Name: name, Arguments: arguments}
}

// Fail answers with an HTTP error in the shape of OpenRouter: {"error":{"code":status,"message":...}}.
func Fail(status int, message string) Step { return Step{Status: status, Message: message} }

// Raw answers with any body and status, as given; a body that starts with "data:" or ":" (server-sent
// events) goes as text/event-stream.
func Raw(status int, body string) Step { return Step{Status: status, Body: body} }

// ErrorIn200 answers HTTP 200 with a top-level error.
func ErrorIn200(code int, message string) Step {
	return Step{Error200: true, Code: code, Message: message}
}

// Empty answers with no text and no tool call, finish reason stop.
func Empty() Step { return Step{} }

// After sets the Retry-After header of an error.
func (s Step) After(v string) Step { s.RetryAfter = v; return s }

// Wait delays the answer.
func (s Step) Wait(d time.Duration) Step { s.Delay = d; return s }

// From sets the model and the provider of the answer.
func (s Step) From(model, provider string) Step { s.Model, s.Provider = model, provider; return s }

// WithUsage sets the usage of the answer.
func (s Step) WithUsage(u llm.Usage) Step { s.Usage = u; return s }

// WithContent sets the text next to tool calls (the junk some providers send).
func (s Step) WithContent(text string) Step { s.Content = &text; return s }

// Think adds reasoning to the answer.
func (s Step) Think(text string) Step { s.Reasoning = text; return s }

// Ending sets the finish reason.
func (s Step) Ending(reason string) Step { s.Finish = reason; return s }

// Pieces sets the size of the fragments of a stream and turns its comment lines on.
func (s Step) Pieces(n int, comments bool) Step { s.Piece, s.Comments = n, comments; return s }

// BreakAfter sends an error chunk after n data frames of a stream.
func (s Step) BreakAfter(n, code int, message string) Step {
	s.BreakAt, s.Code, s.Message = n, code, message
	return s
}

// CutAfter ends a stream after n data frames, with no finish reason and no [DONE].
func (s Step) CutAfter(n int) Step { s.CutAt = n; return s }

// Received is one request the server got, decoded.
type Received struct {
	Model          string
	Models         []string
	Messages       []llm.Message
	Tools          []llm.Tool
	ToolChoice     string
	ResponseFormat json.RawMessage
	Provider       Provider
	MaxTokens      int
	Reasoning      string // reasoning.effort
	Stream         bool
	// Fields are the top-level fields of the body, raw.
	Fields map[string]json.RawMessage
	Raw    []byte
	// Authorized: the Authorization header was "Bearer " and the key of the server.
	HasAuth    bool
	Authorized bool
}

// Provider is the routing of a request.
type Provider struct {
	RequireParameters bool     `json:"require_parameters"`
	DataCollection    string   `json:"data_collection"`
	ZDR               bool     `json:"zdr"`
	Only              []string `json:"only"`
	Ignore            []string `json:"ignore"`
}

// ToolResults are the results of tools in the messages, by the id of the call.
func (r Received) ToolResults() map[string]string {
	out := map[string]string{}
	for _, m := range r.Messages {
		if m.Role == llm.RoleTool {
			out[m.ToolCallID] = m.Content
		}
	}
	return out
}

// allowed are the top-level fields the client may send.
var allowed = map[string]bool{"model": true, "models": true, "messages": true, "tools": true, "tool_choice": true, "response_format": true,
	"max_tokens": true, "provider": true, "reasoning": true, "stream": true}

// Server is the fake model server.
type Server struct {
	// URL is the root of the server (the API is under /api/v1).
	URL string
	srv *httptest.Server
	// Key is the key it expects; another one gets 401 "User not found.", as OpenRouter answers.
	Key string
	t   testing.TB

	mu       sync.Mutex
	steps    []Step
	handler  func(Received) Step
	received []Received
}

// New starts a fake server, closed at the end of the test.
func New(t testing.TB) *Server {
	s := &Server{Key: Key, t: t}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.srv.URL
	t.Cleanup(s.Close)
	return s
}

// Close stops the server (New already does it at the end of the test).
func (s *Server) Close() { s.srv.Close() }

// Add queues steps: each request takes the next one.
func (s *Server) Add(steps ...Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.steps = append(s.steps, steps...)
}

// Handle sets the function that decides the answer when the queue is empty.
func (s *Server) Handle(f func(Received) Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handler = f
}

// Requests are the requests received, in order.
func (s *Server) Requests() []Received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Received(nil), s.received...)
}

// Last is the latest request received (the zero value when none).
func (s *Server) Last() Received {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.received) == 0 {
		return Received{}
	}
	return s.received[len(s.received)-1]
}

// Pending is how many queued steps no request took yet.
func (s *Server) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.steps)
}

// Config is a configuration of the client pointed at the server, with short waits: a request of 5 s
// at most and retries after a few milliseconds.
func (s *Server) Config() llm.Config {
	return llm.Config{APIKey: s.Key, BaseURL: s.URL + "/api/v1", Model: Model, ZDR: true, MaxTokens: 1024,
		Timeout: 5 * time.Second, RetryWait: 5 * time.Millisecond, MaxRetryAfter: 50 * time.Millisecond}
}

// Client is a client of Config.
func (s *Server) Client() *llm.Client {
	c, err := llm.New(s.Config())
	if err != nil {
		s.t.Fatalf("llmtest: %v", err)
	}
	return c
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/api/v1/chat/completions" {
		s.t.Errorf("llmtest: pedido inesperado %s %s", r.Method, r.URL.Path)
		writeError(w, http.StatusNotFound, 404, "not found", "")
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		s.t.Errorf("llmtest: leitura do pedido: %v", err)
		return
	}
	rec, problem := decode(raw)
	auth := r.Header.Get("Authorization")
	rec.HasAuth = strings.HasPrefix(auth, "Bearer ") && len(auth) > len("Bearer ")
	rec.Authorized = auth == "Bearer "+s.Key
	s.mu.Lock()
	s.received = append(s.received, rec)
	var step Step
	found := false
	if problem == "" && rec.Authorized {
		if len(s.steps) > 0 {
			step, s.steps, found = s.steps[0], s.steps[1:], true
		} else if s.handler != nil {
			h := s.handler
			s.mu.Unlock()
			step, found = h(rec), true
			s.mu.Lock()
		}
	}
	s.mu.Unlock()
	switch {
	case problem != "":
		s.t.Errorf("llmtest: %s", problem)
		writeError(w, http.StatusBadRequest, 400, problem, "")
		return
	case !rec.Authorized:
		writeError(w, http.StatusUnauthorized, 401, "User not found.", "")
		return
	case !found:
		s.t.Errorf("llmtest: pedido %d sem passo no roteiro", len(s.Requests()))
		writeError(w, http.StatusInternalServerError, 500, "llmtest: sem passo no roteiro", "")
		return
	}
	if step.Delay > 0 {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(step.Delay):
		}
	}
	if step.Body != "" {
		if step.RetryAfter != "" {
			w.Header().Set("Retry-After", step.RetryAfter)
		}
		if strings.HasPrefix(step.Body, "data:") || strings.HasPrefix(step.Body, ":") {
			w.Header().Set("Content-Type", "text/event-stream")
		}
		status := step.Status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		fmt.Fprint(w, step.Body)
		return
	}
	if step.Status != 0 && step.Status != http.StatusOK {
		writeError(w, step.Status, step.Status, step.Message, step.RetryAfter)
		return
	}
	if rec.Stream {
		s.stream(w, rec, step)
		return
	}
	if step.Error200 {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": step.Code, "message": step.Message}})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(whole(rec, step))
}

// decode reads a request and checks the contract of the client.
func decode(raw []byte) (Received, string) {
	rec := Received{Raw: raw}
	if err := json.Unmarshal(raw, &rec.Fields); err != nil {
		return rec, "corpo do pedido não é um objeto JSON: " + err.Error()
	}
	var body struct {
		Model          string          `json:"model"`
		Models         []string        `json:"models"`
		Messages       []llm.Message   `json:"messages"`
		Tools          []llm.Tool      `json:"tools"`
		ToolChoice     json.RawMessage `json:"tool_choice"`
		ResponseFormat json.RawMessage `json:"response_format"`
		Provider       Provider        `json:"provider"`
		MaxTokens      int             `json:"max_tokens"`
		Reasoning      *struct {
			Effort string `json:"effort"`
		} `json:"reasoning"`
		Stream bool `json:"stream"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return rec, "pedido com campos inválidos: " + err.Error()
	}
	rec.Model, rec.Models, rec.Messages, rec.Tools, rec.ResponseFormat = body.Model, body.Models, body.Messages, body.Tools, body.ResponseFormat
	rec.Provider, rec.MaxTokens, rec.Stream = body.Provider, body.MaxTokens, body.Stream
	if body.Reasoning != nil {
		rec.Reasoning = body.Reasoning.Effort
	}
	if len(body.ToolChoice) > 0 {
		if err := json.Unmarshal(body.ToolChoice, &rec.ToolChoice); err != nil {
			rec.ToolChoice = string(body.ToolChoice)
		}
	}
	for _, f := range []string{"parallel_tool_calls", "max_completion_tokens"} {
		if _, ok := rec.Fields[f]; ok {
			return rec, "o pedido traz " + f + ", que o cliente nunca deve enviar"
		}
	}
	for f := range rec.Fields {
		if !allowed[f] {
			return rec, "o pedido traz o campo desconhecido " + f
		}
	}
	if len(rec.Tools) > 0 && len(rec.ResponseFormat) > 0 && rec.ToolChoice != llm.ToolChoiceNone {
		return rec, `o pedido traz tools e response_format juntos sem tool_choice "none"`
	}
	if rec.Model == "" || len(rec.Messages) == 0 {
		return rec, "pedido sem model ou sem messages"
	}
	return rec, ""
}

func writeError(w http.ResponseWriter, status, code int, message, retryAfter string) {
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func (s Step) model(rec Received) (string, string) {
	model, provider := s.Model, s.Provider
	if model == "" {
		model = rec.Model
	}
	if provider == "" {
		provider = "Fake"
	}
	return model, provider
}

func (s Step) finish() string {
	switch {
	case s.Finish != "":
		return s.Finish
	case len(s.ToolCalls) > 0:
		return llm.FinishToolCalls
	}
	return llm.FinishStop
}

func usage(u llm.Usage) map[string]any {
	return map[string]any{"prompt_tokens": u.PromptTokens, "completion_tokens": u.CompletionTokens, "total_tokens": u.PromptTokens + u.CompletionTokens,
		"cost": u.Cost, "prompt_tokens_details": map[string]any{"cached_tokens": u.CachedTokens},
		"completion_tokens_details": map[string]any{"reasoning_tokens": u.ReasoningTokens}}
}

type wireCall struct {
	Index    *int   `json:"index,omitempty"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// whole is the body of an answer that is not streamed.
func whole(rec Received, s Step) map[string]any {
	model, provider := s.model(rec)
	message := map[string]any{"role": "assistant", "content": s.Content}
	if s.Reasoning != "" {
		message["reasoning"] = s.Reasoning
	}
	if len(s.ToolCalls) > 0 {
		calls := []wireCall{}
		for i, c := range s.ToolCalls {
			w := wireCall{Index: &i, ID: c.ID, Type: "function"}
			w.Function.Name, w.Function.Arguments = c.Name, c.Arguments
			calls = append(calls, w)
		}
		message["tool_calls"] = calls
	}
	return map[string]any{"id": "gen-llmtest", "object": "chat.completion", "created": time.Now().Unix(), "model": model, "provider": provider,
		"choices": []any{map[string]any{"index": 0, "finish_reason": s.finish(), "native_finish_reason": s.finish(), "message": message}},
		"usage":   usage(s.Usage)}
}

// pieces splits a text in fragments of n runes.
func pieces(text string, n int) []string {
	r := []rune(text)
	out := []string{}
	for len(r) > 0 {
		k := min(n, len(r))
		out = append(out, string(r[:k]))
		r = r[k:]
	}
	return out
}

// stream answers with server-sent events, as measured.
func (s *Server) stream(w http.ResponseWriter, rec Received, step Step) {
	model, provider := step.model(rec)
	n := step.Piece
	if n <= 0 {
		n = 4
	}
	frames := []map[string]any{}
	chunk := func(delta map[string]any, finish any) map[string]any {
		return map[string]any{"id": "gen-llmtest", "object": "chat.completion.chunk", "created": time.Now().Unix(), "model": model, "provider": provider,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
	}
	if step.Error200 {
		frames = append(frames, map[string]any{"error": map[string]any{"code": step.Code, "message": step.Message},
			"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "error"}}})
	} else {
		frames = append(frames, chunk(map[string]any{"role": "assistant", "content": ""}, nil))
		for _, p := range pieces(step.Reasoning, n) {
			frames = append(frames, chunk(map[string]any{"role": "assistant", "content": "", "reasoning": p}, nil))
		}
		if step.Content != nil {
			for _, p := range pieces(*step.Content, n) {
				frames = append(frames, chunk(map[string]any{"role": "assistant", "content": p}, nil))
			}
		}
		for i, c := range step.ToolCalls {
			first := wireCall{Index: &i, ID: c.ID, Type: "function"}
			first.Function.Name = c.Name
			frames = append(frames, chunk(map[string]any{"role": "assistant", "tool_calls": []wireCall{first}}, nil))
			for _, p := range pieces(c.Arguments, n) {
				more := wireCall{Index: &i}
				more.Function.Arguments = p
				frames = append(frames, chunk(map[string]any{"role": "assistant", "tool_calls": []wireCall{more}}, nil))
			}
		}
		frames = append(frames, chunk(map[string]any{"role": "assistant", "content": ""}, step.finish()))
		last := chunk(map[string]any{"role": "assistant", "content": ""}, step.finish())
		last["usage"] = usage(step.Usage)
		frames = append(frames, last)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flush := func() {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	if step.Comments {
		fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n")
		flush()
	}
	for i, f := range frames {
		if step.CutAt > 0 && i >= step.CutAt {
			return
		}
		if step.BreakAt > 0 && i >= step.BreakAt {
			b, _ := json.Marshal(map[string]any{"error": map[string]any{"code": step.Code, "message": step.Message},
				"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "error"}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			flush()
			return
		}
		b, _ := json.Marshal(f)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if step.Comments && i == len(frames)/2 {
			fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n")
		}
		flush()
	}
	if step.Error200 {
		return
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	flush()
}
