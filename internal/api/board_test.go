package api

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type testServer = *httptest.Server

type boardResponse struct {
	Columns []core.BoardColumn    `json:"columns"`
	Lanes   []core.BoardLane      `json:"lanes"`
	Cards   []boardCard           `json:"cards"`
	Agents  map[string]boardAgent `json:"agents"`
}

func createProduct(t *testing.T, ts testServer) core.Product {
	t.Helper()
	code, body := req(t, ts, "POST", "/products", "admin", productJSON(), nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	var p core.Product
	json.Unmarshal([]byte(body), &p)
	return p
}

func getBoard(t *testing.T, ts testServer, role string) boardResponse {
	t.Helper()
	code, body := req(t, ts, "GET", "/board", role, "", nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	if strings.Contains(body, "credential") || strings.Contains(body, "repo_url") {
		t.Fatal("board exposes product configuration", body)
	}
	var b boardResponse
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func card(b boardResponse, id string) boardCard {
	for _, c := range b.Cards {
		if c.ID == id {
			return c
		}
	}
	return boardCard{}
}

func TestCreateOnHoldEditInBacklogAndRelease(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	code, body := req(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "Em espera", "description": "Pedido", "paused": true, "priority": true}), nil)
	if code != 201 {
		t.Fatal(code, body)
	}
	var d core.Demand
	json.Unmarshal([]byte(body), &d)
	if d.Status != "paused" || !d.Priority {
		t.Fatal("not created on hold with priority", d.Status, d.Priority)
	}
	code, body = req(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "Normal", "description": "Pedido"}), nil)
	var normal core.Demand
	json.Unmarshal([]byte(body), &normal)
	if code != 201 || normal.Status != "queued" || normal.Priority {
		t.Fatal("default creation changed", code, normal.Status)
	}
	b := getBoard(t, ts, "viewer")
	c := card(b, d.ID)
	if c.Column != "backlog" || c.Lane != "analysis" || c.Group != "queued" || c.Ref == "" || c.Ref != d.Ref || !c.Paused || !c.Priority || !core.Contains(c.Actions, "edit") || !core.Contains(c.Actions, "retry") || core.Contains(c.Actions, "pause") {
		t.Fatalf("%+v", c)
	}
	if len(b.Columns) != len(core.BoardColumns) || b.Columns[0].ID != "backlog" || b.Columns[8].ID != "done" {
		t.Fatal(b.Columns)
	}
	edit := core.JSON(map[string]any{"kind": "bug", "title": "Título novo", "description": "Descrição nova", "acceptance": "Aceite novo", "stage_harness": map[string]string{"development": "codex"}})
	if code, _ = req(t, ts, "PUT", "/demands/"+d.ID, "viewer", edit, nil); code != 403 {
		t.Fatal("viewer edited", code)
	}
	if code, body = req(t, ts, "PUT", "/demands/"+d.ID, "requester", edit, nil); code != 200 {
		t.Fatal(code, body)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if stored.Title != "Título novo" || stored.Description != "Descrição nova" || stored.Acceptance != "Aceite novo" || stored.StageHarness[core.Development] != "codex" {
		t.Fatalf("%+v", stored)
	}
	if code, _ = req(t, ts, "PUT", "/demands/"+d.ID, "requester", `{"title":"","description":"x"}`, nil); code != 400 {
		t.Fatal("empty title accepted", code)
	}
	if code, _ = req(t, ts, "POST", "/demands/"+d.ID+"/retry", "viewer", "", nil); code != 403 {
		t.Fatal("viewer released", code)
	}
	if code, body = req(t, ts, "POST", "/demands/"+d.ID+"/retry", "requester", "", nil); code != 200 {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	for _, want := range []string{"Demanda recebida de requester, correção (bug), em espera, com prioridade.", "Pedido editado por requester: título, descrição, critérios de aceite, preferência de harness.", "Liberada por requester.", `"column":"backlog"`} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want, body)
		}
	}
	// An agent took the demand: the request is preserved from now on.
	s.Get("demand", d.ID, &stored)
	stored.StartedAt, stored.Status = core.Now(), "running"
	s.Put("demand", d.ID, stored)
	if code, body = req(t, ts, "PUT", "/demands/"+d.ID, "admin", edit, nil); code != 409 {
		t.Fatal("edit after an agent took the demand", code, body)
	}
	if c = card(getBoard(t, ts, "viewer"), d.ID); c.Column != "analysis" || core.Contains(c.Actions, "edit") || c.Holder == nil || c.Holder.Stage != core.Analysis {
		t.Fatalf("%+v %+v", c, c.Holder)
	}
}

func TestPriorityAndMoreCyclesRoutesByRole(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	_, body := req(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "T", "description": "D"}), nil)
	var d core.Demand
	json.Unmarshal([]byte(body), &d)
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/prioritize", "viewer", "", nil); code != 403 {
		t.Fatal("viewer prioritized", code)
	}
	for _, role := range []string{"requester", "admin"} {
		if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/prioritize", role, "", nil); code != 200 {
			t.Fatal(role, code, body)
		}
	}
	if c := card(getBoard(t, ts, "viewer"), d.ID); !c.Priority || !core.Contains(c.Actions, "deprioritize") {
		t.Fatalf("%+v", c)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/cycles", "requester", `{"additional":2}`, nil); code != 409 {
		t.Fatal("more cycles outside the cycle limit", code)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	stored.StartedAt, stored.Workspace, stored.Stage, stored.Status, stored.CycleLimit, stored.Iteration = core.Now(), "ws", core.Review, "failed", true, 3
	stored.Error, stored.Feedback = "Limite de ciclos atingido. falta validar o CSV", []string{"falta validar o CSV"}
	s.Put("demand", d.ID, stored)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.Column != "awaiting_development" || c.Attention == nil || c.Attention.Kind != "cycle_limit" || !core.Contains(c.Actions, "cycles") || core.Contains(c.Actions, "retry") {
		t.Fatalf("%+v", c)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/cycles", "viewer", `{"additional":2}`, nil); code != 403 {
		t.Fatal("viewer granted cycles", code)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/cycles", "requester", `{"additional":0}`, nil); code != 409 {
		t.Fatal("zero cycles accepted", code)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/cycles", "requester", `{"additional":2}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	s.Get("demand", d.ID, &stored)
	if stored.Product.MaxIterations != 5 || stored.Iteration != 4 || stored.Stage != core.Development || stored.Status != "queued" {
		t.Fatalf("%+v", stored)
	}
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	if !strings.Contains(body, "requester permitiu mais 2 ciclo(s)") || !strings.Contains(body, "Ciclo 4: falta validar o CSV") {
		t.Fatal(body)
	}
}

// The time limits of the registration reach an existing demand only through the "limits"
// action, offered on the card while the two differ.
func TestApplyLimitsRouteAndCardAction(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	_, body := req(t, ts, "POST", "/demands", "requester", core.JSON(map[string]any{"product_id": p.ID, "kind": "bug", "ref": core.ID(), "title": "T", "description": "D", "paused": true}), nil)
	var d core.Demand
	json.Unmarshal([]byte(body), &d)
	if c := card(getBoard(t, ts, "viewer"), d.ID); core.Contains(c.Actions, "limits") || len(c.LimitChanges) != 0 {
		t.Fatalf("limits offered without a difference: %+v", c)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/limits", "requester", "", nil); code != 409 {
		t.Fatal("nothing to apply", code)
	}
	p.StageTimeoutMinutes = p.StageTimeoutMinutes + 30
	s.Put("product", p.ID, p)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if !core.Contains(c.Actions, "limits") || len(c.LimitChanges) != 1 || c.Actions[len(c.Actions)-1] != "cancel" {
		t.Fatalf("%+v", c)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/limits", "viewer", "", nil); code != 403 {
		t.Fatal("viewer applied limits", code)
	}
	if code, _ := req(t, ts, "POST", "/demands/nao-existe/limits", "requester", "", nil); code != 404 {
		t.Fatal(code)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/limits", "requester", "", nil); code != 200 {
		t.Fatal(code, body)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if stored.Product.StageTimeoutMinutes != p.StageTimeoutMinutes || stored.Status != "paused" {
		t.Fatalf("%+v", stored)
	}
	if c = card(getBoard(t, ts, "viewer"), d.ID); core.Contains(c.Actions, "limits") {
		t.Fatalf("limits still offered: %+v", c)
	}
	if _, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); !strings.Contains(body, "requester aplicou os limites de tempo do cadastro") {
		t.Fatal(body)
	}
}

func TestBoardFlagsDemandsThatNeedAHuman(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	put := func(id string, d core.Demand) {
		d.ID, d.ProductID, d.Product, d.CreatedAt = id, p.ID, p, core.Now()
		s.Put("demand", id, d)
	}
	put("no-agent", core.Demand{Stage: core.Analysis, Status: "waiting_agent"})
	put("publish", core.Demand{Stage: core.Publish, Status: "failed", StartedAt: "x", Workspace: "ws", Error: "push recusado"})
	put("done", core.Demand{Stage: core.Publish, Status: "pr_open", StartedAt: "x", PRURL: "https://forge.test/pr/1"})
	put("cancelled", core.Demand{Stage: core.Testing, Status: "cancelled", StartedAt: "x"})
	// The only account cannot analyse: waiting will not help the first demand.
	s.Put("agent", "a1", core.Agent{ID: "a1", Name: "Conta 1", Harness: "claude", Enabled: true, CredentialID: "ref", Roles: []core.Stage{core.Review}})
	s.Put("run", "r1", core.Run{ID: "r1", DemandID: "publish", AgentID: "a1", Stage: core.Review, Status: "passed", StartedAt: "2026-11-21T10:00:00Z", FinishedAt: "2026-11-21T10:05:00Z"})
	b := getBoard(t, ts, "viewer")
	if c := card(b, "no-agent"); c.Attention == nil || c.Attention.Kind != "no_agent" {
		t.Fatalf("%+v", c)
	}
	if c := card(b, "publish"); c.Column != "review" || c.Attention == nil || c.Attention.Kind != "publish_failed" || len(c.Steps) != 1 || c.Steps[0].Agents[0] != "Conta 1" || c.WaitingSince != "2026-11-21T10:05:00Z" {
		t.Fatalf("%+v", c)
	}
	if c := card(b, "done"); c.Column != "done" || len(c.Actions) != 0 {
		t.Fatalf("%+v", c)
	}
	if c := card(b, "cancelled"); c.Column != "cancelled" || len(c.Actions) != 0 {
		t.Fatalf("%+v", c)
	}
	if b.Agents["a1"].Name != "Conta 1" {
		t.Fatal(b.Agents)
	}
	// Waiting with no account that can take it stopped; a PR is delivered; a cancelled one waits on nobody.
	for id, want := range map[string]string{"no-agent": "fail", "publish": "fail", "done": "done", "cancelled": "idle"} {
		if c := card(b, id); c.Family != want {
			t.Fatalf("%s: family %q, want %q", id, c.Family, want)
		}
	}
	// The lanes come with the board and each card says its lane (core.Lane): a failed publication is
	// in Pull request although its column is the review; a cancelled demand is in none.
	for id, want := range map[string]string{"no-agent": "analysis/queued", "publish": "publish/queued", "done": "publish/merge", "cancelled": "/"} {
		if c := card(b, id); c.Lane+"/"+c.Group != want {
			t.Fatalf("%s: lane %s/%s, want %s", id, c.Lane, c.Group, want)
		}
	}
	if len(b.Lanes) != 5 || b.Lanes[0].ID != "analysis" || b.Lanes[4].Name != "Pull request" || len(b.Columns) != len(core.BoardColumns) {
		t.Fatal(b.Lanes, b.Columns)
	}
}

// Every status a demand can have and every attention of the board has a family (Praxis 2 DS):
// without one, a demand would reach the screen with no answer to "whose move is it". The source
// is read too, so that a status or an attention added to the code without a family fails here.
func TestEveryStatusAndAttentionHasAFamily(t *testing.T) {
	statuses := map[string]string{"queued": "idle", "waiting_agent": "idle", "paused": "idle", "cancelled": "idle", "closed": "idle", "running": "run",
		"prerequisites_pending": "you", "awaiting_approval": "you", "rule_blocked": "you", "link_pending": "you", "preexisting_pending": "you", "unverifiable_pending": "you", "failed": "fail", "pr_open": "done", "given_up": "idle",
		// A PR/MR merged or abandoned in the provider waits for nobody (decision 111).
		"merged": "idle", "pr_abandoned": "idle"}
	attentions := map[string]string{"prerequisites_pending": "you", "awaiting_approval": "you", "rule_blocked": "you", "link_pending": "you", "preexisting_pending": "you", "unverifiable_pending": "you", "impasse": "you",
		"cycle_limit": "fail", "publish_failed": "fail", "failed": "fail", "no_agent": "fail", "product_disabled": "fail"}
	for status, want := range statuses {
		if got := family(status, nil); got != want {
			t.Errorf("status %s: family %q, want %q", status, got, want)
		}
	}
	for kind, want := range attentions {
		// The attention decides, whatever the status under it.
		for _, status := range []string{"waiting_agent", "failed", kind} {
			if got := family(status, &boardAttention{Kind: kind}); got != want {
				t.Errorf("attention %s on %s: family %q, want %q", kind, status, got, want)
			}
		}
	}
	if len(statusFamily) != len(statuses) || len(attentionFamily) != len(attentions) {
		t.Errorf("families changed without this test: %v %v", statusFamily, attentionFamily)
	}
	if family("nao_existe", nil) != "" || family("queued", &boardAttention{Kind: "nao_existe"}) != "" {
		t.Error("an unknown status or attention got a family")
	}
	// What the code says a demand can be: a constant documented as a status, and a literal assigned
	// to or compared with the status of a demand (d.Status); the attentions the board builds.
	read := func(dir string) string {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatal(dir, err)
		}
		var all strings.Builder
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			all.Write(b)
		}
		return all.String()
	}
	coreSrc, api := read("../core"), read(".")
	consts := map[string]string{}
	for _, m := range regexp.MustCompile(`const (\w+) = "([a-z_]+)"`).FindAllStringSubmatch(coreSrc, -1) {
		consts[m[1]] = m[2]
	}
	seenStatuses, seenKinds := map[string]bool{}, map[string]bool{}
	for _, m := range regexp.MustCompile(`// \w+ is the status of [^\n]*\n(?://[^\n]*\n)*const \w+ = "([a-z_]+)"`).FindAllStringSubmatch(coreSrc, -1) {
		seenStatuses[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`\bd\.Status(?:, d\.\w+)* (?:=|==|!=) "([a-z_]+)"`).FindAllStringSubmatch(coreSrc+read("../engine")+api, -1) {
		seenStatuses[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`boardAttention\{(?:"([a-z_]+)"|core\.(\w+))`).FindAllStringSubmatch(api, -1) {
		if m[1] != "" {
			seenKinds[m[1]] = true
		} else {
			seenKinds[consts[m[2]]] = true
		}
	}
	for _, c := range []struct {
		what string
		want map[string]string
		seen map[string]bool
	}{{"status", statuses, seenStatuses}, {"attention", attentions, seenKinds}} {
		for name := range c.seen {
			if _, ok := c.want[name]; !ok {
				t.Errorf("%s %q has no family", c.what, name)
			}
		}
		// A reading that misses names would let anything pass: it must find each one this test knows.
		for name := range c.want {
			if !c.seen[name] {
				t.Errorf("%s %s not found in the source: the reading of the source is out of date", c.what, name)
			}
		}
	}
}
