package llm

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
)

// The stream (server-sent events), as measured: "data: <json>" lines with a blank line between
// events, ": ..." comment lines, "data: [DONE]" at the end. The arguments of a tool call arrive in
// pieces, accumulated by index (the first piece brings the id and the name with empty arguments). The
// reasoning arrives in delta.reasoning. The finish reason comes twice: the second frame carries the
// usage. An error in the middle keeps the HTTP 200 and comes as a chunk with a top-level "error".

type wireChunk struct {
	ID       string     `json:"id"`
	Model    string     `json:"model"`
	Provider string     `json:"provider"`
	Error    *wireError `json:"error"`
	Usage    *wireUsage `json:"usage"`
	Choices  []struct {
		FinishReason *string    `json:"finish_reason"`
		Error        *wireError `json:"error"`
		Delta        struct {
			Content   *string `json:"content"`
			Reasoning *string `json:"reasoning"`
			ToolCalls []struct {
				Index    *int   `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
}

type callBuilder struct {
	id, name string
	args     strings.Builder
}

type streamState struct {
	resp      Response
	content   strings.Builder
	reasoning strings.Builder
	calls     map[int]*callBuilder
	last      int
	done      bool
}

// readStream reads the events of a streamed answer and assembles the Response.
func (c *Client) readStream(body io.Reader, fn func(Delta)) (Response, error) {
	r := bufio.NewReader(io.LimitReader(body, maxBody))
	st := &streamState{calls: map[int]*callBuilder{}, last: -1}
	st.resp.Message.Role = RoleAssistant
	var data []string
	// event handles the data of one event; true at [DONE].
	event := func() (bool, error) {
		if len(data) == 0 {
			return false, nil
		}
		payload := strings.Join(data, "\n")
		data = data[:0]
		if strings.TrimSpace(payload) == "[DONE]" {
			return true, nil
		}
		return false, c.chunk(st, []byte(payload), fn)
	}
	for !st.done {
		line, rerr := r.ReadString('\n')
		if line != "" {
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				done, err := event()
				if err != nil {
					return Response{}, err
				}
				st.done = done
			case strings.HasPrefix(line, ":"):
				// A comment, such as ": OPENROUTER PROCESSING".
			case strings.HasPrefix(line, "data:"):
				v := strings.TrimPrefix(line, "data:")
				data = append(data, strings.TrimPrefix(v, " "))
			}
		}
		if rerr == io.EOF {
			done, err := event()
			if err != nil {
				return Response{}, err
			}
			st.done = st.done || done
			break
		}
		if rerr != nil {
			return Response{}, rerr
		}
	}
	if !st.done && st.resp.FinishReason == "" {
		return Response{}, &Error{Kind: KindUnavailable, Status: http.StatusOK, Message: "a resposta em streaming terminou no meio"}
	}
	st.resp.Reasoning = st.reasoning.String()
	indexes := make([]int, 0, len(st.calls))
	for i := range st.calls {
		indexes = append(indexes, i)
	}
	sort.Ints(indexes)
	calls := []ToolCall{}
	for n, i := range indexes {
		b := st.calls[i]
		call, err := c.call(n, b.id, b.name, json.RawMessage(quote(b.args.String())))
		if err != nil {
			return Response{}, err
		}
		calls = append(calls, call)
	}
	return c.finish(st.resp, st.content.String(), calls)
}

// chunk applies one chunk of the stream.
func (c *Client) chunk(st *streamState, b []byte, fn func(Delta)) error {
	var w wireChunk
	if err := json.Unmarshal(b, &w); err != nil {
		return &Error{Kind: KindInvalidResponse, Status: http.StatusOK, Message: "pedaço do streaming com JSON inválido: " + c.scrub(err.Error())}
	}
	if w.Error != nil {
		return c.apiError(w.Error)
	}
	if w.ID != "" {
		st.resp.ID = w.ID
	}
	if w.Model != "" {
		st.resp.Model = w.Model
	}
	if w.Provider != "" {
		st.resp.Provider = w.Provider
	}
	if w.Usage != nil {
		st.resp.Usage = w.Usage.usage()
	}
	if len(w.Choices) == 0 {
		return nil
	}
	ch := w.Choices[0]
	if ch.Error != nil {
		return c.apiError(ch.Error)
	}
	if ch.FinishReason != nil && *ch.FinishReason != "" {
		if *ch.FinishReason == "error" {
			return &Error{Kind: KindUnavailable, Status: http.StatusOK, Message: "o provedor encerrou a resposta com erro"}
		}
		st.resp.FinishReason = *ch.FinishReason
	}
	d := ch.Delta
	if d.Reasoning != nil && *d.Reasoning != "" {
		st.reasoning.WriteString(*d.Reasoning)
		fn(Delta{Text: *d.Reasoning, Reasoning: true})
	}
	if d.Content != nil && *d.Content != "" {
		st.content.WriteString(*d.Content)
		fn(Delta{Text: *d.Content})
	}
	for _, tc := range d.ToolCalls {
		i := st.last
		switch {
		case tc.Index != nil:
			i = *tc.Index
		case tc.ID != "" || i < 0:
			// No index: a call with a new id is a new call; a piece without id goes to the last one.
			i = len(st.calls)
			for k, b := range st.calls {
				if b.id == tc.ID && tc.ID != "" {
					i = k
				}
			}
		}
		b := st.calls[i]
		if b == nil {
			b = &callBuilder{}
			st.calls[i] = b
		}
		st.last = i
		if tc.ID != "" {
			b.id = tc.ID
		}
		if tc.Function.Name != "" && b.name == "" {
			b.name = tc.Function.Name
		}
		raw := bytes.TrimSpace(tc.Function.Arguments)
		switch {
		case len(raw) == 0 || string(raw) == "null":
		case raw[0] == '"':
			var piece string
			if err := json.Unmarshal(raw, &piece); err != nil {
				return &Error{Kind: KindInvalidResponse, Status: http.StatusOK, Message: "argumentos da ferramenta com JSON inválido no streaming"}
			}
			b.args.WriteString(piece)
		default:
			// The whole object at once.
			b.args.Write(raw)
		}
	}
	return nil
}
