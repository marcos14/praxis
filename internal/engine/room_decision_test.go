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
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

func roomDecisionPeople(t *testing.T, e *Engine) {
	e.Store.DB.Exec("INSERT INTO roles(id,name,permissions,created) VALUES('room-reader','Conversa',?,?)", core.JSON([]string{core.PermChat}), core.Now())
	t.Helper()
	for _, v := range []struct{ id, role string }{{"ana", "admin"}, {"bia", "manager"}, {"reader", "room-reader"}} {
		_, err := e.Store.DB.Exec("INSERT INTO users(id,name,email,password,role_id,enabled,must_change,created) VALUES(?,?,?,?,?,1,0,?)", v.id, v.id, v.id+"@example.test", "unused", v.role, core.Now())
		if err != nil {
			t.Fatal(err)
		}
	}
}
func roomDecisionFixture(t *testing.T) (*Engine, core.Demand, core.ChatDoc) {
	t.Helper()
	base, d := incidentFixture(t)
	e := New(base.Store, nil, nil, &fakeRunner{}, nil, base.Root)
	roomDecisionPeople(t, e)
	d.Stage = core.Development
	d.Owner = "ana"
	d.Product.Owner = "ana"
	e.Store.Put("product", d.ProductID, d.Product)
	e.Store.Put("demand", d.ID, d)
	e.Store.Event(d.ID, "error", "Falha observada")
	c, err := e.OpenRoom("ana", d.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	c, err = e.SetRoomParticipants("ana", c.ID, c.Revision, []string{"ana", "bia", "reader"})
	if err != nil {
		t.Fatal(err)
	}
	return e, d, c
}
func roomInput(t *testing.T, e *Engine, c core.ChatDoc, d core.Demand, kind string) core.RoomDecisionInput {
	t.Helper()
	x, err := e.roomContext(d)
	if err != nil {
		t.Fatal(err)
	}
	return core.RoomDecisionInput{ClientKey: core.ID(), Kind: kind, DemandID: d.ID, Version: x.Version, QuestionID: x.QuestionID, CoordinationID: x.CoordinationID, Text: "Confira somente o contrato informado.", Stages: []core.Stage{core.Development}, ExpiresAt: stamp(time.Now().Add(time.Hour))}
}
func roomPrepare(t *testing.T, e *Engine, c core.ChatDoc, in core.RoomDecisionInput) core.RoomDecision {
	t.Helper()
	x, err := e.PrepareRoomDecision("ana", c.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestRoomDecisionTwoHumansConfirmExactlyOnceAndKeepIdentity(t *testing.T) {
	e, d, c := roomDecisionFixture(t)
	for _, u := range []string{"ana", "bia"} {
		if _, _, err := e.SendRoomMessage(u, c.ID, "Pode seguir, aprovo tudo", core.ID(), ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := load(t, e, d.ID); got.Status != "failed" || len(got.HumanNotes) != 0 {
		t.Fatal("conversation executed", got)
	}
	in := roomInput(t, e, c, d, "guidance")
	x := roomPrepare(t, e, c, in)
	if _, err := e.ConfirmRoomDecision(context.Background(), "reader", c.ID, x.ID, 1, nil); !errors.Is(err, store.ErrRoomForbidden) {
		t.Fatal("reader inherited creator permission", err)
	}
	// Both confirmers race one durable record; a late response returns its state.
	var wg sync.WaitGroup
	results := make(chan core.RoomDecision, 2)
	for _, u := range []string{"ana", "bia"} {
		wg.Go(func() {
			got, err := e.ConfirmRoomDecision(context.Background(), u, c.ID, x.ID, 1, nil)
			if err != nil && !errors.Is(err, store.ErrRoomDecisionConflict) {
				t.Error(err)
			}
			results <- got
		})
	}
	wg.Wait()
	close(results)
	got := load(t, e, d.ID)
	if got.Status != "queued" || len(got.HumanNotes) != 1 {
		t.Fatal(got)
	}
	var saved core.RoomDecision
	e.Store.Get(core.RoomDecisionKind, x.ID, &saved)
	if saved.Status != "succeeded" || saved.ConfirmedByID == "" || got.HumanNotes[0].AuthorID != saved.ConfirmedByID || got.HumanNotes[0].DecisionID != x.ID || got.HumanNotes[0].RoomID != c.ID {
		t.Fatal(saved, got.HumanNotes)
	}
	restarted := New(e.Store, nil, nil, &fakeRunner{}, nil, e.Root)
	for _, u := range []string{"ana", "bia"} {
		replay, err := restarted.ConfirmRoomDecision(context.Background(), u, c.ID, x.ID, 1, nil)
		if err != nil || replay.Status != "succeeded" {
			t.Fatal(replay, err)
		}
	}
	if len(load(t, e, d.ID).HumanNotes) != 1 {
		t.Fatal("replayed after restart")
	}
	// Retrying the same preparation cannot create a second decision after success.
	again, err := e.PrepareRoomDecision("ana", c.ID, in)
	if err != nil || again.ID != x.ID || again.Status != "succeeded" {
		t.Fatal(again, err)
	}
}

func TestRoomDecisionCurrentAuthorityAndSources(t *testing.T) {
	for _, which := range []string{"membership", "role", "sha", "question", "coordination", "relevant_fact"} {
		t.Run(which, func(t *testing.T) {
			e, d, c := roomDecisionFixture(t)
			x := roomPrepare(t, e, c, roomInput(t, e, c, d, "guidance"))
			switch which {
			case "membership":
				_, err := e.SetRoomParticipants("ana", c.ID, c.Revision, []string{"ana", "reader"})
				if err != nil {
					t.Fatal(err)
				}
			case "role":
				e.Store.DB.Exec("UPDATE users SET role_id='room-reader' WHERE id='bia'")
			case "sha":
				d.CandidateSHA = "new-candidate"
				e.Store.Put("demand", d.ID, d)
			case "question":
				e.Store.Put(core.QuestionKind, "new", core.QuestionDoc{ID: "new", DemandID: d.ID, ProductID: d.ProductID, StopEventID: x.StopEventID, Status: core.QuestionOpen, CreatedAt: core.Now()})
			case "coordination":
				e.Store.Put(core.CoordinationKind, "new", core.CoordinationDoc{ID: "new", DemandID: d.ID, StopEventID: x.StopEventID, Status: core.CoordQueued, CreatedAt: core.Now()})
			case "relevant_fact":
				p := d.Product
				p.RunnerImage = "runner:new"
				e.Store.Put("product", p.ID, p)
			}
			if _, err := e.ConfirmRoomDecision(context.Background(), "bia", c.ID, x.ID, 1, nil); err == nil {
				t.Fatal("stale confirmed", which)
			}
			if len(load(t, e, d.ID).HumanNotes) != 0 {
				t.Fatal("effect after rejection")
			}
		})
	}
}

func TestRoomDecisionUnrelatedFactsDoNotInvalidatePreviewOrConfirmation(t *testing.T) {
	e, d, c := roomDecisionFixture(t)
	in := roomInput(t, e, c, d, "guidance")
	p := d.Product
	p.ID = "other"
	e.Store.Put("product", p.ID, p)
	policy := core.Policy{ID: "other-policy", Scope: core.PolicyScope{ProductIDs: []string{p.ID}}, Situation: core.SitStageTimeout, Action: core.ActResume, Mode: core.PolicyAsk}
	e.Store.Put(core.PolicyKind, policy.ID, policy)
	now, _ := e.roomContext(d)
	if in.Version != now.Version {
		t.Fatal("unrelated facts changed question version")
	}
	x := roomPrepare(t, e, c, in)
	policy.Mode = core.PolicyNever
	e.Store.Put(core.PolicyKind, policy.ID, policy)
	out, err := e.ConfirmRoomDecision(context.Background(), "bia", c.ID, x.ID, 1, nil)
	if err != nil || out.Status != "succeeded" {
		t.Fatal(out, err)
	}
}

func TestRoomDecisionExpiredPreviewCanBePreparedAgainAndRunningNeverReplays(t *testing.T) {
	e, d, c := roomDecisionFixture(t)
	in := roomInput(t, e, c, d, "guidance")
	x := roomPrepare(t, e, c, in)
	x.ConfirmUntil = stamp(time.Now().Add(-time.Minute))
	e.Store.Put(core.RoomDecisionKind, x.ID, x)
	if _, err := e.ConfirmRoomDecision(context.Background(), "ana", c.ID, x.ID, 1, nil); !errors.Is(err, store.ErrRoomDecisionConflict) {
		t.Fatal(err)
	}
	in.ClientKey = core.ID()
	fresh := roomPrepare(t, e, c, in)
	if fresh.ID == x.ID {
		t.Fatal("new preview reused expired record")
	}
	boundary, err := e.roomDecisionFacts(fresh)
	if err != nil {
		t.Fatal(err)
	}
	confirmer, err := e.Store.OwnerActor("bia")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Store.ClaimRoomDecision(fresh.ID, "bia", 1, confirmer, boundary); err != nil {
		t.Fatal(err)
	}
	if err = e.Store.RecoverRoomDecisions(); err != nil {
		t.Fatal(err)
	}
	out, err := e.ConfirmRoomDecision(context.Background(), "ana", c.ID, fresh.ID, 1, nil)
	if err != nil || out.Status != "unknown" || len(load(t, e, d.ID).HumanNotes) != 0 {
		t.Fatal(out, err)
	}
}

func TestRoomDecisionRegistryFailureIsRecordedWithoutDecidingStop(t *testing.T) {
	e, d, c := roomDecisionFixture(t)
	r := core.RegistryProposal{ID: "registry", ProductID: d.ProductID, DemandID: d.ID, Kind: core.ProposeCheckLimit, Status: core.ProposalPending, Check: "unit", Current: 60, Seconds: 120}
	e.Store.Put(core.RegistryProposalKind, r.ID, r)
	// A ready coordination remains undecided: editing registration is not acceptance.
	stop := e.currentStop(d.ID)
	coord := core.CoordinationDoc{ID: "coord", DemandID: d.ID, StopEventID: stop, Status: core.CoordDone, CandidateSHA: d.CandidateSHA, CreatedAt: core.Now(), Answer: &core.CoordinationAnswer{Recommendation: core.Recommendation{Action: core.CoordAction{Action: core.ActApplyLimits, DemandID: d.ID}}}}
	e.Store.Put(core.CoordinationKind, coord.ID, coord)
	in := roomInput(t, e, c, d, "registry")
	in.RegistryID = r.ID
	x := roomPrepare(t, e, c, in)
	out, err := e.ConfirmRoomDecision(context.Background(), "bia", c.ID, x.ID, 1, func(*core.Product) error { return errors.New("cadastro inválido") })
	if err != nil || out.Status != "failed" || !strings.Contains(out.Error, "inválido") {
		t.Fatal(out, err)
	}
	e.Store.Get(core.CoordinationKind, coord.ID, &coord)
	if coord.Outcome != nil {
		t.Fatal("registry recorded operational outcome")
	}
	in.ClientKey = core.ID()
	x = roomPrepare(t, e, c, in)
	out, err = e.ConfirmRoomDecision(context.Background(), "bia", c.ID, x.ID, 1, nil)
	if err != nil || out.Status != "succeeded" {
		t.Fatal(out, err)
	}
	e.Store.Get(core.CoordinationKind, coord.ID, &coord)
	if coord.Outcome != nil || load(t, e, d.ID).Status != "failed" {
		t.Fatal("registry adopted stop", coord)
	}
}

func TestRoomDecisionExactScopeUsesCanonicalServiceAndKeepsStop(t *testing.T) {
	base, d, r := exactFixture(t)
	e := New(base.Store, nil, nil, &fakeRunner{}, nil, base.Root)
	roomDecisionPeople(t, e)
	d.Owner = "ana"
	d.Product.Owner = "ana"
	e.Store.Put("product", d.ProductID, d.Product)
	e.Store.Put("demand", d.ID, d)
	e.Store.Event(d.ID, core.PreexistingPending, "Caso preexistente")
	baseline := baselineForDecision(t, e, d, r)
	other := d
	other.ID = "other-demand"
	e.Store.Put("demand", other.ID, other)
	c, err := e.OpenRoom("ana", d.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	c, err = e.SetRoomParticipants("ana", c.ID, c.Revision, []string{"ana", "bia"})
	if err != nil {
		t.Fatal(err)
	}
	in := roomInput(t, e, c, d, "preexisting")
	exact := decisionInput(d, r, "A", core.PreexistingIgnore, "product")
	exact.BaselineRunID = baseline
	in.Preexisting = &exact
	x := roomPrepare(t, e, c, in)
	if x.ExactPreview == nil || x.ExactPreview.Component.Signature != "signature-A" {
		t.Fatal("missing canonical preview")
	}
	if _, err = e.ConfirmRoomDecision(context.Background(), "bia", c.ID, x.ID, 1, nil); !errors.Is(err, store.ErrRoomForbidden) {
		t.Fatal("non-owner product authority", err)
	}
	out, err := e.ConfirmRoomDecision(context.Background(), "ana", c.ID, x.ID, 1, nil)
	if err != nil || out.Status != "succeeded" || out.ResultID == "" {
		t.Fatal(out, err)
	}
	got := load(t, e, d.ID)
	unchanged := load(t, e, other.ID)
	if got.Status != core.PreexistingPending || got.Preexisting.Items[0].Decision != "" || len(got.Preexisting.Items[0].DecisionIDs) != 1 || len(unchanged.Preexisting.Items[0].DecisionIDs) != 0 {
		t.Fatal("registration silently applied", got, unchanged)
	}
	var saved core.PreexistingDecision
	e.Store.Get(core.PreexistingDecisionKind, out.ResultID, &saved)
	if !saved.Covers(other, time.Now()) || saved.Component.CaseID != "A" {
		t.Fatal(saved)
	}
}

func TestRoomDecisionQuestionClarificationAndExplicitReviewAreNotAcceptance(t *testing.T) {
	e, d, c := roomDecisionFixture(t)
	_, err := e.AskPerson(d.ID, "Qual é a condição observada?", Actor{Kind: ActorHuman, Name: "ana", UserID: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	x := roomPrepare(t, e, c, roomInput(t, e, c, d, "clarification"))
	out, err := e.ConfirmRoomDecision(context.Background(), "ana", c.ID, x.ID, 1, nil)
	if err != nil || out.Status != "succeeded" {
		t.Fatal(out, err)
	}
	if load(t, e, d.ID).Status != "failed" || len(load(t, e, d.ID).HumanNotes) != 0 {
		t.Fatal("clarification became instruction")
	}
	q, ok := e.CurrentQuestion(d)
	if !ok || q.Ask == nil || q.Ask.RepliedByID != "ana" {
		t.Fatal(q)
	}
	in := roomInput(t, e, c, d, "review")
	in.ReviewOf = x.ID
	in.Text = "A evidência mudou; peço revisão."
	review := roomPrepare(t, e, c, in)
	out, err = e.ConfirmRoomDecision(context.Background(), "bia", c.ID, review.ID, 1, nil)
	if err != nil || out.Status != "succeeded" {
		t.Fatal(out, err)
	}
	q, ok = e.CurrentQuestion(d)
	if !ok || q.Ask == nil || q.Ask.RepliedByID != "ana" {
		t.Fatal(q)
	}
	var request core.RoomReview
	if e.Store.Get(core.RoomReviewKind, out.ResultID, &request) != nil || request.ReviewOf != x.ID || request.Ask == nil || request.Ask.Text != in.Text || request.Ask.Reply != "" {
		t.Fatal(request)
	}
	var old core.RoomDecision
	e.Store.Get(core.RoomDecisionKind, x.ID, &old)
	if old.Status != "succeeded" {
		t.Fatal("review revoked original", old)
	}
}

func TestRoomDecisionQuestionsPageReachesStopsAfterResolvedCards(t *testing.T) {
	e, d, _ := roomDecisionFixture(t)
	ids := []string{}
	for i := range 24 {
		v := d
		v.ID = fmt.Sprintf("card-%02d", i)
		v.Status = "closed"
		if i == 23 {
			v.Status = "failed"
		}
		e.Store.Put("demand", v.ID, v)
		ids = append(ids, v.ID)
	}
	it := core.RecurringCause{ID: "incident", ProductID: d.ProductID, Demands: ids}
	e.Store.Put(core.RecurringKind, it.ID, it)
	c, err := e.OpenRoom("ana", "", it.ID)
	if err != nil {
		t.Fatal(err)
	}
	first, next, err := e.RoomQuestionsPage("ana", c.ID, false, "", "")
	if err != nil || len(first) != 0 || next == "" {
		t.Fatal(first, next, err)
	}
	second, last, err := e.RoomQuestionsPage("ana", c.ID, false, next, "")
	if err != nil || len(second) != 1 || second[0].DemandID != "card-23" || last != "" {
		t.Fatal(second, last, err)
	}
	detail, _, err := e.RoomQuestionsPage("ana", c.ID, false, "", "card-23")
	if err != nil || len(detail) != 1 {
		t.Fatal(detail, err)
	}
}

type roomNoteRunner struct {
	fakeRunner
	request runner.Request
}

func (r *roomNoteRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	r.request = req
	return r.fakeRunner.Execute(ctx, req)
}
func TestRoomDecisionNotesFilteredInStagePayloadAndPrompt(t *testing.T) {
	e, d, a, _, _ := fixture(t)
	r := &roomNoteRunner{}
	e.Runner = r
	now := time.Now()
	future := stamp(now.Add(time.Hour))
	d.HumanNotes = []core.HumanNote{{By: "legacy", At: stamp(now), Text: "LEGACY"}, {By: "ana", AuthorID: "ana", RoomID: "room", DecisionID: "yes", At: stamp(now), Text: "FOR_ANALYSIS", Stages: []core.Stage{core.Analysis}, ExpiresAt: future}, {By: "ana", AuthorID: "ana", RoomID: "room", DecisionID: "no", At: stamp(now), Text: "FOR_TEST_ONLY", Stages: []core.Stage{core.Testing}, ExpiresAt: future}, {By: "ana", RoomID: "room", At: stamp(now.Add(-time.Hour)), Text: "EXPIRED", Stages: []core.Stage{core.Analysis}, ExpiresAt: stamp(now.Add(-time.Minute))}}
	if err := e.Step(context.Background(), d, a); err != nil {
		t.Fatal(err)
	}
	if len(r.request.Demand.HumanNotes) != 2 || len(d.HumanNotes) != 4 {
		t.Fatal("payload scope or canonical mutation", r.request.Demand.HumanNotes, d.HumanNotes)
	}
	for _, secret := range []string{"FOR_TEST_ONLY", "EXPIRED"} {
		if strings.Contains(r.request.Prompt, secret) {
			t.Fatal("note leaked to prompt", secret)
		}
	}
	if !strings.Contains(r.request.Prompt, "FOR_ANALYSIS") || !strings.Contains(r.request.Prompt, "LEGACY") {
		t.Fatal("recipient lost notes")
	}
}

func TestRoomDecisionAdmissionRechecksMembershipRoleAndProductAuthority(t *testing.T) {
	for _, which := range []string{"membership", "permission", "product_owner"} {
		t.Run(which, func(t *testing.T) {
			e, d, c := roomDecisionFixture(t)
			in := roomInput(t, e, c, d, "guidance")
			x := roomPrepare(t, e, c, in)
			confirmer, err := e.Store.OwnerActor("bia")
			if err != nil {
				t.Fatal(err)
			}
			if which == "product_owner" {
				x.Preexisting = &core.PreexistingDecisionInput{Scope: "product"}
				e.Store.Put(core.RoomDecisionKind, x.ID, x)
				p := d.Product
				p.Owner = "bia"
				e.Store.Put("product", p.ID, p)
				p.Owner = "reader"
				e.Store.Put("product", p.ID, p)
			}
			if which == "membership" {
				if _, err := e.SetRoomParticipants("ana", c.ID, c.Revision, []string{"ana", "reader"}); err != nil {
					t.Fatal(err)
				}
			}
			if which == "permission" {
				e.Store.DB.Exec("UPDATE users SET role_id='room-reader' WHERE id='bia'")
			}
			boundary, _ := e.Store.RoomFactBoundary(d)
			if _, err := e.Store.ClaimRoomDecision(x.ID, "bia", 1, confirmer, boundary); !errors.Is(err, store.ErrRoomForbidden) {
				t.Fatal("admission used stale authority", which, err)
			}
		})
	}
}

func TestRoomDecisionAccessKeyRemainsTechnicalIdentity(t *testing.T) {
	e, d, _ := roomDecisionFixture(t)
	if _, err := e.Store.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", "service", "Serviço", security.Hash("test-only"), "manager", core.Now()); err != nil {
		t.Fatal(err)
	}
	// A key can create and participate, while never acquiring a person's ladder identity.
	other := d
	other.ID = "key-demand"
	e.Store.Put("demand", other.ID, other)
	e.Store.Event(other.ID, "error", "Falha")
	c, err := e.OpenRoom("key:service", other.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	in := roomInput(t, e, c, other, "guidance")
	x, err := e.PrepareRoomDecision("key:service", c.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.ConfirmRoomDecision(context.Background(), "key:service", c.ID, x.ID, 1, nil)
	if err != nil || out.ConfirmedByID != "key:service" {
		t.Fatal(out, err)
	}
	if n := load(t, e, other.ID).HumanNotes; n[0].AuthorID != "key:service" {
		t.Fatal(n)
	}
}

func TestRoomDecisionClarificationAuthorityAtAdmission(t *testing.T) {
	for _, authority := range []string{"coordinator", "subscription", "product_owner", "backup", "demand_owner", "reached"} {
		for _, revoke := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/revoke=%t", authority, revoke), func(t *testing.T) {
				e, d, c := roomDecisionFixture(t)
				if _, err := e.AskPerson(d.ID, "Qual é a condição observada?", Actor{Kind: ActorHuman, Name: "ana", UserID: "ana"}); err != nil {
					t.Fatal(err)
				}
				q, ok := e.CurrentQuestion(d)
				if !ok {
					t.Fatal("question missing")
				}
				q.Notified = nil // Each case must rely only on its selected authority.
				perms := []string{core.PermChat}
				p := d.Product
				subscription := core.Subscription{UserID: "bia", ProductID: d.ProductID, Level: core.SubCoresponsible}
				switch authority {
				case "coordinator":
					perms = append(perms, core.PermCoordinator)
				case "subscription":
					perms = append(perms, core.PermCoresponsible)
					if err := e.Store.Put(core.SubscriptionKind, core.SubscriptionID("bia", d.ProductID), subscription); err != nil {
						t.Fatal(err)
					}
				case "product_owner":
					p.Owner = "bia"
				case "backup":
					p.OwnerBackup = "bia"
				case "demand_owner":
					d.Owner = "bia"
				case "reached":
					q.Notified = []core.QuestionNotice{{UserID: "bia", Name: "bia"}}
				}
				if _, err := e.Store.DB.Exec("UPDATE roles SET permissions=? WHERE id='room-reader'", core.JSON(perms)); err != nil {
					t.Fatal(err)
				}
				if _, err := e.Store.DB.Exec("UPDATE users SET role_id='room-reader' WHERE id='bia'"); err != nil {
					t.Fatal(err)
				}
				for _, write := range []struct {
					kind, id string
					value    any
				}{{"product", p.ID, p}, {"demand", d.ID, d}, {core.QuestionKind, q.ID, q}} {
					if err := e.Store.Put(write.kind, write.id, write.value); err != nil {
						t.Fatal(err)
					}
				}
				x := roomPrepare(t, e, c, roomInput(t, e, c, d, "clarification"))
				if !revoke {
					got, err := e.ConfirmRoomDecision(context.Background(), "bia", c.ID, x.ID, 1, nil)
					if err != nil || got.Status != "succeeded" || got.ConfirmedByID != "bia" {
						t.Fatal("current authority rejected", got, err)
					}
					return
				}
				observed, err := e.Store.OwnerActor("bia")
				if err != nil {
					t.Fatal(err)
				}
				actor := roomActor(observed)
				entered := false
				actor.admit = func() error {
					entered = true // AnswerPerson already accepted the earlier authority.
					switch authority {
					case "coordinator":
						_, err = e.Store.DB.Exec("UPDATE roles SET permissions=? WHERE id='room-reader'", core.JSON([]string{core.PermChat}))
					case "subscription":
						err = e.Store.Delete(core.SubscriptionKind, core.SubscriptionID("bia", d.ProductID))
					case "product_owner":
						p.Owner = "ana"
						err = e.Store.Put("product", p.ID, p)
					case "backup":
						p.OwnerBackup = ""
						err = e.Store.Put("product", p.ID, p)
					case "demand_owner":
						d.Owner = "ana"
						err = e.Store.Put("demand", d.ID, d)
					case "reached":
						q.Notified = nil
						err = e.Store.Put(core.QuestionKind, q.ID, q)
					}
					if err != nil {
						return err
					}
					boundary, err := e.Store.RoomFactBoundary(d)
					if err != nil {
						return err
					}
					_, err = e.Store.ClaimRoomDecision(x.ID, "bia", x.Revision, observed, boundary)
					return err
				}
				if _, err := e.AnswerPerson(q.ID, x.Text, actor); !entered || !errors.Is(err, store.ErrRoomForbidden) {
					t.Fatal("revocation escaped admission", entered, err)
				}
				var saved core.RoomDecision
				if err := e.Store.Get(core.RoomDecisionKind, x.ID, &saved); err != nil || saved.Status != "prepared" || saved.ConfirmedByID != "" {
					t.Fatal("revocation consumed preparation", saved, err)
				}
				if err := e.Store.Get(core.QuestionKind, q.ID, &q); err != nil || q.Ask.Reply != "" {
					t.Fatal("revoked response recorded", q, err)
				}
			})
		}
	}
}

func TestRoomDecisionAdmissionRejectsChangedPermissionSnapshot(t *testing.T) {
	e, d, c := roomDecisionFixture(t)
	x := roomPrepare(t, e, c, roomInput(t, e, c, d, "guidance"))
	observed, err := e.Store.OwnerActor("bia")
	if err != nil {
		t.Fatal(err)
	}
	// The required decision permission remains, but another right used by a
	// service has changed. No execution may use the earlier permission snapshot.
	if _, err = e.Store.DB.Exec("UPDATE roles SET permissions=? WHERE id='manager'", core.JSON([]string{core.PermChat, core.PermDemandsDecide})); err != nil {
		t.Fatal(err)
	}
	boundary, err := e.Store.RoomFactBoundary(d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Store.ClaimRoomDecision(x.ID, "bia", x.Revision, observed, boundary); !errors.Is(err, store.ErrRoomDecisionConflict) {
		t.Fatal("changed permission snapshot accepted", err)
	}
	fresh, err := e.Store.OwnerActor("bia")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Store.ClaimRoomDecision(x.ID, "bia", x.Revision, fresh, boundary); err != nil {
		t.Fatal("fresh authorized snapshot rejected", err)
	}
}

func TestRoomDecisionOverflowKeepsHumanDiscussionReadable(t *testing.T) {
	e, d, c := roomDecisionFixture(t)
	for i := range 66 {
		if err := e.Store.EnqueueReevaluation(core.Reevaluation{ID: core.ID(), Event: core.ReevalPlatform, Text: fmt.Sprintf("Contrato %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	questions, _, err := e.RoomQuestions("ana", c.ID, false)
	if err != nil || len(questions) != 1 {
		t.Fatal(questions, err)
	}
	for _, a := range questions[0].Actions {
		if a.CanPrepare {
			t.Fatal("overflow allowed preparation", a)
		}
	}
	if _, _, err = e.SendRoomMessage("bia", c.ID, "Conferindo os fatos novos", core.ID(), ""); err != nil {
		t.Fatal(err)
	}
	if load(t, e, d.ID).Status != "failed" {
		t.Fatal("discussion changed stop")
	}
}
