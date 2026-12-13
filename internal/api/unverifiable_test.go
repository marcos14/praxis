package api

import (
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// A demand whose testing declared a criterion it cannot verify: card, roles, the decision and the
// mark of the delivery on the board and in the detail.
func TestUnverifiableRoute(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "title": "Cupom fiscal", "description": "Imprimir o cupom", "kind": "bug", "ref": core.ID()})
	d.StartedAt, d.Workspace, d.Status, d.Stage = core.Now(), "ws", core.UnverifiablePending, core.Testing
	core.DeclareUnverifiable(&d, core.Testing, "r1", "a1", []core.Unverifiable{
		{Criterion: "Imprime o cupom na impressora fiscal.", Needs: core.NeedPeripheral, Tried: "dublê da porta serial", Proven: "o texto enviado"},
		{Criterion: "Lê o código no coletor.", Needs: core.NeedDevice, Tried: "código fixo"},
	})
	s.Put("demand", d.ID, d)
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.Column != "testing" || c.Attention == nil || c.Attention.Kind != core.UnverifiablePending || !strings.Contains(strings.Join(c.Actions, ","), "decide_unverifiable") || core.Contains(c.Actions, "decide_preexisting") || c.HumanCheck != "" {
		t.Fatalf("%+v", c)
	}
	path := "/demands/" + d.ID + "/unverifiable"
	if code, _ := req(t, ts, "POST", path, "viewer", `{"unverifiable":["accept","accept"]}`, nil); code != 403 {
		t.Fatal("viewer decided", code)
	}
	if code, _ := req(t, ts, "POST", path, "requester", `{"unverifiable":["accept"]}`, nil); code != 409 {
		t.Fatal("one choice for two criteria", code)
	}
	if code, body := req(t, ts, "POST", path, "requester", `{"unverifiable":["accept","insist"]}`, nil); code != 400 || !strings.Contains(body, "o caminho que a etapa deve tentar") {
		t.Fatal("insisted without a guidance", code, body)
	}
	if code, _ := req(t, ts, "POST", "/demands/nao-existe/unverifiable", "requester", `{"unverifiable":["accept"]}`, nil); code != 404 {
		t.Fatal(code)
	}
	code, body := req(t, ts, "POST", path, "requester", `{"unverifiable":["accept","insist"],"text":"Use o simulador do coletor."}`, nil)
	if code != 200 || !strings.Contains(body, `"decision":"accept"`) || !strings.Contains(body, `"decision":"insist"`) {
		t.Fatal(code, body)
	}
	var stored core.Demand
	s.Get("demand", d.ID, &stored)
	if stored.Stage != core.Testing || stored.Status != "queued" || stored.Unverifiable.Items[0].By != "requester" || stored.Unverifiable.Items[1].Text != "Use o simulador do coletor." {
		t.Fatalf("%+v", stored)
	}
	if code, _ := req(t, ts, "POST", path, "requester", `{"unverifiable":["accept"]}`, nil); code != 409 {
		t.Fatal("decided twice", code)
	}
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	for _, want := range []string{`"unverifiable":{"items":[`, `"needs":"physical_peripheral"`, "Critérios não verificáveis decididos"} {
		if !strings.Contains(body, want) {
			t.Fatal("missing", want, body)
		}
	}

	// Delivered with the accepted criterion: the mark on the board and in the detail.
	stored.Status, stored.Stage, stored.PRURL, stored.HumanCheck = "pr_open", core.Publish, "https://forge.test/pr/1", true
	s.Put("demand", d.ID, stored)
	if c := card(getBoard(t, ts, "viewer"), d.ID); c.HumanCheck != core.HumanCheckMark || c.Attention != nil {
		t.Fatalf("%+v", c)
	}
	if _, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil); !strings.Contains(body, `"human_check":true`) {
		t.Fatal(body)
	}
}
