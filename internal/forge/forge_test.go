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

// The PR/MR of a bug carries the business rule opinions of the analysis and of the review of
// the published commit, the developer's flag and every human decision; other demands without
// decisions keep the body they had.
func TestBugPullRequestCarriesBusinessRuleOpinions(t *testing.T) {
	rule := func(changes, change string) *core.BusinessRule {
		return &core.BusinessRule{Changes: changes, CurrentRule: "desconto máximo de 10%", Source: "manual de vendas", Change: change}
	}
	runs := []core.Run{
		{Stage: core.Analysis, Status: "passed", StartedAt: "1", Report: &core.Report{Summary: "a1", BusinessRule: rule(core.RuleYes, "análise antiga")}},
		{Stage: core.Analysis, Status: "passed", StartedAt: "2", Report: &core.Report{Summary: "a2", BusinessRule: rule(core.RuleYes, "atacado passa a 15%")}},
		{Stage: core.Review, Status: "passed", StartedAt: "3", OutputSHA: "old", Report: &core.Report{Summary: "r-old", BusinessRule: rule(core.RuleNo, "homologação de outro commit")}},
		{Stage: core.Review, Status: "passed", StartedAt: "4", OutputSHA: "abc", Report: &core.Report{Summary: "r", BusinessRule: rule(core.RuleNo, "só o aceito mudou")}},
	}
	d := core.Demand{ID: "x", Kind: core.Bug, Description: "Desconto errado", CandidateSHA: "abc", RuleFlag: &core.RuleDeclaration{BusinessRule: *rule(core.RuleUncertain, "arredondamento no item")},
		RuleDecisions: []core.RuleDecision{{Action: core.RuleAccepted, Stage: core.Analysis, Rule: *rule(core.RuleYes, "atacado passa a 15%"), By: "Ana", At: "2026-11-22T10:00:00Z", Text: "Atacado pode ter 15%."}}}
	b := body(d, runs)
	for _, want := range []string{"Regra de negócio", "- Análise de produto: muda\n  - Regra atual: desconto máximo de 10%\n  - Origem: manual de vendas\n  - O que muda: atacado passa a 15%", "- Bandeira do desenvolvimento: dúvida", "arredondamento no item", "- Homologação deste commit: não muda", "só o aceito mudou", "- Aceite humano: Ana, em 2026-11-22T10:00:00Z, bloqueio na análise de produto: muda", "  - Texto de Ana: Atacado pode ter 15%."} {
		if !strings.Contains(b, want) {
			t.Fatal("missing", want, b)
		}
	}
	if strings.Contains(b, "análise antiga") || strings.Contains(b, "homologação de outro commit") {
		t.Fatal("stale opinion in the body:", b)
	}
	if strings.Index(b, "Regra de negócio") > strings.Index(b, "Aprovação humana e merge") {
		t.Fatal("rule section after the closing note")
	}
	for _, kind := range []string{"", core.Improvement} {
		if b := body(core.Demand{Kind: kind, CandidateSHA: "abc"}, runs); strings.Contains(b, "Regra de negócio") {
			t.Fatal(kind, b)
		}
	}
	converted := core.Demand{Kind: core.Improvement, RuleDecisions: []core.RuleDecision{{Action: core.RuleConverted, Stage: core.Review, Keep: true, Rule: *rule(core.RuleYes, "x"), By: "Bruno", At: "t", Text: "Fica só o cálculo."}}}
	if b := body(converted, runs); !strings.Contains(b, "- Convertida em melhoria por Bruno, em t, bloqueio na homologação, mantendo as alterações: muda") || !strings.Contains(b, "Texto de Bruno: Fica só o cálculo.") || strings.Contains(b, "Análise de produto:") {
		t.Fatal(b)
	}
}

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
