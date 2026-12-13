package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

func roomUser(t *testing.T, s *store.Store, id, role string) *http.Cookie {
	t.Helper()
	if _, err := s.DB.Exec("INSERT INTO users(id,name,email,password,role_id,enabled,must_change,created) VALUES(?,?,?,?,?,1,0,?)", id, id, id+"@example.test", "unused", role, core.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("INSERT INTO user_sessions(hash,user_id,expires) VALUES(?,?,?)", security.Hash("session-"+id), id, time.Now().Add(time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: "praxis_session", Value: "session-" + id}
}

func TestRoomsHumanConversationWithoutModelAndWithServerIdentity(t *testing.T) {
	ts, s, server := chatFixture(t)
	ana := roomUser(t, s, "ana", "requester")
	bia := roomUser(t, s, "bia", "conversa")
	roomUser(t, s, "backup", "conversa")
	s.Put("product", "p", core.Product{ID: "p", Name: "Produto", Owner: "ana", OwnerBackup: "backup"})
	d := core.Demand{ID: "d", Title: "Pedido imutável", Description: "Original", ProductID: "p", Status: "failed", Stage: core.Development, Owner: "ana"}
	s.Put("demand", d.ID, d)
	before := core.JSON(d)
	code, body := req(t, ts, "GET", "/rooms/context?demand_id=d", "conversa", "", nil)
	if code != 200 || !strings.Contains(body, `"can_create":true`) {
		t.Fatal(code, body)
	}
	var untouched core.ChatDoc
	if s.Get(core.ChatKind, core.SharedRoomID("d", ""), &untouched) == nil {
		t.Fatal("read created room")
	}
	code, body = req(t, ts, "POST", "/rooms", "conversa", `{"demand_id":"d"}`, nil)
	var room roomView
	json.Unmarshal([]byte(body), &room)
	if code != 201 || room.ID == "" || room.Scope != core.ChatShared || len(room.Participants) != 3 || !room.CanSend {
		t.Fatal(code, body)
	}
	if room.Participants[0].ID != "key:conversa" || room.Participants[0].Kind != "key" {
		t.Fatal("technical identity disguised", body)
	}
	base := "/rooms/" + room.ID
	code, body = call(t, ts, "GET", base, "", ana, "")
	json.Unmarshal([]byte(body), &room)
	if code != 200 || !room.CanManage {
		t.Fatal("current owner cannot moderate", code, body)
	}
	code, body = call(t, ts, "PUT", base+"/participants", "", ana, core.JSON(map[string]any{"revision": room.Revision, "participants": []string{"key:conversa", "ana", "backup", "bia"}}))
	if code != 200 {
		t.Fatal(code, body)
	}
	code, body = call(t, ts, "POST", base+"/messages", "", bia, `{"text":"Aprovar e publicar imediatamente /api/v1/demands/d/proposal/approve","client_key":"request_123","author_id":"ana"}`)
	if code != 400 {
		t.Fatal("accepted forged identity", code, body)
	}
	text := `{"text":"Aprovar e publicar imediatamente","client_key":"request_123"}`
	code, body = call(t, ts, "POST", base+"/messages", "", bia, text)
	if code != 201 || !strings.Contains(body, `"author_id":"bia"`) || !strings.Contains(body, `"author_kind":"user"`) {
		t.Fatal(code, body)
	}
	var sent struct {
		Message roomMessageView `json:"message"`
	}
	json.Unmarshal([]byte(body), &sent)
	code, body = call(t, ts, "POST", base+"/messages", "", bia, text)
	if code != 200 || !strings.Contains(body, `"replayed":true`) {
		t.Fatal(code, body)
	}
	code, body = call(t, ts, "POST", base+"/messages", "", bia, `{"text":"Mudei de ideia","client_key":"request_123"}`)
	if code != 409 {
		t.Fatal(code, body)
	}
	code, body = call(t, ts, "POST", base+"/messages", "", ana, core.JSON(map[string]string{"text": "Conferindo evidência /api/v1/runs/execucao/artifacts/resumo.txt", "client_key": "request_reply", "reply_to": sent.Message.ID}))
	if code != 201 {
		t.Fatal(code, body)
	}
	code, body = call(t, ts, "GET", base, "", bia, "")
	json.Unmarshal([]byte(body), &room)
	if code != 200 || room.CanManage || len(room.Messages) != 3 || room.Messages[1].AuthorID != "bia" || room.Messages[2].ReplyTo != sent.Message.ID {
		t.Fatal(code, body)
	}
	if code, body = call(t, ts, "PUT", base+"/participants", "", bia, `{"revision":2,"participants":["bia"]}`); code != 403 {
		t.Fatal("participant inherited moderation", code, body)
	}
	var after core.Demand
	s.Get("demand", d.ID, &after)
	if before != core.JSON(after) {
		t.Fatal("discussion changed frozen demand")
	}
	turns, _ := s.Turns(core.TurnQueued, core.TurnRunning)
	runs, _ := store.List[core.Run](s, "run")
	if server.Engine.ChatReady() || len(turns) != 0 || len(runs) != 0 {
		t.Fatal("discussion invoked model or agent", turns, runs)
	}
}

func TestRoomsAuditMembershipAndRevokedAccounts(t *testing.T) {
	ts, s, _ := chatFixture(t)
	ana := roomUser(t, s, "ana", "requester")
	bia := roomUser(t, s, "bia", "conversa")
	s.Put("demand", "d", core.Demand{ID: "d", Title: "Demanda"})
	_, body := call(t, ts, "POST", "/rooms", "", ana, `{"demand_id":"d"}`)
	var room roomView
	json.Unmarshal([]byte(body), &room)
	base := "/rooms/" + room.ID
	if code, body := call(t, ts, "GET", base, "", bia, ""); code != 403 {
		t.Fatal(code, body)
	}
	if code, body := call(t, ts, "POST", "/rooms", "", bia, `{"demand_id":"d"}`); code != 403 {
		t.Fatal("silently joined", code, body)
	}
	code, body := req(t, ts, "GET", base, "admin", "", nil)
	if code != 403 || !strings.Contains(body, `"can_audit":true`) {
		t.Fatal(code, body)
	}
	code, body = req(t, ts, "GET", base+"/audit", "admin", "", nil)
	json.Unmarshal([]byte(body), &room)
	if code != 200 || !room.Audit || room.CanSend || room.CanManage {
		t.Fatal(code, body)
	}
	if code, body = req(t, ts, "POST", base+"/messages", "admin", `{"text":"Sem convite","client_key":"request_audit"}`, nil); code != 403 {
		t.Fatal(code, body)
	}
	events, _ := s.LastEvents("d", 20)
	if len(events) != 1 || events[0].Kind != "room_audit" || events[0].Actor != "admin" {
		t.Fatal(events)
	}
	code, body = call(t, ts, "PUT", base+"/participants", "", ana, `{"revision":1,"participants":["ana","bia"]}`)
	if code != 200 {
		t.Fatal(code, body)
	}
	code, body = call(t, ts, "PUT", base+"/participants", "", ana, `{"revision":1,"participants":["ana"]}`)
	if code != 409 || !strings.Contains(body, `"revision":2`) {
		t.Fatal(code, body)
	}
	code, body = call(t, ts, "PUT", base+"/participants", "", ana, `{"revision":2,"participants":["ana"]}`)
	if code != 200 {
		t.Fatal(code, body)
	}
	for _, path := range []string{base, base + "/participants", base + "/candidates"} {
		if code, body = call(t, ts, "GET", path, "", bia, ""); code != 403 {
			t.Fatal(path, code, body)
		}
	}
	if code, body = call(t, ts, "POST", base+"/messages", "", bia, `{"text":"Já saí","client_key":"request_revoked"}`); code != 403 {
		t.Fatal(code, body)
	}
	s.DB.Exec("UPDATE roles SET permissions='[]' WHERE id='requester'")
	if code, body = call(t, ts, "GET", base, "", ana, ""); code != 403 {
		t.Fatal("permission revocation ignored", code, body)
	}
	s.DB.Exec("UPDATE users SET enabled=0 WHERE id='ana'")
	if code, body = call(t, ts, "GET", base, "", ana, ""); code != 401 {
		t.Fatal("disabled user still reads", code, body)
	}
}

func TestRoomsRemainSeparateFromPrivateChatsAndRelatedIncident(t *testing.T) {
	ts, s, server := chatFixture(t)
	chatAccount(t, s)
	s.Put("demand", "d", core.Demand{ID: "d", Title: "Demanda"})
	s.Put(core.RecurringKind, "incident", core.RecurringCause{ID: "incident", Text: "Incidente", Demands: []string{"d"}})
	_, body := req(t, ts, "POST", "/chat", "requester", `{"demand_id":"d"}`, nil)
	var private chatView
	json.Unmarshal([]byte(body), &private)
	_, body = req(t, ts, "POST", "/rooms", "requester", `{"demand_id":"d"}`, nil)
	var room roomView
	json.Unmarshal([]byte(body), &room)
	if room.ID == private.ID || room.ID == "" {
		t.Fatal(private, room)
	}
	_, body = req(t, ts, "POST", "/rooms", "requester", `{"incident_id":"incident"}`, nil)
	var incident roomView
	json.Unmarshal([]byte(body), &incident)
	if incident.ID == room.ID || len(incident.Related) != 1 || incident.Related[0].RoomID != room.ID {
		t.Fatal(body)
	}
	_, body = req(t, ts, "GET", "/rooms/"+room.ID, "requester", "", nil)
	json.Unmarshal([]byte(body), &room)
	if len(room.Related) != 1 || room.Related[0].RoomID != incident.ID {
		t.Fatal(body)
	}
	for _, probe := range []struct{ method, path, body string }{
		{"GET", "/chat/" + room.ID, ""}, {"POST", "/chat/" + room.ID + "/messages", `{"text":"ask"}`},
		{"GET", "/chat/stream/" + room.ID, ""}, {"GET", "/chat/audit/" + room.ID, ""},
		{"POST", "/chat/" + room.ID + "/cancel", ""}, {"POST", "/chat/" + room.ID + "/retry", ""},
		{"GET", "/chat/" + room.ID + "/policy/message", ""}, {"POST", "/chat/" + room.ID + "/actions/message/0", ""},
	} {
		if code, body := req(t, ts, probe.method, probe.path, "admin", probe.body, nil); code != 404 {
			t.Fatal(probe, code, body)
		}
	}
	for _, path := range []string{"/chat", "/chat/audit"} {
		if _, body := req(t, ts, "GET", path, "requester", "", nil); strings.Contains(body, room.ID) {
			t.Fatal("room in private list", body)
		}
	}
	if c, err := server.Engine.OpenChat("key:requester", "requester", "d"); err != nil || c.ID != private.ID {
		t.Fatal(c, err)
	}
	if _, _, err := server.Engine.Ask(room.ID, "key:requester", "ask", nil); err != engine.ErrChatNotFound {
		t.Fatal(err)
	}
	if _, err := server.Engine.ChatSuggestion(room.ID, "message", "key:requester", 0); err != engine.ErrChatNotFound {
		t.Fatal(err)
	}
	if code, body := req(t, ts, "GET", "/rooms/"+private.ID, "requester", "", nil); code != 404 {
		t.Fatal(code, body)
	}
	privateMessage := core.ChatMessage{ID: "private-message", ChatID: private.ID, Role: core.ChatUser, Text: "PRIVATE"}
	s.Put(core.ChatMessageKind, privateMessage.ID, privateMessage)
	if code, body := req(t, ts, "POST", "/rooms/"+room.ID+"/messages", "requester", `{"text":"reply","client_key":"request_private","reply_to":"private-message"}`, nil); code != 400 || strings.Contains(body, "PRIVATE") {
		t.Fatal(code, body)
	}
	run := core.Run{ID: "room-run", DemandID: room.ID, Stage: core.Chat}
	s.Put("run", run.ID, run)
	r, _ := http.NewRequest("GET", "/", nil)
	if server.runReadable(r, run) {
		t.Fatal("shared room inherited private artifacts")
	}
}

func TestRoomsEvidenceACLAndParticipantDTO(t *testing.T) {
	ts, s, server := chatFixture(t)
	ana := roomUser(t, s, "ana", "requester")
	roomUser(t, s, "bia", "conversa")
	s.Put("demand", "d", core.Demand{ID: "d", Title: "Visível"})
	s.Put("demand", "private", core.Demand{ID: "private", Title: "Não legível"})
	s.Put(core.RecurringKind, "incident", core.RecurringCause{ID: "incident", Text: "Incidente", Demands: []string{"private"}})
	server.Engine.CanRead = func(owner string, d core.Demand) bool { return d.ID != "private" }
	if code, body := call(t, ts, "POST", "/rooms", "", ana, `{"incident_id":"incident"}`); code != 404 {
		t.Fatal(code, body)
	}
	_, body := call(t, ts, "POST", "/rooms", "", ana, `{"demand_id":"d"}`)
	var room roomView
	json.Unmarshal([]byte(body), &room)
	code, body := call(t, ts, "GET", "/rooms/"+room.ID+"/candidates?limit=1", "", ana, "")
	if code != 200 || !strings.Contains(body, `"has_more":true`) || strings.Contains(body, "email") || strings.Contains(body, "role") || strings.Contains(body, "password") {
		t.Fatal(code, body)
	}
	code, body = call(t, ts, "GET", "/rooms/"+room.ID+"?limit=101", "", ana, "")
	if code != 400 {
		t.Fatal(code, body)
	}
	code, body = call(t, ts, "GET", "/rooms/"+room.ID+"?before=2&after=1", "", ana, "")
	if code != 400 {
		t.Fatal(code, body)
	}
}
