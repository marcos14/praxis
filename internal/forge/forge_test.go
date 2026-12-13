package forge

import (
	"context"
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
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
	b := body(d, runs, 0)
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
		if b := body(core.Demand{Kind: kind, CandidateSHA: "abc"}, runs, 0); strings.Contains(b, "Regra de negócio") {
			t.Fatal(kind, b)
		}
	}
	converted := core.Demand{Kind: core.Improvement, RuleDecisions: []core.RuleDecision{{Action: core.RuleConverted, Stage: core.Review, Keep: true, Rule: *rule(core.RuleYes, "x"), By: "Bruno", At: "t", Text: "Fica só o cálculo."}}}
	if b := body(converted, runs, 0); !strings.Contains(b, "- Convertida em melhoria por Bruno, em t, bloqueio na homologação, mantendo as alterações: muda") || !strings.Contains(b, "Texto de Bruno: Fica só o cálculo.") || strings.Contains(b, "Análise de produto:") {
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

// Azure refuses a description over 4000 characters: the text is shortened keeping the closing
// notice, a check shows only the first line of its command, and a refusal carries the
// provider's message.
func TestPullRequestTextFitsTheProvider(t *testing.T) {
	script := "set A=1\r\n" + strings.Repeat("msbuild projeto.dproj /t:Build\r\n", 200)
	runs := []core.Run{{Stage: core.Testing, Status: "passed", OutputSHA: "abc", Report: &core.Report{Summary: strings.Repeat("ç", 3000)}, Checks: []core.CheckResult{{Name: "Compilar", Passed: true, Command: script}}}}
	d := core.Demand{ID: "x", Title: "Demand", Description: strings.Repeat("pedido\n", 300), Branch: "b", CandidateSHA: "abc", TestedSHA: "abc", ReviewedSHA: "abc"}
	if b := body(d, runs, 0); !strings.Contains(b, "- Compilar: PASSOU, executada nesta rodada (set A=1 …)") || strings.Contains(b, "msbuild") {
		t.Fatal("check command not reduced to its first line")
	}
	short := body(d, runs, azureDescription)
	if n := len([]rune(short)); n > azureDescription || !strings.HasSuffix(short, footer) || !strings.Contains(short, "[…]") {
		t.Fatal("description not shortened for the provider:", n)
	}
	if small := body(core.Demand{Description: "curto", CandidateSHA: "abc"}, nil, azureDescription); strings.Contains(small, "[…]") {
		t.Fatal("short description was cut")
	}
	var sent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte(`{"value":[]}`))
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		sent, _ = body["description"].(string)
		w.WriteHeader(400)
		w.Write([]byte(`{"message":"TF401027: sem permissão para criar o pull request."}`))
	}))
	defer server.Close()
	d.Product = core.Product{Provider: "azure", ForgeURL: server.URL, Repository: "org/repo", TargetBranch: "main"}
	_, err := New().Open(context.Background(), d, runs, "test-token")
	if err == nil || !strings.Contains(err.Error(), "HTTP 400: TF401027") {
		t.Fatal("provider message lost:", err)
	}
	if n := len([]rune(sent)); n == 0 || n > azureDescription {
		t.Fatal("description sent over the limit:", n)
	}
}

// The PR/MR records the sources the stages read, with the full commit and the use of each one (a
// source of compilation with its path); a demand without sources keeps the text it had.
func TestPullRequestListsSources(t *testing.T) {
	d := core.Demand{Description: "pedido", CandidateSHA: "abc", Sources: []core.DemandSource{
		{Slug: "erp", Name: "ERP Desktop", RepoURL: "https://example.com/erp.git", Branch: "main", Commit: "0123456789abcdef0123456789abcdef01234567"},
		{Slug: "api", Name: "Backend", RepoURL: "https://example.com/api.git", Branch: "release", Commit: "fedcba9876543210fedcba9876543210fedcba98"},
		{Slug: "lib", Name: "Componentes", RepoURL: "https://example.com/lib.git", Branch: "main", Commit: "1111111111111111111111111111111111111111", Use: core.SourceBuild, Path: "../lib-comum"},
	}}
	b := body(d, nil, 0)
	for _, want := range []string{"Fontes de consulta (somente leitura)", "- erp (ERP Desktop): https://example.com/erp.git, branch main, commit 0123456789abcdef0123456789abcdef01234567; uso: consulta", "- api (Backend): https://example.com/api.git, branch release, commit fedcba9876543210fedcba9876543210fedcba98; uso: consulta", "- lib (Componentes): https://example.com/lib.git, branch main, commit 1111111111111111111111111111111111111111; uso: compilação, em ../lib-comum a partir da raiz do repositório, também nas verificações automáticas"} {
		if !strings.Contains(b, want) {
			t.Fatalf("missing %q:\n%s", want, b)
		}
	}
	d.Sources = nil
	if b := body(d, nil, 0); strings.Contains(b, "Fontes de consulta") {
		t.Fatal(b)
	}
}

// Phase 5: the PRs of linked demands cite each other. The origin names the linked demand, its PR
// and commit, the cancelled ones and a decision to go on without it; the linked one names the origin.
func TestPullRequestsOfLinkedDemandsCiteEachOther(t *testing.T) {
	d := core.Demand{ID: "origem-1", Title: "Status no chat", Description: "pedido", Link: &core.DemandLink{LinkRequest: core.LinkRequest{Source: "api", Title: "Expor o status"}, ProductName: "API", Undone: []core.LinkDecision{{DemandID: "ligada-0", By: "Ana", At: "ontem", UndoneAt: "hoje"}}, Decision: &core.LinkDecision{Action: core.LinkCreated, DemandID: "ligada-1", By: "Ana", At: "hoje"}, PRURL: "https://forge.test/api/pr/7", Branch: "codex/demand-ligada-1", Commit: "abc123"}}
	text := Body(d, nil)
	for _, want := range []string{"Mudança em outro produto", "produto API (@api): Expor o status.", "Demanda ligada ligada-0, criada por Ana em ontem, cancelada em hoje.", "Demanda ligada ligada-1, criada por Ana em hoje.", "PR da demanda ligada: https://forge.test/api/pr/7 (branch codex/demand-ligada-1, commit abc123)", "decisão humana"} {
		if !strings.Contains(text, want) {
			t.Fatalf("misses %q:\n%s", want, text)
		}
	}
	d.Link.Decision = &core.LinkDecision{Action: core.LinkSkipped, By: "Bruno", At: "hoje", Text: "A API já expõe."}
	if text = Body(d, nil); !strings.Contains(text, "Bruno decidiu seguir sem a demanda ligada, em hoje: A API já expõe.") || strings.Contains(text, "PR da demanda ligada") {
		t.Fatal(text)
	}
	linked := core.Demand{ID: "ligada-1", Description: "contrato", LinkedFrom: &core.LinkOrigin{DemandID: "origem-1", ProductName: "Chat", Title: "Status no chat"}}
	if text = Body(linked, nil); !strings.Contains(text, "criada a partir da demanda “Status no chat” do produto Chat (demanda origem-1)") || !strings.Contains(text, "cita este") {
		t.Fatal(text)
	}
	if text = Body(core.Demand{Description: "x"}, nil); strings.Contains(text, "ligada") || strings.Contains(text, "outro produto") {
		t.Fatal(text)
	}
}

// The guidance humans gave to the stages goes in the PR, whole, for whoever merges.
func TestBodyListsHumanNotes(t *testing.T) {
	d := core.Demand{ID: "d1", Description: "Pedido", HumanNotes: []core.HumanNote{{By: "Ana", At: "2026-11-27", Text: "Valide pelo PDF.\nA impressão física fica com o time."}}}
	b := Body(d, nil)
	if !strings.Contains(b, "Orientações humanas às etapas") || !strings.Contains(b, "- Ana, 2026-11-27: Valide pelo PDF. A impressão física fica com o time.") {
		t.Fatal(b)
	}
	if strings.Contains(Body(core.Demand{ID: "d2"}, nil), "Orientações humanas") {
		t.Fatal("empty section")
	}
}

// The PR lists the preexisting problems with the human decision, and a waived gate says so.
func TestBodyListsPreexistingDecisions(t *testing.T) {
	d := core.Demand{ID: "d1", Description: "Pedido", CandidateSHA: "c1", Preexisting: &core.PreexistingBlock{Items: []core.PreexistingItem{
		{Preexisting: core.Preexisting{Problem: "ProdutoIT.precoCalculado falha", Impact: "reprova a integração", Checks: []string{"Integração"}}, Decision: core.PreexistingIgnore, By: "Ana", At: "2026-12-03", Text: "card 1890"},
		{Preexisting: core.Preexisting{Problem: "Tela trava", Impact: "atrapalha o uso"}, Decision: core.PreexistingResolve, By: "Ana", At: "2026-12-03"},
	}}}
	runs := []core.Run{{Stage: core.Testing, Status: "passed", OutputSHA: "c1", Checks: []core.CheckResult{{Name: "Integração", Command: "mvn verify", Waived: true}}}}
	b := Body(d, runs)
	for _, want := range []string{"Integração: FALHOU, dispensada por decisão humana", "Problemas preexistentes", "ProdutoIT.precoCalculado falha: ignorar e tratar fora do Praxis (verificações citadas: Integração; nomes declarados não dispensam casos novos)", "decisão histórica sem delimitação por caso, por Ana em 2026-12-03: card 1890", "Tela trava: resolver nesta demanda; correção solicitada, ainda sem comprovação registrada"} {
		if !strings.Contains(b, want) {
			t.Fatal(want, b)
		}
	}
	// Old runs changed Passed after a waiver. The human exception must remain
	// visible rather than being described as an observed passing gate.
	runs[0].Checks[0].Passed = true
	b = Body(d, runs)
	if !strings.Contains(b, "Integração: FALHOU, dispensada por decisão humana") || strings.Contains(b, "Integração: PASSOU") {
		t.Fatal("legacy effective result hid the human waiver", b)
	}
}
