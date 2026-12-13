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

type roomDecisionAPI struct {
	ts                           *httptest.Server
	s                            *store.Store
	e                            *engine.Engine
	ana, bia, caio               *http.Cookie
	d                            core.Demand
	room, coordination, question string
}

func newRoomDecisionAPI(t *testing.T, configure func(*core.Demand, *core.QuestionDoc)) *roomDecisionAPI {
	t.Helper()
	ts, s, server := chatFixture(t)
	f := &roomDecisionAPI{ts: ts, s: s, e: server.Engine}
	f.ana, f.bia, f.caio = roomUser(t, s, "ana", "admin"), roomUser(t, s, "bia", "admin"), roomUser(t, s, "caio", "conversa")
	p := core.Product{ID: "p", Name: "Produto", Owner: "ana", OwnerBackup: "bia", RepoURL: "https://git.example.test/product.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/product", Enabled: true, MaxIterations: 3, MaxConcurrent: 1, StageTimeoutMinutes: 10, Checks: []core.Check{{Name: "unit", Kind: "unit", Command: "go test ./...", TimeoutSeconds: 120}}}
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	f.d = core.Demand{ID: "d", ProductID: p.ID, Product: p, Owner: "ana", Title: "Pedido original", Description: "Conteúdo imutável", Kind: core.Bug, Status: "failed", Stage: core.Development, Error: "limite de tempo da etapa", CandidateSHA: strings.Repeat("a", 40), Iteration: 1, CreatedAt: core.Now(), UpdatedAt: core.Now()}
	f.d.Product.StageTimeoutMinutes = 5
	q := core.QuestionDoc{ID: "q", DemandID: f.d.ID, ProductID: p.ID, Status: core.QuestionOpen, CreatedAt: core.Now(), Summary: "Conferir a parada", Group: core.LadderShort}
	if configure != nil {
		configure(&f.d, &q)
	}
	if err := s.Put("demand", f.d.ID, f.d); err != nil {
		t.Fatal(err)
	}
	if err := s.Event(f.d.ID, "error", f.d.Error); err != nil {
		t.Fatal(err)
	}
	stop, err := s.LastEventID(f.d.ID)
	if err != nil {
		t.Fatal(err)
	}
	sit := core.Classify(f.d, "", nil)
	c := core.CoordinationDoc{ID: "c", DemandID: f.d.ID, Status: core.CoordDone, StopEventID: stop, StopKind: "error", Situation: sit, CandidateSHA: f.d.CandidateSHA, CreatedAt: core.Now(), Text: "Aplicar o limite atual do cadastro", Answer: &core.CoordinationAnswer{Situation: sit, Diagnosis: "Limite congelado menor que o cadastrado.", History: "Primeira parada.", RootCause: core.RootCause{Kind: "platform_limit", Evidence: []string{"Limite congelado: 5 minutos; cadastro: 10 minutos."}}, Recommendation: core.Recommendation{Action: core.CoordAction{Action: core.ActApplyLimits, DemandID: f.d.ID}, Expected: "Retomar com dez minutos."}, Confidence: "high"}}
	q.CoordinationID, q.StopEventID, q.StopKind, q.Situation = c.ID, stop, "error", sit
	for _, doc := range []struct {
		kind, id string
		v        any
	}{{core.CoordinationKind, c.ID, c}, {core.QuestionKind, q.ID, q}} {
		if err := s.Put(doc.kind, doc.id, doc.v); err != nil {
			t.Fatal(err)
		}
	}
	f.coordination, f.question = c.ID, q.ID
	code, body := call(t, ts, "POST", "/rooms", "", f.ana, `{"demand_id":"d"}`)
	var room roomView
	if err := json.Unmarshal([]byte(body), &room); err != nil || code != 201 {
		t.Fatal(code, err, body)
	}
	if _, err := f.e.SetRoomParticipants("ana", room.ID, room.Revision, []string{"ana", "bia", "caio"}); err != nil {
		t.Fatal(err)
	}
	f.room = room.ID
	return f
}

func (f *roomDecisionAPI) input(t *testing.T, kind string) core.RoomDecisionInput {
	t.Helper()
	code, body := call(t, f.ts, "GET", "/rooms/"+f.room+"/questions/"+f.d.ID, "", f.ana, "")
	var detail roomQuestionDetail
	if err := json.Unmarshal([]byte(body), &detail); err != nil || code != 200 {
		t.Fatal(code, err, body)
	}
	return core.RoomDecisionInput{Kind: kind, DemandID: f.d.ID, QuestionID: detail.QuestionID, CoordinationID: detail.CoordinationID, Version: detail.Version, ClientKey: "request_" + core.ID()}
}

func (f *roomDecisionAPI) prepare(t *testing.T, in core.RoomDecisionInput) roomDecisionView {
	t.Helper()
	code, body := call(t, f.ts, "POST", "/rooms/"+f.room+"/decisions", "", f.ana, core.JSON(in))
	var out roomDecisionView
	if err := json.Unmarshal([]byte(body), &out); err != nil || code != 201 || out.ID == "" || out.Status != "prepared" {
		t.Fatal(code, err, body)
	}
	for _, hidden := range []string{"fact_boundary", "demand_version", "question_version", "registry_version", "input_digest", "client_key"} {
		if strings.Contains(body, `"`+hidden+`"`) {
			t.Fatal("private admission data in response", hidden, body)
		}
	}
	return out
}

func (f *roomDecisionAPI) confirm(t *testing.T, x roomDecisionView, cookie *http.Cookie) (int, string, roomDecisionView) {
	t.Helper()
	code, body := call(t, f.ts, "POST", "/rooms/"+f.room+"/decisions/"+x.ID+"/confirm", "", cookie, core.JSON(map[string]int{"revision": x.Revision}))
	var out roomDecisionView
	json.Unmarshal([]byte(body), &out)
	return code, body, out
}

func TestRoomDecisionAPIRecommendationUsesConfirmerAndRunsOnce(t *testing.T) {
	f := newRoomDecisionAPI(t, nil)
	in := f.input(t, "recommendation")
	if code, body := call(t, f.ts, "POST", "/rooms/"+f.room+"/decisions", "", f.caio, core.JSON(in)); code != 403 {
		t.Fatal("discussion inherited action permission", code, body)
	}
	x := f.prepare(t, in)
	if y := f.prepare(t, in); y.ID != x.ID {
		t.Fatal("prepare retry duplicated", x.ID, y.ID)
	}
	var before core.Demand
	f.s.Get("demand", f.d.ID, &before)
	if before.Status != "failed" || before.Product.StageTimeoutMinutes != 5 {
		t.Fatal("prepare executed", before)
	}
	if code, body, _ := f.confirm(t, x, f.caio); code != 403 {
		t.Fatal("discussion confirmed", code, body)
	}
	code, body, done := f.confirm(t, x, f.bia)
	if code != 200 || done.Status != "succeeded" || done.ConfirmedByID != "bia" {
		t.Fatal(code, body)
	}
	if code, body, replayed := f.confirm(t, x, f.ana); code != 200 || replayed.ConfirmedByID != "bia" {
		t.Fatal("late confirmer changed authorship", code, body)
	}
	var d core.Demand
	f.s.Get("demand", f.d.ID, &d)
	var count int
	if err := f.s.DB.QueryRow("SELECT count(*) FROM events WHERE demand_id=? AND kind='limits'", d.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if d.Status != "queued" || d.Product.StageTimeoutMinutes != 10 || count != 1 || d.Description != f.d.Description {
		t.Fatal("wrong effect", d, count)
	}
}

func TestRoomDecisionAPIGuidanceKeepsScopeAndCurrentMembership(t *testing.T) {
	f := newRoomDecisionAPI(t, nil)
	in := f.input(t, "guidance")
	in.Text = "Use os dados sintéticos deste cenário."
	in.Stages = []core.Stage{core.Development}
	in.ExpiresAt = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	x := f.prepare(t, in)
	var room core.ChatDoc
	f.s.Get(core.ChatKind, f.room, &room)
	if _, err := f.e.SetRoomParticipants("ana", room.ID, room.Revision, []string{"ana", "caio"}); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := f.confirm(t, x, f.bia); code != 403 {
		t.Fatal("removed member confirmed", code, body)
	}
	code, body, done := f.confirm(t, x, f.ana)
	if code != 200 || done.Status != "succeeded" {
		t.Fatal(code, body)
	}
	var d core.Demand
	f.s.Get("demand", f.d.ID, &d)
	if len(d.HumanNotes) != 1 {
		t.Fatal(d.HumanNotes)
	}
	n := d.HumanNotes[0]
	if n.AuthorID != "ana" || n.RoomID != f.room || n.DecisionID != x.ID || n.Text != in.Text || n.ExpiresAt == "" {
		t.Fatal(n)
	}
	if len(core.HumanNotesForStage(d.HumanNotes, core.Testing, time.Now())) != 0 || len(core.HumanNotesForStage(d.HumanNotes, core.Development, time.Now())) != 1 {
		t.Fatal("guidance scope lost", n)
	}
}

func TestRoomDecisionAPIClarificationIsContextNotApproval(t *testing.T) {
	f := newRoomDecisionAPI(t, func(d *core.Demand, q *core.QuestionDoc) {
		q.Ask = &core.PersonQuestion{Text: "Qual base foi preparada?", By: "Coordenador", At: core.Now()}
	})
	in := f.input(t, "clarification")
	in.Text = "A base sintética foi preparada pelo time de testes."
	x := f.prepare(t, in)
	code, body, done := f.confirm(t, x, f.bia)
	if code != 200 || done.Status != "succeeded" {
		t.Fatal(code, body)
	}
	var d core.Demand
	var q core.QuestionDoc
	f.s.Get("demand", f.d.ID, &d)
	f.s.Get(core.QuestionKind, f.question, &q)
	if d.Status != f.d.Status || d.TestedSHA != "" || d.ReviewedSHA != "" || len(d.HumanNotes) != 0 || q.Ask.Reply != in.Text || q.Ask.RepliedBy != "bia" {
		t.Fatal("clarification gained approval", d, q)
	}
}

func TestRoomDecisionAPIPreexistingOnlyDelimitsAndKeepsEvidence(t *testing.T) {
	f := newRoomDecisionAPI(t, func(d *core.Demand, q *core.QuestionDoc) {
		d.Status = core.PreexistingPending
		d.Stage = core.Testing
		d.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "Falha conhecida da suíte", Checks: []string{"unit"}}}}}
	})
	complete := true
	run := core.Run{ID: "observed", DemandID: f.d.ID, Stage: core.Testing, InputSHA: f.d.CandidateSHA, Status: "failed", StartedAt: core.Now(), FinishedAt: core.Now(), Checks: []core.CheckResult{{Name: "unit", Command: "go test ./...", DurationComplete: &complete, Output: "Falha funcional observada"}}}
	if err := f.s.Put("run", run.ID, run); err != nil {
		t.Fatal(err)
	}
	code, body := call(t, f.ts, "GET", "/rooms/"+f.room+"/questions/"+f.d.ID, "", f.ana, "")
	var detail roomQuestionDetail
	if err := json.Unmarshal([]byte(body), &detail); err != nil || code != 200 || detail.Preexisting == nil || len(detail.Preexisting.Options) != 1 {
		t.Fatal(code, err, body)
	}
	option := detail.Preexisting.Options[0]
	item := 0
	in := f.input(t, "preexisting")
	in.Preexisting = &core.PreexistingDecisionInput{Fingerprint: detail.Preexisting.Fingerprint, Item: &item, RunID: run.ID, Check: option.Check, WholeCheck: true, Action: core.PreexistingIgnore, Scope: "demand", Reason: "Tratar este gate fora da demanda", Reviewer: "Ana", ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)}
	x := f.prepare(t, in)
	if x.PreexistingContext == nil || !x.PreexistingContext.WholeCheck {
		t.Fatal("missing reviewable evidence", x)
	}
	code, body, done := f.confirm(t, x, f.bia)
	if code != 200 || done.Status != "succeeded" || done.ResultID == "" {
		t.Fatal(code, body)
	}
	var d core.Demand
	var c core.CoordinationDoc
	var exact core.PreexistingDecision
	f.s.Get("demand", f.d.ID, &d)
	f.s.Get(core.CoordinationKind, f.coordination, &c)
	f.s.Get(core.PreexistingDecisionKind, done.ResultID, &exact)
	if d.Status != core.PreexistingPending || d.Preexisting.Items[0].Decision != "" || len(d.Preexisting.Items[0].DecisionIDs) != 1 || c.Outcome != nil || exact.ByID != "bia" {
		t.Fatal("delimitation treated as operational approval", d, c, exact)
	}
	var saved core.Run
	f.s.Get("run", run.ID, &saved)
	if saved.Checks[0].Passed || saved.Checks[0].Output != run.Checks[0].Output {
		t.Fatal("evidence rewritten", saved)
	}
}

func TestRoomDecisionAPIRegistryEditsCurrentProductWithoutThawingDemand(t *testing.T) {
	f := newRoomDecisionAPI(t, nil)
	proposal, err := f.e.ProposeRegistry(core.RegistryProposalInput{Kind: core.ProposeCheckLimit, Check: "unit", Seconds: 180, Evidence: "Limite a conferir"}, f.d.ID, f.coordination, core.ProposedByAgent)
	if err != nil {
		t.Fatal(err)
	}
	in := f.input(t, "registry")
	in.RegistryID = proposal.ID
	x := f.prepare(t, in)
	code, body, done := f.confirm(t, x, f.bia)
	if code != 200 || done.Status != "succeeded" {
		t.Fatal(code, body)
	}
	var p core.Product
	var d core.Demand
	var c core.CoordinationDoc
	f.s.Get("product", f.d.ProductID, &p)
	f.s.Get("demand", f.d.ID, &d)
	f.s.Get(core.CoordinationKind, f.coordination, &c)
	if p.Checks[0].TimeoutSeconds != 180 || d.Product.Checks[0].TimeoutSeconds != 120 || d.Status != "failed" || c.Outcome != nil {
		t.Fatal("registry acted as stop decision", p, d, c)
	}
}
