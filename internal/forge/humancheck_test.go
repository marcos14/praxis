package forge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// humanCheckDemand is a demand delivered with one criterion accepted without verification.
func humanCheckDemand(p core.Product) core.Demand {
	d := core.Demand{ID: "x", Title: "Cupom fiscal", Description: "Imprimir o cupom", Branch: "codex/x", CandidateSHA: "abc", TestedSHA: "abc", ReviewedSHA: "abc", Product: p}
	core.DeclareUnverifiable(&d, core.Testing, "r1", "a1", []core.Unverifiable{{Criterion: "Imprime o cupom na impressora fiscal.", Needs: core.NeedPeripheral, Tried: "dublê da impressora", Proven: "o texto enviado"}})
	if _, err := core.DecideUnverifiable(&d, []string{core.UnverifiableAccept}, "", "Ana"); err != nil {
		panic(err)
	}
	return d
}

// A demand with a criterion accepted without verification opens its PR/MR marked in the title, with
// the section at the top of the text, and as a draft where the provider has one; a demand without
// it opens as before.
func TestHumanCheckPullRequest(t *testing.T) {
	for _, provider := range []string{"github", "gitlab", "azure"} {
		t.Run(provider, func(t *testing.T) {
			var sent map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == "GET" {
					if provider == "azure" {
						w.Write([]byte(`{"value":[]}`))
					} else {
						w.Write([]byte("[]"))
					}
					return
				}
				sent = map[string]any{}
				json.NewDecoder(r.Body).Decode(&sent)
				switch provider {
				case "github":
					w.Write([]byte(`{"html_url":"https://forge.test/pr/1"}`))
				case "gitlab":
					w.Write([]byte(`{"web_url":"https://forge.test/pr/1"}`))
				case "azure":
					w.Write([]byte(`{"pullRequestId":1,"_links":{"web":{"href":"https://forge.test/pr/1"}}}`))
				}
			}))
			defer server.Close()
			p := core.Product{Provider: provider, ForgeURL: server.URL, Repository: "org/repo", TargetBranch: "main"}
			text := map[string]string{"github": "body", "gitlab": "description", "azure": "description"}[provider]
			for _, marked := range []bool{true, false} {
				d := humanCheckDemand(p)
				if !marked {
					d.Unverifiable = nil
				}
				if _, err := New().Open(context.Background(), d, nil, "test-token"); err != nil {
					t.Fatal(err)
				}
				title, _ := sent["title"].(string)
				b, _ := sent[text].(string)
				wantTitle := core.HumanCheckTitle + "Cupom fiscal"
				if provider == "gitlab" && marked {
					wantTitle = "Draft: " + wantTitle
				}
				if !marked {
					wantTitle = "Cupom fiscal"
				}
				if title != wantTitle {
					t.Fatalf("marked %v: title %q, want %q", marked, title, wantTitle)
				}
				if marked != strings.HasPrefix(b, "## Não verificado pela plataforma") || marked != strings.Contains(b, "Como conferir: Quem tem o periférico") {
					t.Fatalf("marked %v: body %s", marked, b)
				}
				switch provider {
				case "github":
					if sent["draft"] != marked {
						t.Fatalf("draft %v", sent["draft"])
					}
				case "azure":
					if sent["isDraft"] != marked {
						t.Fatalf("isDraft %v", sent["isDraft"])
					}
				}
			}
		})
	}
}

// A GitHub repository without draft pull requests refuses one: it opens as a normal pull request,
// still marked in the title and the text. Any other refusal is not retried.
func TestHumanCheckDraftRefusedOnGitHub(t *testing.T) {
	posts, drafts := 0, []any{}
	refuse := `{"message":"Draft pull requests are not supported in this repository."}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			w.Write([]byte("[]"))
			return
		}
		posts++
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		drafts = append(drafts, body["draft"])
		if body["draft"] == true {
			w.WriteHeader(http.StatusUnprocessableEntity)
			w.Write([]byte(refuse))
			return
		}
		if !strings.HasPrefix(body["title"].(string), core.HumanCheckTitle) {
			t.Error("mark lost in the retry")
		}
		w.Write([]byte(`{"html_url":"https://forge.test/pr/1"}`))
	}))
	defer server.Close()
	d := humanCheckDemand(core.Product{Provider: "github", ForgeURL: server.URL, Repository: "org/repo", TargetBranch: "main"})
	u, err := New().Open(context.Background(), d, nil, "test-token")
	if err != nil || u != "https://forge.test/pr/1" || posts != 2 || drafts[0] != true || drafts[1] != false {
		t.Fatal(u, err, posts, drafts)
	}
	posts, refuse = 0, `{"message":"Validation Failed: head invalid"}`
	if _, err := New().Open(context.Background(), d, nil, "test-token"); err == nil || posts != 1 {
		t.Fatal("another refusal retried", err, posts)
	}
}
