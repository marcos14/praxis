package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func TestRoomReviewAPIAfterResumePreservesNewStopAndAction(t *testing.T) {
	f := newRoomDecisionAPI(t, nil)
	action := f.prepare(t, f.input(t, "recommendation"))
	code, body, applied := f.confirm(t, action, f.ana)
	if code != 200 || applied.Status != "succeeded" {
		t.Fatal(code, body)
	}
	var resumed core.Demand
	if err := f.s.Get("demand", f.d.ID, &resumed); err != nil || resumed.Status != "queued" {
		t.Fatal("recommendation did not resume", err, resumed.Status)
	}
	input := core.RoomDecisionInput{Kind: "review", DemandID: f.d.ID, ReviewOf: applied.ID, Text: "Quero conferir se o novo limite atende o cenário completo.", ClientKey: "review_flow_request"}
	prepared := f.prepare(t, input)
	code, body, request := f.confirm(t, prepared, f.bia)
	if code != 200 || request.Status != "succeeded" || request.ResultID == "" {
		t.Fatal("review after resume", code, body)
	}
	var after core.Demand
	f.s.Get("demand", f.d.ID, &after)
	if core.JSON(after) != core.JSON(resumed) {
		t.Fatal("review changed resumed demand")
	}
	if code, body, retry := f.confirm(t, prepared, f.ana); code != 200 || retry.ResultID != request.ResultID || retry.ConfirmedByID != "bia" {
		t.Fatal("confirmation replay changed author/result", code, body)
	}
	if code, body := call(t, f.ts, "GET", "/room-reviews", "", f.ana, ""); code != 200 || !strings.Contains(body, request.ResultID) {
		t.Fatal("review cannot be discovered without a push device", code, body)
	}
	if code, body := call(t, f.ts, "GET", "/room-reviews", "", f.caio, ""); code != 200 || strings.Contains(body, request.ResultID) {
		t.Fatal("response inbox includes review without authority", code, body)
	}

	// A different stop can happen while the review is waiting for its human reply.
	after.Status, after.Error = "failed", "Outra causa apareceu na execução posterior."
	if err := f.s.Put("demand", after.ID, after); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Event(after.ID, "error", after.Error); err != nil {
		t.Fatal(err)
	}
	stop, err := f.s.LastEventID(after.ID)
	if err != nil {
		t.Fatal(err)
	}
	q := core.QuestionDoc{ID: "new_stop_question", DemandID: after.ID, ProductID: after.ProductID, StopEventID: stop, StopKind: "error", Status: core.QuestionOpen, Summary: "Investigar a nova causa", CreatedAt: core.Now()}
	if err := f.s.Put(core.QuestionKind, q.ID, q); err != nil {
		t.Fatal(err)
	}
	before := core.JSON(after)
	var factsBefore int
	if err := f.s.DB.QueryRow("SELECT count(*) FROM documents WHERE kind=?", core.ReevaluationKind).Scan(&factsBefore); err != nil {
		t.Fatal(err)
	}
	path := "/rooms/" + f.room + "/reviews/" + request.ResultID + "/reply"
	reply := `{"client_key":"review_flow_reply","text":"Limite conferido. O novo bloqueio precisa de uma decisão própria."}`
	if code, body := call(t, f.ts, "POST", path, "", f.caio, reply); code != 403 {
		t.Fatal("discussion-only person answered review", code, body)
	}
	code, body = call(t, f.ts, "POST", path, "", f.bia, reply)
	var result struct {
		ID, Status   string
		ResponseByID string `json:"response_by_id"`
		Response     string `json:"response"`
	}
	if err := json.Unmarshal([]byte(body), &result); err != nil || code != 200 || result.Status != "answered" || result.ResponseByID != "bia" {
		t.Fatal("reply", code, err, body)
	}
	if code, body := call(t, f.ts, "POST", path, "", f.bia, reply); code != 200 || !strings.Contains(body, `"response_by_id":"bia"`) {
		t.Fatal("reply replay", code, body)
	}
	if code, body := call(t, f.ts, "POST", path, "", f.ana, `{"client_key":"review_other_reply","text":"Minha resposta não deve substituir a primeira."}`); code != 409 {
		t.Fatal("second author overwrote answer", code, body)
	}
	if code, body := call(t, f.ts, "POST", path, "", f.bia, `{"client_key":"review_flow_reply","text":"Conteúdo diferente para a mesma chave."}`); code != 409 {
		t.Fatal("idempotency key accepted different content", code, body)
	}
	f.s.Get("demand", after.ID, &after)
	if core.JSON(after) != before {
		t.Fatal("review response changed demand")
	}
	if current, ok := f.e.CurrentQuestion(after); !ok || core.JSON(current) != core.JSON(q) {
		t.Fatal("review consumed or changed new stop question", ok, current)
	}
	var factsAfter, applications int
	if err := f.s.DB.QueryRow("SELECT count(*) FROM documents WHERE kind=?", core.ReevaluationKind).Scan(&factsAfter); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DB.QueryRow("SELECT count(*) FROM events WHERE demand_id=? AND kind='limits'", after.ID).Scan(&applications); err != nil {
		t.Fatal(err)
	}
	if factsBefore != factsAfter || applications != 1 {
		t.Fatal("review replayed action or created automatic reevaluation", factsBefore, factsAfter, applications)
	}
	code, body = call(t, f.ts, "GET", "/rooms/"+f.room+"/reviews", "", f.ana, "")
	if code != 200 || !strings.Contains(body, `"status":"answered"`) || !strings.Contains(body, request.ResultID) {
		t.Fatal("answered review not visible", code, body)
	}
	if code, body := call(t, f.ts, "GET", "/room-reviews", "", f.ana, ""); code != 200 || strings.Contains(body, request.ResultID) {
		t.Fatal("answered review remains pending in inbox", code, body)
	}
}
