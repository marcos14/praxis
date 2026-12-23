package core

import (
	"errors"
	"fmt"
	"math"
)

// The cost ceiling of a demand (decision 97, phase 4b). The limit of cycles of the product stops the
// demand no more: it goes on until the ceiling of the demand, CostCycles cycles or CostHours hours of
// execution, both per product. At the ceiling it stops for a person, with the cause cost; only a
// person extends it (cycles, hours or both) or ends the demand: the coordinator never does, at any
// level of trust. A trial of integration with the target spends no cycle, as before.
//
// The hours of a demand are the time of execution it spent: in each of its runs, the agent (with the
// reopenings of its session and the recovery after a time limit) and the official checks (with the
// rounds on the base of decision 96), plus the arbitrations (decision 98); the analysis is not part of it,
// since the ceiling governs the work after it. What is not execution does
// not count: the queue, the waits for a person, for an account or for the test environment, and the
// preparation of the run (a VM starting, the copy of the repository). A run from before the times of
// its phases counts by its start and end.

// Bounds and defaults of the cost ceiling.
const (
	DefaultCostCycles = 12
	DefaultCostHours  = 24
	MinCostCycles     = 3
	MaxCostCycles     = 30
	MinCostHours      = 2
	MaxCostHours      = 72
	// MaxCostExtension bounds what a person adds at a time.
	MaxCostExtensionCycles = 10
	MaxCostExtensionHours  = 48
)

// CostCeilingOn says whether the cost ceiling governs the demands.
func (s Settings) CostCeilingOn() bool { return s.CostCeiling != "off" }

// ArbitrationOn says whether a contested finding is arbitrated (decision 98).
func (s Settings) ArbitrationOn() bool { return s.Arbitration != "off" }

// CostCeiling is the ceiling of a demand of p: its cycles and its hours.
func (p Product) CostCeiling() (cycles, hours int) {
	cycles, hours = p.CostCycles, p.CostHours
	if cycles == 0 {
		cycles = DefaultCostCycles
	}
	if hours == 0 {
		hours = DefaultCostHours
	}
	return cycles, hours
}

// validCost checks the ceiling of the registration of a product; zero is the default.
func (p Product) validCost() error {
	if p.CostCycles != 0 && (p.CostCycles < MinCostCycles || p.CostCycles > MaxCostCycles) {
		return fmt.Errorf("teto de ciclos por demanda deve estar entre %d e %d", MinCostCycles, MaxCostCycles)
	}
	if p.CostHours != 0 && (p.CostHours < MinCostHours || p.CostHours > MaxCostHours) {
		return fmt.Errorf("teto de horas de execução por demanda deve estar entre %d e %d", MinCostHours, MaxCostHours)
	}
	return nil
}

// CostApplies says whether the cost ceiling governs d: every demand but a test of a card and a route a
// person chose (Manual), which have their own ways.
func CostApplies(d Demand) bool { return !TestOnly(d) && !Manual(d) }

// CostState is the spending of a demand against its ceiling, as the panel shows it: the cycle, the
// hours of execution, the ceilings, when it was measured, and, at a stop by the ceiling, which one
// it reached and what each cycle did in one line.
type CostState struct {
	Cycle       int      `json:"cycle"`
	Hours       float64  `json:"hours"`
	CycleLimit  int      `json:"cycle_ceiling"`
	HourLimit   int      `json:"hour_ceiling"`
	At          string   `json:"at"`
	Reached     string   `json:"reached,omitempty"` // cycles, hours or both, at a stop
	CycleLines  []string `json:"cycle_lines,omitempty"`
	ExtendedBy  []string `json:"extended_by,omitempty"`
	StoppedAt   string   `json:"stopped_at,omitempty"`
	Resume      string   `json:"resume,omitempty"` // where an extension takes the demand back
	StopEventID int64    `json:"stop_event_id,omitempty"`
}

// Where an extension of the ceiling takes the demand back: development, with what returned it, or the
// stage it was about to run when its hours reached the ceiling.
const (
	CostResumeDevelopment = "development"
	CostResumeStage       = "stage"
)

// What reached the ceiling.
const (
	CostReachedCycles = "cycles"
	CostReachedHours  = "hours"
	CostReachedBoth   = "both"
)

// CostReached says which ceiling of d is reached at cycle with hours spent: empty when none.
func CostReached(d Demand, hours float64) string {
	cycles, limit := d.Product.CostCeiling()
	c, h := d.Iteration >= cycles, hours >= float64(limit)
	switch {
	case c && h:
		return CostReachedBoth
	case c:
		return CostReachedCycles
	case h:
		return CostReachedHours
	}
	return ""
}

// CostStopped says that d waits for a person at its cost ceiling.
func CostStopped(d Demand) bool {
	return d.Cost != nil && d.Cost.Reached != "" && d.CycleLimit
}

// CostText is the spending in words: "ciclo 4 de 12 · 5,2 h de 24 h de execução".
func CostText(c CostState) string {
	return fmt.Sprintf("ciclo %d de %d · %s de %d h de execução", c.Cycle, c.CycleLimit, HoursText(c.Hours), c.HourLimit)
}

// CostStopText is the error of a demand stopped by its ceiling.
func CostStopText(c CostState) string {
	what := map[string]string{CostReachedCycles: "o teto de ciclos", CostReachedHours: "o teto de horas de execução", CostReachedBoth: "os tetos de ciclos e de horas de execução"}[c.Reached]
	return fmt.Sprintf("Teto de custo atingido: a demanda chegou a %s (%s). Só uma pessoa amplia o teto (mais ciclos, mais horas ou os dois) ou encerra a demanda.", what, CostText(c))
}

// ExtendCost is the ceiling of d after a person adds cycles and hours at a stop by it: the new values
// of CostCycles and CostHours of its product. It refuses an extension that leaves it at the ceiling.
func ExtendCost(d Demand, cycles, hours int) (int, int, error) {
	if cycles < 0 || cycles > MaxCostExtensionCycles || hours < 0 || hours > MaxCostExtensionHours || cycles+hours == 0 {
		return 0, 0, fmt.Errorf("informe de 1 a %d ciclos ou de 1 a %d horas a mais (ou os dois)", MaxCostExtensionCycles, MaxCostExtensionHours)
	}
	c, h := d.Product.CostCeiling()
	spent := 0.0
	if d.Cost != nil {
		spent = d.Cost.Hours
	}
	newC, newH := c, h
	if cycles > 0 {
		newC = max(c, d.Iteration) + cycles
	}
	if hours > 0 {
		newH = max(h, int(math.Ceil(spent))) + hours
	}
	if d.Iteration >= newC {
		return 0, 0, errors.New("a demanda está no teto de ciclos: informe mais ciclos")
	}
	if spent >= float64(newH) {
		return 0, 0, errors.New("a demanda está no teto de horas de execução: informe mais horas")
	}
	return newC, newH, nil
}

// CycleCeiling is the last cycle of d as the screens show it: its cost ceiling when the ceiling
// measured it, the limit of cycles of its product otherwise.
func CycleCeiling(d Demand) int {
	if d.Cost != nil && d.Cost.CycleLimit > 0 {
		return d.Cost.CycleLimit
	}
	return d.Product.MaxIterations
}

// CostPreview is d as the screens show it before its first measure (20/12/2026): a demand under the
// ceiling (on: the switch) that is still in the analysis or in the queue shows its ceiling and nothing
// spent, instead of the old limit of cycles of its product. It is only a view: nothing is saved. A
// demand out of the ceiling, already measured, or ended, comes as it is.
func CostPreview(d Demand, on bool) Demand {
	if !on || d.Cost != nil || !CostApplies(d) || Contains([]string{"pr_open", Merged, PRAbandoned, Closed, "cancelled", GivenUp}, d.Status) {
		return d
	}
	cycles, hours := d.Product.CostCeiling()
	cycle := d.Iteration
	if cycle < 1 {
		cycle = 1
	}
	d.Cost = &CostState{Cycle: cycle, CycleLimit: cycles, HourLimit: hours}
	return d
}
