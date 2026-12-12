package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

// namedUser creates a user with a name and a role and opens a session for it.
func namedUser(t *testing.T, ts *httptest.Server, name, email, role string) (store.User, *http.Cookie) {
	t.Helper()
	code, body := call(t, ts, "POST", "/users", "admin-test-token", nil, core.JSON(map[string]string{"name": name, "email": email, "role": role, "password": firstPassword}))
	if code != 201 {
		t.Fatal(code, body)
	}
	var u store.User
	json.Unmarshal([]byte(body), &u)
	return u, activate(t, ts, email)
}

type questionWorld struct {
	ts                      *httptest.Server
	s                       *store.Store
	ana, bruno, carla, davi store.User
	cookie                  map[string]*http.Cookie
	owned, free             core.Demand
	q                       core.QuestionDoc
}

// questionWorld: Produto A with Ana as the owner, Bruno as the backup and Carla co-responsible, and
// Produto B without an owner; one demand stopped in each. The question of the stop of A reached Ana
// 12 minutes ago. Davi decides demands but has no place in A.
func newQuestionWorld(t *testing.T) questionWorld {
	t.Helper()
	ts, s := apiFixture(t)
	addRole(t, s, "decide", core.PermDemandsOperate, core.PermDemandsDecide)
	addRole(t, s, "coresp", core.PermDemandsOperate, core.PermDemandsDecide, core.PermCoresponsible)
	w := questionWorld{ts: ts, s: s, cookie: map[string]*http.Cookie{}}
	w.ana, w.cookie["ana"] = namedUser(t, ts, "Ana", "ana@exemplo.test", "decide")
	w.bruno, w.cookie["bruno"] = namedUser(t, ts, "Bruno", "bruno@exemplo.test", "decide")
	w.carla, w.cookie["carla"] = namedUser(t, ts, "Carla", "carla@exemplo.test", "coresp")
	w.davi, w.cookie["davi"] = namedUser(t, ts, "Davi", "davi@exemplo.test", "decide")
	a := core.Product{ID: core.ID(), Name: "Produto A", RepoURL: "https://git.exemplo.test/a.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/a", MaxIterations: 3, StageTimeoutMinutes: 60, Enabled: true, Owner: w.ana.ID, OwnerBackup: w.bruno.ID}
	b := core.Product{ID: core.ID(), Name: "Produto B", RepoURL: "https://git.exemplo.test/b.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/b", MaxIterations: 3, StageTimeoutMinutes: 60, Enabled: true}
	s.Put("product", a.ID, a)
	s.Put("product", b.ID, b)
	s.Put(core.SubscriptionKind, core.SubscriptionID(w.carla.ID, a.ID), core.Subscription{UserID: w.carla.ID, ProductID: a.ID, Level: core.SubCoresponsible})
	stopped := func(p core.Product, ref string) core.Demand {
		d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Exportar vendas " + ref, Ref: ref, Status: "failed", Stage: core.Development, Iteration: 1, Error: "limite de tempo da etapa esgotado (60 min)", CreatedAt: core.Now()}
		s.Put("demand", d.ID, d)
		return d
	}
	w.owned, w.free = stopped(a, "1904"), stopped(b, "1905")
	stop, err := s.EventID(w.owned.ID, "error", w.owned.Error)
	if err != nil {
		t.Fatal(err)
	}
	s.EventID(w.free.ID, "error", w.free.Error)
	at := time.Now().Add(-12 * time.Minute).UTC().Format(time.RFC3339Nano)
	w.q = core.QuestionDoc{ID: core.ID(), DemandID: w.owned.ID, ProductID: a.ID, Situation: core.SitStageTimeout, StopEventID: stop, StopKind: "error", Summary: "Card 1904: tempo da etapa esgotado", Group: core.LadderShort,
		Ladder: []core.QuestionRung{{Role: core.RungOwner, Channel: core.ChannelPush, Due: at, ReachedAt: at}, {AfterMin: 5, Role: core.RungBackup, Channel: core.ChannelPush, Due: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)}},
		Step:   1, Notified: []core.QuestionNotice{{UserID: w.ana.ID, Name: "Ana", Role: core.RungOwner, At: at, Channel: core.ChannelPush}}, Status: core.QuestionOpen, CreatedAt: at}
	s.Put(core.QuestionKind, w.q.ID, w.q)
	return w
}

func (w questionWorld) board(t *testing.T, who string) boardResponseWithCounts {
	t.Helper()
	code, body := call(t, w.ts, "GET", "/board", "", w.cookie[who], "")
	if code != 200 {
		t.Fatal(code, body)
	}
	var b boardResponseWithCounts
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

type boardResponseWithCounts struct {
	Cards  []boardCard    `json:"cards"`
	Counts map[string]int `json:"counts"`
	News   map[string]any `json:"news"`
}

func (b boardResponseWithCounts) card(id string) boardCard {
	for _, c := range b.Cards {
		if c.ID == id {
			return c
		}
	}
	return boardCard{}
}

// The board is per person: the same stop is the turn of Ana, whom the ladder reached, and "Com Ana
// há 12 min" for Carla; the stop of the product without an owner is the turn of both, as before;
// the count of "Sua vez" comes from the server.
func TestBoardIsPerPerson(t *testing.T) {
	w := newQuestionWorld(t)
	ana := w.board(t, "ana")
	if c := ana.card(w.owned.ID); c.Family != "fail" || c.Question == nil || !c.Question.Mine || !c.Question.CanAnswer || c.Question.Phrase != "Com Ana há 12 min" {
		t.Fatalf("%+v %+v", c, c.Question)
	}
	if c := ana.card(w.free.ID); c.Family != "fail" || c.Question != nil {
		t.Fatalf("%+v", c)
	}
	if ana.Counts["you"] != 2 || ana.Counts["them"] != 0 {
		t.Fatalf("%+v", ana.Counts)
	}
	carla := w.board(t, "carla")
	if c := carla.card(w.owned.ID); c.Family != "them" || c.Question == nil || c.Question.Mine || !c.Question.CanAnswer || c.Question.Phrase != "Com Ana há 12 min" || c.Question.With != "Ana" {
		t.Fatalf("%+v %+v", c, c.Question)
	}
	if carla.Counts["you"] != 1 || carla.Counts["them"] != 1 {
		t.Fatalf("%+v", carla.Counts)
	}
	// Davi decides demands but has no place in the product: not his turn, and the route of the
	// question is not his.
	if c := w.board(t, "davi").card(w.owned.ID); c.Family != "them" || c.Question.CanAnswer {
		t.Fatalf("%+v", c.Question)
	}
}

// The page of a demand carries its question as the person sees it (the ladder of the rail "Quem
// responde"); a product without an owner gets the page of before, with neither owner nor question.
func TestDemandPageCarriesTheQuestion(t *testing.T) {
	w := newQuestionWorld(t)
	var page struct {
		Owner    map[string]string    `json:"owner"`
		Question *engine.QuestionView `json:"question"`
	}
	for _, c := range []struct {
		who  string
		mine bool
	}{{"ana", true}, {"carla", false}} {
		code, body := call(t, w.ts, "GET", "/demands/"+w.owned.ID, "", w.cookie[c.who], "")
		if code != 200 || json.Unmarshal([]byte(body), &page) != nil {
			t.Fatal(code, body)
		}
		if page.Owner["name"] != "Ana" || page.Owner["from"] != "product" || page.Question == nil || page.Question.Mine != c.mine || !page.Question.CanAnswer || len(page.Question.Ladder) == 0 || page.Question.Ladder[0].State != "now" {
			t.Fatalf("%s: %+v %+v", c.who, page.Owner, page.Question)
		}
	}
	code, body := call(t, w.ts, "GET", "/demands/"+w.free.ID, "", w.cookie["ana"], "")
	if code != 200 || strings.Contains(body, `"question"`) || strings.Contains(body, `"owner"`) {
		t.Fatal(code, body)
	}
}

// Without an owner the board is the one of before: no question, the family of the status.
func TestBoardWithoutOwnerIsUnchanged(t *testing.T) {
	ts, s := apiFixture(t)
	d, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	_, body := req(t, ts, "GET", "/board", "admin", "", nil)
	card := boardCardOf(t, body, d.ID)
	if card["family"] != "fail" || card["question"] != nil {
		t.Fatal(card)
	}
	if !strings.Contains(body, `"counts":{"them":0,"you":1}`) {
		t.Fatal(body)
	}
}

// The route of the question: Carla, co-responsible, answers; the demand leaves the turn of Ana; the
// second answer gets who answered; Davi, without a place in the product, gets 403 even with the
// permission of the action; by a notification, only a safe action.
func TestAnswerRoute(t *testing.T) {
	w := newQuestionWorld(t)
	path := "/questions/" + w.q.ID + "/answer"
	if code, body := call(t, w.ts, "POST", path, "", w.cookie["davi"], `{"action":"retry"}`); code != 400 {
		t.Fatal(code, body)
	}
	if code, body := call(t, w.ts, "POST", path, "", w.cookie["davi"], `{"action":"resume"}`); code != 403 || !strings.Contains(body, "só quem responde por este produto") {
		t.Fatal(code, body)
	}
	if code, body := call(t, w.ts, "POST", path, "", w.cookie["ana"], `{"action":"more_cycles","n":1,"text":"Siga.","via":"notification"}`); code != 400 || !strings.Contains(body, "pela notificação só vão as ações seguras") {
		t.Fatal(code, body)
	}
	if code, body := call(t, w.ts, "POST", path, "", w.cookie["carla"], `{"action":"resume"}`); code != 200 {
		t.Fatal(code, body)
	}
	code, body := call(t, w.ts, "POST", path, "", w.cookie["ana"], `{"action":"resume","via":"notification"}`)
	if code != 409 || !strings.Contains(body, "Já respondida por Carla às ") {
		t.Fatal(code, body)
	}
	// The same from the screen of the demand.
	if code, body = call(t, w.ts, "POST", "/demands/"+w.owned.ID+"/retry", "", w.cookie["ana"], ""); code != 409 || !strings.Contains(body, "Já respondida por Carla") {
		t.Fatal(code, body)
	}
	if c := w.board(t, "ana").card(w.owned.ID); c.Question != nil || c.Family == "fail" {
		t.Fatalf("%+v", c)
	}
	_, body = call(t, w.ts, "GET", "/demands/"+w.owned.ID+"/question", "", w.cookie["ana"], "")
	if !strings.Contains(body, `"status":"answered"`) || !strings.Contains(body, "Respondida por Carla às ") || !strings.Contains(body, `"state":"answer"`) {
		t.Fatal(body)
	}
	// Ana gets it in her news.
	_, body = call(t, w.ts, "GET", "/me/news", "", w.cookie["ana"], "")
	if !strings.Contains(body, "Carla respondeu no seu lugar") || !strings.Contains(body, `"new":1`) {
		t.Fatal(body)
	}
	call(t, w.ts, "PUT", "/me/news/read", "", w.cookie["ana"], "")
	if b := w.board(t, "ana"); b.News["unread"] != false {
		t.Fatal(b.News)
	}
	events, _ := w.s.Events(w.owned.ID, 0)
	found := false
	for _, e := range events {
		found = found || (e.Kind == "question_answered" && strings.HasPrefix(e.Message, "Carla respondeu no lugar de Ana, 12 min depois") && e.Actor == "Carla" && e.Via == core.ViaScreen)
	}
	if !found {
		t.Fatalf("%+v", events)
	}
}

// The registration refuses an owner without the permissions of the decisions; a client that does
// not send who answers keeps them; the people of the dialog say who can be what.
func TestProductOwnerRules(t *testing.T) {
	w := newQuestionWorld(t)
	viewer, _ := namedUser(t, w.ts, "Vera", "vera@exemplo.test", "viewer")
	body := func(extra map[string]any) string {
		v := map[string]any{"name": "Produto C", "repo_url": "https://git.exemplo.test/c.git", "base_branch": "main", "target_branch": "main", "provider": "github", "repository": "org/c", "checks": []core.Check{{Name: "unit", Kind: "unit", Command: "npm test"}}, "enabled": true}
		for k, x := range extra {
			v[k] = x
		}
		return core.JSON(v)
	}
	code, out := req(t, w.ts, "POST", "/products", "admin", body(map[string]any{"answerers": true, "owner": viewer.ID}), nil)
	if code != 400 || !strings.Contains(out, "Vera não pode ser responsável") || !strings.Contains(out, "Conduzir demandas e Decidir demandas") {
		t.Fatal(code, out)
	}
	code, out = req(t, w.ts, "POST", "/products", "admin", body(map[string]any{"answerers": true, "owner": w.ana.ID, "owner_backup": w.ana.ID}), nil)
	if code != 400 || !strings.Contains(out, "o substituto é outra pessoa") {
		t.Fatal(code, out)
	}
	code, out = req(t, w.ts, "POST", "/products", "admin", body(map[string]any{"answerers": true, "owner": w.ana.ID, "ladder": map[string]any{"short": map[string]int{"backup": 20, "coresponsible": 10}}}), nil)
	if code != 400 || !strings.Contains(out, "escada curta") {
		t.Fatal(code, out)
	}
	code, out = req(t, w.ts, "POST", "/products", "admin", body(map[string]any{"answerers": true, "owner": w.ana.ID, "owner_backup": w.bruno.ID}), nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	var p core.Product
	json.Unmarshal([]byte(out), &p)
	// Saved again by a client that does not know who answers: kept.
	if code, out = req(t, w.ts, "PUT", "/products/"+p.ID, "admin", body(map[string]any{"owner": ""}), nil); code != 200 || !strings.Contains(out, `"owner":"`+w.ana.ID) {
		t.Fatal(code, out)
	}
	_, out = req(t, w.ts, "GET", "/people", "admin", "", nil)
	if !strings.Contains(out, `"can_coresponsible":false,"can_own":false,"id":"`+viewer.ID+`","name":"Vera"`) {
		t.Fatal(out)
	}
	if !strings.Contains(out, `"ladder_default":{"long":{"backup":120,"coresponsible":240,"webhook":1440,"admins":0}`) {
		t.Fatal(out)
	}
}

// A disabled user leaves every list: the product shows that it has no owner (or the backup takes
// the place), the bells go, the administrators see it in their news.
func TestDisabledUserLeavesTheLists(t *testing.T) {
	w := newQuestionWorld(t)
	if code, body := call(t, w.ts, "PUT", "/users/"+w.ana.ID, "admin-test-token", nil, `{"name":"Ana","email":"ana@exemplo.test","role":"decide","enabled":false}`); code != 200 {
		t.Fatal(code, body)
	}
	var p core.Product
	w.s.Get("product", w.owned.ProductID, &p)
	if p.Owner != w.bruno.ID || p.OwnerBackup != "" {
		t.Fatalf("%+v", p)
	}
	if code, body := call(t, w.ts, "PUT", "/users/"+w.bruno.ID, "admin-test-token", nil, `{"name":"Bruno","email":"bruno@exemplo.test","role":"decide","enabled":false}`); code != 200 {
		t.Fatal(code, body)
	}
	_, body := call(t, w.ts, "GET", "/products/owners", "admin-test-token", nil, "")
	if !strings.Contains(body, "Ficou sem responsável: Bruno") {
		t.Fatal(body)
	}
	if _, body = call(t, w.ts, "GET", "/people", "admin-test-token", nil, ""); strings.Contains(body, `"Ana"`) || strings.Contains(body, `"Bruno"`) {
		t.Fatal(body)
	}
	if code, body := call(t, w.ts, "DELETE", "/users/"+w.carla.ID, "admin-test-token", nil, ""); code != 200 {
		t.Fatal(code, body)
	}
	if subs, _ := w.s.Subscriptions("", w.carla.ID); len(subs) != 0 {
		t.Fatalf("%+v", subs)
	}
	events, _ := w.s.Events("", 0)
	found := false
	for _, e := range events {
		found = found || (e.Kind == "owner_gone" && strings.Contains(e.Message, "Produto A ficou sem responsável"))
	}
	if !found {
		t.Fatalf("%+v", events)
	}
}

// Availability and the bell: the zone of the installation decides the end of the day and tomorrow at
// 8:00; being co-responsible asks the permission.
func TestAvailabilityAndBell(t *testing.T) {
	w := newQuestionWorld(t)
	code, body := call(t, w.ts, "PUT", "/me/availability", "", w.cookie["ana"], `{"mute_for":{"product_id":"`+w.owned.ProductID+`","for":"tomorrow"}}`)
	if code != 200 || !strings.Contains(body, "Silenciado até ") || !strings.Contains(body, ", 08:00") || !strings.Contains(body, `"status":"Disponível"`) {
		t.Fatal(code, body)
	}
	away := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
	if code, body = call(t, w.ts, "PUT", "/me/availability", "", w.cookie["ana"], `{"away_until":"`+away+`","hours":{"days":[1,2,3,4,5],"from":"09:00","to":"18:00"}}`); code != 200 || !strings.Contains(body, `"status":"Ausente até `) {
		t.Fatal(code, body)
	}
	if code, body = call(t, w.ts, "PUT", "/me/availability", "", w.cookie["ana"], `{"hours":{"days":[1],"from":"18:00","to":"09:00"}}`); code != 400 {
		t.Fatal(code, body)
	}
	if code, body = call(t, w.ts, "PUT", "/me/availability", "admin-test-token", nil, `{}`); code != 400 {
		t.Fatal(code, body)
	}
	path := "/products/" + w.owned.ProductID + "/subscription"
	if code, body = call(t, w.ts, "PUT", path, "", w.cookie["davi"], `{"level":"coresponsible"}`); code != 403 {
		t.Fatal(code, body)
	}
	if code, body = call(t, w.ts, "PUT", path, "", w.cookie["davi"], `{"level":"follow"}`); code != 200 || !strings.Contains(body, `"level":"follow"`) {
		t.Fatal(code, body)
	}
	if _, body = call(t, w.ts, "GET", "/me/subscriptions", "", w.cookie["davi"], ""); !strings.Contains(body, `"`+w.owned.ProductID+`":"follow"`) {
		t.Fatal(body)
	}
	if code, body = call(t, w.ts, "PUT", path, "", w.cookie["davi"], `{"level":""}`); code != 200 || !strings.Contains(body, `"level":""`) {
		t.Fatal(code, body)
	}
}

// The tab "Tempo de resposta" of the coordinator: by rung, by person and by product.
func TestResponseTimes(t *testing.T) {
	w := newQuestionWorld(t)
	call(t, w.ts, "POST", "/questions/"+w.q.ID+"/answer", "", w.cookie["ana"], `{"action":"resume"}`)
	_, body := req(t, w.ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"by_step":[{"name":"Responsável pelo produto","answered":1,"median":"12 min"`) || !strings.Contains(body, `"by_person":[{"name":"Ana"`) || !strings.Contains(body, `"by_product":[{"name":"Produto A"`) {
		t.Fatal(body)
	}
	if code, _ := call(t, w.ts, "GET", "/coordinator", "", w.cookie["ana"], ""); code != 403 {
		t.Fatal(code)
	}
}
