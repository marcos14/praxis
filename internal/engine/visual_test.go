package engine

import (
	"context"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"path/filepath"
	"strings"
	"testing"
)

// visualRunner answers the analysis of an improvement with a numbered proposal and, when screens
// is set, the screens the executor validated (runner.visualScreens); it keeps every request.
type visualRunner struct {
	*proposalRunner
	screens  bool
	requests map[core.Stage]runner.Request
}

func (v *visualRunner) Execute(ctx context.Context, r runner.Request) (runner.Result, error) {
	if v.requests == nil {
		v.requests = map[core.Stage]runner.Request{}
	}
	v.requests[r.Run.Stage] = r
	res, err := v.proposalRunner.Execute(ctx, r)
	if r.Run.Stage == core.Analysis && v.screens {
		n := v.analyses
		res.Screens = []core.Screen{{Title: fmt.Sprintf("Vendas v%d", n), Description: "Novo botão", After: fmt.Sprintf("proposta-visual/depois-%d.png", n), Marks: []core.Mark{{N: 1, Text: "botão"}}}}
	}
	return res, err
}

// A visual proposal asked for: an approved analysis without validated screens is refused; each
// analysis that delivers one is a version with its screens in its run; a return with images and
// the request for a visual proposal reach the next analysis; once approved, the screens of the
// latest version go to development, testing and review, from the run that produced them.
func TestVisualProposalVersionsAndDelivery(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	vr := &visualRunner{proposalRunner: &proposalRunner{fakeRunner: f}}
	e.Runner = vr
	d.Kind, d.VisualProposal = core.Improvement, true
	ctx := context.Background()
	if err := e.Step(ctx, d, a); err == nil || !strings.Contains(err.Error(), "proposta visual pedida e não entregue") {
		t.Fatal("analysis without screens accepted:", err)
	}
	if d.Proposal != nil || d.Stage != core.Analysis {
		t.Fatalf("%+v", d)
	}
	vr.screens = true
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if d.Status != core.AwaitingApproval || len(d.Proposal.Screens) != 1 || d.Proposal.Screens[0].Title != "Vendas v2" {
		t.Fatalf("%+v", d.Proposal)
	}
	first := d.Proposal.RunID
	if vr.requests[core.Analysis].Screens != "" || vr.requests[core.Analysis].Returns != "" {
		t.Fatal("first analysis received screens or returns")
	}
	e.Store.Put("demand", d.ID, d)
	returned, err := e.ReturnProposal(d.ID, core.ProposalReturn{Text: "Falta a coluna.", By: "Ana", ID: "ret1", Images: []core.ReturnImage{{Name: "01-print.png", Size: 10}}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if returned.ProposalReturns[0].Visual {
		t.Fatal("visual request recorded on a demand that already asked for it")
	}
	*d = returned
	d.Status = "running"
	if err = e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	second := vr.requests[core.Analysis]
	if second.Returns != core.ReturnImagesDir(e.Root, d.ID) || second.Screens != filepath.Join(e.Root, "runs", first, "output") {
		t.Fatalf("second analysis: returns %q screens %q", second.Returns, second.Screens)
	}
	if !strings.Contains(second.Prompt, "PROPOSTA VISUAL") || !strings.Contains(second.Prompt, "/input/devolucoes/1/01-print.png") || !strings.Contains(second.Prompt, "Telas da proposta anterior") {
		t.Fatal(second.Prompt)
	}
	// Two versions, each with its screens in its run.
	runs, _ := e.Store.Runs(d.ID)
	versions := []string{}
	for _, r := range runs {
		if r.Stage == core.Analysis && r.Status == "passed" {
			versions = append(versions, r.Screens[0].Title)
		}
	}
	if len(versions) != 2 || !core.Contains(versions, "Vendas v2") || !core.Contains(versions, "Vendas v3") || d.Proposal.Screens[0].Title != "Vendas v3" {
		t.Fatal(versions, d.Proposal.Screens)
	}
	latest := d.Proposal.RunID
	e.Store.Put("demand", d.ID, d)
	approved, err := e.ApproveProposal(d.ID, "Bruno")
	if err != nil {
		t.Fatal(err)
	}
	*d = approved
	for _, stage := range []core.Stage{core.Development, core.Testing, core.Review} {
		if err = e.Step(ctx, d, stageAgent(a, d.Stage)); err != nil {
			t.Fatal(stage, err)
		}
		e.Store.Put("demand", d.ID, d)
		r := vr.requests[stage]
		if r.Screens != filepath.Join(e.Root, "runs", latest, "output") || !strings.Contains(r.Prompt, "Telas aprovadas") || !strings.Contains(r.Prompt, "/input/proposta-visual/depois-3.png") || strings.Contains(r.Prompt, "depois-2.png") {
			t.Fatal(stage, r.Screens, r.Prompt)
		}
		if strings.Contains(r.Prompt, "/input/devolucoes") {
			t.Fatal("return images reached", stage)
		}
	}
	if !strings.Contains(vr.requests[core.Review].Prompt, "COMPARAÇÃO COM AS TELAS APROVADAS") || !strings.Contains(vr.requests[core.Testing].Prompt, "use-as para derivar casos") || !strings.Contains(vr.requests[core.Development].Prompt, "Siga também as telas aprovadas") {
		t.Fatal("stage notes about the approved screens missing")
	}
}

// Without a visual proposal nothing about screens changes; a return can ask for one, and from then
// on the analysis must deliver it.
func TestReturnCanAskForAVisualProposal(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	vr := &visualRunner{proposalRunner: &proposalRunner{fakeRunner: f}}
	e.Runner = vr
	d.Kind = core.Improvement
	ctx := context.Background()
	if err := e.Step(ctx, d, a); err != nil {
		t.Fatal(err)
	}
	if p := vr.requests[core.Analysis].Prompt; strings.Contains(p, "PROPOSTA VISUAL") || !strings.Contains(p, "A proposta visual não foi pedida") || len(d.Proposal.Screens) != 0 {
		t.Fatal(p)
	}
	e.Store.Put("demand", d.ID, d)
	returned, err := e.ReturnProposal(d.ID, core.ProposalReturn{Text: "Quero ver as telas.", By: "Ana"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !returned.VisualProposal || !returned.ProposalReturns[0].Visual || vr.requests[core.Analysis].Returns != "" {
		t.Fatalf("%+v", returned)
	}
	if kinds := eventKinds(t, e, d.ID); !strings.Contains(kinds, "proposal_returned") {
		t.Fatal(kinds)
	}
	*d = returned
	d.Status = "running"
	if err = e.Step(ctx, d, a); err == nil || !strings.Contains(err.Error(), "proposta visual pedida") {
		t.Fatal("analysis without screens accepted after the request:", err)
	}
	if p := vr.requests[core.Analysis].Prompt; !strings.Contains(p, "PROPOSTA VISUAL") || !strings.Contains(p, "Nesta devolução, o humano passou a pedir proposta visual.") {
		t.Fatal(p)
	}
}
