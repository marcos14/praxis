package llm_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/llm/llmtest"
)

// The providers to exclude go as provider.ignore in every request, streamed or not, and compose with
// the allow list: a slug in both is ignored. Read under both names; never every allowed one ignored.
func TestIgnoreProviders(t *testing.T) {
	envOf := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	c, ok, err := llm.FromEnv(envOf("OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_PROVIDERS", "fireworks, wafer, Novita",
		"OPENROUTER_IGNORE_PROVIDERS", " novita, ,chutes,novita"))
	if !ok || err != nil || !reflect.DeepEqual(c.Providers, []string{"fireworks", "wafer"}) || !reflect.DeepEqual(c.IgnoreProviders, []string{"novita", "chutes"}) {
		t.Fatal(c, ok, err)
	}
	if c, _, err := llm.FromEnv(envOf("PRAXIS_OPENROUTER_API_KEY", "k-123456", "PRAXIS_OPENROUTER_MODEL", "a/b", "PRAXIS_OPENROUTER_IGNORE_PROVIDERS", "chutes",
		"OPENROUTER_IGNORE_PROVIDERS", "outro")); err != nil || !reflect.DeepEqual(c.IgnoreProviders, []string{"chutes"}) || c.Providers != nil {
		t.Fatal(c, err)
	}
	if _, ok, err := llm.FromEnv(envOf("OPENROUTER_API_KEY", "k-123456", "OPENROUTER_MODEL", "a/b", "OPENROUTER_PROVIDERS", "chutes",
		"OPENROUTER_IGNORE_PROVIDERS", "Chutes")); ok || err == nil || !strings.Contains(err.Error(), "PRAXIS_OPENROUTER_IGNORE_PROVIDERS") {
		t.Fatal(ok, err)
	}
	if !strings.Contains(c.String(), "IgnoreProviders:[novita chutes]") {
		t.Fatal(c.String())
	}

	srv := llmtest.New(t)
	cl := client(t, srv, func(cfg *llm.Config) {
		cfg.Providers = []string{"fireworks", "chutes"}
		cfg.IgnoreProviders = []string{"chutes"}
	})
	if got := cl.Config(); !reflect.DeepEqual(got.IgnoreProviders, []string{"chutes"}) || !reflect.DeepEqual(got.Providers, []string{"fireworks"}) {
		t.Fatal(got)
	}
	srv.Add(llmtest.Text("um"), llmtest.Text("dois"))
	msgs := []llm.Message{{Role: llm.RoleUser, Content: "Oi"}}
	if _, err := cl.Complete(context.Background(), llm.Request{Messages: msgs}); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Stream(context.Background(), llm.Request{Messages: msgs}, func(llm.Delta) {}); err != nil {
		t.Fatal(err)
	}
	want := llmtest.Provider{RequireParameters: true, DataCollection: "deny", ZDR: true, Only: []string{"fireworks"}, Ignore: []string{"chutes"}}
	for i, r := range srv.Requests() {
		if !reflect.DeepEqual(r.Provider, want) {
			t.Fatalf("request %d: %+v", i+1, r.Provider)
		}
	}
	// Without the list, nothing is sent.
	plain := client(t, srv, nil)
	srv.Add(llmtest.Text("três"))
	plain.Complete(context.Background(), llm.Request{Messages: msgs})
	if r := srv.Last(); r.Provider.Ignore != nil || strings.Contains(string(r.Raw), `"ignore"`) {
		t.Fatal(string(r.Raw))
	}
}
