package llmtest

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// recorder keeps the failures the server reports instead of failing the test.
type recorder struct {
	testing.TB
	mu     sync.Mutex
	errors []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

// The server refuses, and reports, the requests the client must never send.
func TestContract(t *testing.T) {
	rec := &recorder{TB: t}
	srv := New(rec)
	srv.Handle(func(Received) Step { return Text("ok") })
	post := func(body string) int {
		r, _ := http.NewRequest("POST", srv.URL+"/api/v1/chat/completions", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+Key)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	msgs := `"model":"m","messages":[{"role":"user","content":"oi"}]`
	tool := `"tools":[{"type":"function","function":{"name":"x","parameters":{"type":"object"}}}]`
	format := `"response_format":{"type":"json_schema","json_schema":{"name":"r","strict":true,"schema":{}}}`
	bad := map[string]string{
		"parallel_tool_calls":     `{` + msgs + `,"parallel_tool_calls":false}`,
		"max_completion_tokens":   `{` + msgs + `,"max_completion_tokens":10}`,
		"campo desconhecido":      `{` + msgs + `,"temperature":0}`,
		"tools e response_format": `{` + msgs + `,` + tool + `,` + format + `}`,
	}
	for want, body := range bad {
		rec.errors = nil
		if code := post(body); code != 400 || len(rec.errors) != 1 || !strings.Contains(rec.errors[0], want) {
			t.Fatal(want, code, rec.errors)
		}
	}
	rec.errors = nil
	if code := post(`{` + msgs + `,` + tool + `,` + format + `,"tool_choice":"none"}`); code != 200 || len(rec.errors) != 0 {
		t.Fatal(code, rec.errors)
	}
	if got := srv.Last(); got.ToolChoice != "none" || len(got.Tools) != 1 || got.ResponseFormat == nil || !got.Authorized {
		t.Fatalf("%+v", got)
	}
	// Another key: 401 as OpenRouter answers, recorded.
	r, _ := http.NewRequest("POST", srv.URL+"/api/v1/chat/completions", strings.NewReader(`{`+msgs+`}`))
	r.Header.Set("Authorization", "Bearer outra")
	res, err := http.DefaultClient.Do(r)
	if err != nil || res.StatusCode != 401 {
		t.Fatal(err, res.StatusCode)
	}
	res.Body.Close()
	if got := srv.Last(); !got.HasAuth || got.Authorized || len(srv.Requests()) != 6 {
		t.Fatalf("%+v", got)
	}
}
