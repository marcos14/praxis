package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

// Limits of what is read from an answer.
const (
	maxBody      = 16 << 20 // a whole answer
	maxErrorBody = 64 << 10 // the body of an error
)

// sleep waits d or until ctx ends; tests replace it to see the waits without waiting.
var sleep = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Client sends requests to the model. It is safe for concurrent use.
type Client struct {
	cfg      Config
	http     *http.Client
	endpoint string
}

// New checks the configuration and makes a client.
func New(c Config) (*Client, error) {
	if err := c.normalize(); err != nil {
		return nil, err
	}
	hc := &http.Client{
		// Never follow a redirect: the Authorization header would go with it.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Client{cfg: c, http: hc, endpoint: c.BaseURL + "/chat/completions"}, nil
}

// Config is the configuration in use, without the key.
func (c *Client) Config() Config {
	out := c.cfg
	out.APIKey = ""
	out.Fallbacks = append([]string(nil), c.cfg.Fallbacks...)
	out.Providers = append([]string(nil), c.cfg.Providers...)
	out.IgnoreProviders = append([]string(nil), c.cfg.IgnoreProviders...)
	return out
}

// Complete sends one request and waits for the whole answer.
func (c *Client) Complete(ctx context.Context, r Request) (Response, error) {
	return c.run(ctx, r, nil)
}

// Stream sends one request over server-sent events and calls fn with each piece of text of the
// answer and, flagged, of the reasoning, as they arrive; it returns the whole Response at the end.
// The Response is what counts: when the answer ends with tool calls its Content is empty, even if some
// text was already handed to fn. A temporary failure is tried again only when nothing was handed to
// fn yet. fn may be nil.
func (c *Client) Stream(ctx context.Context, r Request, fn func(Delta)) (Response, error) {
	if fn == nil {
		fn = func(Delta) {}
	}
	return c.run(ctx, r, fn)
}

// run sends the request and, after a temporary failure, once more.
func (c *Client) run(ctx context.Context, r Request, fn func(Delta)) (Response, error) {
	if err := r.check(); err != nil {
		return Response{}, err
	}
	body, err := json.Marshal(c.body(r, fn != nil))
	if err != nil {
		return Response{}, err
	}
	for attempt := 1; ; attempt++ {
		delivered := false
		var call func(Delta)
		if fn != nil {
			call = func(d Delta) { delivered = true; fn(d) }
		}
		resp, err := c.once(ctx, body, call)
		if err == nil {
			resp.Attempts = attempt
			return resp, nil
		}
		var e *Error
		if attempt > 1 || delivered || !errors.As(err, &e) || !e.Temporary() || ctx.Err() != nil {
			return Response{}, err
		}
		wait := c.cfg.RetryWait
		if e.RetryAfter > 0 {
			wait = min(e.RetryAfter, c.cfg.MaxRetryAfter)
		}
		if err := sleep(ctx, wait); err != nil {
			return Response{}, err
		}
	}
}

type wireRequest struct {
	Model          string         `json:"model"`
	Models         []string       `json:"models,omitempty"`
	Messages       []Message      `json:"messages"`
	Tools          []Tool         `json:"tools,omitempty"`
	ToolChoice     string         `json:"tool_choice,omitempty"`
	ResponseFormat *wireFormat    `json:"response_format,omitempty"`
	MaxTokens      int            `json:"max_tokens"`
	Provider       wireProvider   `json:"provider"`
	Reasoning      *wireReasoning `json:"reasoning,omitempty"`
	Stream         bool           `json:"stream,omitempty"`
}

type wireFormat struct {
	Type       string         `json:"type"`
	JSONSchema wireJSONSchema `json:"json_schema"`
}

type wireJSONSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type wireProvider struct {
	RequireParameters bool     `json:"require_parameters"`
	DataCollection    string   `json:"data_collection"`
	ZDR               bool     `json:"zdr,omitempty"`
	Only              []string `json:"only,omitempty"`
	Ignore            []string `json:"ignore,omitempty"`
}

type wireReasoning struct {
	Effort string `json:"effort"`
}

// body is what goes on the wire. Never parallel_tool_calls nor max_completion_tokens: with
// require_parameters, a parameter few endpoints list leaves the request with one provider or none.
func (c *Client) body(r Request, stream bool) wireRequest {
	w := wireRequest{Model: c.cfg.Model, Messages: r.Messages, MaxTokens: r.MaxTokens, Stream: stream,
		Provider: wireProvider{RequireParameters: true, DataCollection: "deny", ZDR: c.cfg.ZDR, Only: c.cfg.Providers, Ignore: c.cfg.IgnoreProviders}}
	if len(c.cfg.Fallbacks) > 0 {
		w.Models = c.cfg.Models()
	}
	if w.MaxTokens == 0 {
		w.MaxTokens = c.cfg.MaxTokens
	}
	if len(r.Tools) > 0 {
		w.Tools, w.ToolChoice = r.Tools, r.ToolChoice
	}
	if o := r.Output; o != nil {
		w.ResponseFormat = &wireFormat{Type: "json_schema", JSONSchema: wireJSONSchema{Name: o.Name, Strict: true, Schema: o.Schema}}
	}
	if c.cfg.ReasoningEffort != "" {
		w.Reasoning = &wireReasoning{Effort: c.cfg.ReasoningEffort}
	}
	return w
}

// once is one HTTP request. With fn the answer is read as a stream.
func (c *Client) once(ctx context.Context, body []byte, fn func(Delta)) (Response, error) {
	actx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(actx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Response{}, c.transport(ctx, actx, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	if fn != nil {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return Response{}, c.transport(ctx, actx, err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return Response{}, redirected(res.StatusCode)
	}
	if res.StatusCode != http.StatusOK {
		b, err := io.ReadAll(io.LimitReader(res.Body, maxErrorBody))
		if err != nil && len(b) == 0 {
			return Response{}, c.transport(ctx, actx, err)
		}
		return Response{}, c.httpError(res.StatusCode, res.Header, b)
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if fn != nil && media == "text/event-stream" {
		resp, err := c.readStream(res.Body, fn)
		if err != nil {
			if _, ok := err.(*Error); !ok {
				return Response{}, c.transport(ctx, actx, err)
			}
		}
		return resp, err
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return Response{}, c.transport(ctx, actx, err)
	}
	return c.parse(b)
}

// transport is the error of a request that got no complete answer: the context of the caller ended
// (its own error), the time of the request ended, or the network failed.
func (c *Client) transport(ctx, actx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(actx.Err(), context.DeadlineExceeded) {
		return &Error{Kind: KindTimeout, Message: "sem resposta em " + c.cfg.Timeout.String()}
	}
	return &Error{Kind: KindUnavailable, Message: c.scrub(err.Error())}
}

type wireUsage struct {
	PromptTokens        int      `json:"prompt_tokens"`
	CompletionTokens    int      `json:"completion_tokens"`
	Cost                *float64 `json:"cost"`
	PromptTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u *wireUsage) usage() Usage {
	if u == nil {
		return Usage{}
	}
	out := Usage{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens}
	if u.Cost != nil {
		out.Cost = *u.Cost
	}
	if u.PromptTokensDetails != nil {
		out.CachedTokens = u.PromptTokensDetails.CachedTokens
	}
	if u.CompletionTokensDetails != nil {
		out.ReasoningTokens = u.CompletionTokensDetails.ReasoningTokens
	}
	return out
}

type wireResponse struct {
	ID       string     `json:"id"`
	Model    string     `json:"model"`
	Provider string     `json:"provider"`
	Error    *wireError `json:"error"`
	Usage    *wireUsage `json:"usage"`
	Choices  []struct {
		FinishReason *string    `json:"finish_reason"`
		Error        *wireError `json:"error"`
		Message      struct {
			Content   *string `json:"content"`
			Reasoning *string `json:"reasoning"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Function struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
}

// parse reads a whole answer.
func (c *Client) parse(b []byte) (Response, error) {
	var w wireResponse
	if err := json.Unmarshal(b, &w); err != nil {
		return Response{}, &Error{Kind: KindInvalidResponse, Status: http.StatusOK, Message: "JSON inválido: " + c.scrub(err.Error())}
	}
	if w.Error != nil {
		return Response{}, c.apiError(w.Error)
	}
	if len(w.Choices) == 0 {
		return Response{}, &Error{Kind: KindInvalidResponse, Status: http.StatusOK, Message: "resposta sem choices"}
	}
	ch := w.Choices[0]
	if ch.Error != nil {
		return Response{}, c.apiError(ch.Error)
	}
	resp := Response{ID: w.ID, Model: w.Model, Provider: w.Provider, Usage: w.Usage.usage(), Message: Message{Role: RoleAssistant}}
	if ch.FinishReason != nil {
		resp.FinishReason = *ch.FinishReason
	}
	if ch.Message.Reasoning != nil {
		resp.Reasoning = *ch.Message.Reasoning
	}
	calls := []ToolCall{}
	for i, tc := range ch.Message.ToolCalls {
		call, err := c.call(i, tc.ID, tc.Function.Name, tc.Function.Arguments)
		if err != nil {
			return Response{}, err
		}
		calls = append(calls, call)
	}
	content := ""
	if ch.Message.Content != nil {
		content = *ch.Message.Content
	}
	return c.finish(resp, content, calls)
}

// call checks one tool call of an answer.
func (c *Client) call(i int, id, name string, raw json.RawMessage) (ToolCall, error) {
	if strings.TrimSpace(name) == "" {
		return ToolCall{}, &Error{Kind: KindInvalidResponse, Status: http.StatusOK, Message: "chamada de ferramenta sem nome"}
	}
	args, err := arguments(raw)
	if err != nil {
		return ToolCall{}, &Error{Kind: KindInvalidResponse, Status: http.StatusOK, Message: c.scrub(err.Error() + " (" + name + ")")}
	}
	if id == "" {
		// The id goes back with the result; an answer without one gets its own.
		id = fmt.Sprintf("call_%d", i+1)
	}
	return ToolCall{ID: id, Name: name, Arguments: args}, nil
}

// finish applies the rules shared by a whole answer and a stream: with tool calls the text is
// ignored (some providers put junk in it); no text and no call is an empty answer, unless the
// ceiling of tokens ended it, which the caller decides.
func (c *Client) finish(resp Response, content string, calls []ToolCall) (Response, error) {
	if len(calls) > 0 {
		resp.Message.ToolCalls = calls
		return resp, nil
	}
	resp.Message.Content = content
	if strings.TrimSpace(content) == "" && (resp.FinishReason == "" || resp.FinishReason == FinishStop || resp.FinishReason == FinishToolCalls) {
		return Response{}, &Error{Kind: KindEmpty, Status: http.StatusOK, Message: "resposta vazia"}
	}
	return resp, nil
}
