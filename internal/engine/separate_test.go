package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

// A problem older than the demand found after the analysis, treated without a person (decision 95).

func setSeparate(e *Engine, v string) {
	s := e.settings()
	s.PreexistingSeparate = v
	e.Store.Put(core.SettingsKind, core.SettingsID, s)
}

// reports is the screen that does not open in the test environment, reproduced without the demand in
// base.txt of the output of the run, keeping criteria from being proved.
func reports(e *Engine, req runner.Request, res *runner.Result, where string, criteria ...string) {
	out := filepath.Join(e.Root, "runs", req.Run.ID, "output")
	os.MkdirAll(out, 0755)
	os.WriteFile(filepath.Join(out, "base.txt"), []byte("tela de relatórios: erro 500 no commit base\n"), 0644)
	res.Report.Preexisting = append(res.Report.Preexisting, core.Preexisting{Problem: "A tela de relatórios não abre no ambiente de teste", Where: where, Reproduce: "Abrir a tela de relatórios no commit base: erro 500", Impact: "Não dá para conferir a exportação pela tela", Criteria: criteria, BaseEvidence: "base.txt"})
}

// proved is the evidence of the criteria ids, by the test the fake runs.
func proved(ids ...string) []core.Evidence {
	out := []core.Evidence{}
	for _, id := range ids {
		out = append(out, core.Evidence{Criterion: id, Action: "node --test", Result: "passou", CriterionID: id, Basis: core.EvidenceRun, Ref: "node --test"})
	}
	return out
}

func separateFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *fakeRunner, *fakePublisher, *bookRunner) {
	e, d, a, f, pub := fixture(t)
	d.Acceptance = "- O relatório exporta o cliente.\n- A tela mostra o total."
	b := &bookRunner{fakeRunner: f, shape: map[core.Stage]func(runner.Request, *runner.Result){}}
	e.Runner = b
	return e, d, a, f, pub, b
}

func runTo(t *testing.T, e *Engine, d *core.Demand, a core.Agent, until core.Stage) {
	t.Helper()
	for i := 0; i < 12 && d.Stage != until && d.Status != "pr_open"; i++ {
		step(t, e, d, a)
	}
}

func followUps(t *testing.T, e *Engine) []core.Demand {
	t.Helper()
	ds, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		t.Fatal(err)
	}
	out := []core.Demand{}
	for _, d := range ds {
		if d.FollowUp != nil {
			out = append(out, d)
		}
	}
	return out
}

// A tester that finds a screen older than the demand that does not open, outside the request, does not
// stop it: the controller checks the reproduction, opens the follow-up card on hold, which no agent
// takes, and the PR/MR carries the decision without being a draft.
func TestSeparateTestingGoesOnWithFollowUpCard(t *testing.T) {
	e, d, a, _, pub, b := separateFixture(t)
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		if !strings.Contains(req.Prompt, "base_evidence (o nome do arquivo") || strings.Contains(req.Prompt, "use verdict=blocked e declare-o em preexisting") {
			t.Error("testing without the section of the rule")
		}
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		reports(e, req, res, "Tela de relatórios")
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || core.HumanCheck(*d) {
		t.Fatalf("%s %s %v", d.Status, d.Error, core.HumanCheck(*d))
	}
	if d.Autonomy == nil || len(d.Autonomy.Problems) != 1 || !d.Autonomy.Problems[0].Verified || d.Autonomy.Problems[0].FollowUp == "" || len(d.Autonomy.Reservations) != 0 {
		t.Fatalf("%+v", d.Autonomy)
	}
	cards := followUps(t, e)
	if len(cards) != 1 {
		t.Fatal(len(cards))
	}
	card := cards[0]
	if card.ID != d.Autonomy.Problems[0].FollowUp || card.Status != "paused" || card.Kind != core.Bug || card.RequestedBy != core.FollowUpRequestedBy || card.ProductID != d.ProductID || !core.InBacklog(card) || card.External != nil ||
		card.Ref != d.ID[:8]+"-A1" || len(card.FollowUp.Origins) != 1 || card.FollowUp.Origins[0].DemandID != d.ID || !strings.Contains(card.Description, "tela de relatórios") {
		t.Fatalf("%+v", card)
	}
	// No agent takes it until a person releases it.
	e.Store.Put("agent", a.ID, a)
	tickAndWait(e)
	if load(t, e, card.ID).Status != "paused" || len(Queue([]core.Demand{card})) != 0 {
		t.Fatal("an agent took the follow-up card")
	}
	runs, _ := e.Store.Runs(d.ID)
	body := forge.Body(*d, runs)
	if !strings.HasPrefix(body, "## Decisões tomadas sem uma pessoa") || !strings.Contains(body, "Card de acompanhamento: "+card.Ref) || strings.Contains(body, "Não verificado pela plataforma") {
		t.Fatal(body)
	}
	var testing core.Run
	for _, r := range runs {
		if r.Stage == core.Testing {
			testing = r
		}
	}
	if testing.Status != "passed" || testing.Autonomy == nil || testing.Autonomy.Cards != 1 || testing.Autonomy.Verified != 1 || len(testing.Report.Preexisting) != 1 {
		t.Fatalf("%+v", testing.Autonomy)
	}
	if kinds := eventKinds(t, e, d.ID); !strings.Contains(kinds, "follow_up_opened") || !strings.Contains(kinds, "self_decision") || strings.Contains(kinds, core.PreexistingPending) {
		t.Fatal(kinds)
	}
	in, _ := ReadFlow(e.Store)
	in.From, in.To = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	m := Flow(in).Autonomy
	if m.Cards != 1 || m.Decisions[core.AutoSeparate] != 1 || m.Recorded.Entries != 2 || m.Recorded.Blocked != 0 || m.After.Count != 0 {
		t.Fatalf("%+v", m)
	}
}

// A second demand of the product that declares the same problem cites the card already open: one card,
// two origins.
func TestSeparateCitesOpenFollowUpCard(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	first := *d
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		reports(e, req, res, "Tela de relatórios")
		if req.Demand.ID != first.ID {
			res.Report.Preexisting[0].Problem = "A tela de relatórios não abre no ambiente de teste (erro 500)"
			res.Report.Preexisting[0].Where = "tela de relatórios."
		}
	}
	runTo(t, e, d, a, core.Review)
	second := first
	second.ID, second.Title, second.CreatedAt = core.ID(), "Outra demanda", core.Now()
	e.Store.Put("demand", second.ID, second)
	runTo(t, e, &second, a, core.Review)
	cards := followUps(t, e)
	if len(cards) != 1 || len(cards[0].FollowUp.Origins) != 2 || cards[0].FollowUp.Origins[1].DemandID != second.ID {
		t.Fatalf("%d %+v", len(cards), cards)
	}
	p := second.Autonomy.Problems[0]
	if !p.Cited || p.FollowUp != cards[0].ID || second.Autonomy.Decisions[0].Kind != core.AutoSeparateCited {
		t.Fatalf("%+v", second.Autonomy)
	}
	if !strings.Contains(eventKinds(t, e, cards[0].ID), "follow_up_cited") {
		t.Fatal(eventKinds(t, e, cards[0].ID))
	}
}

// A problem that keeps a criterion from being proved: the approval goes on with the criterion under a
// reservation, review does not have to prove it, and the PR/MR is a draft for a person to check it.
func TestSeparateReservationMakesDraftPR(t *testing.T) {
	e, d, a, _, pub, b := separateFixture(t)
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1")...)
		reports(e, req, res, "Tela de relatórios", "CA2")
	}
	b.shape[core.Review] = func(req runner.Request, res *runner.Result) {
		if !strings.Contains(req.Prompt, "CRITÉRIOS COM RESSALVA") || !strings.Contains(req.Prompt, "- CA2: A tela mostra o total.") {
			t.Error("review without the criteria with a reservation")
		}
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1")...)
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || pub.calls != 1 || !core.HumanCheck(*d) || !d.HumanCheck {
		t.Fatalf("%s %s", d.Status, d.Error)
	}
	if r := core.ReservedCriteria(*d); len(r) != 1 || r[0].Criterion != "CA2" || r[0].Problem != "P1" {
		t.Fatalf("%+v", d.Autonomy)
	}
	runs, _ := e.Store.Runs(d.ID)
	body := forge.Body(*d, runs)
	i, j := strings.Index(body, "## Não verificado pela plataforma"), strings.Index(body, "## Decisões tomadas sem uma pessoa")
	if i != 0 || j < 0 || !strings.Contains(body[:j], "**CA2: A tela mostra o total.** (com ressalva") || !strings.Contains(body, "com ressalva: o problema anterior à demanda P1") {
		t.Fatal(body)
	}
}

// With every criterion under a reservation nothing was proved here: the demand stops, for lack of access.
func TestSeparateNothingProvedStopsForAccess(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	d.Acceptance = "- A tela mostra o total."
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		reports(e, req, res, "Tela de relatórios", "CA1")
	}
	runTo(t, e, d, a, core.Testing)
	err := e.Step(context.Background(), d, stageAgent(a, d.Stage))
	if err == nil || !strings.HasPrefix(err.Error(), core.AccessStopPrefix) {
		t.Fatal(err)
	}
	if core.StopCause("error", err.Error(), true) != core.CauseAccess || d.TestedSHA != "" || len(followUps(t, e)) != 1 {
		t.Fatal("the stop is not of access, or the delivery was approved")
	}
}

// A reservation development declares is pending: testing receives it to check, proves the criterion and
// the reservation drops; the PR/MR is not a draft.
func TestSeparateDevelopmentReservationCheckedByTesting(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	b.shape[core.Development] = func(req runner.Request, res *runner.Result) {
		os.WriteFile(filepath.Join(req.Workspace, "feature.txt"), []byte("feature implemented\n"), 0644)
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1")...)
		reports(e, req, res, "Tela de relatórios", "CA2")
	}
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		if !strings.Contains(req.Prompt, "RESSALVAS PENDENTES DE CONFERÊNCIA") || !strings.Contains(req.Prompt, "- CA2: A tela mostra o total. (problema P1") {
			t.Error("testing without the pending reservation")
		}
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
	}
	runTo(t, e, d, a, core.Testing)
	if p := core.PendingReservations(*d); len(p) != 1 || p[0].Criterion != "CA2" {
		t.Fatalf("%+v", d.Autonomy)
	}
	step(t, e, d, a)
	if len(core.PendingReservations(*d)) != 0 || len(core.ReservedCriteria(*d)) != 0 || d.Autonomy.Reservations[0].State != core.ReservationDropped || core.HumanCheck(*d) {
		t.Fatalf("%+v", d.Autonomy)
	}
	last := d.Autonomy.Decisions[len(d.Autonomy.Decisions)-1]
	if last.Kind != core.AutoReserveDropped || last.Criteria[0] != "CA2" {
		t.Fatalf("%+v", last)
	}
}

// A stage that stops only for such a problem is asked, in its session, to go on.
func TestSeparateBlockedIsCorrectedInSession(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		reports(e, req, res, "Tela de relatórios")
		res.Report.Verdict = "blocked"
	}
	b.fix = func(_ runner.Request, last runner.Result) runner.Result {
		last.Report.Verdict = "passed"
		return last
	}
	runTo(t, e, d, a, core.Review)
	if d.Status == core.PreexistingPending || len(b.messages) != 1 || !strings.Contains(b.messages[0], separateBlocked) {
		t.Fatalf("%s %v", d.Status, b.messages)
	}
	runs := runsOfStage(t, e, d, core.Testing)
	r := runs[len(runs)-1]
	if r.Status != "passed" || len(r.Repairs) != 1 || r.Repairs[0].Result != "corrected" || r.Autonomy == nil || !r.Autonomy.NotStopped || d.Autonomy.Decisions[0].Kind != core.AutoNotStopped {
		t.Fatalf("%+v %+v", r.Repairs, r.Autonomy)
	}
}

// The place of the problem is a file the demand changed: never a problem older than it.
func TestSeparateRefusesChangedFileAsPreexisting(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		reports(e, req, res, "O total sai errado em feature.txt, linha 1", "CA2")
	}
	b.fix = func(_ runner.Request, last runner.Result) runner.Result {
		last.Report.Preexisting = nil
		return last
	}
	runTo(t, e, d, a, core.Review)
	if len(b.messages) != 1 || !strings.Contains(b.messages[0], "cita em where o arquivo feature.txt, que esta demanda alterou") || !strings.Contains(b.messages[0], "basis criterion") {
		t.Fatal(b.messages)
	}
	if len(followUps(t, e)) != 0 || (d.Autonomy != nil && len(d.Autonomy.Problems) != 0) {
		t.Fatal("a defect became a problem older than the demand")
	}
}

// Decision 96 replaces the stop of decision 35 for the item that names a check: a blocked report is
// corrected in its session, the item is an observation (the controller decides the check by the base),
// the other item of the same report is treated separately, and nothing is waived by the declaration.
func TestSeparateGateItemNoLongerStopsUnderDecision96(t *testing.T) {
	e, d, a, _, pub, b := separateFixture(t)
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		reports(e, req, res, "Tela de relatórios")
		gate := failingUnit()
		gate.Criteria, gate.BaseEvidence = []string{"CA1"}, "base.txt"
		res.Report.Preexisting = append(res.Report.Preexisting, gate)
		res.Report.Verdict = "blocked"
		res.Report.Tests = append(res.Report.Tests, core.TestEvidence{Name: "unit", Command: "mvn verify", Status: "failed"})
	}
	b.fix = func(_ runner.Request, last runner.Result) runner.Result {
		last.Report.Verdict, last.Report.Tests = "passed", last.Report.Tests[:len(last.Report.Tests)-1]
		return last
	}
	runTo(t, e, d, a, core.Publish)
	step(t, e, d, a)
	if d.Status != "pr_open" || d.Preexisting != nil || len(b.messages) != 1 || pub.calls != 1 {
		t.Fatalf("%s %+v %v", d.Status, d.Preexisting, b.messages)
	}
	if len(core.WaivedChecks(*d)) != 0 || len(core.ReservedCriteria(*d)) != 0 {
		t.Fatal("the declaration of a check waived or reserved something")
	}
	if d.Autonomy == nil || len(d.Autonomy.Problems) != 2 || d.Autonomy.Problems[0].Verified || d.Autonomy.Problems[1].FollowUp == "" || len(followUps(t, e)) != 1 {
		t.Fatalf("%+v", d.Autonomy)
	}
}

// And a passed report that names a failing check releases nothing by it: the check of the controller
// fails on the candidate and passes on the base (a failure of the demand), so the demand returns; the
// item of the stage stays an observation. With the rule off, the same, without the comparison.
func TestSeparateNeverReleasesFailingOfficialCheck(t *testing.T) {
	for _, rule := range []string{"on", "off"} {
		e, d, a, f, pub, b := separateFixture(t)
		setSeparate(e, rule)
		setCommitChecks(e, "off")
		b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
			res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
			res.Report.Preexisting = []core.Preexisting{failingUnit()}
		}
		runTo(t, e, d, a, core.Testing)
		f.failCheck = true
		e.Step(context.Background(), d, stageAgent(a, d.Stage))
		if d.TestedSHA != "" || d.Stage == core.Review || d.Stage == core.Publish || pub.calls != 0 || len(core.WaivedChecks(*d)) != 0 || core.HumanCheck(*d) || len(followUps(t, e)) != 0 {
			t.Fatalf("%s: %s %s %+v", rule, d.Stage, d.Status, d.Autonomy)
		}
		if rule == "on" && (d.Autonomy == nil || len(d.Autonomy.Problems) != 1 || d.Autonomy.Problems[0].Verified) {
			t.Fatalf("%+v", d.Autonomy)
		}
	}
}

// A demand already waiting for a person when the rule comes keeps waiting, and the decision works.
func TestSeparateDemandWaitingForPersonKeepsWaiting(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	setSeparate(e, "off")
	pr := &preRunner{ruleRunner: &ruleRunner{fakeRunner: f}, problems: []core.Preexisting{{Problem: "Tela antiga não abre", Where: "Tela de relatórios", Reproduce: "Abrir", Impact: "Não confere"}}, later: core.Testing, left: 1}
	e.Runner = pr
	d.Kind = core.Improvement
	step(t, e, d, a)
	approved, err := e.ApproveProposal(d.ID, "Bruno", nil)
	if err != nil {
		t.Fatal(err)
	}
	*d = approved
	step(t, e, d, a)
	step(t, e, d, a)
	if d.Status != core.PreexistingPending {
		t.Fatalf("%+v", d)
	}
	setSeparate(e, "on")
	e.Store.Put("agent", a.ID, a)
	tickAndWait(e)
	if saved := load(t, e, d.ID); saved.Status != core.PreexistingPending || saved.Autonomy != nil {
		t.Fatal("the rule released a demand waiting for a person", saved.Status)
	}
	if _, err := e.DecidePreexisting(d.ID, []string{core.PreexistingIgnore}, "", "Ana"); err != nil {
		t.Fatal(err)
	}
}

// Records written before the rule load and behave as before: no record of decisions, no human check,
// no section in the PR/MR, and the fingerprint of a declared item unchanged.
func TestSeparateOldRecordsLoadAsBefore(t *testing.T) {
	old := `{"id":"d1","product_id":"p1","title":"Antiga","status":"preexisting_pending","stage":"testing","iteration":1,"preexisting":{"items":[{"problem":"Falha","where":"Teste","reproduce":"Rodar","impact":"Reprova","checks":["unit"]}],"run_id":"r1","agent_id":"a1","created_at":"2026-12-01T00:00:00Z","stage":"testing"}}`
	var d core.Demand
	if err := json.Unmarshal([]byte(old), &d); err != nil {
		t.Fatal(err)
	}
	if d.Autonomy != nil || d.FollowUp != nil || core.HumanCheck(d) || core.AutonomySection(d) != "" || len(core.ReservedCriteria(d)) != 0 {
		t.Fatal("an old demand changed")
	}
	again, _ := json.Marshal(d.Preexisting.Items[0].Preexisting)
	if strings.Contains(string(again), "criteria") || strings.Contains(string(again), "base_evidence") {
		t.Fatal(string(again))
	}
	if core.PreexistingItemFingerprint(d, 0) != core.CaseDigest([]any{"d1", 0, core.Preexisting{Problem: "Falha", Where: "Teste", Reproduce: "Rodar", Impact: "Reprova", Checks: []string{"unit"}}}) {
		t.Fatal("fingerprint changed")
	}
	var r core.Run
	if err := json.Unmarshal([]byte(`{"id":"r1","stage":"testing","status":"blocked"}`), &r); err != nil || r.Autonomy != nil {
		t.Fatal(err)
	}
}

// With the switch off, the stop of decision 35 is the one of before: the prompt, the schema and the stop.
func TestSeparateSwitchOffStopsAsBefore(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	setSeparate(e, "off")
	var prompt string
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		prompt = req.Prompt
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		reports(e, req, res, "Tela de relatórios")
		res.Report.Preexisting[0].Criteria, res.Report.Preexisting[0].BaseEvidence = nil, ""
		res.Report.Verdict = "blocked"
	}
	runTo(t, e, d, a, core.Testing)
	step(t, e, d, a)
	if d.Status != core.PreexistingPending || d.Autonomy != nil || len(followUps(t, e)) != 0 {
		t.Fatalf("%s %+v", d.Status, d.Autonomy)
	}
	if !strings.Contains(prompt, "use verdict=blocked e declare-o em preexisting") || strings.Contains(prompt, "base_evidence (o nome do arquivo") || strings.Contains(prompt, "PROBLEMAS ANTERIORES JÁ TRATADOS") {
		t.Fatal("the prompt of the rule with the switch off")
	}
	runs := runsOfStage(t, e, d, core.Testing)
	if runs[len(runs)-1].Autonomy != nil {
		t.Fatal("recorded with the switch off")
	}
}

// The cause of each stop after the analysis is in the ledger of the demand.
func TestSeparateStopCauseInLedger(t *testing.T) {
	e, d, a, _, _, b := separateFixture(t)
	d.Acceptance = "- A tela mostra o total."
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		reports(e, req, res, "Tela de relatórios", "CA1")
	}
	runTo(t, e, d, a, core.Testing)
	err := e.Step(context.Background(), d, stageAgent(a, d.Stage))
	if err == nil {
		t.Fatal("no stop")
	}
	d.Status, d.Error = "failed", err.Error()
	id, _ := e.Store.EventID(d.ID, "error", d.Error)
	e.recordStop(*d, "error", d.Error, id)
	l, ok := e.loadLedger(d.ID)
	if !ok || len(l.Stops) == 0 || l.Stops[len(l.Stops)-1].Cause != core.CauseAccess {
		t.Fatalf("%+v", l)
	}
}
