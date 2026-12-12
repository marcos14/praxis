package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// chatFixture is apiFixture with the server at hand and a token whose role has only chat.use
// ("conversa": it may talk to the Praxis, never operate or decide a demand).
func chatFixture(t *testing.T) (*httptest.Server, *store.Store, *Server) {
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
	if _, err = s.DB.Exec("INSERT INTO roles(id,name,description,permissions,created) VALUES('conversa','Só conversa','',?,?)", core.JSON([]string{core.PermChat}), core.Now()); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "requester", "viewer", "conversa"} {
		if _, err = s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, role, security.Hash(role+"-test-token"), role, core.Now()); err != nil {
			t.Fatal(err)
		}
	}
	a := &Server{Store: s, Vault: v, Engine: engine.New(s, v, nil, nil, nil, dir), Web: http.NotFoundHandler()}
	ts := httptest.NewServer(a.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	return ts, s, a
}

// chatAccount registers an account with the role chat; without one the chat does not exist.
func chatAccount(t *testing.T, s *store.Store) core.Agent {
	t.Helper()
	a := core.Agent{ID: core.ID(), Name: "Conta A", Harness: "claude", Roles: []core.Stage{core.Chat}, AuthMode: "claude_oauth", CredentialID: "referencia", Enabled: true, CreatedAt: core.Now()}
	if err := s.Put("agent", a.ID, a); err != nil {
		t.Fatal(err)
	}
	return a
}

// answered writes the answer of the open turn of a conversation, as the engine does once it
// validated it: the stop of each demand of an action is the one of now.
func answered(t *testing.T, s *store.Store, chatID string, a core.ChatAnswer) core.ChatMessage {
	t.Helper()
	msgs, err := s.ChatMessages(chatID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Role == core.ChatAssistant && (m.Status == core.TurnQueued || m.Status == core.TurnRunning) {
			m.Status, m.Answer, m.FinishedAt, m.Stops = core.TurnDone, &a, core.Now(), map[string]int64{}
			for _, act := range a.Actions {
				m.Stops[act.DemandID], _ = s.LastEventID(act.DemandID, core.StopKinds...)
			}
			s.Put(core.ChatMessageKind, m.ID, m)
			return m
		}
	}
	t.Fatal("no open turn")
	return core.ChatMessage{}
}

type chatResponse struct {
	ID          string
	Open        bool
	Limit       string
	Demand      *chatDemand
	Pinned      *chatPinned
	Suggestions []string
	Messages    []struct {
		ID, Role, Text, Status, Answer, Error, Wait string
		Retry                                       bool
		Cites                                       []chatCite
		Actions                                     []engine.ChatAction
	}
}

func chatOf(t *testing.T, body string) chatResponse {
	t.Helper()
	var c chatResponse
	if err := json.Unmarshal([]byte(body), &c); err != nil {
		t.Fatal(err, body)
	}
	return c
}

func (c chatResponse) last(t *testing.T, role string) int {
	t.Helper()
	for i := len(c.Messages) - 1; i >= 0; i-- {
		if c.Messages[i].Role == role {
			return i
		}
	}
	t.Fatalf("no message %s", role)
	return -1
}

// Without an account with the role chat, nothing of the chat exists: the board does not announce
// it, the routes say it is unavailable, and the screen Coordenador says what is missing. With one,
// only who has chat.use sees it.
func TestChatExistsOnlyWithAnAccountAndThePermission(t *testing.T) {
	ts, s, _ := chatFixture(t)
	if _, body := req(t, ts, "GET", "/board", "admin", "", nil); strings.Contains(body, `"chat"`) {
		t.Fatal("chat without an account:", body)
	}
	if code, body := req(t, ts, "POST", "/chat", "admin", `{}`, nil); code != 503 || !strings.Contains(body, "nenhuma conta de agente tem o papel Conversa") {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "GET", "/chat", "requester", "", nil); code != 503 {
		t.Fatal(code)
	}
	if _, body := req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"chat_ready":false`) || !strings.Contains(body, "Nenhuma conta ativa tem o papel Conversa") {
		t.Fatal(body)
	}
	// An account in quarantine does not count; a paused one does (the turns wait for it).
	a := chatAccount(t, s)
	a.Quarantine = &core.AgentQuarantine{Reason: "credencial recusada", At: core.Now()}
	s.Put("agent", a.ID, a)
	if _, body := req(t, ts, "GET", "/board", "admin", "", nil); strings.Contains(body, `"chat"`) {
		t.Fatal("quarantined account:", body)
	}
	a.Quarantine, a.CooldownUntil = nil, time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	s.Put("agent", a.ID, a)
	for _, who := range []string{"admin", "requester", "conversa"} {
		if _, body := req(t, ts, "GET", "/board", who, "", nil); !strings.Contains(body, `"chat":true`) {
			t.Fatal(who, body)
		}
	}
	if _, body := req(t, ts, "GET", "/board", "viewer", "", nil); strings.Contains(body, `"chat"`) {
		t.Fatal("viewer without chat.use:", body)
	}
	if code, _ := req(t, ts, "POST", "/chat", "viewer", `{}`, nil); code != 403 {
		t.Fatal(code)
	}
	code, body := req(t, ts, "POST", "/chat", "requester", `{}`, nil)
	c := chatOf(t, body)
	if code != 201 || c.Demand != nil || len(c.Suggestions) == 0 {
		t.Fatal(code, body)
	}
	// The account is paused: the question waits in the queue, and the view says so.
	code, body = req(t, ts, "POST", "/chat/"+c.ID+"/messages", "requester", `{"text":"O que está parado?"}`, nil)
	c = chatOf(t, body)
	if code != 201 || !c.Open || !strings.Contains(c.Messages[c.last(t, core.ChatAssistant)].Wait, "assim que uma conta ficar livre") {
		t.Fatal(code, body)
	}
}

// A conversation tied to a demand: the same one when the person comes back, the question pinned on
// top, suggestions by the situation; a mention of a card is kept only when the person may read it;
// only the owner reads it, the audit reads every one.
func TestChatConversationOfADemand(t *testing.T) {
	ts, s, srv := chatFixture(t)
	chatAccount(t, s)
	d, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	d.Ref = "1886"
	s.Put("demand", d.ID, d)
	other, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActResume})
	other.Ref = "1904"
	s.Put("demand", other.ID, other)
	hidden, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActResume})
	hidden.Ref = "1999"
	s.Put("demand", hidden.ID, hidden)
	srv.Engine.CanRead = func(owner string, x core.Demand) bool { return x.ID != hidden.ID }

	code, body := req(t, ts, "POST", "/chat", "requester", `{"demand_id":"`+d.ID+`"}`, nil)
	c := chatOf(t, body)
	if code != 201 || c.Demand == nil || c.Demand.ID != d.ID || c.Pinned == nil || c.Pinned.Situation != "Tempo da etapa esgotado" || !c.Pinned.CanAnswer || len(c.Suggestions) != 3 {
		t.Fatal(code, body)
	}
	if _, again := req(t, ts, "POST", "/chat", "requester", `{"demand_id":"`+d.ID+`"}`, nil); chatOf(t, again).ID != c.ID {
		t.Fatal("a new conversation for the same demand:", again)
	}
	if code, _ := req(t, ts, "POST", "/chat", "requester", `{"demand_id":"`+hidden.ID+`"}`, nil); code != 404 {
		t.Fatal("conversation about a demand the person cannot read:", code)
	}

	code, body = req(t, ts, "POST", "/chat/"+c.ID+"/messages", "requester", `{"text":"É o mesmo bloqueio do card 1904? E a #1999 e a demanda 1886?"}`, nil)
	if code != 201 || !chatOf(t, body).Open {
		t.Fatal(code, body)
	}
	msgs, _ := s.ChatMessages(c.ID)
	if len(msgs) != 2 || msgs[0].Role != core.ChatUser || strings.Join(msgs[0].Mentions, ",") != other.ID || msgs[1].Status != core.TurnQueued || msgs[1].ReplyTo != msgs[0].ID {
		t.Fatalf("%+v", msgs)
	}
	if code, body := req(t, ts, "POST", "/chat/"+c.ID+"/messages", "requester", `{"text":"E agora?"}`, nil); code != 409 {
		t.Fatal("a second turn at once:", code, body)
	}
	if code, body := req(t, ts, "POST", "/chat/"+c.ID+"/messages", "requester", `{"text":"   "}`, nil); code != 400 {
		t.Fatal(code, body)
	}

	// Only the owner: another person with chat.use, even the administrator, does not find it.
	for _, who := range []string{"admin", "conversa"} {
		if code, _ := req(t, ts, "GET", "/chat/"+c.ID, who, "", nil); code != 404 {
			t.Fatal(who, code)
		}
		if code, _ := req(t, ts, "POST", "/chat/"+c.ID+"/messages", who, `{"text":"Oi"}`, nil); code != 404 {
			t.Fatal(who, code)
		}
	}
	if _, body := req(t, ts, "GET", "/chat", "admin", "", nil); strings.Contains(body, c.ID) {
		t.Fatal("listed for another person:", body)
	}
	if _, body := req(t, ts, "GET", "/chat", "requester", "", nil); !strings.Contains(body, c.ID) || !strings.Contains(body, "É o mesmo bloqueio") {
		t.Fatal(body)
	}
	// The audit (users.manage) reads every conversation, read only.
	if code, _ := req(t, ts, "GET", "/chat/audit", "requester", "", nil); code != 403 {
		t.Fatal(code)
	}
	_, body = req(t, ts, "GET", "/chat/audit", "admin", "", nil)
	if !strings.Contains(body, c.ID) || !strings.Contains(body, `"owner_name":"requester"`) || !strings.Contains(body, `"demand_ref":"1886"`) || !strings.Contains(body, `"turns":1`) {
		t.Fatal(body)
	}
	if code, body := req(t, ts, "GET", "/chat/audit/"+c.ID, "admin", "", nil); code != 200 || !strings.Contains(body, "É o mesmo bloqueio") {
		t.Fatal(code, body)
	}

	// Cancel, then try again: a new turn for the same question.
	if code, body := req(t, ts, "POST", "/chat/"+c.ID+"/cancel", "requester", "", nil); code != 200 || chatOf(t, body).Open {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/chat/"+c.ID, "requester", "", nil)
	view := chatOf(t, body)
	if m := view.Messages[view.last(t, core.ChatAssistant)]; m.Status != core.TurnCancelled || !m.Retry {
		t.Fatalf("%+v", m)
	}
	if code, body := req(t, ts, "POST", "/chat/"+c.ID+"/retry", "requester", "", nil); code != 200 || !chatOf(t, body).Open {
		t.Fatal(code, body)
	}
}

// The actions of an answer follow the class of risk: a safe one runs from the chat with the
// permission of the action (inactive with the reason, and 403, without it), records "pelo chat"
// and closes the question; one of judgment opens the decision (400 here) and, confirmed there,
// is recorded by the way of the chat; an action whose stop was resolved answers 409 with who.
func TestChatActionsFollowTheClassOfRisk(t *testing.T) {
	ts, s, _ := chatFixture(t)
	chatAccount(t, s)
	d, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	g, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActGuide, Text: "Use a base 2."})
	stop, _ := s.LastEventID(d.ID, core.StopKinds...)
	q := core.QuestionDoc{ID: core.ID(), DemandID: d.ID, ProductID: d.ProductID, Situation: core.SitStageTimeout, StopEventID: stop, StopKind: "error", Summary: "Tempo da etapa esgotado", Group: core.LadderShort,
		Ladder: []core.QuestionRung{}, Notified: []core.QuestionNotice{}, Status: core.QuestionOpen, CreatedAt: core.Now()}
	s.Put(core.QuestionKind, q.ID, q)

	answer := core.ChatAnswer{Answer: "O desenvolvimento passou do limite antigo da demanda.", Cites: []core.ChatCite{{Kind: "demand", Ref: d.ID, Label: "a demanda"}, {Kind: "run", Ref: "abcdef12", Label: "execução que não existe"}},
		Actions: []core.CoordAction{{Action: core.ActApplyLimits, DemandID: d.ID}, {Action: core.ActGuide, DemandID: g.ID, Text: "Use a base de homologação 2."}}}
	open := func(who string) string {
		_, body := req(t, ts, "POST", "/chat", who, `{}`, nil)
		id := chatOf(t, body).ID
		if code, body := req(t, ts, "POST", "/chat/"+id+"/messages", who, `{"text":"O que faço?"}`, nil); code != 201 {
			t.Fatal(code, body)
		}
		return id
	}

	// Without the permission of the action: the button is inactive, with why, and the route refuses.
	weak := open("conversa")
	turn := answered(t, s, weak, answer)
	_, body := req(t, ts, "GET", "/chat/"+weak, "conversa", "", nil)
	c := chatOf(t, body)
	acts := c.Messages[c.last(t, core.ChatAssistant)].Actions
	if len(acts) != 2 || acts[0].Enabled || !strings.Contains(acts[0].Reason, "Conduzir demandas") || acts[0].Risk != core.RiskSafe || acts[0].Label == "" || acts[0].Effect == "" {
		t.Fatalf("%+v", acts)
	}
	if acts[1].Risk != core.RiskJudgment || !strings.HasPrefix(acts[1].Label, "Abrir a decisão: ") || acts[1].Text != "Use a base de homologação 2." {
		t.Fatalf("%+v", acts[1])
	}
	cites := c.Messages[c.last(t, core.ChatAssistant)].Cites
	if len(cites) != 2 || cites[0].Href != "#/demands/"+d.ID || cites[1].Href != "" || cites[1].Label != "execução que não existe" {
		t.Fatalf("%+v", cites)
	}
	if code, body := req(t, ts, "POST", "/chat/"+weak+"/actions/"+turn.ID+"/0", "conversa", "", nil); code != 403 {
		t.Fatal(code, body)
	}

	// The owner with the permission.
	mine := open("requester")
	turn = answered(t, s, mine, answer)
	if code, _ := req(t, ts, "POST", "/chat/"+mine+"/actions/"+turn.ID+"/0", "admin", "", nil); code != 404 {
		t.Fatal("another person executed an action of the conversation:", code)
	}
	if code, body := req(t, ts, "POST", "/chat/"+mine+"/actions/"+turn.ID+"/1", "requester", "", nil); code != 400 || !strings.Contains(body, "abra a decisão") {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/chat/"+mine+"/actions/"+turn.ID+"/7", "requester", "", nil); code != 400 {
		t.Fatal(code, body)
	}
	code, body := req(t, ts, "POST", "/chat/"+mine+"/actions/"+turn.ID+"/0", "requester", "", nil)
	if code != 200 || !strings.Contains(body, `"status":"queued"`) || !strings.Contains(body, "Feito: limites aplicados por você.") || !strings.Contains(body, "Feito por requester às ") {
		t.Fatal(code, body)
	}
	events, _ := s.Events(d.ID, 0)
	var limits core.Event
	for _, ev := range events {
		if ev.Kind == "limits" {
			limits = ev
		}
	}
	if limits.Actor != "requester" || limits.Via != core.ViaChat {
		t.Fatalf("%+v", limits)
	}
	var closed core.QuestionDoc
	s.Get(core.QuestionKind, q.ID, &closed)
	if closed.Status != core.QuestionAnswered || closed.AnsweredBy != "requester" || closed.AnsweredVia != core.ViaChat {
		t.Fatalf("%+v", closed)
	}
	// Twice: it was done, and says by whom.
	if code, body := req(t, ts, "POST", "/chat/"+mine+"/actions/"+turn.ID+"/0", "requester", "", nil); code != 409 || !strings.Contains(body, "por requester") {
		t.Fatal(code, body)
	}
	// Another conversation suggested it at the same stop, which is over now: the button says so, and
	// the route answers 409 with who ended it.
	adminChat := open("admin")
	adminTurn := answered(t, s, adminChat, core.ChatAnswer{Answer: "Pode aplicar.", Actions: []core.CoordAction{{Action: core.ActApplyLimits, DemandID: d.ID}}})
	adminTurn.Stops[d.ID] = stop
	s.Put(core.ChatMessageKind, adminTurn.ID, adminTurn)
	_, body = req(t, ts, "GET", "/chat/"+adminChat, "admin", "", nil)
	c = chatOf(t, body)
	if a := c.Messages[c.last(t, core.ChatAssistant)].Actions[0]; a.Enabled || !strings.Contains(a.Reason, "A parada mudou") {
		t.Fatalf("%+v", a)
	}
	if code, body := req(t, ts, "POST", "/chat/"+adminChat+"/actions/"+adminTurn.ID+"/0", "admin", "", nil); code != 409 || !strings.Contains(body, "Já respondida por requester, pelo chat") {
		t.Fatal(code, body)
	}

	// Judgment: the decision opened from the chat carries the reference; confirmed there, it is the
	// way of the chat, and the conversation records it.
	turn2 := answered(t, s, open("requester"), answer)
	ref := "?chat=" + turn2.ChatID + "&msg=" + turn2.ID + "&n=1"
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/guide"+ref, "requester", `{"text":"Use a base 2."}`, nil); code != 400 {
		t.Fatal("the reference of another demand:", code, body)
	}
	if code, body := req(t, ts, "POST", "/demands/"+g.ID+"/guide"+ref, "requester", `{"text":"Use a base de homologação 2, a 1 está cheia."}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	events, _ = s.Events(g.ID, 0)
	var guided core.Event
	for _, ev := range events {
		if ev.Kind == "guided" {
			guided = ev
		}
	}
	if guided.Actor != "requester" || guided.Via != core.ViaChat {
		t.Fatalf("%+v", guided)
	}
	_, body = req(t, ts, "GET", "/chat/"+turn2.ChatID, "requester", "", nil)
	if c := chatOf(t, body); !strings.Contains(c.Messages[len(c.Messages)-1].Text, "Feito: orientação enviada por você.") {
		t.Fatal(body)
	}
	// Without the reference, the same route is the screen, as before.
	g2, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActGuide, Text: "x"})
	req(t, ts, "POST", "/demands/"+g2.ID+"/guide", "requester", `{"text":"Pela tela."}`, nil)
	events, _ = s.Events(g2.ID, 0)
	for _, ev := range events {
		if ev.Kind == "guided" && ev.Via != core.ViaScreen {
			t.Fatalf("%+v", ev)
		}
	}
}

// The ceilings of the latest hour, per person and of the installation, say when they come back;
// the limits are saved with the screen Coordenador and kept by the form of the resources.
func TestChatLimits(t *testing.T) {
	ts, s, _ := chatFixture(t)
	chatAccount(t, s)
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"off","chat":{"per_user":2,"per_hour":3,"minutes":4,"history_kib":16,"retention_days":30}}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	if _, body := req(t, ts, "GET", "/coordinator", "admin", "", nil); !strings.Contains(body, `"chat":{"per_user":2,"per_hour":3,"minutes":4,"history_kib":16,"retention_days":30}`) {
		t.Fatal(body)
	}
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"off","chat":{"minutes":99}}`, nil); code != 400 {
		t.Fatal(code, body)
	}
	ask := func(who, chat string) (int, string) {
		code, body := req(t, ts, "POST", "/chat/"+chat+"/messages", who, `{"text":"Pergunta"}`, nil)
		if code == 201 {
			// The turn ends (failed), so the next question may be asked.
			msgs, _ := s.ChatMessages(chat)
			for _, m := range msgs {
				if m.Status == core.TurnQueued {
					m.Status, m.RunID = core.TurnFailed, "r"
					s.Put(core.ChatMessageKind, m.ID, m)
				}
			}
		}
		return code, body
	}
	_, body := req(t, ts, "POST", "/chat", "requester", `{}`, nil)
	mine := chatOf(t, body).ID
	for range 2 {
		if code, body := ask("requester", mine); code != 201 {
			t.Fatal(code, body)
		}
	}
	code, body := ask("requester", mine)
	if code != 429 || !strings.Contains(body, "Você chegou ao limite de 2 perguntas por hora") || !strings.Contains(body, "Volta às ") {
		t.Fatal(code, body)
	}
	if _, body := req(t, ts, "GET", "/chat/"+mine, "requester", "", nil); !strings.Contains(chatOf(t, body).Limit, "Volta às") {
		t.Fatal(body)
	}
	_, body = req(t, ts, "POST", "/chat", "admin", `{}`, nil)
	other := chatOf(t, body).ID
	if code, body := ask("admin", other); code != 201 {
		t.Fatal(code, body)
	}
	if code, body := ask("admin", other); code != 429 || !strings.Contains(body, "o limite da instalação") {
		t.Fatal(code, body)
	}
}

// The retention deletes the conversations not touched for longer than it, with their messages.
func TestChatRetention(t *testing.T) {
	ts, s, srv := chatFixture(t)
	chatAccount(t, s)
	_, body := req(t, ts, "POST", "/chat", "requester", `{}`, nil)
	old := chatOf(t, body).ID
	req(t, ts, "POST", "/chat/"+old+"/messages", "requester", `{"text":"Antiga"}`, nil)
	answered(t, s, old, core.ChatAnswer{Answer: "Resposta antiga."})
	_, body = req(t, ts, "POST", "/chat", "requester", `{}`, nil)
	fresh := chatOf(t, body).ID
	var c core.ChatDoc
	s.Get(core.ChatKind, old, &c)
	c.UpdatedAt = time.Now().AddDate(0, 0, -91).UTC().Format(time.RFC3339Nano)
	s.Put(core.ChatKind, c.ID, c)
	srv.Engine.SweepChats()
	if code, _ := req(t, ts, "GET", "/chat/"+old, "requester", "", nil); code != 404 {
		t.Fatal("kept past the retention:", code)
	}
	if msgs, _ := s.ChatMessages(old); len(msgs) != 0 {
		t.Fatalf("%+v", msgs)
	}
	if code, _ := req(t, ts, "GET", "/chat/"+fresh, "requester", "", nil); code != 200 {
		t.Fatal("deleted inside the retention:", code)
	}
}

// The factory roles that conduct and decide demands get chat.use, also in an installation from
// before it (once: a person who takes it away is not overruled).
func TestChatPermissionOfTheFactoryRoles(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"manager", "requester"} {
		r, _ := s.Role(id)
		if !core.Contains(r.Permissions, core.PermChat) {
			t.Fatal(id, r.Permissions)
		}
	}
	if r, _ := s.Role("viewer"); core.Contains(r.Permissions, core.PermChat) {
		t.Fatal(r.Permissions)
	}
	// An installation from before: the marker gone and the permission missing.
	s.DB.Exec("DELETE FROM documents WHERE kind='migration' AND id='chat_permission'")
	s.DB.Exec("UPDATE roles SET permissions=? WHERE id='manager'", core.JSON([]string{core.PermDemandsOperate}))
	s.Close()
	s, _ = store.Open(filepath.Join(dir, "db"))
	if r, _ := s.Role("manager"); !core.Contains(r.Permissions, core.PermChat) || !core.Contains(r.Permissions, core.PermDemandsOperate) {
		t.Fatal(r.Permissions)
	}
	s.DB.Exec("UPDATE roles SET permissions=? WHERE id='manager'", core.JSON([]string{core.PermDemandsOperate}))
	s.Close()
	s, _ = store.Open(filepath.Join(dir, "db"))
	defer s.Close()
	if r, _ := s.Role("manager"); core.Contains(r.Permissions, core.PermChat) {
		t.Fatal("given again after a person took it away:", r.Permissions)
	}
}
