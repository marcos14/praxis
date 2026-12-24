package web

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// The page Fluxo (decision 88) draws the answer of GET /metrics/flow as the engine gives it: a
// period without runs and a product without demands open without error and say so with zeros and
// dashes, never "undefined" or "NaN"; a period with runs shows the rate with what it leaves out.
// The card shows the passes of the stages entered more than once, and nothing otherwise.
func TestFlowPageDrawsAnyPeriod(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	start, end := strings.Index(js, "const flowStages="), strings.Index(js, "async function flowView(")
	cardStart, cardEnd := strings.Index(js, "const stageShort="), strings.Index(js, "// Marks a demand already had on the board")
	if start < 0 || end < start || cardStart < 0 || cardEnd < cardStart {
		t.Fatal("flow presentation missing")
	}
	from, _ := time.Parse(time.RFC3339, "2026-12-01T00:00:00Z")
	answer := func(in engine.FlowInput, day string) string {
		in.From, in.To = from, from.AddDate(0, 0, 7)
		b, _ := json.Marshal(engine.Flow(in))
		return "Object.assign(" + string(b) + ",{from:'" + day + "',to:'2026-12-07'})"
	}
	report := &core.Report{Verdict: "passed"}
	full := engine.FlowInput{
		Demands: []core.Demand{{ID: "d", CreatedAt: "2026-11-30T00:00:00Z"}},
		Runs: []core.Run{
			{ID: "1", DemandID: "d", Stage: core.Testing, AgentID: "a", Status: "passed", Report: report, StartedAt: "2026-12-02T10:00:00Z", FinishedAt: "2026-12-02T12:00:00Z"},
			{ID: "2", DemandID: "d", Stage: core.Testing, AgentID: "a", Status: "failed", Error: environmentDownText, StartedAt: "2026-12-02T09:00:00Z", FinishedAt: "2026-12-02T09:01:00Z"},
		},
		Events: []core.Event{{ID: 1, DemandID: "d", Kind: "error", CreatedAt: "2026-12-03T10:00:00Z"}},
	}
	// A deep triage (decision 114) of a card, without the cost: a dash, not zero.
	triaged := engine.FlowInput{Intakes: []core.Intake{{ID: "c"}}, Runs: []core.Run{{ID: "3", DemandID: "c", Stage: core.Triage, TriageMode: core.TriageDeep, Status: "passed", StartedAt: "2026-12-02T10:00:00Z", FinishedAt: "2026-12-02T10:50:00Z"}}}
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const stageNames={analysis:'Análise',development:'Desenvolvimento',testing:'Testes',review:'Homologação'};
const eventTitles={error:'Erro'};
const empty=` + answer(engine.FlowInput{}, "2026-12-01") + `, full=` + answer(full, "2026-12-01") + `;
for(const [a,b] of [[empty,empty],[empty,full]]){
  const html=flowTables(a,b);
  for(const bad of ['undefined','NaN','null'])assert.ok(!html.includes(bad),bad+' in '+html);
  for(const phrase of ['Período A · 01/12/2026 a 07/12/2026','sem contar etapas que não começaram por ambiente fora','Ambiente de teste fora','(fora da taxa)','Passagens por etapa','Homologação'])assert.ok(html.includes(phrase),phrase);
}
assert.ok(flowTables(empty,empty).includes('Nenhuma parada'));
assert.ok(!flowTables(empty,empty).includes('Triagem funda'));
const triages=flowTables(empty,` + answer(triaged, "2026-12-01") + `);
for(const phrase of ['Triagem funda','da preparação da máquina ao parecer','50 min','— · 0 de 1'])assert.ok(triages.includes(phrase),phrase);
assert.ok(!/undefined|NaN/.test(triages));
const both=flowTables(empty,full);
assert.ok(both.includes('1 de 1 (100%)'),'the round of the environment stays out of the rate');
assert.ok(both.includes('>Erro<')&&both.includes('Sem registro da causa'));
assert.equal(cardPasses({steps:[{stage:'development',entries:1},{stage:'testing',entries:1}]}),'');
assert.equal(cardPasses({steps:[{stage:'development',entries:3},{stage:'testing',entries:2},{stage:'review',entries:1}]}),'Desenv. 3× · Testes 2×');
assert.equal(cardPasses({}),'');
`
	if out, err := exec.Command(node, "-e", js[start:end]+js[cardStart:cardEnd]+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const environmentDownText = "ambiente de teste do produto indisponível: o comando de conferência terminou com código 3; o agente não foi iniciado"
