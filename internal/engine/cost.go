package engine

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// The cost ceiling of a demand (decision 97; core/cost.go). The limit of cycles of the product stops the
// demand no more: rework goes on until the ceiling of the demand, in cycles or in hours of execution,
// and there it stops for a person, with the cause cost. Only a person extends it or ends the demand.

// costOn says whether the cost ceiling governs d at this step.
func costOn(d core.Demand) bool { return d.CostCeiling }

// runCostMS is the time of execution of a stage run r (core/cost.go): the agent with its reopenings, the
// official checks with the rounds on the base, and the recovery after a time limit. A run from before
// the times of its phases counts by its start and end; one still running, by its start until now.
func runCostMS(r core.Run, now time.Time) int64 {
	t := r.Times
	if spent := t.AgentMS + t.GatesMS + t.RecoveryMS; spent > 0 {
		return spent
	}
	start := parseStamp(r.StartedAt)
	if start.IsZero() {
		return 0
	}
	end := parseStamp(r.FinishedAt)
	if end.IsZero() {
		if r.Status != "running" {
			return 0
		}
		end = now
	}
	if !end.After(start) {
		return 0
	}
	return end.Sub(start).Milliseconds()
}

// costHours is the time of execution spent by d after its analysis: its stage runs of development,
// testing, review and publication, and its arbitrations. A demand already running when the ceiling was
// turned on counts what it spent before.
func costHours(d core.Demand, runs []core.Run, now time.Time) float64 {
	ms := int64(0)
	running := map[string]bool{}
	for _, r := range runs {
		if r.DemandID != d.ID || !core.IsStage(r.Stage) || r.Stage == core.Analysis {
			continue
		}
		running[r.ID] = r.Status == "running"
		ms += runCostMS(r, now)
	}
	for _, a := range d.Arbitrations {
		// The run still going counts by the clock, with its arbitration in it.
		if !running[a.RunID] {
			ms += a.DurationMS
		}
	}
	return float64(ms) / 3_600_000
}

// measureCost refreshes the spending of d against its ceiling; runs are its runs (nil: read them).
func (e *Engine) measureCost(d *core.Demand, runs []core.Run) {
	if runs == nil {
		runs, _ = e.Store.Runs(d.ID)
	}
	cycles, hours := d.Product.CostCeiling()
	c := core.CostState{}
	if d.Cost != nil {
		c = *d.Cost
	}
	c.Cycle, c.Hours, c.CycleLimit, c.HourLimit, c.At = d.Iteration, costHours(*d, runs, time.Now()), cycles, hours, core.Now()
	d.Cost = &c
}

// costStop stops d at its ceiling (reached: core.CostReached*) for a person; resume says where an
// extension takes it back: development with d.Feedback (a return) or the stage it was about to run.
func (e *Engine) costStop(d *core.Demand, reached string, feedback []string, runs []core.Run, resume string) {
	if runs == nil {
		runs, _ = e.Store.Runs(d.ID)
	}
	d.Feedback = feedback
	d.TestedSHA, d.ReviewedSHA = "", ""
	d.Cost.Reached, d.Cost.Resume, d.Cost.StoppedAt = reached, resume, core.Now()
	d.Cost.CycleLines = e.cycleLines(*d, runs)
	d.Status, d.CycleLimit = "failed", true
	d.Error = core.CostStopText(*d.Cost)
	if len(feedback) > 0 {
		d.Error += " Pendente: " + strings.Join(feedback, "; ")
	}
	id, _ := e.Store.EventID(d.ID, "cycle_limit", d.Error)
	d.Cost.StopEventID = id
	e.stopped(*d, "cycle_limit", "cycle_limit", d.Error, id)
}

// costBeforeStage stops d before a stage of development, testing or review when its hours reached the
// ceiling; true when it stopped.
func (e *Engine) costBeforeStage(d *core.Demand) bool {
	if !costOn(*d) || (d.Stage != core.Development && d.Stage != core.Testing && d.Stage != core.Review) {
		return false
	}
	runs, _ := e.Store.Runs(d.ID)
	e.measureCost(d, runs)
	_, limit := d.Product.CostCeiling()
	if d.Cost.Hours < float64(limit) {
		return false
	}
	e.costStop(d, core.CostReachedHours, d.Feedback, runs, core.CostResumeStage)
	return true
}

// costRework is rework under the ceiling: development again, or the stop at the ceiling.
func (e *Engine) costRework(d *core.Demand, feedback []string) {
	runs, _ := e.Store.Runs(d.ID)
	e.measureCost(d, runs)
	if reached := core.CostReached(*d, d.Cost.Hours); reached != "" {
		e.costStop(d, reached, feedback, runs, core.CostResumeDevelopment)
		return
	}
	d.Feedback = feedback
	e.restartDevelopment(d)
}

// cycleLines are the lines of each cycle of d for the person who decides at the stop: who returned the
// demand, by what, and how long the cycle took.
func (e *Engine) cycleLines(d core.Demand, runs []core.Run) []string {
	names := map[string]string{}
	if agents, err := store.List[core.Agent](e.Store, "agent"); err == nil {
		for _, a := range agents {
			names[a.ID] = a.Name
		}
	}
	sorted := append([]core.Run(nil), runs...)
	sort.SliceStable(sorted, func(i, j int) bool { return earlier(sorted[i].StartedAt, sorted[j].StartedAt) })
	byCycle := map[int][]string{}
	spent := map[int]int64{}
	now := time.Now()
	for _, r := range sorted {
		if !core.IsStage(r.Stage) || r.Stage == core.Analysis {
			continue
		}
		spent[r.Iteration] += runCostMS(r, now)
		if r.Status != "changes_requested" {
			continue
		}
		who := names[r.AgentID]
		if who == "" {
			who = r.AgentID
		}
		switch {
		case r.Stage == core.Development:
			byCycle[r.Iteration] = append(byCycle[r.Iteration], "as verificações oficiais reprovaram a entrega do desenvolvimento "+failedChecks(r))
		case r.ChecksOnly:
			byCycle[r.Iteration] = append(byCycle[r.Iteration], "as verificações oficiais reprovaram o commit no começo dos testes "+failedChecks(r))
		default:
			byCycle[r.Iteration] = append(byCycle[r.Iteration], fmt.Sprintf("%s (%s, %s) devolveu %s", core.StageNames[r.Stage], who, r.Harness, returnedWhat(r)))
		}
	}
	out := []string{}
	for c := 1; c <= d.Iteration; c++ {
		line := fmt.Sprintf("Ciclo %d (%s): ", c, core.HoursText(float64(spent[c])/3_600_000))
		if len(byCycle[c]) == 0 {
			line += "sem devolução registrada"
		} else {
			line += strings.Join(byCycle[c], "; ")
		}
		out = append(out, line)
	}
	return out
}

// failedChecks are the official checks of r that failed, in words.
func failedChecks(r core.Run) string {
	failed := []string{}
	for _, c := range r.Checks {
		if !c.Passed && !c.Skipped && !c.BaseCovered() {
			failed = append(failed, c.Name)
		}
	}
	return "(" + strings.Join(failed, ", ") + ")"
}

// returnedWhat is what a run of testing or review that returned the demand returned it by, in words.
func returnedWhat(r core.Run) string {
	parts := []string{}
	if ids := core.ReturnedCriteria(r); len(ids) > 0 {
		parts = append(parts, "pelo(s) critério(s) "+strings.Join(ids, ", "))
	}
	if r.Convergence != nil {
		if n := r.Convergence.Blocking[core.BasisRegression]; n > 0 {
			parts = append(parts, fmt.Sprintf("por %d regressão(ões)", n))
		}
		if n := r.Convergence.Blocking[core.BasisSecurity]; n > 0 {
			parts = append(parts, fmt.Sprintf("por %d risco(s) de segurança", n))
		}
	}
	if len(parts) == 0 {
		summary := ""
		if r.Report != nil {
			summary = r.Report.Summary
		}
		return "com correções pedidas: " + clip(strings.Join(strings.Fields(summary), " "), 200)
	}
	findings := []string{}
	if r.Report != nil {
		for _, f := range r.Report.FindingDetails {
			if f.Kind == "defect" && f.State == "open" && f.Demoted == "" {
				findings = append(findings, f.ID+" “"+clip(strings.Join(strings.Fields(f.Title), " "), 80)+"”")
			}
		}
	}
	text := strings.Join(parts, " e ")
	if len(findings) > 0 {
		text += ": " + strings.Join(findings, ", ")
	}
	return text
}

// ErrCostCoordinator: the coordinator never extends nor ends a demand at its cost ceiling.
var ErrCostCoordinator = errors.New("a demanda está no teto de custo: só uma pessoa amplia o teto ou encerra a demanda")

// extendCost is the extension of the ceiling of d by a person: cycles and hours more; text, optional,
// guides the stages from now on. The demand goes back to development with what returned it, or to the
// stage it was about to run. Called under mu, from moreCycles.
func (e *Engine) extendCost(d *core.Demand, cycles, hours int, text, strategy, by string) error {
	newCycles, newHours, err := core.ExtendCost(*d, cycles, hours)
	if err != nil {
		return err
	}
	d.Product.CostCycles, d.Product.CostHours = newCycles, newHours
	what := []string{}
	if cycles > 0 {
		what = append(what, fmt.Sprintf("mais %d ciclo(s)", cycles))
	}
	if hours > 0 {
		what = append(what, fmt.Sprintf("mais %d h de execução", hours))
	}
	resume := d.Cost.Resume
	d.Cost.ExtendedBy = append(d.Cost.ExtendedBy, fmt.Sprintf("%s: %s, em %s", by, strings.Join(what, " e "), core.Now()))
	d.Cost.Reached, d.Cost.Resume, d.Cost.CycleLimit, d.Cost.HourLimit = "", "", newCycles, newHours
	d.CycleLimit, d.Impasse = false, false
	message := fmt.Sprintf("%s ampliou o teto de custo: %s; teto desta demanda: %d ciclos e %d h de execução.", by, strings.Join(what, " e "), newCycles, newHours)
	if text != "" {
		d.HumanNotes = append(d.HumanNotes, core.HumanNote{By: by, At: core.Now(), Text: text})
		message += " Orientação" + strategyClause(strategy) + ": " + text
	}
	e.Store.Event(d.ID, "cycles", message)
	if resume == core.CostResumeStage {
		d.Status, d.Error = "queued", ""
		return nil
	}
	e.restartDevelopment(d)
	return nil
}
