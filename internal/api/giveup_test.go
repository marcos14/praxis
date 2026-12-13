package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// Ending a stopped demand without conclusion and reopening it: the routes, their permissions and
// texts, the mark of the board and the report of the page.
func TestGiveUpAndReopenRoutes(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	d := createDemand(t, ts, map[string]any{"product_id": p.ID, "title": "Cupom fiscal", "description": "Imprimir o cupom", "kind": "bug", "ref": core.ID()})
	d.Status, d.Stage, d.Iteration, d.Error = "failed", core.Testing, 2, "limite de tempo da etapa esgotado (60 min)"
	s.Put("demand", d.ID, d)
	s.EventID(d.ID, "error", d.Error)
	if c := card(getBoard(t, ts, "viewer"), d.ID); !c.CanGiveUp || c.GivenUp != "" || core.Contains(c.Actions, core.ActGiveUp) {
		t.Fatalf("%+v", c)
	}
	path := "/demands/" + d.ID + "/give-up"
	if code, _ := req(t, ts, "POST", path, "viewer", `{"text":"sem ambiente"}`, nil); code != 403 {
		t.Fatal("viewer gave up", code)
	}
	if code, body := req(t, ts, "POST", path, "requester", `{"text":" "}`, nil); code != 400 || !strings.Contains(body, "motivo") {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "POST", "/demands/nao-existe/give-up", "requester", `{"text":"sem ambiente"}`, nil); code != 404 {
		t.Fatal(code)
	}
	code, body := req(t, ts, "POST", path, "requester", `{"text":"A homologação não tem a impressora fiscal."}`, nil)
	if code != 200 || !strings.Contains(body, `"status":"given_up"`) {
		t.Fatal(code, body)
	}
	c := card(getBoard(t, ts, "viewer"), d.ID)
	if c.GivenUp != core.GivenUpMark || c.Column != "done" || c.Lane != "" || c.Family != "idle" || c.CanGiveUp || strings.Join(c.Actions, ",") != "reopen,cancel" || !strings.Contains(c.Note, "impressora fiscal") {
		t.Fatalf("%+v", c)
	}
	code, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	var view struct {
		GivenUp map[string]string `json:"given_up"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &view) != nil || view.GivenUp["mark"] != core.GivenUpMark || !strings.Contains(view.GivenUp["report"], "Motivo: A homologação não tem a impressora fiscal.") {
		t.Fatal(code, body)
	}
	// Retrying or pausing a demand given up is refused: it is reopened.
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/retry", "requester", "", nil); code != 409 || !strings.Contains(body, "reabra") {
		t.Fatal(code, body)
	}
	reopen := "/demands/" + d.ID + "/reopen"
	if code, body := req(t, ts, "POST", reopen, "requester", `{"text":""}`, nil); code != 400 || !strings.Contains(body, "orientação") {
		t.Fatal(code, body)
	}
	code, body = req(t, ts, "POST", reopen, "requester", `{"text":"Use o simulador da impressora."}`, nil)
	if code != 200 || !strings.Contains(body, `"status":"queued"`) || !strings.Contains(body, `"stage":"testing"`) {
		t.Fatal(code, body)
	}
	if c := card(getBoard(t, ts, "viewer"), d.ID); c.GivenUp != "" || c.Column == "done" {
		t.Fatalf("%+v", c)
	}
	if code, _ := req(t, ts, "POST", reopen, "requester", `{"text":"de novo"}`, nil); code != 409 {
		t.Fatal("reopened twice", code)
	}
}

// The answer in words to the question of the coordinator: who may answer, the answer recorded, and the
// question shown on the page of a demand of a product without an owner.
func TestAnswerToTheCoordinatorQuestion(t *testing.T) {
	w := newQuestionWorld(t)
	path := "/questions/" + w.q.ID + "/answer"
	if code, body := call(t, w.ts, "POST", path, "", w.cookie["ana"], `{"text":"Pode."}`); code != 409 || !strings.Contains(body, "não tem pergunta do coordenador") {
		t.Fatal(code, body)
	}
	w.q.Ask = &core.PersonQuestion{Text: "A suíte de vendas pode rodar separada?", By: "Coordenador", At: time.Now().UTC().Format(time.RFC3339Nano)}
	w.s.Put(core.QuestionKind, w.q.ID, w.q)
	if code, _ := call(t, w.ts, "POST", path, "", w.cookie["davi"], `{"text":"Pode."}`); code != 403 {
		t.Fatal("davi answered", code)
	}
	code, body := call(t, w.ts, "POST", path, "", w.cookie["ana"], `{"text":"Pode: são independentes."}`)
	if code != 200 || !strings.Contains(body, `"reply":"Pode: são independentes."`) || !strings.Contains(body, "Respondida por Ana") {
		t.Fatal(code, body)
	}
	if code, _ := call(t, w.ts, "POST", path, "", w.cookie["ana"], `{"text":"De novo."}`); code != 409 {
		t.Fatal(code)
	}
	var d core.Demand
	w.s.Get("demand", w.owned.ID, &d)
	if d.Status != "failed" {
		t.Fatal(d.Status)
	}
	// A product without an owner: the page shows the question of the coordinator all the same.
	stop, _ := w.s.LastEventID(w.free.ID, "error")
	q := core.QuestionDoc{ID: core.ID(), DemandID: w.free.ID, ProductID: w.free.ProductID, Situation: core.SitStageTimeout, StopEventID: stop, StopKind: "error", Status: core.QuestionOpen, NoOwner: true,
		Ask: &core.PersonQuestion{Text: "Qual base de homologação o time usa?", By: "Coordenador", At: time.Now().UTC().Format(time.RFC3339Nano)}, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	w.s.Put(core.QuestionKind, q.ID, q)
	code, body = call(t, w.ts, "GET", "/demands/"+w.free.ID, "", w.cookie["davi"], "")
	if code != 200 || !strings.Contains(body, "Qual base de homologação o time usa?") || !strings.Contains(body, "Este produto não tem responsável cadastrado") {
		t.Fatal(code, body)
	}
}
