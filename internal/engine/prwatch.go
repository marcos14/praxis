package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

// The pull request of a demand after it opens (decision 111). The Praxis opens the PR/MR and never
// merges it; until this decision nothing read what a person did with it in the provider, and a
// demand stayed "PR aberto" for good, also after the merge. Here the engine asks the provider for
// the state of the PR/MR of every demand that waits for its merge, a few minutes apart, and the
// demand follows the answer: completed, it ends as merged (core.Merged) and leaves the wait for the
// merge; closed without a merge, it ends as abandoned (core.PRAbandoned). A check that fails
// changes nothing but its error, visible in the demand, and the next one tries again. A person may
// ask for the check now (CheckPullRequest), which also brings back a demand whose PR/MR was
// reactivated in the provider.

// PullRequestReader reads the state of the pull requests (forge.Client).
type PullRequestReader interface {
	PullRequestState(ctx context.Context, p core.Product, token, address string) (core.PullRequestState, error)
}

const (
	// prLookEvery is the time between two looks at the demands that wait for a merge.
	prLookEvery = time.Minute
	// prCheckEvery is the time between two checks of the PR/MR of the same demand.
	prCheckEvery = 10 * time.Minute
	// prPassTime bounds one pass of checks; what did not fit goes in the next.
	prPassTime = 2 * time.Minute
	// prCheckTime bounds the check a person asks for.
	prCheckTime = 30 * time.Second
)

// ErrNoPullRequest: the demand has no PR/MR whose state can be asked.
var ErrNoPullRequest = errors.New("esta demanda não tem PR/MR aberto ou abandonado para conferir")

// errPRMoved: the demand changed while the provider answered, so the answer was not applied.
var errPRMoved = errors.New("a demanda mudou durante a conferência do PR/MR")

// ErrNoPullRequestReader: the installation has no client of the providers.
var ErrNoPullRequestReader = errors.New("a conferência do PR/MR não está disponível nesta instalação")

// prTick starts a pass of the checks of the PRs/MRs when one is due and none runs. The caller
// holds mu and gives the demands it has just read.
func (e *Engine) prTick(ctx context.Context, ds []core.Demand) {
	if e.PRs == nil || e.prWatching || time.Since(e.prLooked) < prLookEvery {
		return
	}
	e.prLooked = time.Now()
	if e.prChecked == nil {
		e.prChecked = map[string]time.Time{}
	}
	// The demands whose check is due, the ones never checked by this run first, then the ones
	// checked longest ago: a pass that runs out of time leaves the freshest for the next.
	due, waiting := []string{}, map[string]bool{}
	for _, d := range ds {
		if !core.PRWatched(d) {
			continue
		}
		waiting[d.ID] = true
		if last, ok := e.prChecked[d.ID]; !ok || time.Since(last) >= prCheckEvery {
			due = append(due, d.ID)
		}
	}
	for id := range e.prChecked {
		if !waiting[id] {
			delete(e.prChecked, id)
		}
	}
	if len(due) == 0 {
		return
	}
	sort.SliceStable(due, func(i, j int) bool { return e.prChecked[due[i]].Before(e.prChecked[due[j]]) })
	e.prWatching = true
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		pass, cancel := context.WithTimeout(ctx, prPassTime)
		defer cancel()
		for _, id := range due {
			if pass.Err() != nil {
				break
			}
			e.checkPR(pass, id, "")
		}
		e.mu.Lock()
		e.prWatching = false
		e.mu.Unlock()
	}()
}

// prToken is the credential the PR/MR of d is read with: the one of the product as registered now,
// or the one the demand froze when the product is gone.
func (e *Engine) prToken(d core.Demand) (string, error) {
	id := e.currentProduct(d).CredentialID
	if id == "" {
		id = d.Product.CredentialID
	}
	if id == "" {
		return "", errors.New("o produto não tem credencial cadastrada: o token do provedor fica no cadastro do produto")
	}
	token, err := e.Vault.Get(id)
	if err != nil {
		return "", errors.New("não foi possível ler a credencial do produto")
	}
	return token, nil
}

// checkPR asks the provider for the state of the PR/MR of one demand and applies the answer. by is
// the person who asked for the check; empty in the pass of the engine. It answers the demand as it
// is afterwards and whether its status changed. The error of a check that failed is the message
// recorded in the demand, without secrets; errPRMoved says the answer was not applied.
func (e *Engine) checkPR(ctx context.Context, id, by string) (core.Demand, bool, error) {
	e.mu.Lock()
	var d core.Demand
	err := e.Store.Get("demand", id, &d)
	if err == nil && e.prChecked != nil {
		e.prChecked[id] = time.Now()
	}
	e.mu.Unlock()
	if err != nil {
		return d, false, err
	}
	if !core.PRWatched(d) && (by == "" || !core.PRCheckable(d)) {
		return d, false, ErrNoPullRequest
	}
	address := d.PRURL
	token, err := e.prToken(d)
	var state core.PullRequestState
	if err == nil {
		// The PR/MR is in the repository the demand froze, whatever the registration says now.
		state, err = e.PRs.PullRequestState(ctx, d.Product, token, address)
	}
	if err != nil && ctx.Err() != nil {
		// The controller is stopping or the pass ran out of time: nothing failed.
		return d, false, ctx.Err()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if getErr := e.Store.Get("demand", id, &d); getErr != nil {
		return d, false, getErr
	}
	if d.PRURL != address || !core.PRCheckable(d) || (by == "" && !core.PRWatched(d)) {
		// The demand changed while the provider answered: the answer is of another moment.
		return d, false, errPRMoved
	}
	if d.PR == nil {
		d.PR = &core.PullRequest{}
	}
	now := core.Now()
	if err != nil {
		message := security.Redact(err.Error(), security.CredentialValues(token)...)
		failed := errors.New(message)
		if d.PR.Error == message {
			return d, false, failed
		}
		if d.PR.Error == "" {
			d.PR.ErrorAt = now
		}
		d.PR.Error = message
		// Only a demand that waits for the merge is asked again by the engine.
		after := "A demanda continua aguardando o merge e a conferência é repetida."
		if d.Status == core.PRAbandoned {
			after = "A demanda continua como PR abandonado; a conferência só é repetida a pedido."
		}
		e.Store.Event(id, "pr_check_failed", fmt.Sprintf("O Praxis não conseguiu conferir no provedor o estado do PR/MR: %s %s", sentence(message), after))
		if putErr := e.Store.Put("demand", id, d); putErr != nil {
			slog.Error("persistência da conferência do PR", "id", id, "erro", putErr)
		}
		return d, false, failed
	}
	status := core.PRStatus(state.State)
	if d.Status == status && d.PR.State == state.State && d.PR.Error == "" {
		return d, false, nil
	}
	changed := d.Status != status
	if d.PR.State != state.State {
		d.PR.SeenAt = now
	}
	d.PR.PullRequestState, d.PR.Error, d.PR.ErrorAt = state, "", ""
	if changed {
		asked := ""
		if by != "" {
			asked = " Conferência pedida por " + by + "."
		}
		switch status {
		case core.Merged:
			d.Status, d.Error = core.Merged, ""
			e.Store.Event(id, "pr_merged", fmt.Sprintf("PR/MR concluído no provedor%s: a entrega está na branch %s e a demanda deixa de aguardar o merge.%s %s", core.PRClosing(state), d.Product.TargetBranch, asked, d.PRURL))
			// The card follows the demand to the place of this moment (decision 112, cardmove.go).
			e.wantCardMove(&d, core.CardAtMerged)
		case core.PRAbandoned:
			d.Status, d.Error = core.PRAbandoned, ""
			e.Store.Event(id, "pr_abandoned", fmt.Sprintf("PR/MR abandonado no provedor%s, sem merge: a demanda deixa de aguardar o merge. Se ele for reativado no provedor, “Conferir o PR agora” traz a demanda de volta.%s %s", core.PRClosing(state), asked, d.PRURL))
		default:
			d.Status, d.Error = "pr_open", ""
			e.Store.Event(id, "pr_reopened", fmt.Sprintf("O PR/MR foi reativado no provedor: a demanda volta a aguardar o merge.%s %s", asked, d.PRURL))
		}
		d.UpdatedAt = now
	}
	if putErr := e.Store.Put("demand", id, d); putErr != nil {
		slog.Error("persistência da conferência do PR", "id", id, "erro", putErr)
		return d, false, putErr
	}
	return d, changed, nil
}

// CheckPullRequest asks the provider now for the state of the PR/MR of a demand, for a person: of
// one that waits for the merge, or of one whose PR/MR was abandoned (reactivated in the provider,
// it brings the demand back). The answer is the demand as it is afterwards; an error of the
// provider is recorded in it and returned.
func (e *Engine) CheckPullRequest(ctx context.Context, id, by string) (core.Demand, error) {
	if e.PRs == nil {
		return core.Demand{}, ErrNoPullRequestReader
	}
	ctx, cancel := context.WithTimeout(ctx, prCheckTime)
	defer cancel()
	d, changed, err := e.checkPR(ctx, id, by)
	if errors.Is(err, errPRMoved) {
		// Another check, or a person, changed the demand meanwhile: the answer is the demand as it is.
		return d, nil
	}
	if err == nil && !changed {
		// A change of the demand has its own event, which names who asked.
		e.Store.Event(id, "pr_checked", fmt.Sprintf("%s pediu a conferência do PR/MR no provedor: continua %s.", by, core.PRStateNames[prStateOf(d)]))
	}
	return d, err
}

// prStateOf is the state of the PR/MR of a demand as its status says it.
func prStateOf(d core.Demand) string {
	switch d.Status {
	case core.Merged:
		return core.PRMerged
	case core.PRAbandoned:
		return core.PRClosed
	}
	return core.PROpen
}
