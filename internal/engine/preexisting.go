package engine

import (
	"errors"
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// Preexisting problems (decision 35, core/preexisting.go): the analysis of a bug that declared
// problems older than the demand, and no business rule block, stops here for a human; the
// improvement decides them with the approval of the proposal and the blocked bug with the
// acceptance of the rule.

var ErrNoPreexisting = errors.New("a demanda não está aguardando decisão sobre problema preexistente")

// holdPreexisting holds a bug for a human after its analysis. The caller saves the demand.
func (e *Engine) holdPreexisting(d *core.Demand) {
	d.Status, d.Error = core.PreexistingPending, ""
	e.waitHuman(*d, core.PreexistingPending, preexistingMessage(*d))
}

// preexistingMessage is the notice of the stop.
func preexistingMessage(d core.Demand) string {
	problems := []string{}
	if d.Preexisting != nil {
		for _, it := range d.Preexisting.Items {
			if it.Decision == "" {
				p := strings.Join(strings.Fields(it.Problem), " ")
				if len(it.Checks) > 0 {
					p += " (faz falhar " + strings.Join(it.Checks, ", ") + ")"
				}
				problems = append(problems, p)
			}
		}
	}
	return fmt.Sprintf("A análise encontrou %d problema(s) anterior(es) à demanda que impedem a entrega: %s. Um humano decide, para cada um, ignorar (tratado fora do Praxis, com a verificação dispensada nesta demanda) ou resolver nesta demanda.", len(problems), strings.Join(problems, "; "))
}

// DecidePreexisting records the human choices on the preexisting problems of a bug held after
// its analysis (one per undecided problem, in order: core.PreexistingIgnore or
// core.PreexistingResolve) and sends it to development. text, optional, explains the choice.
func (e *Engine) DecidePreexisting(id string, choices []string, text, by string) (core.Demand, error) {
	text, err := core.CleanDecisionText(text, false)
	if err != nil {
		return core.Demand{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return d, err
	}
	if _, ok := e.active[id]; ok || d.Status != core.PreexistingPending || !core.PreexistingUndecided(d) {
		return d, ErrNoPreexisting
	}
	message, err := core.DecidePreexisting(&d, choices, text, by)
	if err != nil {
		return d, err
	}
	d.Stage, d.Status, d.Error = core.Development, "queued", ""
	d.UpdatedAt = core.Now()
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	return d, e.Store.Event(id, "preexisting_decided", message+linkWaitNote(d))
}
