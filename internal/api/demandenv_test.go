package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// apiEnvs is a service of the environments of the demands that only records the removals.
type apiEnvs struct{ removed []string }

func (a *apiEnvs) EnvUp(context.Context, runner.EnvSpec) (runner.EnvUpResult, error) {
	return runner.EnvUpResult{}, nil
}
func (a *apiEnvs) EnvStop(context.Context, string, int) (*core.EnvStop, error) { return nil, nil }
func (a *apiEnvs) EnvDiscard(context.Context, string) error                    { return nil }
func (a *apiEnvs) EnvRemove(_ context.Context, name string) error {
	a.removed = append(a.removed, name)
	return nil
}
func (a *apiEnvs) EnvList(context.Context) ([]runner.EnvUnit, error) { return nil, nil }
func (a *apiEnvs) EnvSubnets(context.Context) ([]string, error)      { return nil, nil }
func (a *apiEnvs) EnvName(key string) string                         { return "api-amb-" + key }

func demandEnvAPI(t *testing.T) (*httptest.Server, *store.Store, *security.Vault, *apiEnvs) {
	t.Helper()
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := security.NewVault(s, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "requester", "viewer"} {
		if _, err = s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now()); err != nil {
			t.Fatal(err)
		}
	}
	e := engine.New(s, v, nil, nil, nil, dir)
	envs := &apiEnvs{}
	e.Envs = envs
	ts := httptest.NewServer((&Server{Store: s, Vault: v, Engine: e, Web: http.NotFoundHandler()}).Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	return ts, s, v, envs
}

func apiEnvSpec() map[string]any {
	return map[string]any{"enabled": true, "image": "node:22-alpine", "command": []string{"node", "/servico/servidor.mjs"}, "port": 8080, "mounts": []map[string]string{{"from": "dados", "to": "/dados", "mode": "copy"}, {"from": "servico", "to": "/servico", "mode": "shared"}}, "variables": map[string]string{"DADOS_URL": "http://{host}:{porta}/"}, "service_env": []string{"DADOS_SENHA"}, "service_env_id": "forged-id"}
}

func TestDemandEnvRegistrationKeepsTheValuesOfTheServiceWriteOnly(t *testing.T) {
	ts, s, v, _ := demandEnvAPI(t)
	body := productWith(t, map[string]any{"demand_environment": apiEnvSpec(), "demand_environment_values": map[string]string{"DADOS_SENHA": "senha-do-servico-1"}})
	code, out := req(t, ts, "POST", "/products", "admin", body, nil)
	if code != 200 || strings.Contains(out, "senha-do-servico-1") {
		t.Fatal(code, out)
	}
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	spec := p.DemandEnvironment
	if spec == nil || spec.ServiceEnvID == "" || spec.ServiceEnvID == "forged-id" || spec.ReadySeconds != core.DefaultEnvReadySeconds || spec.Mounts[0].Mode != core.EnvCopy {
		t.Fatalf("%+v", spec)
	}
	if vaultEnv(t, v, spec.ServiceEnvID)["DADOS_SENHA"] != "senha-do-servico-1" {
		t.Fatal("value not in the vault")
	}
	var stored string
	s.DB.QueryRow("SELECT body FROM documents WHERE kind='product'").Scan(&stored)
	if strings.Contains(stored, "senha-do-servico-1") {
		t.Fatal("plaintext value in the product")
	}
	for _, role := range []string{"requester", "viewer"} {
		if _, list := req(t, ts, "GET", "/products", role, "", nil); strings.Contains(list, "demand_environment") || strings.Contains(list, "DADOS_SENHA") {
			t.Fatal(role, list)
		}
	}
	path := "/products/" + p.ID
	// A client of before (no field) keeps the registration and the value.
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": ""}), nil); code != 200 {
		t.Fatal(code, out)
	}
	s.Get("product", p.ID, &p)
	if p.DemandEnvironment == nil || p.DemandEnvironment.ServiceEnvID != spec.ServiceEnvID || vaultEnv(t, v, spec.ServiceEnvID)["DADOS_SENHA"] != "senha-do-servico-1" {
		t.Fatal("save without the field lost the environment")
	}
	// Listed without a value keeps it; a new value replaces it.
	edit := apiEnvSpec()
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": "", "demand_environment": edit}), nil); code != 200 || vaultEnv(t, v, spec.ServiceEnvID)["DADOS_SENHA"] != "senha-do-servico-1" {
		t.Fatal(code, out)
	}
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": "", "demand_environment": edit, "demand_environment_values": map[string]string{"DADOS_SENHA": "senha-do-servico-2"}}), nil); code != 200 || vaultEnv(t, v, spec.ServiceEnvID)["DADOS_SENHA"] != "senha-do-servico-2" {
		t.Fatal(code, out)
	}
	for name, bad := range map[string]map[string]any{
		"value of a name not listed": {"demand_environment": edit, "demand_environment_values": map[string]string{"OUTRA": "valor-qualquer"}},
		"new name without a value":   {"demand_environment": func() map[string]any { x := apiEnvSpec(); x["service_env"] = []string{"DADOS_SENHA", "NOVA"}; return x }()},
		"no port":                    {"demand_environment": func() map[string]any { x := apiEnvSpec(); x["port"] = 0; return x }()},
		"unknown placeholder": {"demand_environment": func() map[string]any {
			x := apiEnvSpec()
			x["variables"] = map[string]string{"X": "{servidor}"}
			return x
		}()},
		"values without the registration": {"demand_environment_remove": true, "demand_environment_values": map[string]string{"DADOS_SENHA": "x-valor"}},
	} {
		fields := map[string]any{"credential": ""}
		for k, val := range bad {
			fields[k] = val
		}
		if code, out = req(t, ts, "PUT", path, "admin", productWith(t, fields), nil); code != 400 || strings.Contains(out, "senha-do-servico") {
			t.Error(name, code, out)
		}
	}
	// Removing the registration takes its values from the vault.
	if code, out = req(t, ts, "PUT", path, "admin", productWith(t, map[string]any{"credential": "", "demand_environment_remove": true}), nil); code != 200 {
		t.Fatal(code, out)
	}
	var removed core.Product
	s.Get("product", p.ID, &removed)
	if removed.DemandEnvironment != nil {
		t.Fatal("registration kept")
	}
	if _, err := v.Get(spec.ServiceEnvID); err == nil {
		t.Fatal("values of the service kept in the vault")
	}
}

func TestEnvironmentsListAndRemoval(t *testing.T) {
	ts, s, _, envs := demandEnvAPI(t)
	d := core.Demand{ID: core.ID(), ProductID: "p1", Product: core.Product{Name: "Produto"}, Title: "Demanda com ambiente", Status: "running", Stage: core.Testing, CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	s.Put(core.DemandEnvKind, d.ID, core.DemandEnv{DemandID: d.ID, ProductID: "p1", Name: "api-amb-" + d.ID, Subnet: "10.231.0.0/28", IP: "10.231.0.2", Port: 8080, State: core.EnvRunning, Bytes: 5 << 20, Generation: 1, CreatedAt: core.Now(), UsedAt: core.Now()})
	code, out := req(t, ts, "GET", "/environments", "viewer", "", nil)
	var report engine.EnvReport
	if code != 200 || json.Unmarshal([]byte(out), &report) != nil || len(report.Items) != 1 || report.Items[0].Title != "Demanda com ambiente" || report.UsedBytes != 5<<20 || report.MaxBytes != 120<<30 || !report.On {
		t.Fatal(code, out)
	}
	if code, _ = req(t, ts, "POST", "/demands/"+d.ID+"/environment/remove", "viewer", "{}", nil); code != 403 {
		t.Fatal("viewer removed an environment", code)
	}
	if code, out = req(t, ts, "POST", "/demands/"+d.ID+"/environment/remove", "admin", "{}", nil); code != 409 {
		t.Fatal("removed the environment of a running demand", code, out)
	}
	d.Status = "paused"
	s.Put("demand", d.ID, d)
	if code, out = req(t, ts, "POST", "/demands/"+d.ID+"/environment/remove", "admin", "{}", nil); code != 200 || len(envs.removed) != 1 {
		t.Fatal(code, out)
	}
	var rec core.DemandEnv
	s.Get(core.DemandEnvKind, d.ID, &rec)
	if rec.State != core.EnvRemoved || !strings.Contains(rec.RemovedWhy, "admin") {
		t.Fatalf("%+v", rec)
	}
	// The event carries who asked: the history marks it as an action of a person.
	events, _ := s.Events(d.ID, 0)
	if len(events) == 0 || events[len(events)-1].Kind != "environment_removed" || events[len(events)-1].Actor != "admin" || events[len(events)-1].Via != core.ViaScreen {
		t.Fatalf("%+v", events)
	}
	// The demand view shows its environment.
	if _, out = req(t, ts, "GET", "/demands/"+d.ID, "admin", "", nil); !strings.Contains(out, `"demand_env"`) {
		t.Fatal(out)
	}
	if code, _ = req(t, ts, "POST", "/demands/nada/environment/remove", "admin", "{}", nil); code != 404 {
		t.Fatal(code)
	}
}

func TestSettingsKeepTheEnvironmentsOfTheDemands(t *testing.T) {
	ts, _, _, _ := demandEnvAPI(t)
	set := core.DefaultSettings
	set.DemandEnvironments, set.EnvironmentMaxGB, set.EnvironmentKeepHours, set.EnvironmentIdleDays = "off", 50, 24, 2
	if code, out := req(t, ts, "PUT", "/settings", "admin", core.JSON(set), nil); code != 200 {
		t.Fatal(code, out)
	}
	// A client that does not know them keeps the saved ones.
	if code, out := req(t, ts, "PUT", "/settings", "admin", core.JSON(core.DefaultSettings), nil); code != 200 {
		t.Fatal(code, out)
	}
	_, out := req(t, ts, "GET", "/settings", "admin", "", nil)
	var got core.Settings
	json.Unmarshal([]byte(out), &got)
	if got.DemandEnvironments != "off" || got.EnvironmentMaxGB != 50 || got.EnvironmentKeepHours != 24 || got.EnvironmentIdleDays != 2 {
		t.Fatalf("%+v", got)
	}
	bad := core.DefaultSettings
	bad.DemandEnvironments = "talvez"
	if code, _ := req(t, ts, "PUT", "/settings", "admin", core.JSON(bad), nil); code != 400 {
		t.Fatal("invalid switch accepted", code)
	}
}

// Decision 102: a person restarts or restores the environment of a demand whose stage is not running;
// the answer comes at once with the environment, the events carry who did it.
func TestEnvironmentRestartAndRestoreByAPerson(t *testing.T) {
	ts, s, _, _ := demandEnvAPI(t)
	spec := core.DemandEnvSpec{Enabled: true, Image: "node:22-alpine", Port: 8080, Mounts: []core.EnvMount{{From: "dados", To: "/dados", Mode: core.EnvCopy}}}
	p := core.Product{ID: "p1", Name: "Produto", Platform: "linux", DemandEnvironment: &spec}
	s.Put("product", p.ID, p)
	d := core.Demand{ID: core.ID(), ProductID: "p1", Product: p, Title: "Demanda com ambiente", Status: "running", Stage: core.Testing, CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	s.Put(core.DemandEnvKind, d.ID, core.DemandEnv{DemandID: d.ID, ProductID: "p1", Name: "api-amb-" + d.ID, Subnet: "10.231.0.0/28", IP: "10.231.0.2", Port: 8080, State: core.EnvRunning, Bytes: 1, Generation: 1, CreatedAt: core.Now(), UsedAt: core.Now()})
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/environment/restart", "viewer", "{}", nil); code != 403 {
		t.Fatal("viewer restarted an environment", code)
	}
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/environment/restore", "admin", "{}", nil); code != 409 || !strings.Contains(out, "em execução") {
		t.Fatal("restored the environment of a running demand", code, out)
	}
	d.Status = "paused"
	s.Put("demand", d.ID, d)
	// The reference is missing: the restore says what is missing, at once.
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/environment/restore", "admin", "{}", nil); code != 409 || !strings.Contains(out, "referência") {
		t.Fatal(code, out)
	}
	if code, out := req(t, ts, "POST", "/demands/"+d.ID+"/environment/restart", "admin", "{}", nil); code != 202 || !strings.Contains(out, `"items"`) {
		t.Fatal(code, out)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		events, _ := s.Events(d.ID, 0)
		var restarted *core.Event
		for i := range events {
			if events[i].Kind == "environment_restarted" {
				restarted = &events[i]
			}
		}
		if restarted != nil && restarted.Actor != "" {
			if restarted.Actor != "admin" || restarted.Via != core.ViaScreen {
				t.Fatalf("%+v", restarted)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no restart event with who did it")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if code, _ := req(t, ts, "POST", "/demands/nada/environment/restart", "admin", "{}", nil); code != 404 {
		t.Fatal(code)
	}
}

// The page of a demand shows its environment and the buttons from the view exactly as GET
// /demands/{id} returns it (demand_env and demand_env_repair at the top, beside criteria), and the
// history opens on the repairs, the restores and the requests of a person. The functions of the panel
// run in node, when there is one.
func TestDemandPageReadsTheEnvironmentFromTheView(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	ts, s, _, _ := demandEnvAPI(t)
	d := core.Demand{ID: core.ID(), ProductID: "p1", Product: core.Product{Name: "Produto"}, Title: "Demanda com ambiente", Status: "paused", Stage: core.Development, CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	s.Put(core.DemandEnvKind, d.ID, core.DemandEnv{DemandID: d.ID, ProductID: "p1", Name: "api-amb-" + d.ID, Subnet: "10.231.0.0/28", IP: "10.231.0.2", Port: 8080, Revision: "r1", State: core.EnvRunning, Bytes: 5 << 20, Generation: 1, CreatedAt: core.Now(), UsedAt: core.Now()})
	// The events as the engine writes them; a request of a person carries who asked.
	s.Event(d.ID, "environment_started", "Desenvolvimento: ambiente da demanda iniciado de novo, com os dados que tinha, em 0,6 s.")
	s.Event(d.ID, "environment_repair", "Desenvolvimento: a conferência do ambiente do produto falhou no ambiente da demanda. Antes do agente, o controlador reinicia o serviço e, se não bastar, restaura os dados da referência do produto (o que a demanda gravou nele se perde).")
	s.Event(d.ID, "environment_repair", "Desenvolvimento: o reparo do ambiente da demanda não resolveu (base fora). Os dados que a demanda tinha gravado no ambiente se perderam na restauração: o ambiente tem agora os dados da referência. Segue a espera do ambiente.")
	before, _ := s.LastEventID(d.ID)
	s.Event(d.ID, "environment_restored", "Ambiente da demanda restaurado da referência do produto (revisão r1) por Ana: o que a demanda tinha gravado nele se perdeu; o endereço continua o mesmo (10.231.0.2:8080).")
	s.MarkEvents(d.ID, before, []string{"environment_restored"}, "Ana", core.ViaScreen)
	code, out := req(t, ts, "GET", "/demands/"+d.ID, "admin", "", nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	source, err := os.ReadFile(filepath.Join("..", "..", "web", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	js := strings.ReplaceAll(string(source), "\r\n", "\n")
	slice := func(from, to string) string {
		start := strings.Index(js, from)
		end := strings.Index(js[start+1:], to) + start + 1
		if start < 0 || end <= start {
			t.Fatal("panel code missing:", from)
		}
		return js[start:end]
	}
	code1 := slice("// Decision 102: restart, restore and remove the environment", "function bindEnvActions(")
	code2 := slice("const historyHuman=", "function historyItems(")
	check := `
const assert=require('assert');
const esc=s=>String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;');
const can=()=>true;
const view=` + out + `;
let state={detail:view};
const d=view.demand;
assert.equal(d.demand_env,undefined,'the API keeps the environment at the top of the view');
let row=envFactRow(d);
assert.ok(row&&row[0]==='Ambiente da demanda','no line of the environment: '+JSON.stringify(row));
for(const part of ['Ligado','10.231.0.2:8080','r1','data-env-act="restart"','data-env-act="restore"','data-env-act="remove"'])assert.ok(row[1].includes(part),part+' in '+row[1]);
state={detail:{...view,demand_env_repair:'restoring'}};
row=envFactRow(d);
assert.ok(row[1].includes('Restaurando da referência')&&!row[1].includes('data-env-act'),row[1]);
state={detail:{...view,demand_env:{...view.demand_env,state:'removed'}}};
assert.equal(envFactRow(d),false);
state={detail:{...view,demand:{...d,id:'outra'}}};
assert.equal(envFactRow(d),false,'the environment of another demand');
const marks=Object.fromEntries(view.events.map(e=>[e.message.slice(0,40),historyEventMarks(e,false)]));
const by=prefix=>Object.entries(marks).find(([m])=>m.startsWith(prefix))[1];
assert.deepEqual(by('Desenvolvimento: ambiente da demanda ini'),{cls:'',key:false});
assert.deepEqual(by('Desenvolvimento: a conferência do ambien'),{cls:'is-auto',key:true});
assert.deepEqual(by('Desenvolvimento: o reparo do ambiente da'),{cls:'is-fail',key:true});
assert.deepEqual(by('Ambiente da demanda restaurado da refer'),{cls:'is-human',key:true});
for(const kind of ['environment_repair','environment_restored','environment_restarted','environment_removed'])assert.ok(historyKey.includes(kind),kind);
for(const kind of ['environment_created','environment_started','environment_stopped'])assert.ok(!historyKey.includes(kind),kind);
assert.equal(historyEventMarks({kind:'environment_repair',message:'O pedido de Ana para restaurar o ambiente da demanda falhou: x',actor:'Ana',via:'screen'},false).cls,'is-fail');
`
	if out, err := exec.Command(node, "-e", code1+code2+check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
