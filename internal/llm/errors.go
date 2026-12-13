package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/security"
)

// Kind is the class of a failure of the model.
type Kind string

const (
	KindAuth            Kind = "auth"             // 401: the key was refused
	KindCredits         Kind = "credits"          // 402: no credits left
	KindForbidden       Kind = "forbidden"        // 403: permission, moderation or guardrail
	KindRateLimit       Kind = "rate_limit"       // 429
	KindNoProvider      Kind = "no_provider"      // 503, or 404 saying so: no provider meets the routing
	KindUnavailable     Kind = "unavailable"      // other 5xx, a network error, a stream cut short
	KindTimeout         Kind = "timeout"          // 408, 524, or the request passed Config.Timeout
	KindBadRequest      Kind = "bad_request"      // 400 and other 4xx: the request itself is wrong
	KindInvalidResponse Kind = "invalid_response" // the answer could not be read
	KindEmpty           Kind = "empty"            // no text and no tool call
)

// Error is a failure of the model or of the API. Message is what the API said, scrubbed of the key;
// Reason is the cause in plain Portuguese.
type Error struct {
	Kind   Kind
	Status int    // HTTP status (0: no answer); for an error inside an HTTP 200, its code
	Code   string // the code of the API's error, when it sent one
	Type   string // metadata.error_type, when sent (context_length_exceeded, ...)
	// Message is the message of the API or of the transport, without the key.
	Message string
	// RetryAfter is the wait the server asked for (Retry-After), when it asked.
	RetryAfter time.Duration
}

// Error is the reason followed by the technical detail, for the logs.
func (e *Error) Error() string {
	detail := string(e.Kind)
	if e.Status > 0 {
		detail = fmt.Sprintf("HTTP %d, %s", e.Status, e.Kind)
	}
	if e.Message != "" {
		detail += ": " + e.Message
	}
	return e.Reason() + " (" + detail + ")"
}

// Temporary says a new attempt may work: rate limit, provider down, timeout, empty answer.
func (e *Error) Temporary() bool {
	switch e.Kind {
	case KindRateLimit, KindUnavailable, KindTimeout, KindEmpty:
		return true
	}
	return false
}

// Reason is the cause in plain Portuguese, for the screen.
func (e *Error) Reason() string {
	switch e.Kind {
	case KindAuth:
		return "a chave da OpenRouter foi recusada"
	case KindCredits:
		return "os créditos da OpenRouter acabaram"
	case KindForbidden:
		return "a OpenRouter negou o pedido (permissão ou moderação)" + e.said()
	case KindRateLimit:
		if e.RetryAfter > 0 {
			return fmt.Sprintf("a OpenRouter limitou os pedidos; tente de novo em %d s", int(math.Ceil(e.RetryAfter.Seconds())))
		}
		return "a OpenRouter limitou os pedidos; tente de novo em instantes"
	case KindNoProvider:
		return "nenhum provedor do modelo aceita os parâmetros pedidos (ferramentas, schema ou sem retenção de dados)"
	case KindUnavailable:
		if e.Status == 0 {
			return "a OpenRouter não respondeu"
		}
		return "a OpenRouter ou o provedor do modelo está fora do ar ou sobrecarregado"
	case KindTimeout:
		return "a OpenRouter não respondeu a tempo"
	case KindBadRequest:
		if strings.Contains(e.Type, "context_length") || strings.Contains(strings.ToLower(e.Message), "context length") {
			return "o pedido passou do tamanho que o modelo aceita"
		}
		return "a OpenRouter recusou o pedido (modelo ou parâmetros inválidos)" + e.said()
	case KindInvalidResponse:
		return "a resposta do modelo veio num formato que não dá para ler" + e.said()
	case KindEmpty:
		return "o modelo devolveu uma resposta vazia"
	}
	return "falha ao falar com a OpenRouter"
}

// said is what the API said, short, for the reasons that are not actionable without it.
func (e *Error) said() string {
	m := strings.TrimSpace(e.Message)
	if m == "" {
		return ""
	}
	if r := []rune(m); len(r) > 160 {
		m = string(r[:160]) + "…"
	}
	return ": " + m
}

// Reason is the cause of any error of this package in plain Portuguese: the reason of an *Error,
// the cancellation or the end of the time of the context, or a generic sentence. It never carries the
// key (the errors of this package never do).
func Reason(err error) string {
	var e *Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &e):
		return e.Reason()
	case errors.Is(err, context.Canceled):
		return "o pedido ao modelo foi cancelado"
	case errors.Is(err, context.DeadlineExceeded):
		return "a OpenRouter não respondeu a tempo"
	case errors.Is(err, ErrToolsWithSchema):
		return "o pedido ao modelo foi montado errado (ferramentas e formato de resposta juntos)"
	}
	return "falha ao falar com a OpenRouter"
}

// wireError is the error object of the API.
type wireError struct {
	Code     json.RawMessage `json:"code"`
	Message  string          `json:"message"`
	Metadata map[string]any  `json:"metadata"`
}

// scrub removes the key and any other known secret pattern from a text, collapses its spaces and
// makes it short.
func (c *Client) scrub(text string) string {
	text = security.Redact(text, c.cfg.APIKey)
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 400 {
		text = string(r[:400]) + "…"
	}
	return text
}

// httpError is the error of an answer with a status other than 200.
func (c *Client) httpError(status int, header http.Header, body []byte) *Error {
	e := &Error{Status: status, RetryAfter: retryAfter(header.Get("Retry-After"))}
	var w struct {
		Error *wireError `json:"error"`
	}
	parsed := json.Unmarshal(body, &w) == nil && w.Error != nil
	if parsed {
		c.fill(e, w.Error)
	} else {
		e.Message = c.scrub(string(body))
	}
	e.Kind = kindOf(status, e.Message, parsed)
	return refine(e)
}

// apiError is an error the API sent inside an HTTP 200 (top level or in a choice): its code is the
// status it stands for.
func (c *Client) apiError(w *wireError) *Error {
	e := &Error{}
	c.fill(e, w)
	if n, err := strconv.Atoi(e.Code); err == nil {
		e.Status = n
	}
	if e.Status == 0 {
		// No code: a failure of the provider in the middle of the answer.
		e.Kind = KindUnavailable
		e.Status = http.StatusOK
		return e
	}
	e.Kind = kindOf(e.Status, e.Message, true)
	return refine(e)
}

func (c *Client) fill(e *Error, w *wireError) {
	e.Message = c.scrub(w.Message)
	if code := strings.Trim(string(w.Code), `"`); code != "" && code != "null" {
		e.Code = c.scrub(code)
	}
	if t, ok := w.Metadata["error_type"].(string); ok {
		e.Type = c.scrub(t)
	}
}

// kindOf classifies a status. A 503 is "no provider" when the API itself answered (its JSON error);
// a 503 with any other body came from something in the way and is a provider down.
func kindOf(status int, message string, api bool) Kind {
	lower := strings.ToLower(message)
	switch {
	case status == http.StatusUnauthorized:
		return KindAuth
	case status == http.StatusPaymentRequired:
		return KindCredits
	case status == http.StatusForbidden:
		return KindForbidden
	case status == http.StatusTooManyRequests:
		return KindRateLimit
	case status == http.StatusServiceUnavailable && api:
		return KindNoProvider
	case status == http.StatusNotFound && (strings.Contains(lower, "no endpoints") || strings.Contains(lower, "no provider") || strings.Contains(lower, "no allowed providers")):
		return KindNoProvider
	case status == http.StatusRequestTimeout || status == 524:
		return KindTimeout
	case status >= 500:
		return KindUnavailable
	}
	return KindBadRequest
}

// refine tells a provider overloaded or down for now (503 with that type, worth one more attempt)
// from a routing no provider meets.
func refine(e *Error) *Error {
	if e.Kind == KindNoProvider && (strings.Contains(e.Type, "overloaded") || strings.Contains(e.Type, "provider_unavailable")) {
		e.Kind = KindUnavailable
	}
	return e
}

// redirected is the error of a redirect, which is never followed: the key would go elsewhere.
func redirected(status int) *Error {
	return &Error{Kind: KindBadRequest, Status: status, Message: "redirecionamento recusado; confira " + EnvBaseURL}
}

// retryAfter reads a Retry-After header: seconds or an HTTP date.
func retryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil {
		if n <= 0 {
			return 0
		}
		return time.Duration(n * float64(time.Second))
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}
