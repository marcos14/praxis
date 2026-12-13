package llm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// Roles of the messages.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Tool choices. Empty sends nothing: the model decides, as with auto.
const (
	ToolChoiceAuto = "auto"
	ToolChoiceNone = "none"
)

// Finish reasons a caller usually looks at.
const (
	FinishStop      = "stop"
	FinishToolCalls = "tool_calls"
	FinishLength    = "length"
)

// Message is one message of the conversation. On the wire it is the OpenAI shape: an assistant
// message that asked for tools has "content": null and "tool_calls"; a tool result has
// "tool_call_id".
type Message struct {
	Role       string
	Content    string
	ToolCalls  []ToolCall // assistant only
	ToolCallID string     // tool only: the id of the call this is the result of
}

// ToolCall is one call of a tool the model asked for. Arguments is the JSON object text of the
// arguments, as the model wrote it (an empty one is "{}").
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// Tool is one tool the model may call. Parameters is the JSON schema of its arguments (an object
// schema; empty: no arguments).
type Tool struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// Schema is the structured output asked for: the model answers with JSON content that follows it
// (response_format json_schema, strict).
type Schema struct {
	Name   string // a-z A-Z 0-9 _ -, at most 64
	Schema json.RawMessage
}

// Request is one request to the model.
type Request struct {
	Messages []Message
	Tools    []Tool
	// ToolChoice: "", ToolChoiceAuto or ToolChoiceNone. It is sent only with tools.
	ToolChoice string
	// Output, when set, asks for a structured answer. Never with tools that may be called (see the
	// package comment): with Tools, ToolChoice must be ToolChoiceNone.
	Output *Schema
	// MaxTokens is the ceiling of the answer, reasoning included; 0: the default of the Config.
	MaxTokens int
}

// Usage is what the request used, as the API reports it.
type Usage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	ReasoningTokens  int     `json:"reasoning_tokens"`
	CachedTokens     int     `json:"cached_tokens"`
	Cost             float64 `json:"cost"` // dollars (usage.cost)
}

// Response is the answer of the model.
type Response struct {
	ID string
	// Message is the assistant message: Content, or ToolCalls (and then Content is empty: some
	// providers put junk in it next to the calls).
	Message Message
	// Reasoning is the reasoning the model showed, when it showed any; never part of the answer.
	Reasoning string
	// FinishReason: FinishStop, FinishToolCalls, FinishLength (the ceiling of tokens ended the answer:
	// the caller decides), content_filter, or empty.
	FinishReason string
	// Model and Provider answered (with fallbacks and routing, they change from call to call).
	Model    string
	Provider string
	Usage    Usage
	// Attempts is how many HTTP requests it took (2 after a temporary failure).
	Attempts int
}

// Truncated says the ceiling of tokens ended the answer.
func (r Response) Truncated() bool { return r.FinishReason == FinishLength }

// Delta is one piece of a streamed answer: text of the answer or, with Reasoning, of the reasoning.
type Delta struct {
	Text      string
	Reasoning bool
}

// ErrToolsWithSchema refuses a request with an output schema and tools that may be called.
var ErrToolsWithSchema = errors.New("pedido ao modelo com ferramentas e formato de resposta juntos: use primeiro as ferramentas, sem formato, e peça a resposta estruturada num pedido final com a escolha de ferramenta \"none\" ou sem ferramentas")

var schemaName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// wire shapes.

type wireFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type wireToolCall struct {
	Index    *int             `json:"index,omitempty"`
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function wireFunctionCall `json:"function"`
}

type wireMessage struct {
	Role       string         `json:"role"`
	Content    *string        `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

// MarshalJSON writes the OpenAI shape.
func (m Message) MarshalJSON() ([]byte, error) {
	w := wireMessage{Role: m.Role, ToolCallID: m.ToolCallID}
	if m.Content != "" || len(m.ToolCalls) == 0 {
		content := m.Content
		w.Content = &content
	}
	for _, c := range m.ToolCalls {
		args := c.Arguments
		if args == "" {
			args = "{}"
		}
		w.ToolCalls = append(w.ToolCalls, wireToolCall{ID: c.ID, Type: "function", Function: wireFunctionCall{Name: c.Name, Arguments: args}})
	}
	return json.Marshal(w)
}

// UnmarshalJSON reads the OpenAI shape (a fake server decodes the requests with it). The arguments of
// a call may come as a JSON string or as the object itself.
func (m *Message) UnmarshalJSON(b []byte) error {
	var w struct {
		Role      string          `json:"role"`
		Content   json.RawMessage `json:"content"`
		ToolCalls []struct {
			ID       string `json:"id"`
			Function struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
		ToolCallID string `json:"tool_call_id"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*m = Message{Role: w.Role, ToolCallID: w.ToolCallID}
	if len(w.Content) > 0 && string(w.Content) != "null" {
		if err := json.Unmarshal(w.Content, &m.Content); err != nil {
			return fmt.Errorf("content: %w", err)
		}
	}
	for _, c := range w.ToolCalls {
		args, err := arguments(c.Function.Arguments)
		if err != nil {
			return err
		}
		m.ToolCalls = append(m.ToolCalls, ToolCall{ID: c.ID, Name: c.Function.Name, Arguments: args})
	}
	return nil
}

// arguments normalizes the arguments of a call to JSON object text: a JSON string holding an object,
// the object itself, or nothing ("{}"). Anything else is an error.
func arguments(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	text := string(raw)
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", fmt.Errorf("argumentos da ferramenta: %w", err)
		}
	}
	if len(bytes.TrimSpace([]byte(text))) == 0 || text == "null" {
		return "{}", nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &obj); err != nil || obj == nil {
		return "", errors.New("argumentos da ferramenta não são um objeto JSON")
	}
	return text, nil
}

type wireFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}

type wireTool struct {
	Type     string       `json:"type"`
	Function wireFunction `json:"function"`
}

var emptyParameters = json.RawMessage(`{"type":"object","properties":{}}`)

// MarshalJSON writes the OpenAI shape of a function tool.
func (t Tool) MarshalJSON() ([]byte, error) {
	p := t.Parameters
	if len(bytes.TrimSpace(p)) == 0 {
		p = emptyParameters
	}
	return json.Marshal(wireTool{Type: "function", Function: wireFunction{Name: t.Name, Description: t.Description, Parameters: p}})
}

// UnmarshalJSON reads the OpenAI shape of a function tool.
func (t *Tool) UnmarshalJSON(b []byte) error {
	var w wireTool
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*t = Tool{Name: w.Function.Name, Description: w.Function.Description, Parameters: w.Function.Parameters}
	return nil
}

// check refuses, before any network call, a request the API would refuse or that would misbehave.
func (r Request) check() error {
	if len(r.Messages) == 0 {
		return errors.New("pedido ao modelo sem mensagens")
	}
	switch r.ToolChoice {
	case "", ToolChoiceAuto, ToolChoiceNone:
	default:
		return fmt.Errorf("escolha de ferramenta inválida %q: use auto, none ou vazio", r.ToolChoice)
	}
	if r.Output != nil && len(r.Tools) > 0 && r.ToolChoice != ToolChoiceNone {
		return ErrToolsWithSchema
	}
	if r.MaxTokens < 0 {
		return errors.New("limite de tokens negativo")
	}
	names := map[string]bool{}
	for _, t := range r.Tools {
		if !schemaName.MatchString(t.Name) {
			return fmt.Errorf("nome de ferramenta inválido %q: use letras, números, _ ou -, até 64", t.Name)
		}
		if names[t.Name] {
			return fmt.Errorf("ferramenta repetida: %s", t.Name)
		}
		names[t.Name] = true
		if len(bytes.TrimSpace(t.Parameters)) > 0 && !json.Valid(t.Parameters) {
			return fmt.Errorf("schema dos parâmetros da ferramenta %s não é JSON válido", t.Name)
		}
	}
	if o := r.Output; o != nil {
		if !schemaName.MatchString(o.Name) {
			return fmt.Errorf("nome do formato de resposta inválido %q: use letras, números, _ ou -, até 64", o.Name)
		}
		if !json.Valid(o.Schema) {
			return errors.New("schema do formato de resposta não é JSON válido")
		}
	}
	for i, m := range r.Messages {
		switch m.Role {
		case RoleSystem, RoleUser:
		case RoleAssistant:
			for _, c := range m.ToolCalls {
				if c.ID == "" || c.Name == "" {
					return fmt.Errorf("mensagem %d: chamada de ferramenta sem id ou nome", i)
				}
				if _, err := arguments(json.RawMessage(quote(c.Arguments))); err != nil {
					return fmt.Errorf("mensagem %d: %w", i, err)
				}
			}
		case RoleTool:
			if m.ToolCallID == "" {
				return fmt.Errorf("mensagem %d: resultado de ferramenta sem tool_call_id", i)
			}
		default:
			return fmt.Errorf("mensagem %d: papel desconhecido %q", i, m.Role)
		}
		if m.Role != RoleAssistant && len(m.ToolCalls) > 0 {
			return fmt.Errorf("mensagem %d: só o assistente chama ferramentas", i)
		}
	}
	return nil
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
