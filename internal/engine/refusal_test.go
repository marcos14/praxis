package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

// reachRunner answers the analysis with a refusal while refuse is set, and keeps what each
// analysis received.
type reachRunner struct {
	*fakeRunner
	refuse   *core.OutOfReach
	analyses []runner.Request
}

func (r *reachRunner) Execute(ctx context.Context, req runner.Request) (runner.Result, error) {
	if req.Run.Stage == core.Analysis {
		r.analyses = append(r.analyses, req)
		if r.refuse != nil {
			return runner.Result{Report: core.Report{Verdict: "blocked", Summary: "O pedido depende do certificado do cliente.", OutOfReach: r.refuse}}, nil
		}
	}
	return r.fakeRunner.Execute(ctx, req)
}

func certificateRefusal() *core.OutOfReach {
	return &core.OutOfReach{Reason: "O pedido é a transmissão da nota de serviço, que só responde com o certificado do cliente.", Items: []core.OutOfReachItem{
		{Need: "certificate_or_credential", What: "Assinar o lote da nota de serviço", Why: "O ambiente de teste não tem certificado A1"},
		{Need: core.NeedProductRule, What: "Transmissão da nota de serviço", Why: "A orientação do produto declara a nota de serviço fora do alcance."},
	}}
}

// refusalFixture is the product of cardFlowFixture with a place for the card of a refused demand
// and, when refuse is set, the refusal of the analysis on; its demand came from the card 1696, and
// the write back of the triage is off. The analysis refuses the request.
func refusalFixture(t *testing.T, refuse bool) (*Engine, *reachRunner, *fakeCards, string) {
	t.Helper()
	e, p, _, id := cardFlowFixture(t)
	p.CardFlow.Steps[core.CardAtRefused] = core.CardPlace{Board: flowBoard, Column: "New"}
	if refuse {
		p.Reach = &core.Reach{Refuse: true}
	}
	if err := core.CleanCardFlow(&p); err != nil {
		t.Fatal(err)
	}
	e.Store.Put("product", p.ID, p)
	cards := newFakeCards(&fakeBoard{cards: []forge.Card{{ID: 1696, Rev: 1, Title: "Transmitir nota de serviço", Type: "Bug", Project: "Produto"}}})
	e.Writer = cards
	run := &reachRunner{fakeRunner: e.Runner.(*fakeRunner), refuse: certificateRefusal()}
	e.Runner = run
	return e, run, cards, id
}

// An analysis that declares the request out of the reach of the platform ends the demand as refused
// (decision 117): the status of a demand given up with the refusal in its report, no stage after
// it, the reasons and the tag in its card also with the write back of the triage off, the card in
// the place of the refusal, the event, and a notice without the words of the agent. A person
// reopens it with a guidance, and the card hears of it.
func TestAnalysisRefusesARequestOutOfReach(t *testing.T) {
	e, run, cards, id := refusalFixture(t, true)
	// What the product declares out of reach goes from its repository to the prompt of the analysis.
	source := filepath.Join(filepath.Dir(e.Root), "source")
	os.MkdirAll(filepath.Join(source, core.ConfigDir), 0700)
	os.WriteFile(filepath.Join(source, core.ConfigDir, core.ReachFile), []byte("Fica fora: transmissão de nota de serviço e tudo que pede certificado digital.\n"), 0644)
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", "alcance do produto"}, {"push", load(t, e, id).Product.RepoURL, "main"}} {
		if _, err := gitops.Run(context.Background(), source, "", "", nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	chat := newChat(t)
	e.NotifyClient = chat.client()
	setHook(t, e, load(t, e, id).ProductID, testHook)
	e.e2eTick(t)
	e.writeBack(context.Background())
	d := load(t, e, id)
	if d.Status != core.GivenUp || !core.Refused(d) || d.Stage != core.Analysis || d.Error != "" {
		t.Fatalf("%s %s %q\n%s", d.Status, d.Stage, d.Error, events(t, e, id))
	}
	r := d.GivenUp
	if r.By != core.RefusedBy || r.ByKind != core.RefusedByKind || r.Reason != certificateRefusal().Reason || len(r.Refusal.Items) != 2 || r.Refusal.RunID == "" || r.Stage != core.Analysis || r.Iteration != 1 {
		t.Fatalf("%+v %+v", r, r.Refusal)
	}
	if len(run.analyses) != 1 || !run.analyses[0].Refusal {
		t.Fatal("the analysis was not told it may refuse", len(run.analyses))
	}
	for _, want := range []string{"FORA DO ALCANCE DESTA PLATAFORMA", "ORIENTAÇÃO DO PRODUTO SOBRE O ALCANCE (.praxis/alcance.md do repositório)", "Fica fora: transmissão de nota de serviço e tudo que pede certificado digital."} {
		if !strings.Contains(run.analyses[0].Prompt, want) {
			t.Fatal("prompt of the analysis without", want)
		}
	}
	// The card: the reasons and the tag of a card the Praxis did not take, then the place of the refusal.
	comment := strings.Join(cards.comments[1696], "\n")
	for _, want := range []string{core.RefusedMark, "Recusada pelo Praxis: Original demand.", "Motivo: O pedido é a transmissão da nota de serviço", "- Certificado ou credencial que a plataforma não tem: Assinar o lote da nota de serviço. O ambiente de teste não tem certificado A1.", "- Restrição declarada na orientação do produto:", "Praxis 2 · recusa da análise " + id} {
		if !strings.Contains(comment, want) {
			t.Fatalf("comment without %q:\n%s", want, comment)
		}
	}
	if len(cards.comments[1696]) != 1 || !core.Contains(cards.tags[1696], core.TagRejected) || core.Contains(cards.tags[1696], core.GivenUpTag) {
		t.Fatal(cards.comments[1696], cards.tags)
	}
	if n := d.CardNotes; len(n) != 1 || n[0].Pending() || n[0].Kind != core.CardNoteRefused || !n[0].Explicit || n[0].Card != 1696 {
		t.Fatalf("%+v", d.CardNotes)
	}
	if got := cards.moves; len(got) == 0 || got[len(got)-1] != "1696 New" {
		t.Fatal(got)
	}
	if m := d.CardMove; m == nil || m.Pending() || m.Moment != core.CardAtRefused || m.Column != "New" {
		t.Fatalf("%+v", d.CardMove)
	}
	if ev := eventsOf(t, e, id, "refused"); len(ev) != 1 || !strings.Contains(ev[0].Message, "Recusada pelo Praxis: Original demand.") || !strings.Contains(ev[0].Message, "O que impede:") {
		t.Fatal(ev)
	}
	if got := eventsOf(t, e, id, "given_up"); len(got) != 0 {
		t.Fatal("a refusal is no give-up of a person", got)
	}
	// The notice names the reasons by the closed list, never by what the agent wrote.
	e.noticeWG.Wait()
	sent := chat.messages()
	if len(sent) != 1 {
		t.Fatalf("%+v", sent)
	}
	if text := sent[0].text; !strings.Contains(text, "fora do alcance do Praxis") || !strings.Contains(text, "certificado ou credencial que a plataforma não tem; restrição declarada na orientação do produto") || strings.Contains(text, "nota de serviço") {
		t.Fatal(text)
	}
	// Nothing else runs for a refused demand.
	e.e2eTick(t)
	if len(run.analyses) != 1 || load(t, e, id).Status != core.GivenUp {
		t.Fatal("a refused demand ran again")
	}
	// A person reopens it with a guidance: back to the queue of the analysis, and the card is told.
	run.refuse = nil
	back, err := e.Reopen(id, "O ambiente de homologação da prefeitura já responde sem certificado.", "Bia")
	if err != nil || back.Status != "queued" || back.Stage != core.Analysis || core.Refused(back) {
		t.Fatal(err, back.Status, back.Stage)
	}
	e.writeBack(context.Background())
	if n := cards.comments[1696]; len(n) != 2 || !strings.Contains(n[1], "Bia") || !strings.Contains(n[1], core.TagRejected) {
		t.Fatal(n)
	}
	if ev := lastEvent(t, e, id, "reopened"); !strings.Contains(ev.Message, "Bia reabriu a demanda recusada pela análise") {
		t.Fatal(ev.Message)
	}
	e.e2eTick(t)
	if d := load(t, e, id); d.Status == core.GivenUp || len(run.analyses) != 2 || !strings.Contains(run.analyses[1].Prompt, "O ambiente de homologação da prefeitura já responde sem certificado.") {
		t.Fatalf("%s %d\n%s", d.Status, len(run.analyses), events(t, e, id))
	}
}

// With the refusal off in the product, the analysis is not asked about the reach, and a report that
// brings the field anyway refuses nothing: it is a blocked analysis as any other.
func TestRefusalOffRefusesNothing(t *testing.T) {
	e, run, cards, id := refusalFixture(t, false)
	e.e2eTick(t)
	e.writeBack(context.Background())
	d := load(t, e, id)
	if d.Status == core.GivenUp || d.GivenUp != nil || len(d.CardNotes) != 0 {
		t.Fatalf("%s %+v\n%s", d.Status, d.GivenUp, events(t, e, id))
	}
	if len(run.analyses) == 0 || run.analyses[0].Refusal || strings.Contains(run.analyses[0].Prompt, "FORA DO ALCANCE DESTA PLATAFORMA") {
		t.Fatal("the analysis was asked about the reach")
	}
	if len(cards.comments[1696]) != 0 || len(cards.tags[1696]) != 0 || len(eventsOf(t, e, id, "refused")) != 0 {
		t.Fatal(cards.comments, cards.tags)
	}
	for _, m := range cards.moves {
		if m == "1696 New" {
			t.Fatal(cards.moves)
		}
	}
}

// A demand without a card is refused all the same, with nothing to write; and an analysis that
// goes on in a product with the refusal on is an analysis as always.
func TestRefusalWithoutACardAndAnalysisThatGoesOn(t *testing.T) {
	e, run, cards, id := refusalFixture(t, true)
	d := load(t, e, id)
	d.External = nil
	e.Store.Put("demand", id, d)
	e.e2eTick(t)
	e.writeBack(context.Background())
	if d = load(t, e, id); !core.Refused(d) || len(d.CardNotes) != 0 || d.CardMove != nil || len(cards.calls) != 0 {
		t.Fatalf("%s %+v %v\n%s", d.Status, d.CardNotes, cards.calls, events(t, e, id))
	}

	e, run, _, id = refusalFixture(t, true)
	run.refuse = nil
	e.e2eTick(t)
	if d = load(t, e, id); d.Status == core.GivenUp || d.GivenUp != nil || d.Stage == core.Analysis && d.Status == "failed" {
		t.Fatalf("%s %s %s\n%s", d.Status, d.Stage, d.Error, events(t, e, id))
	}
	if !run.analyses[0].Refusal || !strings.Contains(run.analyses[0].Prompt, "FORA DO ALCANCE DESTA PLATAFORMA") || strings.Contains(run.analyses[0].Prompt, "ORIENTAÇÃO DO PRODUTO SOBRE O ALCANCE (") {
		t.Fatal("prompt of the analysis")
	}
}
