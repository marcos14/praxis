package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// Planted where a tool could reach them: none may ever come back.
const (
	plantedEnv    = "valor-ambiente-secreto"
	plantedPatch  = "MARCADOR-DO-PATCH-NAO-PODE-SAIR"
	plantedSource = "MARCADOR-DO-CODIGO-NAO-PODE-SAIR"
	plantedAuth   = "MARCADOR-DA-PASTA-AUTH"
)

// plantedSecrets are every secret of the fixture: the credential of the account, the webhook of the
// product, the value of the test environment.
var plantedSecrets = []string{"test-secret-not-real", "chave-secreta-de-teste", "token-secreto-de-teste", plantedEnv}

// toolsFixture is coordFixture with secrets planted where the tools read: the test environment of the
// product, an event and a long log that quote them, a run of the demand with its patch, its folder
// auth and a source file beside it.
func toolsFixture(t *testing.T) (coordSetup, core.Run) {
	t.Helper()
	s := coordFixture(t)
	var p core.Product
	s.e.Store.Get("product", s.d.ProductID, &p)
	p.TestEnvID, _ = s.e.Vault.Put("", core.JSON(map[string]string{"ERP_SENHA": plantedEnv}))
	p.TestEnv = []string{"ERP_SENHA"}
	s.e.Store.Put("product", p.ID, p)
	s.e.Store.Event(s.d.ID, "notice_failed", "Aviso não enviado para "+testHook+" com "+plantedEnv)
	r := core.Run{ID: core.ID(), DemandID: s.d.ID, Stage: core.Development, AgentID: s.a.ID, Harness: "codex", Iteration: 1, Status: "failed",
		Error: "falhou com " + plantedEnv, StartedAt: core.Now(), FinishedAt: core.Now(),
		Checks: []core.CheckResult{{Name: "unit", Kind: "unit", Output: "saída com " + plantedEnv, DurationMS: 4000}}}
	s.e.Store.Put("run", r.ID, r)
	dir := filepath.Join(s.e.Root, "runs", r.ID)
	os.MkdirAll(filepath.Join(dir, "auth"), 0o755)
	os.MkdirAll(filepath.Join(dir, "gates", "02-tela"), 0o755)
	os.MkdirAll(filepath.Join(dir, "workspace"), 0o755)
	var log strings.Builder
	log.WriteString("COMECO-DO-LOG\n")
	for i := 0; log.Len() < 40<<10; i++ {
		fmt.Fprintf(&log, "linha %d do log, com a senha %s e o gancho %s\n", i, plantedEnv, testHook)
	}
	log.WriteString("FIM-DO-LOG\n")
	os.WriteFile(filepath.Join(dir, "run.log"), []byte(log.String()), 0o644)
	os.WriteFile(filepath.Join(dir, "change.patch"), []byte(plantedPatch), 0o644)
	os.WriteFile(filepath.Join(dir, "auth", "auth.json"), []byte(plantedAuth), 0o644)
	os.WriteFile(filepath.Join(dir, "workspace", "main.go"), []byte(plantedSource), 0o644)
	os.WriteFile(filepath.Join(dir, "gates", "02-tela", "resumo.txt"), []byte("a tela abriu; senha "+plantedEnv), 0o644)
	return s, r
}

// noLeak fails when text carries a secret or what never leaves through a tool.
func noLeak(t *testing.T, where, text string) {
	t.Helper()
	for _, x := range append(append([]string{}, plantedSecrets...), plantedPatch, plantedSource, plantedAuth, testHook) {
		if strings.Contains(text, x) {
			t.Fatalf("%s carries %q:\n%s", where, x, text)
		}
	}
}

func callTool(t *testing.T, e *Engine, c ToolCaller, name, args string) (map[string]any, string, bool) {
	t.Helper()
	text, ok := e.CallTool(context.Background(), c, name, args)
	if len(text) > toolResultMax {
		t.Fatalf("%s: %d bytes", name, len(text))
	}
	out := map[string]any{}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s did not give a JSON object: %v\n%s", name, err, text)
	}
	return out, text, ok
}

// The registry: every tool reads, answers bounded and masked JSON, and never gives the code, the
// patch, the folder auth, a credential or a value of the test environment.
func TestToolsAreBoundedAndMasked(t *testing.T) {
	s, r := toolsFixture(t)
	c := CoordinatorCaller(s.d.ID)
	listed := ToolsFor(c)
	names := []string{}
	for _, tool := range listed {
		names = append(names, tool.Name)
		var schema map[string]any
		if err := json.Unmarshal(tool.Parameters, &schema); err != nil || schema["type"] != "object" || schema["additionalProperties"] != false || tool.Description == "" {
			t.Fatalf("%s: %s", tool.Name, tool.Parameters)
		}
	}
	want := "ler_demanda listar_eventos listar_execucoes ler_execucao ler_log listar_paradas ler_tentativas ler_produto listar_contas ler_fila listar_autorizacoes buscar_mesma_causa"
	if strings.Join(names, " ") != want {
		t.Fatal(names)
	}
	calls := map[string]string{"ler_demanda": `{}`, "listar_eventos": `{"limite":50}`, "listar_execucoes": `{}`, "ler_execucao": `{"execucao":"` + r.ID + `"}`,
		"ler_log": `{"execucao":"` + r.ID + `"}`, "listar_paradas": `{}`, "ler_tentativas": `{}`, "ler_produto": `{}`, "listar_contas": `{}`, "ler_fila": `{}`,
		"listar_autorizacoes": `{}`, "buscar_mesma_causa": `{}`}
	for name, args := range calls {
		out, text, ok := callTool(t, s.e, c, name, args)
		if !ok || out["erro"] != nil {
			t.Fatalf("%s: %s", name, text)
		}
		noLeak(t, name, text)
	}
	// The run: its checks and the end of their output, masked; the vault ids never.
	_, text, _ := callTool(t, s.e, c, "ler_execucao", `{"execucao":"`+r.ID+`"}`)
	if !strings.Contains(text, "[REDACTED]") || !strings.Contains(text, `"nome":"unit"`) {
		t.Fatal(text)
	}
	_, text, _ = callTool(t, s.e, c, "ler_produto", `{}`)
	var p core.Product
	s.e.Store.Get("product", s.d.ProductID, &p)
	if strings.Contains(text, p.TestEnvID) || strings.Contains(text, p.NotifyWebhookID) || !strings.Contains(text, "ERP_SENHA") {
		t.Fatal(text)
	}
	// The summary of a gate, by its name; a name that is not there says which are.
	out, text, ok := callTool(t, s.e, c, "ler_log", `{"execucao":"`+r.ID+`","verificacao":"02-tela"}`)
	if !ok || !strings.Contains(out["texto"].(string), "a tela abriu") {
		t.Fatal(text)
	}
	noLeak(t, "resumo", text)
	if out, text, ok = callTool(t, s.e, c, "ler_log", `{"execucao":"`+r.ID+`","verificacao":"../auth"}`); ok || !strings.Contains(out["erro"].(string), "02-tela") {
		t.Fatal(text)
	}
}

// A long log comes in pieces counted from the end, each saying how to ask for the one before; the
// events come in pages, the newest first.
func TestToolsPage(t *testing.T) {
	s, r := toolsFixture(t)
	c := CoordinatorCaller(s.d.ID)
	out, text, _ := callTool(t, s.e, c, "ler_log", `{"execucao":"`+r.ID+`"}`)
	if !strings.Contains(out["texto"].(string), "FIM-DO-LOG") || strings.Contains(out["texto"].(string), "COMECO-DO-LOG") || out["continuar"] == nil {
		t.Fatal(text)
	}
	seen := 0
	for skip := out["proximo_pular"]; skip != nil && seen < 20; seen++ {
		out, text, _ = callTool(t, s.e, c, "ler_log", fmt.Sprintf(`{"execucao":"%s","pular":%d}`, r.ID, int(skip.(float64))))
		noLeak(t, "ler_log", text)
		skip = out["proximo_pular"]
	}
	if !strings.Contains(out["texto"].(string), "COMECO-DO-LOG") || out["aviso"] != "Este é o começo do log." || seen < 2 {
		t.Fatal(seen, text)
	}
	for i := 0; i < 5; i++ {
		s.e.Store.Event(s.d.ID, "guided", fmt.Sprintf("orientação %d", i))
	}
	out, text, _ = callTool(t, s.e, c, "listar_eventos", `{"limite":2}`)
	events := out["eventos"].([]any)
	if len(events) != 2 || !strings.Contains(events[0].(map[string]any)["mensagem"].(string), "orientação 4") || out["continuar"] == nil {
		t.Fatal(text)
	}
	last := int(events[1].(map[string]any)["id"].(float64))
	out, text, _ = callTool(t, s.e, c, "listar_eventos", fmt.Sprintf(`{"limite":2,"antes":%d,"tipo":"guided"}`, last))
	events = out["eventos"].([]any)
	if len(events) != 2 || !strings.Contains(events[0].(map[string]any)["mensagem"].(string), "orientação 2") {
		t.Fatal(text)
	}
}

// What goes wrong in a call is an error text the model can read, never a panic nor the end of the
// analysis: an unknown tool, arguments that are not JSON or out of the schema, a demand out of scope.
func TestToolErrorsAreText(t *testing.T) {
	s, r := toolsFixture(t)
	c := CoordinatorCaller(s.d.ID)
	for _, x := range []struct{ name, args, want string }{
		{"apagar_tudo", `{}`, "não existe"},
		{"ler_demanda", `{"demanda":`, "não são um objeto JSON"},
		{"ler_demanda", `[1,2]`, "não são um objeto JSON"},
		{"ler_demanda", `{"caminho":"/etc"}`, "desconhecido"},
		{"listar_eventos", `{"limite":"muitos"}`, "inteiro"},
		{"listar_eventos", `{"limite":500}`, "de 1 a 50"},
		{"ler_execucao", `{}`, "falta o parâmetro"},
		{"ler_execucao", `{"execucao":"de-outra"}`, "não é desta demanda"},
		{"ler_demanda", `{"demanda":"outra-demanda"}`, "fora do escopo"},
		{"listar_contas", `{"x":1}`, "não recebe parâmetros"},
	} {
		out, text, ok := callTool(t, s.e, c, x.name, x.args)
		if ok || !strings.Contains(fmt.Sprint(out["erro"]), x.want) {
			t.Fatalf("%s %s: %s", x.name, x.args, text)
		}
	}
	// A run of another demand is out of scope too.
	other := r
	other.ID, other.DemandID = core.ID(), "outra-demanda"
	s.e.Store.Put("run", other.ID, other)
	if out, text, ok := callTool(t, s.e, c, "ler_log", `{"execucao":"`+other.ID+`"}`); ok || !strings.Contains(fmt.Sprint(out["erro"]), "não é desta demanda") {
		t.Fatal(text)
	}
	// A person reads only what the panel lets them read, and must name the demand.
	s.e.CanRead = func(owner string, d core.Demand) bool { return owner == "ana" }
	person := PersonCaller("bruno", func(string) bool { return true })
	if out, text, ok := callTool(t, s.e, person, "ler_demanda", `{"demanda":"`+s.d.ID+`"}`); ok || !strings.Contains(fmt.Sprint(out["erro"]), "não foi encontrada") {
		t.Fatal(text)
	}
	if out, text, ok := callTool(t, s.e, person, "ler_demanda", `{}`); ok || !strings.Contains(fmt.Sprint(out["erro"]), "informe a demanda") {
		t.Fatal(text)
	}
	if _, text, ok := callTool(t, s.e, PersonCaller("ana", func(string) bool { return true }), "ler_demanda", `{"demanda":"`+s.d.ID+`"}`); !ok {
		t.Fatal(text)
	}
}

// buscar_mesma_causa finds the other demands stopped by the same cause, with what was tried: all of
// them for the coordinator, only the readable ones for a person.
func TestSameCauseAcrossDemands(t *testing.T) {
	s, _ := toolsFixture(t)
	own, err := s.e.Ledger(s.d.ID)
	if err != nil || len(own.Stops) == 0 {
		t.Fatalf("%+v %v", own, err)
	}
	print := own.Stops[0].Print
	other := core.Demand{ID: core.ID(), ProductID: s.d.ProductID, Product: s.d.Product, Ref: "1886", Title: "Outra demanda", Status: "failed", Stage: core.Development}
	s.e.Store.Put("demand", other.ID, other)
	s.e.Store.Put(core.LedgerKind, other.ID, core.CauseLedger{DemandID: other.ID,
		Stops:    []core.LedgerStop{{EventID: 9001, At: core.Now(), Print: print, Occurrence: 1}, {EventID: 9002, At: core.Now(), Print: print, Occurrence: 2}},
		Attempts: []core.Attempt{{StopEventID: 9001, Print: print.Hash, Strategy: core.Strategy{Action: core.ActResume}, By: "Ana", At: core.Now(), Returned: true}}})
	c := CoordinatorCaller(s.d.ID)
	out, text, ok := callTool(t, s.e, c, "buscar_mesma_causa", `{}`)
	list, _ := out["demandas"].([]any)
	if !ok || len(list) != 1 || list[0].(map[string]any)["card"] != "1886" || list[0].(map[string]any)["paradas"] != float64(2) || !strings.Contains(text, `"a_causa_voltou":true`) {
		t.Fatal(text)
	}
	noLeak(t, "buscar_mesma_causa", text)
	s.e.CanRead = func(owner string, d core.Demand) bool { return d.ID != other.ID }
	out, text, _ = callTool(t, s.e, PersonCaller("bruno", func(string) bool { return true }), "buscar_mesma_causa", `{"demanda":"`+s.d.ID+`"}`)
	if list, _ := out["demandas"].([]any); len(list) != 0 {
		t.Fatal(text)
	}
}
