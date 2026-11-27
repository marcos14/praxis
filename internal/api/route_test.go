package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The internal ID is required at creation, unique in the product while its demand is not
// cancelled (letter case does not tell two apart), and names the branch by the kind.
func TestRefIsRequiredUniqueAndNamesTheBranch(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	base := map[string]any{"product_id": p.ID, "kind": "bug", "title": "Impressão MDFe", "description": "Folha preta"}
	with := func(extra map[string]any) string {
		body := map[string]any{}
		for k, v := range base {
			body[k] = v
		}
		for k, v := range extra {
			body[k] = v
		}
		return core.JSON(body)
	}
	if code, body := req(t, ts, "POST", "/demands", "requester", with(nil), nil); code != 400 || !strings.Contains(body, "ID interno") {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/demands", "requester", with(map[string]any{"ref": "1674/x"}), nil); code != 400 || !strings.Contains(body, "ID interno inválido") {
		t.Fatal(code, body)
	}
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "kind": "bug", "title": "Impressão MDFe", "description": "Folha preta", "ref": " 1674 "})
	if d.Ref != "1674" || d.Branch != "hotfix/T_1674" {
		t.Fatal(d.Ref, d.Branch)
	}
	if code, body := req(t, ts, "POST", "/demands", "requester", with(map[string]any{"ref": "1674", "kind": "improvement"}), nil); code != 409 || !strings.Contains(body, "já é usado") {
		t.Fatal(code, body)
	}
	pk := createDemand(t, ts, map[string]any{"product_id": p.ID, "kind": "improvement", "title": "Customização", "description": "D", "ref": "PK-10"})
	if pk.Branch != "T_PK-10" {
		t.Fatal(pk.Branch)
	}
	if code, _ := req(t, ts, "POST", "/demands", "requester", with(map[string]any{"ref": "pk-10"}), nil); code != 409 {
		t.Fatal("same ref in another case accepted", code)
	}
	// Another product has its own refs.
	other := createProduct(t, ts)
	createDemand(t, ts, map[string]any{"product_id": other.ID, "kind": "bug", "title": "T", "description": "D", "ref": "1674"})

	// In the backlog, changing the kind renames the branch; the ref may change, never to one in use.
	edit := func(fields map[string]any) (int, string) {
		body := map[string]any{"kind": "bug", "title": "Impressão MDFe", "description": "Folha preta"}
		for k, v := range fields {
			body[k] = v
		}
		return req(t, ts, "PUT", "/demands/"+d.ID, "requester", core.JSON(body), nil)
	}
	if code, body := edit(map[string]any{"kind": "improvement"}); code != 200 || !strings.Contains(body, `"branch":"T_1674"`) {
		t.Fatal(code, body)
	}
	if code, body := edit(map[string]any{"ref": "PK-10"}); code != 409 || !strings.Contains(body, "já é usado") {
		t.Fatal(code, body)
	}
	if code, body := edit(map[string]any{"ref": "1675"}); code != 200 || !strings.Contains(body, `"branch":"hotfix/T_1675"`) {
		t.Fatal(code, body)
	}
	// A cancelled demand frees its ref.
	if code, _ := req(t, ts, "POST", "/demands/"+pk.ID+"/cancel", "admin", "", nil); code != 200 {
		t.Fatal(code)
	}
	createDemand(t, ts, map[string]any{"product_id": p.ID, "kind": "bug", "title": "T", "description": "D", "ref": "PK-10"})
	// The ref of a demand imported from a card is the card number.
	var imported core.Demand
	s.Get("demand", d.ID, &imported)
	imported.External = &core.ExternalCard{Provider: "azure", Base: "https://dev.azure.com/org", ID: 1675}
	s.Put("demand", d.ID, imported)
	if code, body := edit(map[string]any{"ref": "1676"}); code != 409 || !strings.Contains(body, "número do card") {
		t.Fatal(code, body)
	}
}

// Guide and move are human decisions (demands.decide), offered on the card when they apply.
func TestGuideAndMoveRoutesAndCardActions(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "kind": "bug", "title": "T", "description": "D", "ref": "1"})
	if c := card(getBoard(t, ts, "viewer"), d.ID); strings.Join(c.Actions, ",") != "prioritize,pause,edit,move,cancel" {
		t.Fatal(c.Actions)
	}
	d.Status, d.Stage, d.StartedAt, d.Workspace, d.Error = "failed", core.Review, core.Now(), "ws", "agente não conseguiu comprovar a entrega"
	s.Put("demand", d.ID, d)
	if c := card(getBoard(t, ts, "viewer"), d.ID); strings.Join(c.Actions, ",") != "prioritize,retry,guide,move,cancel" {
		t.Fatal(c.Actions)
	}
	for _, path := range []string{"guide", "move"} {
		if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/"+path, "viewer", `{"to":"done","text":"x"}`, nil); code != 403 {
			t.Fatal("viewer decided", path, code)
		}
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/guide", "admin", `{"text":" "}`, nil); code != 400 {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/move", "admin", `{"to":"development","text":"x"}`, nil); code != 400 {
		t.Fatal(code, body)
	}
	code, body := req(t, ts, "POST", "/demands/"+d.ID+"/guide", "admin", `{"text":"Valide pelo PDF do Microsoft Print to PDF; a impressão física fica com o time."}`, nil)
	var got core.Demand
	json.Unmarshal([]byte(body), &got)
	if code != 200 || got.Status != "queued" || got.Stage != core.Review || len(got.HumanNotes) != 1 || got.HumanNotes[0].By != "admin" {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "POST", "/demands/"+d.ID+"/guide", "admin", `{"text":"de novo"}`, nil); code != 409 {
		t.Fatal("queued demand guided", code)
	}
	// Moved to done before anything was committed: closed at once, in the done column, no action.
	code, body = req(t, ts, "POST", "/demands/"+d.ID+"/move", "admin", `{"to":"done","text":"Homologação feita pelo time"}`, nil)
	json.Unmarshal([]byte(body), &got)
	if code != 200 || got.Status != core.Closed {
		t.Fatal(code, body)
	}
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.Column != "done" || len(c.Actions) != 0 || !strings.Contains(c.Note, "Concluída sem PR") {
		t.Fatalf("%+v", c)
	}
}
