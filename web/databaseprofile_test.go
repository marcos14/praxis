package web

import (
	"os/exec"
	"strings"
	"testing"
)

func TestDatabaseProfilesFormKeepsValuesWriteOnlyAndSeparate(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	source, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	start, end := strings.Index(js, "function envRow("), strings.Index(js, "function sourceRow(")
	if start < 0 || end < start {
		t.Fatal("environment form functions missing")
	}
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const icon=()=>'';
const field=(label,name,value,placeholder)=>'<label>'+esc(label)+'<input name="'+name+'" value="'+esc(value)+'" placeholder="'+esc(placeholder)+'"></label>';
const area=(label,name,value)=>'<label>'+esc(label)+'<textarea name="'+name+'">'+esc(value)+'</textarea></label>';
const $=(selector,row)=>({value:row.fields[selector.slice(6,-1)],checked:row.fields[selector.slice(6,-1)]===true});
const $$=(selector,row)=>selector==='.database-profile-row'?row.profiles:row.variables;
const profile={id:'erp',name:'ERP.FDB',aliases:['ERP_TESTE'],env:['DB_PASSWORD'],env_id:'never-render-vault-id',revision:'public-v1'};
const html=databaseProfileRow(profile);
assert.ok(html.includes('type="password"')&&html.includes('Novo valor (vazio mantém o atual)'));
assert.ok(html.includes('name="db_profile_id" value="erp"')&&html.includes('readonly'));
assert.ok(!html.includes('never-render-vault-id'));
assert.ok(databaseProfileRow({...profile,name:'<script>bad()</script>'}).includes('&lt;script&gt;'));
const row={dataset:{revision:'public-v1'},fields:{db_profile_id:'erp',db_profile_name:'ERP.FDB',db_profile_aliases:'ERP_TESTE\n'},variables:[{fields:{env_name:'DB_PASSWORD',env_value:''}}]};
assert.deepEqual(databaseProfilesData({profiles:[row]}),{database_profiles:[{id:'erp',name:'ERP.FDB',aliases:['ERP_TESTE'],env:['DB_PASSWORD'],revision:'public-v1'}],database_profile_values:{}});
row.variables[0].fields.env_value='new-private-value';
const changed=databaseProfilesData({profiles:[row]});
assert.deepEqual(changed.database_profile_values,{erp:{DB_PASSWORD:'new-private-value'}});
assert.ok(!JSON.stringify(changed.database_profiles).includes('new-private-value'));
assert.deepEqual(databaseProfilesData({profiles:[]}),{database_profiles:[],database_profile_values:{}});
assert.ok(html.includes('name="db_profile_default"')&&!html.includes('name="db_profile_default" checked')&&html.includes('Base padrão do produto')&&html.includes('não cita nenhuma base cadastrada'));
assert.ok(databaseProfileRow({...profile,default:true}).includes('name="db_profile_default" checked'));
row.fields.db_profile_default=true;
assert.equal(databaseProfilesData({profiles:[row]}).database_profiles[0].default,true);
const boxes=[{checked:true},{checked:false},{checked:true}];
boxes[1].checked=true;exclusiveDatabaseDefault(boxes,boxes[1]);
assert.deepEqual(boxes.map(b=>b.checked),[false,true,false]);
boxes[1].checked=false;exclusiveDatabaseDefault(boxes,boxes[1]);
assert.deepEqual(boxes.map(b=>b.checked),[false,false,false]);
`
	if out, err := exec.Command(node, "-e", js[start:end]+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
