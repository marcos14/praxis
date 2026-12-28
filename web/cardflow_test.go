package web

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// The panel after decisions 111 and 112: the section of the product form with the place of the
// card at each moment (the column turns a moment on, a moment without a board uses the board of
// the moment above, the form always sends the section), the check of the boards that says the
// column that does not exist, the move of the card in the page of the demand, the step of a demand
// whose PR ended, and the new statuses and events with their names.
func TestCardFlowAndPullRequestStateInThePanel(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	cut := func(from, to string) string {
		start := strings.Index(js, from)
		if start < 0 {
			t.Fatal("missing in app.js:", from)
		}
		end := strings.Index(js[start:], to)
		if end < 0 {
			t.Fatal("missing in app.js:", to)
		}
		return js[start : start+end]
	}
	for _, use := range []string{
		"cardFlowFields(p)+", "Object.assign(data,cardFlowData(fd));for(const k of Object.keys(data))if(k.startsWith('flow_'))delete data[k];",
		"${cardLinkState(d)}${cardMoveState(d)}", "if(act==='check_pr')return checkPullRequest(d.id,b);", "'/pull-request/check'", "'/card-move'", "'/board-columns?board='",
		"merged:'PR concluído',pr_abandoned:'PR abandonado'", "group('PRs concluídos',ended.filter(c=>c.status==='merged'))", "group('PRs abandonados',ended.filter(c=>c.status==='pr_abandoned'))",
		"open=!['cancelled','pr_open','closed','merged','pr_abandoned'].includes(st)",
	} {
		if !strings.Contains(js, use) {
			t.Fatal("the panel does not have", use)
		}
	}
	block := func(name string) string {
		m := regexp.MustCompile(`const ` + name + `=\{([^}]*)\};`).FindStringSubmatch(js)
		if m == nil {
			t.Fatal(name, "not found")
		}
		return m[1]
	}
	titles, icons := block("eventTitles"), block("eventIcons")
	for _, kind := range []string{"card_moved", "card_move_failed", "card_move_retry", "pr_merged", "pr_abandoned", "pr_reopened", "pr_check_failed", "pr_checked"} {
		if !strings.Contains(titles, kind+":'") || !strings.Contains(icons, kind+":'") {
			t.Fatal("event without title or icon:", kind)
		}
	}
	if !strings.Contains(block("idleIcons"), "merged:'check',pr_abandoned:'close'") {
		t.Fatal("the new statuses have no icon")
	}
	// What opens in the main filter of the history: the end of the PR, the failures and what a person asked.
	history := cut("const historyHuman=", "// How a line of the history is marked")
	for _, kind := range []string{"'card_move_retry'", "'pr_checked'", "'card_move_failed'", "'pr_check_failed'", "'pr_merged'", "'pr_abandoned'", "'pr_reopened'"} {
		if !strings.Contains(history, kind) {
			t.Fatal("event out of the main filter of the history:", kind)
		}
	}
	if strings.Contains(history, "'card_moved'") {
		t.Fatal("a card that moved is routine: it stays out of the main filter")
	}
	form := cut("const cardFlowMoments=", "async function cardFlowCheck(")
	pr := cut("const prCheckable=", "async function checkPullRequest(")
	move := cut("const cardMoments=", "document.addEventListener('click',async e=>{\n  const b=e.target.closest?.('[data-card-move]')")
	check := `
const assert=require('assert');
const esc=v=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const field=(label,name,value='',placeholder='')=>'<label class="field"><span>'+label+'</span><input type="text" name="'+name+'" value="'+esc(value)+'" placeholder="'+esc(placeholder)+'"></label>';
const sentence=t=>/[.!?]$/.test(String(t||'').trim())?String(t).trim():String(t||'').trim()+'.';
const date=v=>'DIA('+v+')';
let allowed=true;
const can=()=>allowed;
` + form + pr + move + `
const board='https://dev.azure.com/acme/Loja/_boards/board/t/Fabrica/Backlog%20items',other='https://dev.azure.com/acme/Loja/_boards/board/t/Suporte/Backlog%20items';
// The form: seven moments (the last is the refusal of the analysis, decision 117), empty for a product without the section, the check only for a saved product.
const empty=cardFlowFields({}),saved=cardFlowFields({id:'p1',card_flow:{steps:{analysis:{board,column:'Em análise'},merged:{board:other,column:'Concluído "final"'}}}});
assert.ok(empty.includes('<h3>Movimentação do card no Azure DevOps</h3>'));
assert.equal((empty.match(/name="flow_board_/g)||[]).length,7);
assert.equal((empty.match(/name="flow_column_/g)||[]).length,7);
assert.ok(empty.includes('Recusada pelo Praxis: quadro (quando a análise recusa o pedido por estar fora do alcance do Praxis'));
assert.ok(!empty.includes('flow-columns-load')&&empty.includes('Depois de salvar o produto'));
for(const s of ['Análise: quadro (quando a análise começa)','Desenvolvimento: quadro','Testes: quadro','Homologação: quadro','PR aberto: quadro (quando o pull request é aberto)','PR concluído: quadro (quando o pull request é concluído no provedor)','Momento sem coluna não move o card','vale o quadro do momento de cima','demandas criadas à mão não têm card para mover','não para a demanda','se alguém o arrastar, ele fica onde a pessoa pôs','Work Items (leitura e escrita)'])assert.ok(empty.includes(s),s);
assert.ok(saved.includes('value="'+board+'"')&&saved.includes('value="Em análise"')&&saved.includes('value="Concluído &quot;final&quot;"')&&saved.includes('id="flow-columns-load"')&&saved.includes('Nada é escrito'));
// What the form sends: only the moments with a column, each with its board or the one above.
const fd=v=>({get:n=>v[n]});
assert.deepEqual(cardFlowData(fd({})),{card_flow:{steps:{},types:[]}});
assert.deepEqual(cardFlowData(fd({flow_board_analysis:' '+board+' ',flow_column_analysis:' Em análise ',flow_column_development:'Fazendo',flow_board_testing:other,flow_column_review:'Homologando',flow_board_pr_open:board,flow_column_pr_open:'Aguardando merge'})),
  {card_flow:{steps:{analysis:{board,column:'Em análise'},development:{board,column:'Fazendo'},review:{board:other,column:'Homologando'},pr_open:{board,column:'Aguardando merge'}},types:[]}});
// A column with no board anywhere above goes as it is: the server says what is missing.
assert.deepEqual(cardFlowData(fd({flow_column_testing:'Testando'})),{card_flow:{steps:{testing:{board:'',column:'Testando'}},types:[]}});
// The check of the boards: the columns of each, the column that does not exist, the board that failed.
const groups=cardFlowGroups(n=>({flow_board_analysis:board,flow_column_analysis:'em análise',flow_column_development:'Fazendo',flow_board_merged:other,flow_column_merged:'Concluído'})[n]);
assert.deepEqual(groups,[{label:'',pre:'',steps:{analysis:{board,column:'em análise'},development:{board,column:'Fazendo'},merged:{board:other,column:'Concluído'}}}]);
assert.deepEqual(cardFlowReport(groups,{[board]:{board:'Fabrica / Backlog items',columns:[{name:'Novo'},{name:'Em análise'},{name:'Concluído'}]},[other]:{error:'o projeto Loja não tem o quadro'}}),
  ['Fabrica / Backlog items: Novo, Em análise, Concluído.','Desenvolvimento: a coluna “Fazendo” não existe nesse quadro.','PR concluído: o projeto Loja não tem o quadro.']);
// The flows by type of card (decision 113): the saved ones and one more, empty, each with its six
// moments; the form sends the ones with a type or a column, each with its own board above.
const typed=cardFlowFields({id:'p1',card_flow:{steps:{analysis:{board,column:'Desenv'}},types:[{types:['Bug','Impediment'],steps:{analysis:{board:other,column:'Desenvolvimento'},pr_open:{board:other,column:'Ag. "QA"'}}}]}});
assert.ok(empty.includes('<strong>Por tipo de card.</strong>')&&empty.includes('O card de um tipo informado segue só a movimentação do tipo')&&empty.includes('Os cards dos outros tipos seguem a movimentação acima'));
assert.equal((empty.match(/name="flow_t0_(board|column)_/g)||[]).length,14);
assert.ok(empty.includes('Outro tipo de card (opcional)')&&empty.includes('name="flow_t0_types" value=""')&&!empty.includes('flow_t1_'));
assert.ok(typed.includes('Tipos de card desta movimentação')&&typed.includes('name="flow_t0_types" value="Bug, Impediment"')&&typed.includes('name="flow_t0_column_analysis" value="Desenvolvimento"')&&typed.includes('name="flow_t0_column_pr_open" value="Ag. &quot;QA&quot;"')&&typed.includes('list="flow-columns-t0_analysis"')&&typed.includes('<datalist id="flow-columns-t0_analysis">'));
assert.ok(typed.includes('name="flow_t1_types" value=""')&&typed.includes('name="flow_t1_board_merged"')&&!typed.includes('flow_t2_'));
assert.ok(typed.includes('name="flow_column_analysis" value="Desenv"'));
const sent={flow_board_analysis:board,flow_column_analysis:'Desenv',flow_t0_types:' Bug , Impediment,, ',flow_t0_board_analysis:other,flow_t0_column_analysis:' Desenvolvimento ',flow_t0_column_pr_open:'Ag. QA',flow_t1_types:'',flow_t1_column_testing:'Testando',flow_t2_types:'Task',flow_t3_types:' '};
const blank=n=>n in sent?sent[n]:null;
assert.deepEqual(cardFlowData({get:blank}),{card_flow:{steps:{analysis:{board,column:'Desenv'}},types:[
  {types:['Bug','Impediment'],steps:{analysis:{board:other,column:'Desenvolvimento'},pr_open:{board:other,column:'Ag. QA'}}},
  {types:[],steps:{testing:{board:'',column:'Testando'}}},
  {types:['Task'],steps:{}}]}});
// The check reads the boards of every flow and names the type in what it says.
const typedGroups=cardFlowGroups(blank);
assert.deepEqual(typedGroups.map(g=>[g.label,g.pre]),[['',''],['Bug, Impediment','t0_'],['Tipo não informado','t1_'],['Task','t2_']]);
assert.deepEqual(cardFlowReport(typedGroups.slice(0,2),{[board]:{board:'Fabrica / Backlog items',columns:[{name:'Desenv'}]},[other]:{board:'Suporte / Backlog items',columns:[{name:'Triagem'},{name:'desenvolvimento'}]}}),
  ['Fabrica / Backlog items: Desenv.','Suporte / Backlog items: Triagem, desenvolvimento.','Bug, Impediment · PR aberto: a coluna “Ag. QA” não existe nesse quadro.']);
assert.deepEqual(cardFlowReport(typedGroups.slice(0,2),{[other]:{error:'o time não existe'}}),['Bug, Impediment · Análise, Bug, Impediment · PR aberto: o time não existe.']);
// The PR of a demand: who may ask for the check, how it ended, the failure of the check.
const waiting={id:'d1',status:'pr_open',pr_url:'https://dev.azure.com/acme/Loja/_git/api/pullrequest/7'};
assert.deepEqual(prCheckAct(waiting),[{act:'check_pr',label:'Conferir o PR agora'}]);
assert.deepEqual(prCheckAct({...waiting,status:'pr_abandoned'}),[{act:'check_pr',label:'Conferir o PR agora'}]);
assert.deepEqual(prCheckAct({...waiting,status:'merged'}),[]);
assert.deepEqual(prCheckAct({status:'pr_open'}),[]);
allowed=false;assert.deepEqual(prCheckAct(waiting),[]);allowed=true;
assert.equal(prClosed({pull_request:{state:'merged',closed_by:'Ana Souza',closed_at:'2026-12-21T14:02:11Z'}},'Concluído'),'Concluído por Ana Souza em DIA(2026-12-21T14:02:11Z)');
assert.equal(prClosed({},'Concluído'),'Concluído');
assert.equal(prCheckProblem(waiting),'');
assert.equal(prCheckProblem({...waiting,pull_request:{error:'o provedor <recusou> o token',error_at:'2026-12-22T10:00:00Z'}}),' A consulta ao PR no provedor está falhando desde DIA(2026-12-22T10:00:00Z): o provedor &lt;recusou&gt; o token. O Praxis repete a consulta a cada 10 minutos.');
assert.ok(!prCheckProblem({...waiting,status:'pr_abandoned',pull_request:{error:'fora do ar'}}).includes('a cada 10 minutos'));
assert.deepEqual(Object.keys(prCheckToasts).sort(),['merged','pr_abandoned','pr_open']);
// The move of the card in the page of the demand: written, pending, failed with the new attempt.
assert.equal(cardMoveState({}),'');
const moved=cardMoveState({id:'d1',card_move:{card:1696,moment:'development',column:'Fazendo',moved_at:'2026-12-23T12:00:00Z',state:'Committed'}});
assert.ok(moved.includes('Card movido para a coluna Fazendo (Desenvolvimento) em DIA(2026-12-23T12:00:00Z); estado do card: Committed.'),moved);
assert.ok(cardMoveState({id:'d1',card_move:{card:1696,moment:'merged',column:'Concluído'}}).includes('Movimentação do card para a coluna Concluído (PR concluído) pendente'));
const failed=cardMoveState({id:'d"1',card_move:{card:1696,moment:'pr_open',column:'<Aguardando>',error:'o quadro não tem a coluna',next_at:'2026-12-23T12:05:00Z'}});
assert.ok(failed.includes('O card 1696 não foi movido para a coluna &lt;Aguardando&gt; (PR aberto): o quadro não tem a coluna. A demanda segue normalmente. Nova tentativa automática a partir de DIA(2026-12-23T12:05:00Z).'),failed);
assert.ok(failed.includes('data-card-move="d&quot;1"')&&failed.includes('Tentar de novo'));
allowed=false;assert.ok(!cardMoveState({id:'d1',card_move:{card:1,moment:'testing',column:'X',error:'recusado'}}).includes('data-card-move'));
`
	if out, err := exec.Command(node, "-e", check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
