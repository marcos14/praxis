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
// acceptance of the rule. Development, testing and review that stop only for such problems
// also wait here, in their stage.

var ErrNoPreexisting = errors.New("a demanda não está aguardando decisão sobre problema preexistente")

// holdPreexisting holds a bug for a human after its analysis. The caller saves the demand.
func (e *Engine) holdPreexisting(d *core.Demand) {
	d.Status, d.Error = core.PreexistingPending, ""
	e.waitHuman(*d, core.PreexistingPending, preexistingMessage(*d))
}

// declarePreexisting records the problems a stage after the analysis stopped for (verdict
// blocked) and holds the demand for a human. Development that delivered code (already applied
// by the caller) is complete: the demand waits before the testing. The caller saves.
func (e *Engine) declarePreexisting(d *core.Demand, r core.Run, a core.Agent, report core.Report) {
	if d.Preexisting == nil {
		d.Preexisting = &core.PreexistingBlock{}
	}
	for _, p := range report.Preexisting {
		d.Preexisting.Items = append(d.Preexisting.Items, core.PreexistingItem{Preexisting: p})
	}
	d.Preexisting.Stage, d.Preexisting.RunID, d.Preexisting.AgentID, d.Preexisting.CreatedAt = d.Stage, r.ID, a.ID, core.Now()
	e.Store.Event(d.ID, "preexisting", fmt.Sprintf("A etapa de %s parou só por problema anterior à demanda: %s", stageLabels[d.Stage], report.Summary))
	if d.Stage == core.Development && r.OutputSHA != "" {
		d.Stage = core.Testing
	}
	e.holdPreexisting(d)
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
	who := "A análise"
	if core.PreexistingLater(d) {
		who = "A etapa de " + stageLabels[d.Preexisting.Stage]
	}
	return fmt.Sprintf(who+" encontrou %d problema(s) anterior(es) à demanda que impedem a entrega: %s. Um humano decide, para cada um, ignorar nesta demanda e tratar separadamente ou resolver nesta demanda. Ignorar não aprova a entrega: falhas de verificações obrigatórias exigem decisão delimitada válida e os casos continuam sendo executados.", len(problems), strings.Join(problems, "; "))
}

// DecidePreexisting records the human choices on the preexisting problems of a demand held for
// them (one per undecided problem, in order: core.PreexistingIgnore or core.PreexistingResolve).
// text, optional, explains the choice. Held after the analysis, the demand goes to
// development. Held by a later stage, it goes on in that stage when every problem is ignored
// and back to development, as a new cycle, when one is to be resolved.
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
	if _, ok := e.active[id]; !ok && core.ContractWaiting(d) {
		// Under the contract (decision 99) the route answers its part; the demand waits for the rest.
		return e.contractPart(d, core.QuestionPreexisting, choices, text, by)
	}
	if _, ok := e.active[id]; ok || d.Status != core.PreexistingPending || !core.PreexistingUndecided(d) {
		return d, ErrNoPreexisting
	}
	pending := map[int]bool{}
	for i, it := range d.Preexisting.Items {
		pending[i] = it.Decision == ""
	}
	if err := e.validatePreexistingChoices(&d, choices); err != nil {
		return d, err
	}
	message, err := core.DecidePreexisting(&d, choices, text, by)
	if err != nil {
		return d, err
	}
	d.Status, d.Error = "queued", ""
	if !core.PreexistingLater(d) {
		d.Stage = core.Development
	} else {
		resolve := []string{}
		for i, it := range d.Preexisting.Items {
			if pending[i] && it.Decision == core.PreexistingResolve {
				resolve = append(resolve, "Resolver o problema anterior à demanda (decisão humana): "+strings.Join(strings.Fields(it.Problem), " "))
			}
		}
		if len(resolve) > 0 {
			e.Store.Event(id, "preexisting_decided", message)
			message = ""
			e.rework(&d, resolve)
		}
	}
	d.UpdatedAt = core.Now()
	if err = e.Store.Put("demand", id, d); err != nil {
		return d, err
	}
	if message == "" {
		return d, nil
	}
	return d, e.Store.Event(id, "preexisting_decided", message+linkWaitNote(d))
}
