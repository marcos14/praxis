package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/llm"
)

// The model of the coordinator (docs/COORDENADOR-ATIVO.md 3.1, phase B): the page Coordenador tests
// the model configured in the environment with one minimal request.

var (
	// modelTestTimeout bounds the test, under the write timeout of the server (30 s).
	modelTestTimeout = 25 * time.Second
	modelTestPrompt  = "Responda apenas: ok"
)

// modelTestTokens is the ceiling of the answer of the test: a reasoning model counts its reasoning in
// it, so it is not tiny; it costs a fraction of a cent.
const modelTestTokens = 512

type modelTestResult struct {
	OK               bool    `json:"ok"`
	Model            string  `json:"model"`
	Provider         string  `json:"provider,omitempty"`
	MS               int64   `json:"ms"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	Cost             float64 `json:"cost"`
	// Answer is the start of what the model answered, for a person to see it is alive.
	Answer string `json:"answer,omitempty"`
	// Error is the reason of a failure in plain Portuguese, never with the key.
	Error string `json:"error,omitempty"`
}

// testModel: POST /coordinator/model/test sends one minimal request to the model (no tools, a small
// ceiling) and says who answered, how fast and for how much, or why it failed (200 with ok false).
// 409 when no model is configured or a test is already running.
func (s *Server) testModel(w http.ResponseWriter, r *http.Request) {
	if s.Engine == nil || s.Engine.LLM == nil {
		problem(w, 409, errors.New("nenhum modelo configurado: defina PRAXIS_OPENROUTER_API_KEY e PRAXIS_OPENROUTER_MODEL no .env e reinicie o controlador"))
		return
	}
	if !s.modelMu.TryLock() {
		problem(w, 409, errors.New("um teste do modelo já está em andamento"))
		return
	}
	defer s.modelMu.Unlock()
	c := s.Engine.LLM
	ctx, cancel := context.WithTimeout(r.Context(), modelTestTimeout)
	defer cancel()
	start := time.Now()
	resp, err := c.Complete(ctx, llm.Request{Messages: []llm.Message{{Role: llm.RoleUser, Content: modelTestPrompt}}, MaxTokens: modelTestTokens})
	out := modelTestResult{Model: c.Config().Model, MS: time.Since(start).Milliseconds()}
	if err != nil {
		out.Error = llm.Reason(err)
		respond(w, 200, out)
		return
	}
	out.OK, out.Provider = true, resp.Provider
	// The test spends too: it counts in the spend of the day (engine/coordmodel.go).
	s.Engine.RecordModelUse(engine.ModelForTest, 1, resp.Usage, 0)
	if resp.Model != "" {
		out.Model = resp.Model
	}
	out.PromptTokens, out.CompletionTokens, out.Cost = resp.Usage.PromptTokens, resp.Usage.CompletionTokens, resp.Usage.Cost
	answer := strings.Join(strings.Fields(resp.Message.Content), " ")
	if a := []rune(answer); len(a) > 80 {
		answer = string(a[:80]) + "…"
	}
	out.Answer = answer
	if answer == "" && resp.Truncated() {
		out.Answer = "(o limite de tokens do teste acabou antes do texto: o modelo respondeu, mas gastou o limite pensando)"
	}
	respond(w, 200, out)
}
