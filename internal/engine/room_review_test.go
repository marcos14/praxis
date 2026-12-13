package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func roomReviewFixture(t *testing.T) (*Engine, core.Demand, core.ChatDoc, core.RoomDecision) {
	t.Helper()
	e, d, c := roomDecisionFixture(t)
	x := core.RoomDecision{ID: "original", RoomID: c.ID, DemandID: d.ID, Kind: "recommendation", Status: "succeeded", Revision: 3, Effect: "Aplicar limite", Scope: "Somente esta demanda", ConfirmedBy: "ana", ConfirmedByID: "ana", ConfirmedAt: core.Now(), Result: "Demanda retomada"}
	if err := e.Store.Put(core.RoomDecisionKind, x.ID, x); err != nil {
		t.Fatal(err)
	}
	return e, d, c, x
}

func roomReviewInput(d core.Demand, x core.RoomDecision) core.RoomDecisionInput {
	return core.RoomDecisionInput{Kind: "review", DemandID: d.ID, ReviewOf: x.ID, ClientKey: core.ID(), Text: "A evidência exige conferir a decisão anterior."}
}

func requestReview(t *testing.T, e *Engine, d core.Demand, c core.ChatDoc, x core.RoomDecision) core.RoomReview {
	t.Helper()
	p := roomPrepare(t, e, c, roomReviewInput(d, x))
	result, err := e.ConfirmRoomDecision(context.Background(), "ana", c.ID, p.ID, p.Revision, nil)
	if err != nil || result.Status != "succeeded" {
		t.Fatal(result, err)
	}
	var review core.RoomReview
	if err := e.Store.Get(core.RoomReviewKind, result.ResultID, &review); err != nil {
		t.Fatal(err)
	}
	return review
}

func TestRoomReviewEveryDemandStateAndTransientChanges(t *testing.T) {
	for _, status := range []string{"queued", "waiting_agent", "running", "paused", "failed", "pr_open", core.Closed, core.GivenUp, "cancelled"} {
		t.Run(status, func(t *testing.T) {
			e, d, c, source := roomReviewFixture(t)
			// The source version is immutable; the demand may move after preparation.
			prepared := roomPrepare(t, e, c, roomReviewInput(d, source))
			d.Status = status
			d.Error = "estado atual"
			e.Store.Put("demand", d.ID, d)
			before := core.JSON(d)
			result, err := e.ConfirmRoomDecision(context.Background(), "bia", c.ID, prepared.ID, 1, nil)
			if err != nil || result.Status != "succeeded" || result.ResultID == "" {
				t.Fatal(result, err)
			}
			var review core.RoomReview
			e.Store.Get(core.RoomReviewKind, result.ResultID, &review)
			if review.CreatedByID != "ana" || review.ReviewOf != source.ID || review.Ask.Text != prepared.Text {
				t.Fatal(review)
			}
			// A long wait and the notice ladder are not an acceptance or a timeout.
			e.roomReviewTick(time.Now().Add(365 * 24 * time.Hour))
			e.Store.Get(core.RoomReviewKind, review.ID, &review)
			if review.Status != core.QuestionOpen {
				t.Fatal(review.Status)
			}
			if _, err := e.ReplyRoomReview("ana", c.ID, review.ID, "reply_state", "Conferido; qualquer mudança precisa de decisão própria."); err != nil {
				t.Fatal(err)
			}
			if got := load(t, e, d.ID); core.JSON(got) != before {
				t.Fatal("review mutated demand", got)
			}
			qs, _ := e.Store.Questions(d.ID)
			if len(qs) != 0 {
				t.Fatal("review became stop question", qs)
			}
			for _, kind := range []string{core.CoordinationKind, core.LedgerKind} {
				var count int
				e.Store.DB.QueryRow("SELECT count(*) FROM documents WHERE kind=?", kind).Scan(&count)
				if count != 0 {
					t.Fatalf("review created %s: %d", kind, count)
				}
			}
		})
	}
}

func TestRoomReviewKeepsStopQuestionAndSurvivesNewStop(t *testing.T) {
	e, d, c, source := roomReviewFixture(t)
	stop := e.currentStop(d.ID)
	if !e.ask(d, "error", "", "", stop) {
		t.Fatal("question")
	}
	q, ok := e.CurrentQuestion(d)
	if !ok {
		t.Fatal("missing stop")
	}
	review := requestReview(t, e, d, c, source)
	if got, ok := e.CurrentQuestion(d); !ok || core.JSON(got) != core.JSON(q) {
		t.Fatal("review replaced current question", got)
	}
	// The next stop supersedes only the previous stop question.
	e.Store.Event(d.ID, "error", "Outra causa")
	stop = e.currentStop(d.ID)
	if !e.ask(d, "error", "", "", stop) {
		t.Fatal("next question")
	}
	newQuestion, ok := e.CurrentQuestion(d)
	if !ok || newQuestion.ID == q.ID {
		t.Fatal(newQuestion)
	}
	e.Store.Get(core.RoomReviewKind, review.ID, &review)
	if review.Status != core.QuestionOpen {
		t.Fatal("new stop consumed review", review)
	}
	// Operational answering/coordinating cannot find the independent review.
	if _, err := e.AnswerPerson(review.ID, "não pode", Actor{UserID: "ana", Permissions: core.AllPermissions()}); !errors.Is(err, ErrNoQuestion) {
		t.Fatal(err)
	}
	e.answered(review.ID, Actor{Name: "ana"}, core.CoordAction{Action: core.ActResume})
	e.questionCoordinated(core.CoordinationDoc{DemandID: d.ID, StopEventID: stop}, "")
	if _, err := e.ReplyRoomReview("ana", c.ID, review.ID, "reply_newstop", "A nova parada permanece independente."); err != nil {
		t.Fatal(err)
	}
	if got, ok := e.CurrentQuestion(d); !ok || got.ID != newQuestion.ID || got.Status != core.QuestionOpen {
		t.Fatal(got)
	}
}

func TestRoomReviewConcurrentConfirmReplyAndRestartAreIdempotent(t *testing.T) {
	e, d, c, source := roomReviewFixture(t)
	var beforeMessages int
	e.Store.DB.QueryRow("SELECT count(*) FROM documents WHERE kind=? AND json_extract(body,'$.chat_id')=? AND json_extract(body,'$.role')=?", core.ChatMessageKind, c.ID, core.ChatSystem).Scan(&beforeMessages)
	in := roomReviewInput(d, source)
	p := roomPrepare(t, e, c, in)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			owner := "ana"
			if i%2 == 1 {
				owner = "bia"
			}
			out, err := e.ConfirmRoomDecision(context.Background(), owner, c.ID, p.ID, 1, nil)
			if err != nil || out.Status != "succeeded" {
				t.Error(out, err)
			}
		})
	}
	wg.Wait()
	list, _, err := e.Store.RoomReviews(c.ID, "", 20)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	r := list[0]
	// Give Bia a current responsible role without coordinator authority.
	product := d.Product
	product.OwnerBackup = "bia"
	e.Store.Put("product", d.ProductID, product)
	for _, owner := range []string{"ana", "bia"} {
		wg.Go(func() {
			_, err := e.ReplyRoomReview(owner, c.ID, r.ID, "reply_"+owner, "Resposta de "+owner)
			if err != nil && !errors.Is(err, store.ErrRoomReviewAnswered) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	e.Store.Get(core.RoomReviewKind, r.ID, &r)
	if r.Status != core.QuestionAnswered || r.AnsweredByID == "" {
		t.Fatal(r)
	}
	restarted := New(e.Store, nil, nil, &fakeRunner{}, nil, e.Root)
	if err := restarted.Store.RecoverRoomDecisions(); err != nil {
		t.Fatal(err)
	}
	prepared, err := restarted.PrepareRoomDecision("ana", c.ID, in)
	if err != nil || prepared.ResultID != r.ID || prepared.Status != "succeeded" {
		t.Fatal(prepared, err)
	}
	if out, err := restarted.ConfirmRoomDecision(context.Background(), "ana", c.ID, p.ID, 1, nil); err != nil || out.ResultID != r.ID {
		t.Fatal(out, err)
	}
	if _, err := restarted.ReplyRoomReview(r.AnsweredByID, c.ID, r.ID, r.ReplyKey, r.Ask.Reply); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.ReplyRoomReview(r.AnsweredByID, c.ID, r.ID, r.ReplyKey, "troca indevida"); !errors.Is(err, store.ErrRoomKeyConflict) {
		t.Fatal(err)
	}
	var messages int
	e.Store.DB.QueryRow("SELECT count(*) FROM documents WHERE kind=? AND json_extract(body,'$.chat_id')=? AND json_extract(body,'$.role')=?", core.ChatMessageKind, c.ID, core.ChatSystem).Scan(&messages)
	if messages != beforeMessages+2 {
		t.Fatal("duplicate request/reply", messages)
	}
	if core.JSON(load(t, e, d.ID)) != core.JSON(d) {
		t.Fatal("changed demand")
	}
}

func TestRoomReviewCurrentAuthorityMembershipAndPermission(t *testing.T) {
	for _, change := range []string{"responsibility", "membership", "permission", "disabled", "password"} {
		t.Run(change, func(t *testing.T) {
			e, d, c, source := roomReviewFixture(t)
			// Ordinary operator: membership or historical delivery is insufficient.
			e.Store.DB.Exec("INSERT INTO roles(id,name,permissions,created) VALUES('review-operator','Revisor',?,?)", core.JSON([]string{core.PermChat, core.PermDemandsOperate}), core.Now())
			e.Store.DB.Exec("UPDATE users SET role_id='review-operator' WHERE id='bia'")
			d.Product.OwnerBackup = "bia"
			e.Store.Put("product", d.ProductID, d.Product)
			r := requestReview(t, e, d, c, source)
			r.Notified = append(r.Notified, core.QuestionNotice{UserID: "bia", Name: "bia"})
			e.Store.Put(core.RoomReviewKind, r.ID, r)
			switch change {
			case "responsibility":
				d.Product.OwnerBackup = ""
				e.Store.Put("product", d.ProductID, d.Product)
			case "membership":
				_, err := e.SetRoomParticipants("ana", c.ID, c.Revision, []string{"ana", "reader"})
				if err != nil {
					t.Fatal(err)
				}
			case "permission":
				e.Store.DB.Exec("UPDATE roles SET permissions=? WHERE id='review-operator'", core.JSON([]string{core.PermChat}))
			case "disabled":
				e.Store.DB.Exec("UPDATE users SET enabled=0 WHERE id='bia'")
			case "password":
				e.Store.DB.Exec("UPDATE users SET must_change=1 WHERE id='bia'")
			}
			// Call the transaction directly to establish authorization is inside it.
			if _, err := e.Store.ReplyRoomReview(c.ID, r.ID, "bia", "reply_denied", "Aprovo"); !errors.Is(err, store.ErrRoomForbidden) {
				t.Fatal(err)
			}
			if v := e.RoomReviewView("bia", r, false); v.CanRespond {
				t.Fatal(v)
			}
			e.Store.Get(core.RoomReviewKind, r.ID, &r)
			if r.Status != core.QuestionOpen || r.Ask.Reply != "" {
				t.Fatal(r)
			}
		})
	}
}

func TestRoomReviewLegacyPreparedAndExpiredPreviewCannotRun(t *testing.T) {
	for _, legacy := range []bool{true, false} {
		t.Run(fmt.Sprint(legacy), func(t *testing.T) {
			e, d, c, source := roomReviewFixture(t)
			p := roomPrepare(t, e, c, roomReviewInput(d, source))
			if legacy {
				p.ReviewVersion = ""
			} else {
				p.ConfirmUntil = stamp(time.Now().Add(-time.Minute))
			}
			e.Store.Put(core.RoomDecisionKind, p.ID, p)
			if ok, _ := e.RoomDecisionCanConfirm("ana", p); ok {
				t.Fatal("invalid preview available")
			}
			if _, err := e.ConfirmRoomDecision(context.Background(), "ana", c.ID, p.ID, 1, nil); !errors.Is(err, store.ErrRoomDecisionConflict) {
				t.Fatal(err)
			}
			qs, _ := e.Store.Questions(d.ID)
			reviews, _, _ := e.Store.RoomReviews(c.ID, "", 20)
			if len(qs) != 0 || len(reviews) != 0 {
				t.Fatal(qs, reviews)
			}
		})
	}
}

func TestRoomReviewInboxPagesAndLadderContinuePastFirstBatch(t *testing.T) {
	e, d, c, source := roomReviewFixture(t)
	for i := range 70 {
		r := core.RoomReview{QuestionDoc: core.QuestionDoc{ID: fmt.Sprintf("review-%03d", i), RoomID: c.ID, DemandID: d.ID, ProductID: d.ProductID, Status: core.QuestionOpen, CreatedAt: core.Now(), Situation: core.SitOther, Group: core.LadderShort, Ladder: []core.QuestionRung{{Role: core.RungOwner, Channel: core.ChannelPanel, Due: stamp(time.Now().Add(-time.Minute))}}}, ReviewOf: source.ID}
		e.Store.Put(core.RoomReviewKind, r.ID, r)
	}
	e.roomReviewTick(time.Now())
	if e.roomReviewCursor == "" {
		t.Fatal("no continuation")
	}
	e.roomReviewTick(time.Now())
	if e.roomReviewCursor != "" {
		t.Fatal("cursor did not wrap")
	}
	list, _ := e.Store.OpenRoomReviews()
	for _, r := range list {
		if r.Step != 1 {
			t.Fatal(r.ID, r.Step)
		}
	}
	count, before := 0, ""
	for {
		page, more, err := e.Store.RoomReviewInbox("ana", before)
		if err != nil || len(page) > 20 {
			t.Fatal(page, err)
		}
		count += len(page)
		if !more {
			break
		}
		before = page[len(page)-1].ID
	}
	if count != 70 {
		t.Fatal(count)
	}
	if _, err := e.SetRoomParticipants("ana", c.ID, c.Revision, []string{"bia"}); err != nil {
		t.Fatal(err)
	}
	if list, _, err := e.Store.RoomReviewInbox("ana", ""); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestRoomReviewPushKeepsPrivateTextInRoom(t *testing.T) {
	e, d, c, source := roomReviewFixture(t)
	r := requestReview(t, e, d, c, source)
	r.Ask.Text = "private-review-material"
	r.Ask.Reply = "private-response-material"
	m := pushMessage(r.QuestionDoc, d, d.Product, "ana", false, "")
	if m.URL != "/#/rooms/"+c.ID || m.QuickAction != "" || strings.Contains(m.Body, "private-") {
		t.Fatal(m)
	}
	closed := pushMessage(r.QuestionDoc, d, d.Product, "ana", false, "A revisão foi respondida.")
	if strings.Contains(closed.Body, "private-") || closed.URL != m.URL {
		t.Fatal(closed)
	}
}

func TestRoomReviewActiveRunAndLateDeliveryDoNotConsumeAnswer(t *testing.T) {
	e, d, c, source := roomReviewFixture(t)
	r := requestReview(t, e, d, c, source)
	d.Status = "running"
	e.Store.Put("demand", d.ID, d)
	e.active[d.ID] = active{}
	r.Ladder = []core.QuestionRung{{Role: core.RungOwner, Channel: core.ChannelPanel, Due: stamp(time.Now().Add(-time.Minute))}}
	r.Notified = nil
	e.Store.Put(core.RoomReviewKind, r.ID, r)
	e.questionTick()
	e.Store.Get(core.RoomReviewKind, r.ID, &r)
	if r.Step != 1 || r.Status != core.QuestionOpen || len(r.Notified) == 0 {
		t.Fatal("active run blocked review ladder", r)
	}
	answered, err := e.ReplyRoomReview("ana", c.ID, r.ID, "late_delivery", "A resposta permanece após o retorno do envio.")
	if err != nil {
		t.Fatal(err)
	}
	e.PushDelivered(r.ID, "ana", 2)
	e.Store.Get(core.RoomReviewKind, r.ID, &r)
	if r.Status != core.QuestionAnswered || r.Ask.Reply != answered.Ask.Reply || r.Notified[0].Devices != 2 {
		t.Fatal(r)
	}
}

func TestRoomReviewFallbackLadderDoesNotDependOnDemandStop(t *testing.T) {
	e, d, _, _ := roomReviewFixture(t)
	d.Owner = ""
	p := d.Product
	p.Owner = ""
	p.OwnerBackup = "bia"
	e.Store.Put("product", p.ID, p)
	d.Status = core.AwaitingApproval
	stopped := e.reviewQuestion(d, "room")
	d.Status = "queued"
	queued := e.reviewQuestion(d, "room")
	if stopped.Group != core.LadderShort || queued.Group != core.LadderShort || len(stopped.Ladder) != len(queued.Ladder) || stopped.Ladder[0].Role != core.RungBackup {
		t.Fatal(stopped, queued)
	}
}

func TestRoomReviewWebhookRespectsFilterAndDoesNotSendPrivateText(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			e, d, c, source := roomReviewFixture(t)
			chat := newChat(t)
			e.NotifyDefault, e.NotifyClient, e.PublicURL = testHook, chat.client(), "https://praxis.example.test"
			p := d.Product
			p.NotifyStates = []string{"error"}
			if enabled {
				p.NotifyStates = []string{core.NoticeRoomReview}
			}
			e.Store.Put("product", p.ID, p)
			r := requestReview(t, e, d, c, source)
			r.Ask.Text = "private-review-material"
			r.Ask.Reply = "private-response-material"
			r.Ladder = []core.QuestionRung{{Role: core.RungWebhook, Due: stamp(time.Now().Add(-time.Minute))}}
			e.Store.Put(core.RoomReviewKind, r.ID, r)
			e.roomReviewTick(time.Now())
			e.noticeWG.Wait()
			messages := chat.messages()
			if len(messages) != map[bool]int{true: 1, false: 0}[enabled] {
				t.Fatal(messages)
			}
			if enabled && (!strings.Contains(messages[0].text, core.NoticeNames[core.NoticeRoomReview]) || !strings.Contains(messages[0].text, "/#/rooms/"+c.ID) || strings.Contains(messages[0].text, "private-")) {
				t.Fatal(messages)
			}
			e.roomReviewTick(time.Now().Add(time.Hour))
			e.noticeWG.Wait()
			if len(chat.messages()) != len(messages) {
				t.Fatal("repeated webhook rung")
			}
		})
	}
}

func TestRoomReviewMorningReachesPendingInbox(t *testing.T) {
	e, d, c, source := roomReviewFixture(t)
	r := requestReview(t, e, d, c, source)
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	oldClock := questionClock
	questionClock = func() time.Time { return now }
	t.Cleanup(func() { questionClock = oldClock })
	r.CreatedAt = stamp(now.Add(-24 * time.Hour))
	r.Notified = []core.QuestionNotice{{UserID: "ana", Name: "ana", Channel: core.ChannelPush, Skipped: "fora do horário"}}
	e.Store.Put(core.RoomReviewKind, r.ID, r)
	push := &fakePusher{}
	e.Push = push
	e.morningTick()
	e.noticeWG.Wait()
	msgs := push.sent()
	if len(msgs) != 1 || msgs[0].URL != "/#/sua-vez" || !strings.Contains(msgs[0].Body, "revisões") {
		t.Fatal(msgs)
	}
}
