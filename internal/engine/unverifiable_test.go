package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// unvReply is what a stage answers once: its verdict and the criteria it declares.
type unvReply struct {
	verdict string
	list    []core.Unverifiable
}

// unvRunner answers each stage with the replies the test queued for it, in order; after them, the
// stages that declare repeat the items of repeat in their passed report.
type unvRunner struct {
	*ruleRunner
	replies map[core.Stage][]unvReply
	repeat  []core.Unverifiable
}

func (u *unvRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	res, err := u.ruleRunner.Execute(ctx, req)
	if q := u.replies[req.Run.Stage]; len(q) > 0 {
		u.replies[req.Run.Stage] = q[1:]
		if q[0].verdict != "" {
			res.Report.Verdict = q[0].verdict
		}
		res.Report.Unverifiable = append([]core.Unverifiable{}, q[0].list...)
		return res, err
	}
	if core.DeclaresUnverifiable(req.Run.Stage) && u.repeat != nil {
		res.Report.Unverifiable = append([]core.Unverifiable{}, u.repeat...)
	}
	return res, err
}

// acceptedSection opens the section of the accepted criteria (the note of the stage only names it).
const acceptedSection = "CRITÉRIOS ACEITOS SEM VERIFICAÇÃO NESTA PLATAFORMA\nUm humano aceitou"

func printerCriterion() core.Unverifiable {
	return core.Unverifiable{Criterion: "Imprime o cupom na impressora fiscal.", Needs: core.NeedPeripheral, Tried: "Rodei a rotina de impressão com um dublê da porta serial.", Proven: "O texto enviado à porta é o do cupom."}
}

func scannerCriterion() core.Unverifiable {
	return core.Unverifiable{Criterion: "Lê o código de barras no coletor.", Needs: core.NeedDevice, Tried: "Chamei o leitor com um código fixo.", Proven: ""}
}

// unvFixture is a bug whose stages answer through an unvRunner.
func unvFixture(t *testing.T, replies map[core.Stage][]unvReply) (*Engine, *core.Demand, core.Agent, *fakeRunner, *fakePublisher, *unvRunner) {
	t.Helper()
	e, d, a, f, pub := fixture(t)
	// The stop of decision 55, as before the contract of the analysis (decision 99, contract_test.go).
	setContract(e, "off")
	u := &unvRunner{ruleRunner: &ruleRunner{fakeRunner: f, rules: map[core.Stage]*core.BusinessRule{core.Analysis: keepsRule(), core.Review: keepsRule()}}, replies: replies}
	e.Runner = u
	d.Kind = core.Bug
	return e, d, a, f, pub, u
}

func decideUnv(e *Engine, id, text string, choices ...string) (core.Demand, error) {
	return e.Execute(context.Background(), Action{Kind: core.ActDecideUnverifiable, Demand: id, Choices: choices, Text: text}, ana())
}

// The testing that cannot verify a criterion stops for a decision, is never scheduled and, once a
// person accepts it, runs again with the accepted criterion in its prompt; the PR/MR comes out
// marked for a human check, and the decision is an attempt in the ledger of the stop.
func TestTestingUnverifiableAcceptedReachesAMarkedPR(t *testing.T) {
	e, d, a, f, pub, u := unvFixture(t, map[core.Stage][]unvReply{core.Testing: {{"blocked", []core.Unverifiable{printerCriterion()}}}})
	step(t, e, d, a)
	step(t, e, d, a)
	if p := f.prompts[core.Development]; !strings.Contains(p, "CRITÉRIO QUE A PLATAFORMA NÃO TEM COMO VERIFICAR") || strings.Contains(p, acceptedSection) {
		t.Fatal("development prompt", p)
	}
	step(t, e, d, a)
	if d.Status != core.UnverifiablePending || d.Stage != core.Testing || core.Column(*d) != "testing" || d.Unverifiable == nil || len(core.PendingUnverifiable(*d)) != 1 || d.Unverifiable.Stage != core.Testing {
		t.Fatalf("%+v", d)
	}
	if !strings.Contains(eventKinds(t, e, d.ID), "unverifiable_declared,unverifiable_pending") {
		t.Fatal(eventKinds(t, e, d.ID))
	}
	if got := core.Classify(*d, "", nil); got != core.SitUnverifiable {
		t.Fatal(got)
	}
	e.Store.Put("agent", a.ID, a)
	tickAndWait(e)
	if saved := load(t, e, d.ID); saved.Status != core.UnverifiablePending {
		t.Fatal("scheduler took a demand waiting for a decision", saved.Status)
	}
	if _, err := decideUnv(e, d.ID, "", core.UnverifiableAccept, core.UnverifiableAccept); err == nil {
		t.Fatal("two choices for one criterion")
	}
	if _, err := decideUnv(e, d.ID, "", core.UnverifiableInsist); err == nil {
		t.Fatal("insisted without a guidance")
	}
	decided, err := decideUnv(e, d.ID, "", core.UnverifiableAccept)
	if err != nil {
		t.Fatal(err)
	}
	it := decided.Unverifiable.Items[0]
	if decided.Stage != core.Testing || decided.Status != "queued" || it.Decision != core.UnverifiableAccept || it.By != "Ana" || decided.HumanCheck {
		t.Fatalf("%+v", decided)
	}
	if ev := lastEvent(t, e, d.ID, "unverifiable_decided"); !strings.Contains(ev.Message, "por Ana") || !strings.Contains(ev.Message, "volta para a etapa de") {
		t.Fatal(ev.Message)
	}
	if _, err := e.DecideUnverifiable(d.ID, []string{core.UnverifiableAccept}, "", "Ana"); !errors.Is(err, ErrNoUnverifiable) {
		t.Fatal("decided twice", err)
	}
	l := ledgerOf(t, e, d.ID)
	if len(l.Stops) != 1 || l.Stops[0].Print.Situation != core.SitUnverifiable || len(l.Attempts) != 1 || l.Attempts[0].Strategy.Action != core.ActDecideUnverifiable || l.Attempts[0].By != "Ana" {
		t.Fatalf("%+v", l)
	}
	*d = decided
	u.repeat = []core.Unverifiable{printerCriterion()}
	untilPR(t, e, d, a)
	for _, s := range []core.Stage{core.Testing, core.Review} {
		if p := f.prompts[s]; !strings.Contains(p, acceptedSection) || !strings.Contains(p, "aceito por Ana") {
			t.Fatal(s, "prompt without the accepted criterion", p)
		}
	}
	if pub.calls != 1 || !d.HumanCheck || !core.HumanCheck(*d) {
		t.Fatalf("%d %+v", pub.calls, d)
	}
	if ev := lastEvent(t, e, d.ID, "human_check"); !strings.Contains(ev.Message, core.HumanCheckMark) || !strings.Contains(ev.Message, d.PRURL) || !strings.Contains(ev.Message, "aceito por Ana") {
		t.Fatal(ev.Message)
	}
	// Not a product with the write back on: nothing goes to a card.
	if d.CardCheck != nil {
		t.Fatalf("%+v", d.CardCheck)
	}
}

// Insisted, the criterion goes back to the stage with the guidance; a passed report that lists a
// criterion nobody accepted is a new declaration, never an approval.
func TestUnverifiableInsistAndAPassedReportWithANewCriterion(t *testing.T) {
	e, d, a, f, pub, _ := unvFixture(t, map[core.Stage][]unvReply{core.Testing: {{"blocked", []core.Unverifiable{printerCriterion()}}, {"passed", []core.Unverifiable{scannerCriterion()}}}})
	for range 3 {
		step(t, e, d, a)
	}
	decided, err := decideUnv(e, d.ID, "Use o simulador da impressora em tools/sim.", core.UnverifiableInsist)
	if err != nil {
		t.Fatal(err)
	}
	if decided.Stage != core.Testing || decided.Status != "queued" || decided.Unverifiable.Items[0].Text != "Use o simulador da impressora em tools/sim." || core.HumanCheck(decided) {
		t.Fatalf("%+v", decided)
	}
	*d = decided
	step(t, e, d, a)
	if p := f.prompts[core.Testing]; !strings.Contains(p, "CRITÉRIOS EM QUE UM HUMANO INSISTIU") || !strings.Contains(p, "tools/sim") || strings.Contains(p, acceptedSection) {
		t.Fatal("testing prompt", p)
	}
	if d.Status != core.UnverifiablePending || d.Stage != core.Testing || pub.calls != 0 {
		t.Fatalf("a passed report with an unaccepted criterion went on: %+v", d)
	}
	if p := core.PendingUnverifiable(*d); len(p) != 1 || p[0].Needs != core.NeedDevice {
		t.Fatalf("%+v", d.Unverifiable.Items)
	}
	if got := eventsOf(t, e, d.ID, "unverifiable_declared"); len(got) != 2 || !strings.Contains(got[1].Message, "aprovou, mas listou") {
		t.Fatalf("%+v", got)
	}
	// Both runs of the testing are recorded as blocked, the passed one included.
	runs, _ := e.Store.Runs(d.ID)
	blocked := 0
	for _, r := range runs {
		if r.Stage == core.Testing && r.Status == "blocked" {
			blocked++
		}
	}
	if blocked != 2 {
		t.Fatalf("%d blocked testing runs: %+v", blocked, runs)
	}
}

// An accepted criterion never relaxes a gate: the mandatory check that fails sends the demand back
// to development as always.
func TestUnverifiableAcceptedDoesNotRelaxTheGates(t *testing.T) {
	e, d, a, f, pub, u := unvFixture(t, map[core.Stage][]unvReply{core.Testing: {{"blocked", []core.Unverifiable{printerCriterion()}}}})
	for range 3 {
		step(t, e, d, a)
	}
	decided, err := decideUnv(e, d.ID, "", core.UnverifiableAccept)
	if err != nil {
		t.Fatal(err)
	}
	*d = decided
	u.repeat = []core.Unverifiable{printerCriterion()}
	f.failCheck = true
	step(t, e, d, a)
	if d.Stage != core.Development || len(d.Feedback) == 0 || pub.calls != 0 || d.HumanCheck {
		t.Fatalf("the gate was relaxed: %+v", d)
	}
}

// Development that cannot verify a criterion keeps its code and runs again after the decision; the
// analysis never declares (the field is ignored there).
func TestDevelopmentUnverifiableKeepsItsCode(t *testing.T) {
	e, d, a, _, _, u := unvFixture(t, map[core.Stage][]unvReply{
		core.Analysis:    {{"passed", []core.Unverifiable{printerCriterion()}}},
		core.Development: {{"blocked", []core.Unverifiable{printerCriterion()}}},
	})
	step(t, e, d, a)
	if d.Status != "queued" || d.Stage != core.Development || d.Unverifiable != nil {
		t.Fatalf("the analysis declared: %+v", d)
	}
	step(t, e, d, a)
	if d.Status != core.UnverifiablePending || d.Stage != core.Development || d.CandidateSHA == "" || d.CandidateSHA == d.BaseSHA || core.Column(*d) != "development" {
		t.Fatalf("%+v", d)
	}
	decided, err := decideUnv(e, d.ID, "", core.UnverifiableAccept)
	if err != nil {
		t.Fatal(err)
	}
	if decided.Stage != core.Development || decided.Status != "queued" {
		t.Fatalf("%+v", decided)
	}
	*d = decided
	u.repeat = []core.Unverifiable{printerCriterion()}
	step(t, e, d, a)
	if d.Stage != core.Testing || d.Status != "queued" {
		t.Fatalf("%+v", d)
	}
}

// unverifiableStop stops the demand of s in the testing for one pending criterion; own says whether
// the demand has a commit of its own over its base.
func unverifiableStop(t *testing.T, s coordSetup, own bool) core.Demand {
	t.Helper()
	d := load(t, s.e, s.d.ID)
	d.Status, d.Stage, d.Error, d.BaseSHA, d.CandidateSHA = core.UnverifiablePending, core.Testing, "", "b0", "b0"
	if own {
		d.CandidateSHA = "c1"
	}
	core.DeclareUnverifiable(&d, core.Testing, "r1", "a1", []core.Unverifiable{printerCriterion()})
	s.e.Store.Put("demand", d.ID, d)
	s.e.waitHuman(d, core.UnverifiablePending, core.UnverifiableMessage(d))
	return d
}

// The coordinator decides the criteria by itself only in auto, under an authorization of a person,
// with high confidence and with the code of the demand done; otherwise it only recommends.
func TestUnverifiableByAuthorization(t *testing.T) {
	accept := core.CoordAction{Action: core.ActDecideUnverifiable, Choices: []string{core.UnverifiableAccept}}
	authorize := func(p *core.Policy) {
		p.Situation, p.Action, p.Conditions = core.SitUnverifiable, core.ActDecideUnverifiable, core.PolicyConditions{MinConfidence: "medium"}
	}
	for name, c := range map[string]struct {
		own        bool
		confidence string
		want       string // the reason not to act; empty: it acts
	}{
		"acts":         {true, "high", ""},
		"without code": {false, "high", "código próprio"},
		"medium":       {true, "medium", "confiança alta"},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := autoFixture(t, authorize)
			s.run.answer = recommendWith(core.SitUnverifiable, accept, c.confidence)
			d := unverifiableStop(t, s, c.own)
			tick(s.e)
			got := load(t, s.e, d.ID)
			decided := got.Unverifiable.Items[0].Decision == core.UnverifiableAccept
			if decided != (c.want == "") {
				t.Fatalf("%+v", got.Unverifiable.Items[0])
			}
			if decided {
				if got.Status != "queued" || got.Stage != core.Testing || !strings.Contains(got.Unverifiable.Items[0].By, "Coordenador, com autorização de Ana") {
					t.Fatalf("%+v", got)
				}
				return
			}
			if skipped := eventsOf(t, s.e, d.ID, "autonomy_skipped"); len(skipped) != 1 || !strings.Contains(skipped[0].Message, c.want) {
				t.Fatalf("%+v", skipped)
			}
		})
	}
	// In auto without an authorization, the recommendation waits for a person.
	s := coordFixture(t, func(set *core.Settings) { set.CoordinatorMode = core.CoordinatorAuto })
	s.run.answer = recommend(core.SitUnverifiable, accept)
	d := unverifiableStop(t, s, true)
	tick(s.e)
	if got := load(t, s.e, d.ID); got.Status != core.UnverifiablePending || got.Unverifiable.Items[0].Decision != "" {
		t.Fatalf("acted without an authorization: %+v", got)
	}
}

// A demand delivered with an accepted criterion has its card tagged and commented, once, while the
// write back of the product is on: the card of the demand, or the work item of its number, checked
// in the provider. A number that is no card of the project is recorded and nothing is written.
func TestHumanCheckIsWrittenToTheCard(t *testing.T) {
	e, p, _, cards := writeFixture(t, true)
	mk := func(ref string) core.Demand {
		d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Cupom", Ref: ref, Status: "pr_open", Stage: core.Publish, PRURL: "https://dev.azure.com/acme/Loja/_git/api/pullrequest/7"}
		core.DeclareUnverifiable(&d, core.Testing, "r1", "a1", []core.Unverifiable{printerCriterion()})
		if _, err := core.DecideUnverifiable(&d, []string{core.UnverifiableAccept}, "", "Ana"); err != nil {
			t.Fatal(err)
		}
		if !e.humanCheck(&d, "PR/MR "+d.PRURL) {
			t.Fatal("no human check")
		}
		e.Store.Put("demand", d.ID, d)
		return d
	}
	byRef := mk("101")
	if c := byRef.CardCheck; c == nil || c.Card != 101 || c.Found != "ref" || c.Project != "" || c.Tag.Name != core.HumanCheckTag {
		t.Fatalf("%+v", c)
	}
	e.writeBack(context.Background())
	comment := strings.Join(cards.comments[101], "\n")
	for _, want := range []string{core.HumanCheckMark, "Imprime o cupom na impressora fiscal.", "Como conferir", byRef.PRURL, "Praxis 2 · conferência humana " + byRef.ID} {
		if !strings.Contains(comment, want) {
			t.Fatal("comment without", want, comment)
		}
	}
	if !core.Contains(cards.tags[101], core.HumanCheckTag) || len(cards.comments[101]) != 1 {
		t.Fatal(cards.tags, cards.comments)
	}
	saved := load(t, e, byRef.ID)
	if saved.CardCheck.Pending() || saved.CardCheck.Project != "Loja" || saved.CardCheck.Error != "" {
		t.Fatalf("%+v", saved.CardCheck)
	}
	before := len(cards.calls)
	e.writeBack(context.Background())
	if len(cards.calls) != before {
		t.Fatal("written twice", cards.calls[before:])
	}

	// A number with no card: an event, nothing written, nothing pending.
	missing := mk("999")
	e.writeBack(context.Background())
	if saved := load(t, e, missing.ID); saved.CardCheck != nil || !saved.HumanCheck {
		t.Fatalf("%+v", saved.CardCheck)
	}
	if ev := lastEvent(t, e, missing.ID, "card_check_not_found"); !strings.Contains(ev.Message, "card 999") {
		t.Fatal(ev.Message)
	}
	if len(cards.comments[999]) != 0 {
		t.Fatal(cards.comments)
	}
	// An ID that is no number: an event when marked, no write.
	named := mk("PRX-12")
	if named.CardCheck != nil {
		t.Fatalf("%+v", named.CardCheck)
	}
	if ev := lastEvent(t, e, named.ID, "card_check_skipped"); !strings.Contains(ev.Message, "PRX-12") {
		t.Fatal(ev.Message)
	}
}

// With the write back off nothing is queued for the card.
func TestHumanCheckWriteOffQueuesNothing(t *testing.T) {
	e, p, _, cards := writeFixture(t, false)
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: "Cupom", Ref: "101", Status: "pr_open", Stage: core.Publish}
	core.DeclareUnverifiable(&d, core.Testing, "r1", "a1", []core.Unverifiable{printerCriterion()})
	core.DecideUnverifiable(&d, []string{core.UnverifiableAccept}, "", "Ana")
	if !e.humanCheck(&d, "PR/MR x") || d.CardCheck != nil || !d.HumanCheck {
		t.Fatalf("%+v", d)
	}
	e.Store.Put("demand", d.ID, d)
	e.writeBack(context.Background())
	if len(cards.calls) != 0 {
		t.Fatal(cards.calls)
	}
	// A demand without an accepted criterion has no mark.
	plain := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Ref: "102"}
	if e.humanCheck(&plain, "PR/MR x") || plain.HumanCheck || plain.CardCheck != nil {
		t.Fatalf("%+v", plain)
	}
}
