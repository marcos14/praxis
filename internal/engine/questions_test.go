package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// fakePusher records what would go to the devices.
type fakePusher struct {
	mu   sync.Mutex
	msgs []PushMessage
}

func (f *fakePusher) Push(_ context.Context, m PushMessage) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, m)
	return 1, nil
}

func (f *fakePusher) sent() []PushMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]PushMessage{}, f.msgs...)
}

type questionSetup struct {
	e      *Engine
	d      *core.Demand
	chat   *chat
	push   *fakePusher
	now    *time.Time
	agent  core.Agent
	runner *fakeRunner
}

// person inserts an enabled (or disabled) user with a role.
func person(t *testing.T, e *Engine, id, name, role string, enabled bool) {
	t.Helper()
	if _, err := e.Store.DB.Exec("INSERT INTO users(id,name,email,password,role_id,enabled,must_change,created) VALUES(?,?,?,?,?,?,0,?)", id, name, id+"@exemplo.test", "", role, enabled, core.Now()); err != nil {
		t.Fatal(err)
	}
}

func role(t *testing.T, e *Engine, id string, perms ...string) {
	t.Helper()
	if _, err := e.Store.DB.Exec("INSERT INTO roles(id,name,description,permissions,created) VALUES(?,?,'',?,?)", id, "Papel "+id, core.JSON(perms), core.Now()); err != nil {
		t.Fatal(err)
	}
}

// questionFixture: Produto with Ana as the owner, Bruno as the backup, Carla co-responsible, Davi
// only following and Eva administrator; a webhook; a fake clock on Monday 11:00 of the zone of the
// installation; a fake pusher. The demand is not stopped yet.
func questionFixture(t *testing.T) questionSetup {
	t.Helper()
	e, d, a, f, c := notifyFixture(t)
	role(t, e, "decide", core.PermDemandsOperate, core.PermDemandsDecide)
	role(t, e, "coresp", core.PermDemandsOperate, core.PermDemandsDecide, core.PermCoresponsible)
	person(t, e, "ana", "Ana", "decide", true)
	person(t, e, "bruno", "Bruno", "decide", true)
	person(t, e, "carla", "Carla", "coresp", true)
	person(t, e, "davi", "Davi", "decide", true)
	person(t, e, "eva", "Eva", core.AdminRole, true)
	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	p.Owner, p.OwnerBackup = "ana", "bruno"
	e.Store.Put("product", p.ID, p)
	for _, s := range []core.Subscription{{UserID: "carla", ProductID: p.ID, Level: core.SubCoresponsible}, {UserID: "davi", ProductID: p.ID, Level: core.SubFollow}} {
		e.Store.Put(core.SubscriptionKind, core.SubscriptionID(s.UserID, s.ProductID), s)
	}
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC) // Monday, 11:00 in São Paulo
	oldClock, oldEvery := questionClock, questionEvery
	questionClock, questionEvery = func() time.Time { return now }, 0
	t.Cleanup(func() { questionClock, questionEvery = oldClock, oldEvery })
	push := &fakePusher{}
	e.Push = push
	return questionSetup{e: e, d: d, chat: c, push: push, now: &now, agent: a, runner: f}
}

// at moves the clock to minutes after the start and looks at the ladders.
func (s questionSetup) at(minutes int) {
	*s.now = time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
	s.e.mu.Lock()
	s.e.questionTick()
	s.e.mu.Unlock()
	s.e.noticeWG.Wait()
}

func (s questionSetup) question(t *testing.T) core.QuestionDoc {
	t.Helper()
	list, err := s.e.Store.Questions(s.d.ID)
	if err != nil || len(list) == 0 {
		t.Fatalf("no question: %v", err)
	}
	return list[len(list)-1]
}

// reached lists who the question reached, "name" or "name-" when skipped, in order.
func reached(q core.QuestionDoc) string {
	out := []string{}
	for _, n := range q.Notified {
		if n.Skipped != "" {
			out = append(out, n.Name+"-")
		} else {
			out = append(out, n.Name)
		}
	}
	return strings.Join(out, ",")
}

func questionEvents(t *testing.T, e *Engine, id string) string {
	t.Helper()
	list, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, ev := range list {
		if strings.HasPrefix(ev.Kind, "question_") {
			out = append(out, ev.Kind+" "+ev.Message)
		}
	}
	return strings.Join(out, "\n")
}

// The ladder of an operational stop (short): Ana at once, Bruno at 5 min, Carla at 10, the webhook
// at 30 and the administrators at 2 h; nothing before its time, and the webhook never at the stop.
func TestLadderClimbsAtItsTimes(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	s.e.noticeWG.Wait()
	q := s.question(t)
	if q.Group != core.LadderShort || reached(q) != "Ana" || q.Status != core.QuestionOpen || q.Summary != "Tempo da etapa esgotado" {
		t.Fatalf("%+v", q)
	}
	if got := s.chat.messages(); len(got) != 0 {
		t.Fatalf("the webhook went at the stop: %+v", got)
	}
	if got := s.push.sent(); len(got) != 1 || got[0].UserID != "ana" || got[0].Tag != q.ID || got[0].URL != "/#/demands/"+s.d.ID || got[0].Title != "Test" {
		t.Fatalf("%+v", got)
	}
	for _, step := range []struct {
		min  int
		want string
	}{{4, "Ana"}, {5, "Ana,Bruno"}, {9, "Ana,Bruno"}, {10, "Ana,Bruno,Carla"}, {29, "Ana,Bruno,Carla"}} {
		s.at(step.min)
		if got := reached(s.question(t)); got != step.want {
			t.Fatalf("at %d min: %s, want %s", step.min, got, step.want)
		}
	}
	if got := s.chat.messages(); len(got) != 0 {
		t.Fatalf("the webhook before 30 min: %+v", got)
	}
	s.at(30)
	if got := waitMessages(s.chat, 1); len(got) != 1 || !strings.Contains(got[0].text, "limite de tempo da etapa esgotado") {
		t.Fatalf("%+v", got)
	}
	s.at(120)
	q = s.question(t)
	if reached(q) != "Ana,Bruno,Carla,Eva" || q.NextAt != "" || q.Step != 5 || q.Morning {
		t.Fatalf("%s %+v", reached(q), q)
	}
	events := questionEvents(t, s.e, s.d.ID)
	for _, want := range []string{"Pergunta enviada a Ana, responsável pelo produto.", "Pergunta enviada a Bruno, substituto.", "Pergunta enviada a Carla, corresponsável.", "Pergunta enviada ao espaço do produto no chat da equipe: ninguém respondeu em 30 min.", "Pergunta enviada a Eva, administrador."} {
		if !strings.Contains(events, want) {
			t.Fatalf("missing %q in\n%s", want, events)
		}
	}
	if strings.Contains(events, "Davi") {
		t.Fatal("who only follows is not called:", events)
	}
}

// A person away, out of the hours of attendance or with the product muted is skipped at once, with
// the reason, and the next rung of people is reached at once; nobody in hours leaves the question
// for the summary of the morning. The webhook keeps its time.
func TestUnavailablePeopleAreSkippedAtOnce(t *testing.T) {
	s := questionFixture(t)
	far := s.now.Add(72 * time.Hour).UTC().Format(time.RFC3339)
	s.e.Store.Put(core.AvailabilityKind, "ana", core.Availability{UserID: "ana", AwayUntil: far})
	s.e.Store.Put(core.AvailabilityKind, "bruno", core.Availability{UserID: "bruno", Hours: &core.Hours{Days: []int{1, 2, 3, 4, 5}, From: "13:00", To: "18:00"}})
	s.e.Store.Put(core.AvailabilityKind, "carla", core.Availability{UserID: "carla", Mute: map[string]string{s.d.ProductID: far}})
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	q := s.question(t)
	if reached(q) != "Ana-,Bruno-,Carla-,Eva" {
		t.Fatalf("%s", reached(q))
	}
	if q.Notified[1].Skipped != "fora do horário de atendimento" || !strings.HasPrefix(q.Notified[0].Skipped, "ausente até ") || !strings.HasPrefix(q.Notified[2].Skipped, "silenciou o produto até ") {
		t.Fatalf("%+v", q.Notified)
	}
	if h := q.Holder(); h.Name != "Eva" {
		t.Fatalf("%+v", h)
	}
	if got := s.chat.messages(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	events := questionEvents(t, s.e, s.d.ID)
	if !strings.Contains(events, "Ninguém avisado no degrau de responsável pelo produto. Pulado: Ana (ausente até") || !strings.Contains(events, "Pergunta enviada a Eva, administrador.") {
		t.Fatal(events)
	}

	// Nobody in hours: the question waits for the morning.
	s2 := questionFixture(t)
	for _, id := range []string{"ana", "bruno", "carla", "eva"} {
		s2.e.Store.Put(core.AvailabilityKind, id, core.Availability{UserID: id, Hours: &core.Hours{Days: []int{6, 7}, From: "08:00", To: "18:00"}})
	}
	stop(t, s2.e, s2.d, "limite de tempo da etapa esgotado (5 min)")
	q = s2.question(t)
	if !q.Morning || reached(q) != "Ana-,Bruno-,Carla-,Eva-" || q.Status != core.QuestionOpen {
		t.Fatalf("%s %+v", reached(q), q)
	}
	if events := questionEvents(t, s2.e, s2.d.ID); !strings.Contains(events, "Ninguém em horário de atendimento. A pergunta entra no resumo da manhã, às 08:00.") {
		t.Fatal(events)
	}
	if got := s2.push.sent(); len(got) != 0 {
		t.Fatalf("pushed to someone out of hours: %+v", got)
	}
}

// The state of the ladder is in the store: a controller that starts again in the middle goes on
// where it was, and a rung that came due while it was stopped is reached once.
func TestRestartInTheMiddleDoesNotRepeat(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	s.at(5)
	before := questionEvents(t, s.e, s.d.ID)
	pushes := len(s.push.sent())
	// A new engine on the same store, as after a restart.
	e2 := New(s.e.Store, s.e.Vault, s.e.Git, s.e.Runner, s.e.Publisher, s.e.Root)
	e2.NotifyClient, e2.Push = s.e.NotifyClient, s.push
	s.e = e2
	s.at(5)
	if after := questionEvents(t, s.e, s.d.ID); after != before || len(s.push.sent()) != pushes {
		t.Fatalf("repeated:\n%s\n---\n%s", before, after)
	}
	// Stopped for three hours: every rung due is reached once, the webhook too.
	s.at(180)
	s.at(181)
	q := s.question(t)
	if reached(q) != "Ana,Bruno,Carla,Eva" {
		t.Fatal(reached(q))
	}
	if got := waitMessages(s.chat, 2); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if n := strings.Count(questionEvents(t, s.e, s.d.ID), "Pergunta enviada a Carla"); n != 1 {
		t.Fatal(n)
	}
}

// The first answer is the one that counts: two at once, one runs and the other gets who answered.
func TestFirstAnswerCounts(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	s.at(6)
	q := s.question(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, who := range []Actor{{Kind: ActorHuman, Name: "Ana", UserID: "ana", Via: core.ViaScreen, Permissions: []string{core.PermDemandsOperate}}, {Kind: ActorHuman, Name: "Bruno", UserID: "bruno", Via: core.ViaNotification, Permissions: []string{core.PermDemandsOperate}}} {
		wg.Add(1)
		go func(i int, who Actor) {
			defer wg.Done()
			_, errs[i] = s.e.AnswerQuestion(context.Background(), q.ID, Action{Kind: core.ActResume}, who)
		}(i, who)
	}
	wg.Wait()
	ok, late := 0, 0
	var answered AnsweredError
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.As(err, &answered):
			late++
			if !strings.HasPrefix(err.Error(), "Já respondida por ") || !strings.Contains(err.Error(), " às 11:06.") {
				t.Fatal(err)
			}
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || late != 1 {
		t.Fatalf("%v", errs)
	}
	q = s.question(t)
	if q.Status != core.QuestionAnswered || q.AnswerSeconds != 360 || q.AnsweredStep != 2 || !q.AnsweredInLadder || q.AnswerAction != core.ActResume {
		t.Fatalf("%+v", q)
	}
	events := questionEvents(t, s.e, s.d.ID)
	if !strings.Contains(events, "question_answered Ana respondeu em 6 min.") && !strings.Contains(events, "question_answered Bruno respondeu pela notificação no lugar de Ana, 6 min depois.") {
		t.Fatal(events)
	}
	// Answered: the webhook does not go at its rung.
	s.at(30)
	if got := s.chat.messages(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// The route of the question is for the people of the product: the permission of the action is not
// enough; coordinator.manage is. By a notification only a safe action goes.
func TestAnswerRouteRules(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	q := s.question(t)
	davi := Actor{Kind: ActorHuman, Name: "Davi", UserID: "davi", Via: core.ViaScreen, Permissions: []string{core.PermDemandsOperate, core.PermDemandsDecide}}
	if _, err := s.e.AnswerQuestion(context.Background(), q.ID, Action{Kind: core.ActResume}, davi); !errors.Is(err, ErrNotInLadder) {
		t.Fatal(err)
	}
	ana := Actor{Kind: ActorHuman, Name: "Ana", UserID: "ana", Via: core.ViaNotification, Permissions: []string{core.PermDemandsOperate, core.PermDemandsDecide}}
	if _, err := s.e.AnswerQuestion(context.Background(), q.ID, Action{Kind: core.ActMoreCycles, N: 1, Text: "Siga."}, ana); !errors.Is(err, ErrOnlySafeHere) {
		t.Fatal(err)
	}
	if _, err := s.e.AnswerQuestion(context.Background(), q.ID, Action{Kind: core.ActResume}, Actor{Kind: ActorHuman, Name: "Ana", UserID: "ana", Via: core.ViaScreen}); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if s.question(t).Status != core.QuestionOpen {
		t.Fatal("a refused answer closed the question")
	}
	eva := Actor{Kind: ActorHuman, Name: "Eva", UserID: "eva", Via: core.ViaScreen, Permissions: core.AllPermissions()}
	if _, err := s.e.AnswerQuestion(context.Background(), q.ID, Action{Kind: core.ActResume}, eva); err != nil {
		t.Fatal(err)
	}
	if q = s.question(t); q.AnsweredBy != "Eva" || q.AnsweredInLadder {
		t.Fatalf("%+v", q)
	}
	if events := questionEvents(t, s.e, s.d.ID); !strings.Contains(events, "Eva respondeu no lugar de Ana, menos de 1 min depois.") {
		t.Fatal(events)
	}
}

// A decision from the screen, of anyone with the permission, closes the question; the stop that ends
// by another way closes it as expired; a product without an owner has no question and its notice
// goes at the stop, as before.
func TestQuestionClosesByAnyWay(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	davi := Actor{Kind: ActorHuman, Name: "Davi", UserID: "davi", Via: core.ViaScreen, Permissions: []string{core.PermDemandsOperate}}
	if _, err := s.e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: s.d.ID}, davi); err != nil {
		t.Fatal(err)
	}
	if q := s.question(t); q.Status != core.QuestionAnswered || q.AnsweredBy != "Davi" {
		t.Fatalf("%+v", q)
	}
	// A second decision of the same stop gets who answered.
	_, err := s.e.Execute(context.Background(), Action{Kind: core.ActResume, Demand: s.d.ID}, davi)
	var answered AnsweredError
	if !errors.As(err, &answered) || answered.By != "Davi" {
		t.Fatal(err)
	}
	// Pushed to Ana, the question is replaced on her device by who answered.
	if got := s.push.sent(); len(got) != 2 || !got[1].Closed || got[1].UserID != "ana" || !strings.Contains(got[1].Body, "Respondida por Davi às 11:00.") {
		t.Fatalf("%+v", got)
	}

	// Ended by another way (here, the demand put back in the queue by the store): expired.
	s2 := questionFixture(t)
	stop(t, s2.e, s2.d, "limite de tempo da etapa esgotado (5 min)")
	d := load(t, s2.e, s2.d.ID)
	d.Status = "queued"
	s2.e.Store.Put("demand", d.ID, d)
	s2.at(1)
	if q := s2.question(t); q.Status != core.QuestionExpired {
		t.Fatalf("%+v", q)
	}
	if events := questionEvents(t, s2.e, s2.d.ID); !strings.Contains(events, "question_expired A pergunta a Ana foi encerrada") {
		t.Fatal(events)
	}

	// Without an owner: no question, the notice at the stop.
	e, d3, _, _, c := notifyFixture(t)
	stop(t, e, d3, "limite de tempo da etapa esgotado (5 min)")
	if list, _ := e.Store.Questions(d3.ID); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
	if got := waitMessages(c, 1); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

// A disabled user leaves every list: the ladder skips over the person without a line, and the store
// takes the person out of the bells, the demands and the product.
func TestDisabledUserLeavesTheLists(t *testing.T) {
	s := questionFixture(t)
	s.e.Store.DB.Exec("UPDATE users SET enabled=0 WHERE id='bruno'")
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	s.at(10)
	if got := reached(s.question(t)); got != "Ana,Carla" {
		t.Fatal(got)
	}
	d := load(t, s.e, s.d.ID)
	d.Owner = "carla"
	s.e.Store.Put("demand", d.ID, d)
	products, err := s.e.Store.ForgetUser("ana", "Ana")
	if err != nil || len(products) != 1 || products[0].Owner != "bruno" {
		t.Fatalf("%v %+v", err, products)
	}
	if _, err := s.e.Store.ForgetUser("carla", "Carla"); err != nil {
		t.Fatal(err)
	}
	if subs, _ := s.e.Store.Subscriptions(s.d.ProductID, ""); len(subs) != 1 || subs[0].UserID != "davi" {
		t.Fatalf("%+v", subs)
	}
	if d = load(t, s.e, s.d.ID); d.Owner != "" {
		t.Fatal(d.Owner)
	}
	products, _ = s.e.Store.ForgetUser("bruno", "Bruno")
	var p core.Product
	s.e.Store.Get("product", s.d.ProductID, &p)
	if p.Owner != "" || p.OwnerBackup != "" || p.OwnerGone == nil || p.OwnerGone.Name != "Bruno" || len(products) != 1 {
		t.Fatalf("%+v", p)
	}
}

// Without the coordination in 2 min the question goes with the reason of the stop only, and is
// updated (same tag, without sound) when the recommendation comes.
func TestQuestionWaitsForTheCoordinationTwoMinutesAtMost(t *testing.T) {
	s := questionFixture(t)
	set := core.DefaultSettings
	set.CoordinatorMode = core.CoordinatorShadow
	s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	s.e.Store.Put("agent", s.agent.ID, s.agent)
	coord := s.agent
	coord.ID, coord.Name, coord.Roles = "conta-coordenacao", "Conta C", []core.Stage{core.Coordination}
	s.e.Store.Put("agent", coord.ID, coord)
	var p core.Product
	s.e.Store.Get("product", s.d.ProductID, &p)
	p.StageTimeoutMinutes = 120
	s.e.Store.Put("product", p.ID, p)
	s.e.Runner = &coordRunner{fakeRunner: s.runner, answer: recommend(core.SitStageTimeout, core.CoordAction{Action: core.ActApplyLimits})}
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	q := s.question(t)
	if q.CoordinationID == "" || q.HoldUntil == "" || reached(q) != "Ana" {
		t.Fatalf("%+v", q)
	}
	// The panel has it at once; the push waits for the recommendation.
	if got := s.push.sent(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	s.at(3)
	got := s.push.sent()
	if len(got) != 1 || got[0].Body != "Tempo da etapa esgotado." || got[0].Silent || got[0].QuickAction != "" {
		t.Fatalf("%+v", got)
	}
	// The coordination answers: the question gets the recommendation, and the device an update
	// with the same tag, without sound, with the quick action of the class safe.
	tick(s.e)
	s.e.noticeWG.Wait()
	q = s.question(t)
	if q.Recommendation == "" || q.QuickAction != core.ActApplyLimits || q.Risk != core.RiskSafe || !q.Updated || q.HoldUntil != "" {
		t.Fatalf("%+v", q)
	}
	got = s.push.sent()
	if len(got) != 2 || !got[1].Silent || got[1].Tag != q.ID || !strings.Contains(got[1].Body, "Recomendação: aplicar os limites de tempo do cadastro") || got[1].QuickAction != core.ActApplyLimits || got[1].QuickLabel != "Aplicar limites" {
		t.Fatalf("%+v", got)
	}
	// The webhook still waits for its rung, now with the recommendation.
	if got := s.chat.messages(); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	s.at(30)
	if msgs := waitMessages(s.chat, 1); len(msgs) != 1 || !strings.Contains(msgs[0].text, "Recomendação do coordenador:") {
		t.Fatalf("%+v", msgs)
	}
}
