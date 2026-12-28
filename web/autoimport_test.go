package web

import (
	"os/exec"
	"strings"
	"testing"
)

// The panel after decision 117: the two sections of the product form (the automatic import of the
// cards of a board and the refusal by the analysis), which the form always sends; the line of the
// latest reading of the board; the moment of the refusal in the move of the card; and the marks of
// a refused demand in the board, the lists and the page.
func TestAutoImportAndRefusalInThePanel(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	start, end := strings.Index(js, "function intakeFields(p){"), strings.Index(js, "function triageFields(p){")
	if start < 0 || end < start {
		t.Fatal("the form functions of the automatic import are missing")
	}
	for _, use := range []string{
		"intakeFields(p)+", "Object.assign(data,intakeData(fd));for(const k of Object.keys(data))if(k.startsWith('autoimp_')||k==='reach_refuse')delete data[k];",
		"'/auto-import/run'", "await request('/products/'+encodeURIComponent(id)+'/auto-import')",
		"['refused','Recusada pelo Praxis','quando a análise recusa o pedido por estar fora do alcance do Praxis", "merged:'PR concluído',refused:'Recusada pelo Praxis'};",
		"group('Recusadas pelo Praxis',ended.filter(c=>c.status==='given_up'&&c.refused))+group('Encerradas sem conclusão',ended.filter(c=>c.status==='given_up'&&!c.refused))",
		"c.status==='given_up'?(c.refused?'Recusada pelo Praxis':'Encerrada sem conclusão')", "g.refused?'RECUSADA PELA ANÁLISE':'ENCERRADA SEM CONCLUSÃO'",
		"if(r.refusal)return step('Recusada pelo Praxis',", "given_up:'Encerrada sem conclusão',refused:'Recusada pelo Praxis',", "'given_up','refused','person_asked'",
	} {
		if !strings.Contains(js, use) {
			t.Fatal("the panel does not have", use)
		}
	}
	check := `
const assert=require('assert');
const esc=v=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const field=(label,name,value='',placeholder='',type='text')=>'<label class="field"><span>'+label+'</span><input type="'+type+'" name="'+name+'" value="'+esc(value)+'" placeholder="'+esc(placeholder)+'"></label>';
const date=v=>'DIA('+v+')';
` + js[start:end] + `
const board='https://dev.azure.com/acme/Loja/_boards/board/t/Suporte/Backlog%20items?System.State=New&Custom.produto=loja';
// A product without the sections: both off, the default limit, no reading to ask for.
const off=intakeFields({});
assert.ok(off.includes('<h3>Importação automática de cards</h3>')&&off.includes('<h3>Recusa na análise</h3>')&&!off.includes('checked')&&!off.includes('autoimp-run'));
assert.ok(off.includes('name="autoimp_daily" value="20"')&&off.includes('name="autoimp_filter" value=""'));
for(const s of ['Bug vira correção','mesmo cancelada, não volta sozinho','fica com a triagem','Sem o estado, cards de todas as colunas viram demanda','Card com o campo do produto vazio não é importado por ninguém','O que passar do limite espera no quadro','<code>Rejeitado_Praxis</code>','Um critério isolado que não dá para provar aqui não recusa o pedido','<code>.praxis/alcance.md</code>','reabrir a demanda recusada com uma orientação'])assert.ok(off.includes(s),s);
// A saved product with both on: the values, and the reading asked for now.
const on=intakeFields({id:'p1',auto_import:{enabled:true,filter:board,daily_limit:5},reach:{refuse:true}});
assert.equal((on.match(/checked/g)||[]).length,2);
assert.ok(on.includes('value="'+esc(board)+'"')&&on.includes('name="autoimp_daily" value="5"')&&on.includes('id="autoimp-run"')&&on.includes('Salve antes de ler um quadro novo'));
// Saved and off, or not saved yet: nothing to read.
assert.ok(!intakeFields({id:'p1',auto_import:{enabled:false,filter:board}}).includes('autoimp-run'));
assert.ok(!intakeFields({auto_import:{enabled:true,filter:board}}).includes('autoimp-run'));
// The form always sends both sections.
const fd=v=>({has:n=>n in v,get:n=>v[n]});
assert.deepEqual(intakeData(fd({})),{auto_import:{enabled:false,filter:'',daily_limit:0},reach:{refuse:false}});
assert.deepEqual(intakeData(fd({autoimp_enabled:'on',autoimp_filter:' '+board+' ',autoimp_daily:'7',reach_refuse:'on'})),{auto_import:{enabled:true,filter:board,daily_limit:7},reach:{refuse:true}});
// The latest reading in one line.
assert.equal(autoImportText(undefined),'O quadro ainda não foi lido desde que o controlador subiu.');
assert.equal(autoImportText({at:'T',error:'o token não tem acesso'}),'Leitura de DIA(T): o token não tem acesso');
assert.equal(autoImportText({at:'T',listed:4,created:3}),'Leitura de DIA(T): 4 card(s) no quadro, 3 demanda(s) criada(s).');
assert.equal(autoImportText({at:'T',listed:200,truncated:true,created:0,waiting:2,in_triage:1,problems:['card 104: sem título']}),
  'Leitura de DIA(T): 200 card(s) no quadro (há mais do que o limite de uma leitura), 0 demanda(s) criada(s), 2 esperando o limite diário, 1 na triagem. Não importados: card 104: sem título.');
`
	if out, err := exec.Command(node, "-e", check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
