package forge

import (
	"context"
	"encoding/json"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProvidersAndIdempotentPublication(t *testing.T) {
	for _, provider := range []string{"github", "gitlab", "azure"} {
		t.Run(provider, func(t *testing.T) {
			created := false
			posts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if provider == "gitlab" && r.Header.Get("PRIVATE-TOKEN") != "test-token" {
					t.Error("missing token")
				}
				if provider != "gitlab" && r.Header.Get("Authorization") == "" {
					t.Error("missing auth")
				}
				if r.Method == "GET" {
					if !created {
						if provider == "azure" {
							w.Write([]byte(`{"value":[]}`))
						} else {
							w.Write([]byte("[]"))
						}
						return
					}
					switch provider {
					case "github":
						w.Write([]byte(`[{"html_url":"https://forge.test/pr/1"}]`))
					case "gitlab":
						w.Write([]byte(`[{"web_url":"https://forge.test/pr/1"}]`))
					case "azure":
						w.Write([]byte(`{"value":[{"pullRequestId":1,"_links":{"web":{"href":"https://forge.test/pr/1"}}}]}`))
					}
					return
				}
				posts++
				created = true
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				var branch string
				switch provider {
				case "github":
					branch, _ = body["base"].(string)
					w.Write([]byte(`{"html_url":"https://forge.test/pr/1"}`))
				case "gitlab":
					branch, _ = body["target_branch"].(string)
					w.Write([]byte(`{"web_url":"https://forge.test/pr/1"}`))
				case "azure":
					branch, _ = body["targetRefName"].(string)
					w.Write([]byte(`{"pullRequestId":1,"_links":{"web":{"href":"https://forge.test/pr/1"}}}`))
				}
				if !strings.HasSuffix(branch, "release") {
					t.Error("wrong target", body)
				}
			}))
			defer server.Close()
			c := New()
			d := core.Demand{ID: "x", Title: "Demand", Description: "Original request", Branch: "codex/demand-x", CandidateSHA: "abc", TestedSHA: "abc", ReviewedSHA: "abc", Product: core.Product{Provider: provider, ForgeURL: server.URL, Repository: "org/repo", TargetBranch: "release"}}
			for i := 0; i < 2; i++ {
				u, err := c.Open(context.Background(), d, nil, "test-token")
				if err != nil || u != "https://forge.test/pr/1" {
					t.Fatal(u, err)
				}
			}
			if posts != 1 {
				t.Fatal("duplicate publication")
			}
			d.CandidateSHA = "changed"
			if _, err := c.Open(context.Background(), d, nil, "test-token"); err == nil {
				t.Fatal("published untested commit")
			}
		})
	}
}
