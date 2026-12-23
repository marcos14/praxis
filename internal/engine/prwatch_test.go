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
)

// fakePRs answers the state of the pull requests by address and records what it was asked.
type fakePRs struct {
	mu     sync.Mutex
	states map[string]core.PullRequestState
	err    error
	calls  []string
	// onAsk runs while the provider answers.
	onAsk func()
}

func (f *fakePRs) PullRequestState(_ context.Context, p core.Product, token, address string) (core.PullRequestState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, p.Repository+" "+address)
	if f.onAsk != nil {
		f.onAsk()
	}
	if f.err != nil {
		return core.PullRequestState{}, fmt.Errorf("%w (token %s)", f.err, token)
	}
	state, ok := f.states[address]
	if !ok {
		return core.PullRequestState{State: core.PROpen}, nil
	}
	return state, nil
}

func (f *fakePRs) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

const prAddress = "https://dev.azure.com/acme/Loja/_git/api/pullrequest/"

// prFixture is the fixture of the card flow with three demands that wait for the merge of their
// PRs (7, 8 and 9), the first one of the card 1696.
func prFixture(t *testing.T) (*Engine, *fakePRs, *fakeCards) {
	t.Helper()
	e, p, cards, id := cardFlowFixture(t)
	base := load(t, e, id)
	for i, n := range []string{"7", "8", "9"} {
		putDemand(t, e, base, "pr-"+n, func(d *core.Demand) {
			d.Product = p
			d.Status, d.Stage, d.PRURL, d.StartedAt = "pr_open", core.Publish, prAddress+n, core.Now()
			if i > 0 {
				d.External = nil
			}
		})
	}
	// The demand of the fixture of the flow stays out of the way.
	queued := base
	queued.Status = "paused"
	e.Store.Put("demand", id, queued)
	prs := &fakePRs{states: map[string]core.PullRequestState{}}
	e.PRs = prs
	return e, prs, cards
}

// prRound runs one round of the queue with the look at the PRs due, as the controller does.
func prRound(t *testing.T, e *Engine) {
	t.Helper()
	e.mu.Lock()
	e.prLooked = time.Time{}
	e.mu.Unlock()
	e.e2eTick(t)
}

// A PR a person completed in the provider (decision 111) ends the demand as merged: it leaves the
// wait for the merge, the history says who completed it and when, and its card goes to the place
// of that moment (decision 112). An abandoned one ends as abandoned. The ones still open stay,
// and none is asked again before its time.
func TestDemandFollowsItsPullRequest(t *testing.T) {
	e, prs, cards := prFixture(t)
	prs.states[prAddress+"7"] = core.PullRequestState{State: core.PRMerged, ClosedAt: "2026-12-21T14:02:11Z", ClosedBy: "Ana Souza"}
	prs.states[prAddress+"8"] = core.PullRequestState{State: core.PRClosed, ClosedAt: "2026-12-02T09:00:00Z", ClosedBy: "Rui"}
	prRound(t, e)
	merged, abandoned, open := load(t, e, "pr-7"), load(t, e, "pr-8"), load(t, e, "pr-9")
	if merged.Status != core.Merged || merged.PR == nil || merged.PR.State != core.PRMerged || merged.PR.ClosedBy != "Ana Souza" || merged.PR.SeenAt == "" || merged.PR.Error != "" {
		t.Fatalf("%s %+v", merged.Status, merged.PR)
	}
	if lane, _ := core.Lane(merged); lane != "" || !core.Finished(merged) {
		t.Fatal("a merged demand still waits for the merge")
	}
	if ev := lastEvent(t, e, "pr-7", "pr_merged"); !strings.Contains(ev.Message, "PR/MR concluído no provedor por Ana Souza em 21/12/2026: a entrega está na branch main e a demanda deixa de aguardar o merge.") || !strings.Contains(ev.Message, prAddress+"7") {
		t.Fatal(ev.Message)
	}
	if abandoned.Status != core.PRAbandoned || abandoned.PR.State != core.PRClosed {
		t.Fatalf("%s %+v", abandoned.Status, abandoned.PR)
	}
	if ev := lastEvent(t, e, "pr-8", "pr_abandoned"); !strings.Contains(ev.Message, "PR/MR abandonado no provedor por Rui em 02/12/2026, sem merge") || !strings.Contains(ev.Message, "Conferir o PR agora") {
		t.Fatal(ev.Message)
	}
	if open.Status != "pr_open" || open.PR == nil || open.PR.State != core.PROpen || open.UpdatedAt != load(t, e, "pr-9").UpdatedAt {
		t.Fatalf("%s %+v", open.Status, open.PR)
	}
	if got := eventsOf(t, e, "pr-9", "pr_merged", "pr_abandoned", "pr_check_failed", "pr_reopened"); len(got) != 0 {
		t.Fatal(got)
	}
	if prs.asked() != 3 {
		t.Fatal(prs.calls)
	}
	// The card of the merged demand goes to the place of the merge, in the same round or the next.
	e.writeBack(context.Background())
	if got := strings.Join(cards.moves, "|"); got != "1696 Concluído" {
		t.Fatal(got, events(t, e, "pr-7"))
	}
	if m := load(t, e, "pr-7").CardMove; m == nil || m.Pending() || m.Moment != core.CardAtMerged {
		t.Fatalf("%+v", m)
	}
	// The abandoned one moves no card, and the demands without a card none either.
	if load(t, e, "pr-8").CardMove != nil || load(t, e, "pr-9").CardMove != nil {
		t.Fatal("a card moved without a place")
	}
	// Before its time nothing is asked again; the ended ones are never asked again by the engine.
	prRound(t, e)
	if prs.asked() != 3 {
		t.Fatal("asked again before its time", prs.calls)
	}
	e.mu.Lock()
	for id := range e.prChecked {
		e.prChecked[id] = time.Now().Add(-2 * prCheckEvery)
	}
	e.mu.Unlock()
	prRound(t, e)
	if prs.asked() != 4 || !strings.HasSuffix(prs.calls[3], prAddress+"9") {
		t.Fatal(prs.calls)
	}
	e.mu.Lock()
	kept := len(e.prChecked)
	e.mu.Unlock()
	if kept != 1 {
		t.Fatal("the checks of the ended demands are forgotten:", kept)
	}
}

// A check that fails changes nothing but its error: the demand keeps waiting for the merge, the
// failure is visible without the token and said once, and a check that works clears it.
func TestPullRequestCheckFailureIsVisibleAndChangesNothing(t *testing.T) {
	e, prs, _ := prFixture(t)
	prs.err = errors.New("o provedor não aceitou o token do produto para ler o PR/MR")
	prRound(t, e)
	d := load(t, e, "pr-9")
	if d.Status != "pr_open" || d.PR == nil || !strings.Contains(d.PR.Error, "não aceitou o token") || strings.Contains(d.PR.Error, "pat-do-produto-de-teste") || d.PR.ErrorAt == "" || d.PR.State != "" {
		t.Fatalf("%s %+v", d.Status, d.PR)
	}
	failed := eventsOf(t, e, "pr-9", "pr_check_failed")
	if len(failed) != 1 || !strings.Contains(failed[0].Message, "A demanda continua aguardando o merge") || strings.Contains(failed[0].Message, "pat-do-produto-de-teste") {
		t.Fatal(failed)
	}
	since := d.PR.ErrorAt
	e.mu.Lock()
	e.prChecked = map[string]time.Time{}
	e.mu.Unlock()
	prRound(t, e)
	if got := eventsOf(t, e, "pr-9", "pr_check_failed"); len(got) != 1 || load(t, e, "pr-9").PR.ErrorAt != since {
		t.Fatal("the same failure said twice", got)
	}
	prs.err = nil
	prs.states[prAddress+"9"] = core.PullRequestState{State: core.PRMerged}
	e.mu.Lock()
	e.prChecked = map[string]time.Time{}
	e.mu.Unlock()
	prRound(t, e)
	if d = load(t, e, "pr-9"); d.Status != core.Merged || d.PR.Error != "" || d.PR.ErrorAt != "" {
		t.Fatalf("%s %+v", d.Status, d.PR)
	}
	if ev := lastEvent(t, e, "pr-9", "pr_merged"); !strings.Contains(ev.Message, "PR/MR concluído no provedor: a entrega") {
		t.Fatal(ev.Message)
	}
}

// A person asks for the check now: of a demand that waits for the merge, or of one whose PR was
// abandoned, which comes back when the PR was reactivated in the provider. A merged one, or a
// demand without a PR, has nothing to check.
func TestCheckPullRequestNow(t *testing.T) {
	e, prs, _ := prFixture(t)
	ctx := context.Background()
	d, err := e.CheckPullRequest(ctx, "pr-9", "Ana")
	if err != nil || d.Status != "pr_open" || d.PR.State != core.PROpen {
		t.Fatal(d.Status, err)
	}
	if ev := lastEvent(t, e, "pr-9", "pr_checked"); !strings.Contains(ev.Message, "Ana pediu a conferência do PR/MR no provedor: continua aberto.") {
		t.Fatal(ev.Message)
	}
	prs.states[prAddress+"9"] = core.PullRequestState{State: core.PRClosed, ClosedBy: "Rui"}
	if d, err = e.CheckPullRequest(ctx, "pr-9", "Ana"); err != nil || d.Status != core.PRAbandoned {
		t.Fatal(d.Status, err)
	}
	if ev := lastEvent(t, e, "pr-9", "pr_abandoned"); !strings.Contains(ev.Message, "Conferência pedida por Ana.") {
		t.Fatal(ev.Message)
	}
	// The engine no longer asks about it; a person does, and the PR is still abandoned.
	prRound(t, e)
	asked := prs.asked()
	if d, err = e.CheckPullRequest(ctx, "pr-9", "Ana"); err != nil || d.Status != core.PRAbandoned || prs.asked() != asked+1 {
		t.Fatal(d.Status, err, prs.calls)
	}
	// Reactivated in the provider: the demand waits for the merge again.
	prs.states[prAddress+"9"] = core.PullRequestState{State: core.PROpen}
	if d, err = e.CheckPullRequest(ctx, "pr-9", "Ana"); err != nil || d.Status != "pr_open" || d.PR.State != core.PROpen || d.PR.ClosedBy != "" {
		t.Fatal(d.Status, err)
	}
	if ev := lastEvent(t, e, "pr-9", "pr_reopened"); !strings.Contains(ev.Message, "volta a aguardar o merge") {
		t.Fatal(ev.Message)
	}
	if lane, group := core.Lane(d); lane != string(core.Publish) || group != "merge" {
		t.Fatal(lane, group)
	}
	prs.states[prAddress+"9"] = core.PullRequestState{State: core.PRMerged}
	if d, err = e.CheckPullRequest(ctx, "pr-9", "Ana"); err != nil || d.Status != core.Merged {
		t.Fatal(d.Status, err)
	}
	if _, err = e.CheckPullRequest(ctx, "pr-9", "Ana"); !errors.Is(err, ErrNoPullRequest) {
		t.Fatal(err)
	}
	if _, err = e.CheckPullRequest(ctx, "do-card", "Ana"); !errors.Is(err, ErrNoPullRequest) {
		t.Fatal(err)
	}
	if _, err = e.CheckPullRequest(ctx, "nao-existe", "Ana"); err == nil {
		t.Fatal("unknown demand")
	}
	// The failure of the provider comes back to who asked, without the token, and stays in the demand.
	prs.err = errors.New("API azure respondeu HTTP 500")
	if d, err = e.CheckPullRequest(ctx, "pr-8", "Ana"); err == nil || d.Status != "pr_open" || !strings.Contains(d.PR.Error, "HTTP 500") || !strings.Contains(err.Error(), "HTTP 500") || strings.Contains(err.Error(), "pat-do-produto-de-teste") {
		t.Fatal(d.Status, err)
	}
	if ev := lastEvent(t, e, "pr-8", "pr_check_failed"); !strings.Contains(ev.Message, "continua aguardando o merge e a conferência é repetida") {
		t.Fatal(ev.Message)
	}
	// Of an abandoned one, the failure does not say that the demand waits for the merge.
	gone := load(t, e, "pr-7")
	gone.Status = core.PRAbandoned
	e.Store.Put("demand", gone.ID, gone)
	if d, err = e.CheckPullRequest(ctx, "pr-7", "Ana"); err == nil || d.Status != core.PRAbandoned {
		t.Fatal(d.Status, err)
	}
	if ev := lastEvent(t, e, "pr-7", "pr_check_failed"); strings.Contains(ev.Message, "aguardando o merge") || !strings.Contains(ev.Message, "continua como PR abandonado; a conferência só é repetida a pedido") {
		t.Fatal(ev.Message)
	}
	// The demand changes while the provider answers (the pass of the engine got there first): the
	// answer is not applied, the person receives the demand as it is and no check is recorded.
	prs.err = nil
	prs.onAsk = func() {
		prs.onAsk = nil
		now := load(t, e, "pr-8")
		now.Status = core.Merged
		e.Store.Put("demand", now.ID, now)
	}
	checked := len(eventsOf(t, e, "pr-8", "pr_checked", "pr_merged"))
	if d, err = e.CheckPullRequest(ctx, "pr-8", "Ana"); err != nil || d.Status != core.Merged {
		t.Fatal(d.Status, err)
	}
	if got := len(eventsOf(t, e, "pr-8", "pr_checked", "pr_merged")); got != checked {
		t.Fatal("a check that was not applied was recorded")
	}
	e.PRs = nil
	if _, err = e.CheckPullRequest(ctx, "pr-9", "Ana"); !errors.Is(err, ErrNoPullRequestReader) {
		t.Fatal(err)
	}
	// Without a reader the round of the queue asks nothing and fails nothing.
	prRound(t, e)
}

// Control refuses the actions of the flow on a demand whose PR ended, saying how it ended.
func TestControlOnAnEndedPullRequest(t *testing.T) {
	e, prs, _ := prFixture(t)
	prs.states[prAddress+"7"] = core.PullRequestState{State: core.PRMerged}
	prs.states[prAddress+"8"] = core.PullRequestState{State: core.PRClosed}
	prRound(t, e)
	if err := e.Control("pr-7", "retry", "Ana"); err == nil || !strings.Contains(err.Error(), "PR já concluído no provedor") {
		t.Fatal(err)
	}
	if err := e.Control("pr-8", "cancel", "Ana"); err == nil || !strings.Contains(err.Error(), "PR abandonado no provedor") {
		t.Fatal(err)
	}
	if Movable(load(t, e, "pr-7")) || Guidable(load(t, e, "pr-8")) {
		t.Fatal("an ended demand is neither moved nor guided")
	}
}
