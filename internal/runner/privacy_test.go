package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The privacy section of the product (decisions 109 and 110).

const prohibition = "Não tente acessar bases arbitrárias citadas por endereço."

// Off, the section is the one of before in every stage. On, every stage gets the delimited
// permission instead of the prohibition (decision 110): the analysis only reads the database of the
// request; development, testing and review confirm the fix in it, after the database of the demand,
// and may write in it.
func TestPrerequisiteSectionOutsideDatabases(t *testing.T) {
	profiles := []core.DatabaseProfile{{ID: "cenario", Name: "CENARIO50"}}
	if outsideDatabaseRule(core.Publish, true) != "" {
		t.Fatal("a rule for a stage that runs no agent")
	}
	first := map[core.Stage]string{
		core.Development: "desenvolva, escreva os testes e comprove a correção ali. Só depois aplique a correção na base do pedido",
		core.Testing:     "teste a entrega ali. Depois confira você mesmo na base do pedido",
		core.Review:      "para entender o caso, comparar o comportamento e conferir nela a correção",
	}
	for _, catalog := range [][]core.DatabaseProfile{profiles, nil} {
		for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
			d := core.Demand{Stage: stage}
			off, on := PrerequisiteSection(d, catalog, false), PrerequisiteSection(d, catalog, true)
			if !strings.Contains(off, prohibition) || strings.Contains(off, "FORA DO CADASTRO") {
				t.Fatal(stage, "option off changed the section")
			}
			rule := outsideDatabaseRule(stage, len(catalog) > 0)
			if rule == "" || !strings.Contains(on, rule) {
				t.Fatal(stage, "rule missing")
			}
			if strings.Contains(on, prohibition) || strings.Replace(strings.Replace(on, rule, "", 1), "não comprova a base.\n", "não comprova a base. "+prohibition+"\n", 1) != off {
				t.Fatal(stage, "the permission does not replace only the prohibition:", on)
			}
			for _, want := range []string{"BASE DO PEDIDO FORA DO CADASTRO (opção de privacidade do produto)", "não conta como segunda base", "nunca vira a base da demanda", "não use blocked para pedir a troca", "não procure outras bases na rede", "profile_id vazio", "verified, com check_command e check_result", "unavailable, com o erro", "Não imprima endereço, usuário ou senha", "prevalece sobre instrução do produto ou do repositório que mande usar a base do pedido como a base da demanda em todas as etapas"} {
				if !strings.Contains(rule, want) {
					t.Fatal(stage, "missing:", want)
				}
			}
			readOnly := strings.Contains(rule, "Só leitura") && strings.Contains(rule, "nunca crie nem altere objeto") && strings.Contains(rule, "precisa chegar inteiro às etapas que vão conferir a correção")
			var missing []string
			for _, want := range []string{"Pode gravar nela", "a base citada num pedido é descartável", "Nunca rode os testes automatizados nem as verificações oficiais na base do pedido", "devolva ao que era tudo o que você apontou para a base do pedido", "registre-a nas evidências do critério como uma execução", "cenário já consumido não é defeito da entrega", "a etapa não para por isso", "Não aprove como se a tivesse conferido"} {
				if !strings.Contains(rule, want) {
					missing = append(missing, want)
				}
			}
			if stage == core.Analysis && (!readOnly || len(missing) != 8) || stage != core.Analysis && (readOnly || len(missing) != 0) {
				t.Fatal(stage, "reading and writing: ", readOnly, missing)
			}
			analysis := strings.Contains(rule, "Leve para o parecer e para o contrato") && strings.Contains(rule, "que a comprovação dele é a conferência nela") && strings.Contains(rule, "Não faça pergunta a uma pessoa sobre como comprovar um critério só porque o cenário não existe") && strings.Contains(rule, "Se PENDÊNCIA A CONFERIR tiver um item de base que seja essa base fora do cadastro") && strings.Contains(rule, "responder not_needed deixa o item aberto e a demanda parada")
			if analysis != (stage == core.Analysis) || strings.Contains(rule, "PENDÊNCIA A CONFERIR") != (stage == core.Analysis) {
				t.Fatal(stage, rule)
			}
			if want := first[stage]; want != "" && !strings.Contains(rule, want) {
				t.Fatal(stage, "missing:", want)
			}
			if stage == core.Analysis && strings.Contains(rule, "a demanda para nos pré-requisitos") != (len(catalog) > 0) {
				t.Fatal("without a catalog an unavailable database holds nothing (decision 77)", rule)
			}
		}
	}
}

func TestStageRequestCarriesTheWebSearchOption(t *testing.T) {
	for _, c := range []struct {
		r    Request
		want bool
	}{
		{Request{Run: core.Run{Stage: core.Analysis}, WebSearch: true}, true},
		{Request{Run: core.Run{Stage: core.Development}, WebSearch: true, resume: true}, true},
		{Request{Run: core.Run{Stage: core.Testing}}, false},
		{Request{Run: core.Run{Stage: core.Chat}, WebSearch: true}, false},
		{Request{Run: core.Run{Stage: core.Review}, WebSearch: true, Probe: true}, false},
	} {
		c.r.Agent = core.Agent{Harness: "claude", AuthMode: "claude_oauth"}
		in, _, _, err := stage(filepath.Join(t.TempDir(), "r"), c.r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(in, "request.json"))
		if strings.Contains(string(b), `"web_search":"1"`) != c.want || !c.want && strings.Contains(string(b), "web_search") {
			t.Fatalf("%s: %s", c.r.Run.Stage, b)
		}
	}
}

// Claude Code receives WebSearch and WebFetch only with the option; without it the command line is
// the one of before. Codex is left as it is (its exec has no search flag in the installed version).
func TestAdapterGivesTheWebToolsOnlyWithTheOption(t *testing.T) {
	off := runAdapter(t, "claude", "claude-stream.jsonl")
	if off.code != 0 || allowedTools(off.args) != "Read,Edit,Write,Bash,Glob,Grep,Agent" {
		t.Fatal(off.code, off.stderr, allowedTools(off.args))
	}
	on := runAdapter(t, "claude", "claude-stream.jsonl", "@web_search=1")
	if on.code != 0 || allowedTools(on.args) != "Read,Edit,Write,Bash,Glob,Grep,Agent,WebSearch,WebFetch" {
		t.Fatal(on.code, on.stderr, allowedTools(on.args))
	}
	// Everything but the tools is the same, apart from the folder of each run.
	same := func(run adapterRun) string {
		var out []string
		for _, a := range run.args {
			if !strings.HasPrefix(a, "Read,") {
				out = append(out, strings.ReplaceAll(a, run.root, "<raiz>"))
			}
		}
		return strings.Join(out, " ")
	}
	if same(on) != same(off) {
		t.Fatal("the option changed more than the tools:", on.args, off.args)
	}

	codexOff, codexOn := runAdapter(t, "codex", "codex-exec.jsonl"), runAdapter(t, "codex", "codex-exec.jsonl", "@web_search=1")
	if codexOn.code != 0 || same(codexOn) != same(codexOff) || strings.Contains(same(codexOn), "search") {
		t.Fatal("codex changed:", codexOn.code, codexOn.stderr, codexOn.args, codexOff.args)
	}
}

// The Windows VM receives the option the same way: the request of the job, also the reopening of
// the session of the stage.
func TestKeptVMRequestCarriesTheWebSearchOption(t *testing.T) {
	k := keptVM(t)
	d := keptDemand(t)
	var requests []string
	k.act = func(_, job, _ string) int {
		b, _ := os.ReadFile(filepath.Join(job, "input", "request.json"))
		requests = append(requests, string(b))
		os.WriteFile(filepath.Join(job, "output", "report.json"), []byte(`{"verdict":"passed","summary":"entregue"}`), 0600)
		return 0
	}
	ctx, _, stop := WithPhaseBudget(context.Background(), d.Product, time.Minute)
	defer stop()
	r := Request{Demand: d, Run: core.Run{ID: "etapa-1", Stage: core.Development}, Agent: core.Agent{Harness: "claude", AuthMode: "claude_oauth"}, Credential: "fixture-credential", Workspace: k.snapshot(d)}
	if _, err := k.Execute(ctx, r); err != nil {
		t.Fatal(err)
	}
	r.Run.ID, r.WebSearch = "etapa-2", true
	if _, err := k.Execute(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Repair(ctx, r, "CORREÇÃO DO PARECER: o motivo."); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 || strings.Contains(requests[0], "web_search") || !strings.Contains(requests[1], `"web_search":"1"`) || !strings.Contains(requests[2], `"web_search":"1"`) || !strings.Contains(requests[2], `"resume":"1"`) {
		t.Fatal(requests)
	}
}
