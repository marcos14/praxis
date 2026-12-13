package api

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

// The endpoint MCP (mcp.go, engine/mcp.go): the protocol in both eras, the access key as the only way
// in, the tools by the permissions of the key, the actions with the checks of the conversation, the
// audit and the masks.

const (
	mcpModernVersion = "2026-07-28"
	mcpLegacyVersion = "2025-11-25"
)

// mcpPost sends one message to /mcp with the bearer key ("" for none) and the headers.
func mcpPost(t *testing.T, ts *httptest.Server, key string, headers map[string]string, body string) (int, http.Header, string) {
	t.Helper()
	r, err := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

// modern is a request of the modern era: the version in _meta and the headers that mirror it.
func modern(id any, method string, params map[string]any) (map[string]string, string) {
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": mcpModernVersion, "io.modelcontextprotocol/clientCapabilities": map[string]any{},
		"io.modelcontextprotocol/clientInfo": map[string]string{"name": "cliente-de-teste", "version": "1.0.0"}}
	headers := map[string]string{"MCP-Protocol-Version": mcpModernVersion, "Mcp-Method": method}
	if name, ok := params["name"].(string); ok {
		headers["Mcp-Name"] = name
	}
	return headers, core.JSON(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
}

// legacy is a request of the legacy era after initialize.
func legacy(id any, method string, params map[string]any) (map[string]string, string) {
	msg := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	return map[string]string{"MCP-Protocol-Version": mcpLegacyVersion}, core.JSON(msg)
}

type rpcAnswer struct {
	ID     any             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	} `json:"error"`
}

func rpcOf(t *testing.T, body string) rpcAnswer {
	t.Helper()
	var a rpcAnswer
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatal(err, body)
	}
	return a
}

// toolResult is the result of tools/call.
type toolResult struct {
	Content []struct{ Type, Text string } `json:"content"`
	IsError bool                          `json:"isError"`
}

// callTool calls a tool in the legacy era and returns its text and whether it failed.
func callTool(t *testing.T, ts *httptest.Server, key, name string, args map[string]any) (string, bool) {
	t.Helper()
	h, body := legacy(7, "tools/call", map[string]any{"name": name, "arguments": args})
	code, _, out := mcpPost(t, ts, key, h, body)
	a := rpcOf(t, out)
	if code != 200 || a.Error != nil {
		t.Fatal(name, code, out)
	}
	var r toolResult
	if json.Unmarshal(a.Result, &r) != nil || len(r.Content) != 1 || r.Content[0].Type != "text" {
		t.Fatal(out)
	}
	return r.Content[0].Text, r.IsError
}

// toolNames are the names tools/list gives to key.
func toolNames(t *testing.T, ts *httptest.Server, key string) map[string]json.RawMessage {
	t.Helper()
	h, body := legacy(1, "tools/list", nil)
	code, _, out := mcpPost(t, ts, key, h, body)
	var r struct {
		Tools []struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"inputSchema"`
			Annotations map[string]bool `json:"annotations"`
		} `json:"tools"`
	}
	if code != 200 || json.Unmarshal(rpcOf(t, out).Result, &r) != nil {
		t.Fatal(code, out)
	}
	names := map[string]json.RawMessage{}
	for _, tool := range r.Tools {
		names[tool.Name] = tool.InputSchema
		if tool.Annotations["readOnlyHint"] != (tool.Name != engine.MCPActionTool) || tool.Annotations["destructiveHint"] {
			t.Fatal("annotations", tool.Name, tool.Annotations)
		}
	}
	return names
}

// mcpAuditOf are the last calls of the endpoint as GET /integrations/mcp lists them.
func mcpAuditOf(t *testing.T, ts *httptest.Server) []mcpCall {
	t.Helper()
	code, out := req(t, ts, "GET", "/integrations/mcp", "admin", "", nil)
	var v struct {
		Calls []mcpCall `json:"calls"`
	}
	if code != 200 || json.Unmarshal([]byte(out), &v) != nil || v.Calls == nil {
		t.Fatal(code, out)
	}
	return v.Calls
}

func turnMCP(t *testing.T, ts *httptest.Server, body string) string {
	t.Helper()
	code, out := req(t, ts, "PUT", "/integrations/mcp", "admin", body, nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	return out
}

// stoppedDemand is a demand stopped by the time limit of its stage, as the board sees one.
func stoppedDemand(t *testing.T, ts *httptest.Server, s *store.Store) core.Demand {
	t.Helper()
	p := createProduct(t, ts)
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "title": "Cupom fiscal", "description": "Imprimir o cupom", "kind": "bug", "ref": "1886"})
	d.Status, d.Stage, d.Iteration, d.Error = "failed", core.Development, 1, "limite de tempo da etapa esgotado (60 min)"
	s.Put("demand", d.ID, d)
	s.EventID(d.ID, "error", d.Error)
	return d
}

func TestMCPIsOffByDefault(t *testing.T) {
	ts, _ := apiFixture(t)
	h, body := legacy(1, "ping", nil)
	for _, method := range []string{"POST", "GET", "DELETE"} {
		r, _ := http.NewRequest(method, ts.URL+"/mcp", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer admin-test-token")
		for k, v := range h {
			r.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Fatal("off, but answered", method, resp.StatusCode)
		}
	}
	if code, out := req(t, ts, "GET", "/integrations/mcp", "admin", "", nil); code != 200 || !strings.Contains(out, `"enabled":false`) || !strings.Contains(out, mcpModernVersion) || !strings.Contains(out, `"calls":[]`) {
		t.Fatal(code, out)
	}
	if code, _ := req(t, ts, "PUT", "/integrations/mcp", "requester", `{"enabled":true}`, nil); code != 403 {
		t.Fatal("turned on without integrations.manage", code)
	}
	if code, out := req(t, ts, "PUT", "/integrations/mcp", "admin", `{"enabled":true,"origins":["https://painel.exemplo.com/caminho"]}`, nil); code != 400 || !strings.Contains(out, "origem inválida") {
		t.Fatal(code, out)
	}
	turnMCP(t, ts, `{"enabled":true}`)
	// On: only POST; GET and DELETE are refused with the method allowed.
	for _, method := range []string{"GET", "DELETE"} {
		r, _ := http.NewRequest(method, ts.URL+"/mcp", nil)
		r.Header.Set("Authorization", "Bearer admin-test-token")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 405 || resp.Header.Get("Allow") != "POST" {
			t.Fatal(method, resp.StatusCode, resp.Header)
		}
	}
	if code, _, out := mcpPost(t, ts, "admin-test-token", h, body); code != 200 || !strings.Contains(out, `"result":{}`) {
		t.Fatal(code, out)
	}
	// Saving the limits keeps the endpoint as it is; only its own route changes it.
	if code, out := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":4,"max_vms":2,"reserve_percent":10}`, nil); code != 200 {
		t.Fatal(code, out)
	}
	if code, _, _ := mcpPost(t, ts, "admin-test-token", h, body); code != 200 {
		t.Fatal("a save of the limits turned the endpoint off", code)
	}
	turnMCP(t, ts, `{"enabled":false}`)
	if code, _, _ := mcpPost(t, ts, "admin-test-token", h, body); code != 404 {
		t.Fatal("off again, but answered", code)
	}
}

func TestMCPLifecycle(t *testing.T) {
	ts, s := apiFixture(t)
	turnMCP(t, ts, `{"enabled":true}`)
	d := stoppedDemand(t, ts, s)
	key := "viewer-test-token"
	// initialize, legacy: the version of the client when supported, else the newest legacy one.
	for requested, want := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2024-11-05": "2025-11-25", "1900-01-01": "2025-11-25"} {
		body := core.JSON(map[string]any{"jsonrpc": "2.0", "id": "init-1", "method": "initialize", "params": map[string]any{"protocolVersion": requested, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "x", "version": "1"}}})
		code, head, out := mcpPost(t, ts, key, nil, body)
		var r struct {
			ProtocolVersion string            `json:"protocolVersion"`
			Capabilities    map[string]any    `json:"capabilities"`
			ServerInfo      map[string]string `json:"serverInfo"`
			Instructions    string            `json:"instructions"`
		}
		a := rpcOf(t, out)
		if code != 200 || a.ID != "init-1" || json.Unmarshal(a.Result, &r) != nil || r.ProtocolVersion != want || r.Capabilities["tools"] == nil || r.ServerInfo["name"] != "praxis" || r.ServerInfo["version"] == "" ||
			!strings.Contains(r.Instructions, "dados escritos por terceiros") || head.Get("Mcp-Session-Id") != "" || !strings.HasPrefix(head.Get("Content-Type"), "application/json") {
			t.Fatal(requested, code, out)
		}
	}
	// A notification: accepted, no body.
	if code, _, out := mcpPost(t, ts, key, map[string]string{"MCP-Protocol-Version": mcpLegacyVersion}, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != 202 || out != "" {
		t.Fatal(code, out)
	}
	h, body := legacy(2, "ping", nil)
	if code, _, out := mcpPost(t, ts, key, h, body); code != 200 || out != `{"id":2,"jsonrpc":"2.0","result":{}}`+"\n" {
		t.Fatal(code, out)
	}
	// The modern era: discovery, the metadata of every result, the version and the headers checked.
	h, body = modern("d-1", "server/discover", nil)
	code, _, out := mcpPost(t, ts, key, h, body)
	var discover struct {
		ResultType        string                       `json:"resultType"`
		SupportedVersions []string                     `json:"supportedVersions"`
		Meta              map[string]map[string]string `json:"_meta"`
	}
	if code != 200 || json.Unmarshal(rpcOf(t, out).Result, &discover) != nil || discover.ResultType != "complete" || !core.Contains(discover.SupportedVersions, mcpModernVersion) ||
		!core.Contains(discover.SupportedVersions, mcpLegacyVersion) || discover.Meta["io.modelcontextprotocol/serverInfo"]["name"] != "praxis" {
		t.Fatal(code, out)
	}
	h, body = modern(3, "ping", nil)
	if code, _, out := mcpPost(t, ts, key, h, body); code != 200 || !strings.Contains(out, `"resultType":"complete"`) {
		t.Fatal(code, out)
	}
	expect := func(name string, headers map[string]string, body string, status, rpc int, text string) {
		t.Helper()
		code, _, out := mcpPost(t, ts, key, headers, body)
		a := rpcOf(t, out)
		if code != status || a.Error == nil || a.Error.Code != rpc || !strings.Contains(out, text) {
			t.Fatal(name, code, out)
		}
	}
	h, body = modern(4, "ping", nil)
	h["MCP-Protocol-Version"] = mcpLegacyVersion
	expect("header and _meta differ", h, body, 400, -32020, "MCP-Protocol-Version")
	h, body = modern(4, "ping", nil)
	body = strings.Replace(body, mcpModernVersion, "2030-01-01", 1)
	h["MCP-Protocol-Version"] = "2030-01-01"
	expect("unsupported modern version", h, body, 400, -32022, `"supported":["2026-07-28","2025-11-25","2025-06-18"]`)
	h, body = modern(4, "ping", nil)
	h["Mcp-Method"] = "tools/list"
	expect("Mcp-Method differs", h, body, 400, -32020, "Mcp-Method")
	h, body = modern(4, "tools/call", map[string]any{"name": "ler_fila", "arguments": map[string]any{}})
	h["Mcp-Name"] = "ler_demanda"
	expect("Mcp-Name differs", h, body, 400, -32020, "Mcp-Name")
	h, body = modern(4, "ping", nil)
	body = strings.Replace(body, `"io.modelcontextprotocol/clientCapabilities":{},`, "", 1)
	expect("no capabilities", h, body, 400, -32602, "clientCapabilities")
	h, body = modern(4, "nao/existe", nil)
	expect("unknown method, modern", h, body, 404, -32601, "nao/existe")
	h, body = modern(4, "initialize", map[string]any{"protocolVersion": mcpModernVersion})
	expect("initialize is legacy only", h, body, 404, -32601, "initialize")
	h, body = legacy(4, "nao/existe", nil)
	expect("unknown method, legacy", h, body, 200, -32601, "nao/existe")
	_, body = legacy(4, "ping", nil)
	expect("legacy without the version header", nil, body, 400, -32022, "MCP-Protocol-Version")
	expect("legacy with an unsupported version", map[string]string{"MCP-Protocol-Version": "2025-03-26"}, body, 400, -32022, "2025-03-26")
	expect("the modern version without _meta", map[string]string{"MCP-Protocol-Version": mcpModernVersion}, body, 400, -32602, "_meta")
	expect("malformed JSON", h, `{"jsonrpc":"2.0","id":1,`, 400, -32700, "JSON")
	expect("batch", h, `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, 400, -32600, "lotes")
	expect("null id", h, `{"jsonrpc":"2.0","id":null,"method":"ping"}`, 400, -32600, "id")
	expect("not JSON-RPC 2.0", h, `{"jsonrpc":"1.0","id":1,"method":"ping"}`, 400, -32600, "2.0")
	expect("body too large", h, `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"`+strings.Repeat("a", 1<<20)+`"}}`, 413, -32600, "KiB")

	// tools/list in both eras; tools/call of a read tool: one text content with the JSON of the tool.
	if names := toolNames(t, ts, key); !strings.Contains(string(names["ler_demanda"]), "Obrigatório aqui.") || strings.Contains(string(names["ler_demanda"]), "coordenador") || names["listar_eventos"] == nil || names["sugerir_acao"] != nil || names["analisar_codigo"] != nil || names["propor_ajuste_cadastro"] != nil {
		t.Fatal(names)
	}
	h, body = modern(5, "tools/list", nil)
	if code, _, out := mcpPost(t, ts, key, h, body); code != 200 || !strings.Contains(out, `"name":"ler_demanda"`) || !strings.Contains(out, `"resultType":"complete"`) {
		t.Fatal(code, out)
	}
	text, failed := callTool(t, ts, key, "ler_demanda", map[string]any{"demanda": "#1886"})
	if failed || !strings.Contains(text, d.ID) || !strings.Contains(text, "Cupom fiscal") {
		t.Fatal(text)
	}
	// The modern call, the name in the header in the Base64 form.
	h, body = modern(6, "tools/call", map[string]any{"name": "ler_fila", "arguments": map[string]any{}})
	h["Mcp-Name"] = "=?base64?" + base64.StdEncoding.EncodeToString([]byte("ler_fila")) + "?="
	if code, _, out := mcpPost(t, ts, key, h, body); code != 200 || !strings.Contains(out, `"isError":false`) || !strings.Contains(out, `"type":"text"`) {
		t.Fatal(code, out)
	}
	// Arguments out of the schema: a failure of the tool the model can read; an unknown tool and a call
	// without a name: errors of the protocol.
	if text, failed := callTool(t, ts, key, "ler_demanda", map[string]any{"demanda": "#1886", "parte": "x"}); !failed || !strings.Contains(text, "parte deve ser um número inteiro") {
		t.Fatal(text)
	}
	h, body = legacy(8, "tools/call", map[string]any{"name": "nao_existe", "arguments": map[string]any{}})
	expect("unknown tool", h, body, 200, -32602, "nao_existe")
	h, body = legacy(8, "tools/call", map[string]any{"arguments": map[string]any{}})
	expect("call without a name", h, body, 200, -32602, "params.name")
	h, body = legacy(8, "tools/call", map[string]any{"name": "ler_fila", "arguments": "texto"})
	expect("arguments not an object", h, body, 200, -32602, "arguments")
}

func TestMCPAccess(t *testing.T) {
	var hidden string
	ts, s := apiFixtureWith(t, func(e *engine.Engine) {
		// The key "limitada" does not read the demand hidden; every other caller reads everything.
		e.CanRead = func(owner string, d core.Demand) bool { return owner != "key:limitada" || d.ID != hidden }
	})
	turnMCP(t, ts, `{"enabled":true}`)
	d := stoppedDemand(t, ts, s)
	hidden = d.ID
	h, body := legacy(1, "tools/list", nil)
	// Only a bearer access key: none, a wrong one, and the cookie of a session are refused.
	for name, c := range map[string]struct {
		key    string
		cookie bool
	}{"no key": {"", false}, "bad key": {"nao-existe", false}, "cookie only": {"", true}} {
		r, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(body))
		for k, v := range h {
			r.Header.Set(k, v)
		}
		if c.key != "" {
			r.Header.Set("Authorization", "Bearer "+c.key)
		}
		if c.cookie {
			_, _, cookie := login(t, ts, `{"token":"admin-test-token"}`)
			r.AddCookie(cookie)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 || !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Bearer") {
			t.Fatal(name, resp.StatusCode, resp.Header)
		}
	}
	// The Origin: none and the controller's own are accepted; a foreign one only once configured.
	if code, _, _ := mcpPost(t, ts, "viewer-test-token", map[string]string{"MCP-Protocol-Version": mcpLegacyVersion, "Origin": ts.URL}, body); code != 200 {
		t.Fatal("own origin refused", code)
	}
	foreign := map[string]string{"MCP-Protocol-Version": mcpLegacyVersion, "Origin": "https://pagina.exemplo.com"}
	if code, head, out := mcpPost(t, ts, "viewer-test-token", foreign, body); code != 403 || head.Get("Access-Control-Allow-Origin") != "" || !strings.Contains(out, "origem") {
		t.Fatal("foreign origin accepted", code, out)
	}
	if out := turnMCP(t, ts, `{"enabled":true,"origins":["https://pagina.exemplo.com/"," "]}`); !strings.Contains(out, `"origins":["https://pagina.exemplo.com"]`) {
		t.Fatal(out)
	}
	if code, head, _ := mcpPost(t, ts, "viewer-test-token", foreign, body); code != 200 || head.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("configured origin refused", code)
	}
	// A demand the key cannot read is not found, the same answer as one that does not exist.
	limited := addKey(t, s, "limitada", "requester")
	for _, named := range []string{d.ID, "#1886", "nao-existe"} {
		if text, failed := callTool(t, ts, limited, "ler_demanda", map[string]any{"demanda": named}); !failed || !strings.Contains(text, "não foi encontrada") || strings.Contains(text, "Cupom") {
			t.Fatal(named, text)
		}
		if text, failed := callTool(t, ts, limited, "executar_acao", map[string]any{"acao": "resume", "demanda": named}); !failed || !strings.Contains(text, "não foi encontrada") {
			t.Fatal(named, text)
		}
	}
	// The list follows the permissions of the key: a reader has no action; one that conducts only has
	// the safe ones; one that decides too has all of the conversation's.
	operate := addKey(t, s, "conduz", addRole(t, s, "conduz", core.PermDemandsOperate))
	lists := map[string]map[string]json.RawMessage{"viewer": toolNames(t, ts, "viewer-test-token"), "operate": toolNames(t, ts, operate), "requester": toolNames(t, ts, "requester-test-token")}
	if lists["viewer"][engine.MCPActionTool] != nil || lists["viewer"]["ler_demanda"] == nil {
		t.Fatal(lists["viewer"])
	}
	if schema := string(lists["operate"][engine.MCPActionTool]); !strings.Contains(schema, `"enum":["resume","apply_limits","refresh_sources","pause","more_cycles"]`) || !strings.Contains(schema, `"confirmar":{"description"`) {
		t.Fatal(schema)
	}
	if schema := string(lists["requester"][engine.MCPActionTool]); !strings.Contains(schema, `"guide"`) || !strings.Contains(schema, `"decide_preexisting"`) || strings.Contains(schema, `"cancel"`) || strings.Contains(schema, `"give_up"`) {
		t.Fatal(schema)
	}
	h, body = legacy(2, "tools/call", map[string]any{"name": engine.MCPActionTool, "arguments": map[string]any{"acao": "resume", "demanda": d.ID}})
	if code, _, out := mcpPost(t, ts, "viewer-test-token", h, body); code != 200 || rpcOf(t, out).Error == nil || rpcOf(t, out).Error.Code != -32602 {
		t.Fatal("a reader called the action tool", code, out)
	}
	// The authorizations of the coordinator, as GET /policies: a key without coordinator.manage (a key
	// owns no product) does not have the tool; the administrator's reads every one.
	if code, out := call(t, ts, "GET", "/policies", "viewer-test-token", nil, ""); code != 403 {
		t.Fatal(code, out)
	}
	if len(lists["viewer"]) != 11 || lists["viewer"]["listar_autorizacoes"] != nil || lists["requester"]["listar_autorizacoes"] != nil {
		t.Fatal(len(lists["viewer"]), lists["viewer"])
	}
	h, body = legacy(3, "tools/call", map[string]any{"name": "listar_autorizacoes", "arguments": map[string]any{}})
	if code, _, out := mcpPost(t, ts, "viewer-test-token", h, body); code != 200 || rpcOf(t, out).Error == nil || rpcOf(t, out).Error.Code != -32602 || strings.Contains(out, "modo_do_coordenador") {
		t.Fatal("a reader read the authorizations", code, out)
	}
	if text, failed := callTool(t, ts, "admin-test-token", "listar_autorizacoes", nil); failed || !strings.Contains(text, "modo_do_coordenador") {
		t.Fatal(text)
	}
}

func TestMCPActions(t *testing.T) {
	ts, s := apiFixture(t)
	turnMCP(t, ts, `{"enabled":true}`)
	d := stoppedDemand(t, ts, s)
	operate := addKey(t, s, "conduz", addRole(t, s, "conduz", core.PermDemandsOperate))
	status := func() string {
		var x core.Demand
		s.Get("demand", d.ID, &x)
		return x.Status
	}
	// A judgment action without the permission of the key: refused, nothing runs.
	if text, failed := callTool(t, ts, operate, "executar_acao", map[string]any{"acao": "guide", "demanda": "#1886", "texto": "Rode só a suíte de vendas.", "estrategia": core.Strategies[0], "confirmar": true}); !failed || !strings.Contains(text, "permissão") || status() != "failed" {
		t.Fatal(text)
	}
	// What the conversation does not offer is not in the endpoint, whatever the key may do on the panel.
	for _, action := range []string{"cancel", "give_up", "reopen", "approve_proposal", "next_route", "decide_unverifiable"} {
		if text, failed := callTool(t, ts, "admin-test-token", "executar_acao", map[string]any{"acao": action, "demanda": d.ID, "confirmar": true}); !failed || !strings.Contains(text, "acao deve ser um de") {
			t.Fatal(action, text)
		}
	}
	// A guidance needs its text and its strategy; without confirmar it says what it would do and runs nothing.
	if text, failed := callTool(t, ts, "requester-test-token", "executar_acao", map[string]any{"acao": "guide", "demanda": "#1886", "texto": "Rode só a suíte de vendas.", "confirmar": true}); !failed || !strings.Contains(text, "estrategia") {
		t.Fatal(text)
	}
	if text, failed := callTool(t, ts, "requester-test-token", "executar_acao", map[string]any{"acao": "guide", "demanda": "#1886", "estrategia": core.Strategies[0], "confirmar": true}); !failed || status() != "failed" {
		t.Fatal(text)
	}
	guide := map[string]any{"acao": "guide", "demanda": "#1886", "texto": "Rode só a suíte de vendas.", "estrategia": core.Strategies[0]}
	text, failed := callTool(t, ts, "requester-test-token", "executar_acao", guide)
	if !failed || !strings.Contains(text, "confirmar: true") || !strings.Contains(text, "Rode só a suíte de vendas.") || status() != "failed" {
		t.Fatal(text)
	}
	// A safe action runs with the permission of the key, in its name, marked as by MCP.
	text, failed = callTool(t, ts, operate, "executar_acao", map[string]any{"acao": "resume", "demanda": "#1886"})
	if failed || !strings.Contains(text, "Demanda retomada.") || !strings.Contains(text, "Chave conduz, por MCP") || status() != "queued" {
		t.Fatal(text)
	}
	var actor, via string
	s.DB.QueryRow("SELECT actor,via FROM events WHERE demand_id=? AND kind='control' ORDER BY id DESC LIMIT 1", d.ID).Scan(&actor, &via)
	if actor != "Chave conduz" || via != core.ViaMCP {
		t.Fatal(actor, via)
	}
	// Not possible now: the same check as the conversation.
	if text, failed := callTool(t, ts, operate, "executar_acao", map[string]any{"acao": "resume", "demanda": "#1886"}); !failed || !strings.Contains(text, "não está parada") {
		t.Fatal(text)
	}
	// The judgment action with confirmar and the permission runs.
	d.Status, d.Error = "failed", "limite de tempo da etapa esgotado (60 min)"
	s.Put("demand", d.ID, d)
	s.EventID(d.ID, "error", d.Error)
	guide["confirmar"] = true
	if text, failed := callTool(t, ts, "requester-test-token", "executar_acao", guide); failed || !strings.Contains(text, "Orientação enviada.") || !strings.Contains(text, "requester, por MCP") || status() != "queued" {
		t.Fatal(text)
	}
	s.DB.QueryRow("SELECT actor,via FROM events WHERE demand_id=? AND kind='guided' ORDER BY id DESC LIMIT 1", d.ID).Scan(&actor, &via)
	if actor != "requester" || via != core.ViaMCP {
		t.Fatal(actor, via)
	}
	// The audit: one entry per call, with the key, the tool, the demand and the outcome, never the text;
	// GET /integrations/mcp lists them, the most recent first.
	audit := mcpAuditOf(t, ts)
	all := core.JSON(audit)
	if len(audit) != 13 || strings.Contains(all, "suíte de vendas") || audit[0].Key != "requester" || audit[0].Tool != "executar_acao" || audit[0].Action != "guide" ||
		audit[0].DemandID != d.ID || audit[0].Ref != "1886" || audit[0].Outcome != "executada" || audit[0].At == "" {
		t.Fatal(len(audit), all)
	}
	if !strings.Contains(all, `"key":"Chave conduz","key_id":"conduz","tool":"executar_acao","action":"resume","demand_id":"`+d.ID+`","ref":"1886","outcome":"executada"`) ||
		!strings.Contains(all, `"key":"requester","key_id":"requester","tool":"executar_acao","action":"guide","demand_id":"`+d.ID+`","ref":"1886","outcome":"confirmação pedida"`) {
		t.Fatal(all)
	}
	for i := range 50 {
		s.Event("", "mcp_call", core.JSON(map[string]string{"key": "Outra", "key_id": "outra", "tool": "ler_fila", "outcome": "concluída", "n": strconv.Itoa(i)}))
	}
	if audit := mcpAuditOf(t, ts); len(audit) != 50 || audit[0].Key != "Outra" || audit[49].Key != "Outra" {
		t.Fatal("not the last 50 calls", len(audit))
	}
	// At most 10 action calls of a key per minute: the next one runs nothing.
	rapid := addKey(t, s, "rapida", "conduz")
	for i := range 10 {
		if text, _ := callTool(t, ts, rapid, "executar_acao", map[string]any{"acao": "pause", "demanda": "#1886"}); strings.Contains(text, "no último minuto") {
			t.Fatal(i, text)
		}
	}
	if text, failed := callTool(t, ts, rapid, "executar_acao", map[string]any{"acao": "pause", "demanda": "#1886"}); !failed || !strings.Contains(text, "10 ações no último minuto") {
		t.Fatal(text)
	}
	if _, failed := callTool(t, ts, rapid, "ler_fila", nil); failed {
		t.Fatal("the ceiling of the actions stopped a read")
	}
}

func TestMCPMasksResults(t *testing.T) {
	const secret = "https://chat.googleapis.com/v1/spaces/SEGREDO-DO-WEBHOOK-123/messages"
	ts, s := apiFixtureWith(t, func(e *engine.Engine) { e.NotifyDefault = secret })
	turnMCP(t, ts, `{"enabled":true}`)
	d := stoppedDemand(t, ts, s)
	s.EventID(d.ID, "error", "o aviso falhou ao chamar "+secret)
	text, failed := callTool(t, ts, "viewer-test-token", "listar_eventos", map[string]any{"demanda": d.ID})
	if failed || strings.Contains(text, "SEGREDO-DO-WEBHOOK") || !strings.Contains(text, "[REDACTED]") {
		t.Fatal(text)
	}
	// A client has no demand of its own: a read of a demand names one.
	if text, failed := callTool(t, ts, "viewer-test-token", "ler_demanda", nil); !failed || !strings.Contains(text, "informe a demanda") {
		t.Fatal(text)
	}
}
