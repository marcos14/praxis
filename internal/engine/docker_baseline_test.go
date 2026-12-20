package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// casesScript is the official check of the product of TestDockerSeparateBaseline: two cases with the
// report of cases of the platform. "relatorio" fails always, with the same message (older than any
// demand); "soma" fails when sum.cjs does not add. Committed on the target, so the base has it.
const casesScript = `const fs=require('fs'),path=require('path'),crypto=require('crypto');
const digest=crypto.createHash('sha256').update(fs.readFileSync(__filename)).digest('hex');
const cases=[];
const run=(name,fn)=>{let msg='';try{fn()}catch(e){msg=String(e.message)}
  const status=msg?'failed':'passed';
  cases.push({file:'casos.cjs',suite:['Casos'],project:'',variant:'',name,source_digest:digest,status,reason:'',expected_failure:false,
    attempts:[{status,reason:'',failure_type:msg?'assertion':'',message:msg,duration_ms:5,duration_complete:true,evidence:[]}],evidence:[]});
  console.log((msg?'fail ':'ok ')+name+(msg?': '+msg:''));};
run('relatorio',()=>{throw new Error('tela de relatórios: erro 500')});
run('soma',()=>{const {sum}=require('./sum.cjs');if(sum(1,2)!==3)throw new Error('sum(1,2) deu '+sum(1,2))});
const dir=process.env.PRAXIS_EVIDENCE;fs.mkdirSync(dir,{recursive:true});
fs.writeFileSync(path.join(dir,'casos.json'),JSON.stringify({version:'praxis-cases-v1',adapter:'playwright',tool_version:'1.0.0',configuration:'{"arquivo":"casos.cjs"}',selection:[],complete:true,reason:'',expected:cases.length,cases}));
process.exit(cases.some(c=>c.status==='failed')?1:0);
`

// An official check that fails also on the commit of the target, with real containers, the adapter of
// this tree and the fake CLIs of the test image, development and testing on each harness. The first
// demand: the check fails only in "relatorio", which fails the same way on the target; the base runs
// once, the demand goes to testing without a cycle, the follow-up card stays on hold and the PR/MR
// carries the decision. The second demand ([verificacao-falha-primeiro]) breaks "soma", which passes on
// the target: it returns to development as before; once corrected, the check fails only in
// "relatorio" and the demand goes on, reusing the result of the base of the first demand and citing
// its card.
func TestDockerSeparateBaseline(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	for name, harnesses := range map[string][2]string{"dev-claude-qa-codex": {"claude", "codex"}, "dev-codex-qa-claude": {"codex", "claude"}} {
		t.Run(name, func(t *testing.T) {
			e, d, a, _, pub := fixture(t)
			// The target gets the check and a sum that adds.
			root := filepath.Dir(e.Root)
			source := filepath.Join(root, "source")
			git := func(args ...string) {
				t.Helper()
				if _, err := gitops.Run(context.Background(), source, "", "", nil, args...); err != nil {
					t.Fatal(err)
				}
			}
			os.WriteFile(filepath.Join(source, "casos.cjs"), []byte(casesScript), 0644)
			os.WriteFile(filepath.Join(source, "sum.cjs"), []byte("// soma do destino\nexports.sum = (a, b) => a + b;\n"), 0644)
			git("add", ".")
			git("commit", "-m", "casos")
			git("push", filepath.Join(root, "remote.git"), "main")

			e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
			d.Product.Checks = []core.Check{{Name: "Casos", Kind: "e2e", Command: "node casos.cjs", TimeoutSeconds: 60}}
			e.Store.Put("product", d.ProductID, d.Product)
			d.Acceptance = "- A soma de dois números positivos está certa.\n- A soma aceita negativos e zero."
			mode := map[string]string{"claude": "claude_oauth", "codex": "api_key"}
			dev, qa, rv := a, a, a
			dev.Harness, dev.AuthMode = harnesses[0], mode[harnesses[0]]
			qa.ID, qa.Harness, qa.AuthMode = "independent-tester", harnesses[1], mode[harnesses[1]]
			rv.ID = "independent-reviewer"
			for _, x := range []core.Agent{dev, qa, rv} {
				e.Store.Put("agent", x.ID, x)
			}
			second := *d
			d.Description += ". A soma de dois números."
			e.Store.Put("demand", d.ID, d)
			second.ID, second.Title, second.CreatedAt = core.ID(), "Outra demanda", core.Now()
			second.Description += ". A soma de dois números. [verificacao-falha-primeiro]"
			e.Store.Put("demand", second.ID, second)
			clean := second
			drive := func(d *core.Demand) []core.Run {
				var stepErr error
				for i := 0; i < 14 && d.Status != "pr_open" && stepErr == nil; i++ {
					agent := map[core.Stage]core.Agent{core.Analysis: dev, core.Development: dev, core.Testing: qa, core.Review: rv, core.Publish: dev}[d.Stage]
					stepErr = e.Step(context.Background(), d, agent)
					e.Store.Put("demand", d.ID, d)
				}
				runs := stageRuns(t, e, d)
				if stepErr != nil || d.Status != "pr_open" {
					b := ""
					for _, r := range runs {
						b += string(r.Stage) + " " + r.Status + " " + r.Error + " " + core.JSON(r.Checks) + "\n"
					}
					t.Fatalf("%v %s %s\n%s", stepErr, d.Status, d.Error, b)
				}
				return runs
			}
			count := func(runs []core.Run, stage core.Stage) int {
				n := 0
				for _, r := range runs {
					if r.Stage == stage && !r.ChecksOnly {
						n++
					}
				}
				return n
			}

			runs := drive(d)
			if count(runs, core.Development) != 1 || count(runs, core.Testing) != 1 {
				t.Fatalf("a covered check spent a cycle: %d development, %d testing", count(runs, core.Development), count(runs, core.Testing))
			}
			cards := followUps(t, e)
			if len(cards) != 1 || cards[0].Status != "paused" || !core.InBacklog(cards[0]) || len(cards[0].FollowUp.Gates) != 1 || d.HumanCheck {
				t.Fatalf("%+v %v", cards, d.HumanCheck)
			}
			card := cards[0]
			executed, reused := 0, 0
			for _, r := range runs {
				if r.Baseline == nil {
					continue
				}
				for _, x := range r.Baseline.Rounds {
					executed += len(x.Executed)
					reused += len(x.Reused)
					if len(x.Covered) != 1 || x.Cases != 1 || len(x.NotCovered) != 0 {
						t.Fatalf("%+v", x)
					}
				}
			}
			if executed != 1 {
				t.Fatalf("the base ran %d times for the first demand", executed)
			}
			if body := forge.Body(*d, runs); !strings.Contains(body, "## Decisões tomadas sem uma pessoa") || !strings.Contains(body, "falhou também na base (mesmo caso e assinatura); separado em "+card.Ref) {
				t.Fatal(body)
			}
			if _, err := os.Stat(filepath.Join(e.Root, "runs", runs[1].ID, "output", "base")); err != nil {
				t.Fatalf("evidence of the base not kept: %v", err)
			}

			runs = drive(&second)
			if count(runs, core.Development) != 2 || count(runs, core.Testing) != 1 {
				t.Fatalf("the case of the demand did not return it once: %d development, %d testing", count(runs, core.Development), count(runs, core.Testing))
			}
			first := runs[1]
			if first.Stage != core.Development || len(first.Checks) != 1 || first.Checks[0].Baseline == nil || first.Checks[0].Baseline.Result != core.BaseNotCovered || !first.Checks[0].Baseline.Reused {
				t.Fatalf("%s %+v", first.Stage, first.Checks)
			}
			for _, r := range runs {
				if r.Baseline != nil {
					for _, x := range r.Baseline.Rounds {
						if len(x.Executed) != 0 {
							t.Fatalf("the second demand ran the base again: %+v", x)
						}
					}
				}
			}
			if p := second.Autonomy.Problems; len(p) != 1 || !p[0].Cited || p[0].FollowUp != card.ID || len(followUps(t, e)) != 1 || len(load(t, e, card.ID).FollowUp.Origins) != 2 || pub.calls != 2 {
				t.Fatalf("%+v", second.Autonomy)
			}
			if name != "dev-claude-qa-codex" {
				return
			}
			// A check without cases that fails whole with and without the demand (adjustment of 4a2):
			// the output of the base, taken in a real container and masked, reaches testing beside the
			// one of the candidate, with the instruction to compare them; the PR/MR says so.
			d.Product.Checks = []core.Check{{Name: "Geral", Kind: "unit", Command: `node -e "console.log('geral: relatorio falhou');process.exit(1)"`, TimeoutSeconds: 60}}
			e.Store.Put("product", d.ProductID, d.Product)
			third := clean
			third.ID, third.Title, third.CreatedAt = core.ID(), "Terceira demanda", core.Now()
			third.Description, third.Product = d.Description, d.Product
			e.Store.Put("demand", third.ID, third)
			runs = drive(&third)
			var testing core.Run
			for _, r := range runs {
				if r.Stage == core.Testing && !r.ChecksOnly {
					testing = r
				}
			}
			file, err := os.ReadFile(filepath.Join(e.Root, "runs", testing.ID, "input", "verificacoes.json"))
			if err != nil || !strings.Contains(string(file), `"base_output_tail":"geral: relatorio falhou`) || !strings.Contains(string(file), `"output_tail":"geral: relatorio falhou`) || strings.Contains(string(file), "não é desta demanda") {
				t.Fatalf("%v %s", err, file)
			}
			prompt, _ := os.ReadFile(filepath.Join(e.Root, "runs", testing.ID, "input", "prompt.txt"))
			if !strings.Contains(string(prompt), "VERIFICAÇÃO QUE FALHOU INTEIRA COM E SEM A DEMANDA") {
				t.Fatal(string(prompt))
			}
			if !third.HumanCheck || !strings.Contains(forge.Body(third, runs), "A comparação das duas saídas, com e sem a demanda, foi pedida aos testes e à homologação.") {
				t.Fatal(forge.Body(third, runs))
			}
		})
	}
}
