package web

import (
	"os/exec"
	"strings"
	"testing"
)

// The privacy section of the product form (decision 109): both options off for a product without
// the section, each with a help that says what it does and what it does not guarantee; the form
// always sends both; the history names the new events.
func TestProductFormPrivacySection(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	start, end := strings.Index(js, "const privacyFields="), strings.Index(js, "// The environment of data of each demand")
	if start < 0 || end < start {
		t.Fatal("privacy form functions missing")
	}
	for _, use := range []string{"privacyFields(p)+", "Object.assign(data,privacyData(fd));"} {
		if !strings.Contains(js, use) {
			t.Fatal("the product form does not use", use)
		}
	}
	for _, kind := range []string{"prerequisite_outside_consulted", "prerequisite_outside_used", "prerequisite_outside_unreached", "prerequisite_outside_ignored"} {
		if strings.Count(js, kind+":'") != 2 || !strings.Contains(js, "'"+kind+"'") {
			t.Fatal("event without title, icon or place in the history:", kind)
		}
	}
	check := `
const assert=require('assert');
const off=privacyFields({}),on=privacyFields({privacy:{outside_databases:true,web_search:true}});
assert.ok(off.includes('<h3>Privacidade</h3>')&&!off.includes('checked'));
assert.equal((on.match(/checked/g)||[]).length,2);
assert.equal((privacyFields({privacy:{web_search:true}}).match(/checked/g)||[]).length,1);
for(const s of ['Acessa bases fora das cadastradas','A análise só consulta','Desenvolvimento, testes e homologação usam essa base para conferir a correção','nela podem gravar','Os testes automatizados e as verificações oficiais continuam só nas bases cadastradas','segue sem parar e registra isso','regra dada ao agente: o Praxis não bloqueia acesso nem gravação nessa base','Acessa a internet para buscas','WebSearch e WebFetch','a rede da máquina da etapa não é bloqueada'])assert.ok(off.includes(s),s);
const fd=names=>({has:n=>names.includes(n)});
assert.deepEqual(privacyData(fd([])),{privacy:{outside_databases:false,web_search:false}});
assert.deepEqual(privacyData(fd(['privacy_outside_databases'])),{privacy:{outside_databases:true,web_search:false}});
assert.deepEqual(privacyData(fd(['privacy_outside_databases','privacy_web_search'])),{privacy:{outside_databases:true,web_search:true}});
`
	if out, err := exec.Command(node, "-e", js[start:end]+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
