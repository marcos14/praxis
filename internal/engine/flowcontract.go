package engine

import (
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowContract measures decision 99 over the demands whose analysis delivered a contract in the
// period: how many asked anything, the questions (asked by the analysis, and in all), the ones a
// person answered keeping or changing the recommended answer, the ones that went marked (the
// correction did not fix them), the stops before the contract was answered per demand (the target is
// one), and the premises development wrote after the analysis.
type FlowContract struct {
	Demands       int            `json:"demands"`
	WithQuestions int            `json:"with_questions"`
	Questions     int            `json:"questions"`
	ByKind        map[string]int `json:"by_kind"`
	Kept          int            `json:"kept"`
	Changed       int            `json:"changed"`
	Marked        int            `json:"marked"`
	Pending       int            `json:"pending"`
	AnalysisStops int            `json:"analysis_stops"`
	StopsMax      int            `json:"analysis_stops_max"`
	StopsMean     *float64       `json:"analysis_stops_per_demand"`
	Premises      int            `json:"premises"`
	ScopeStops    int            `json:"scope_premises"`
}

// flowContract measures the period.
func flowContract(demands map[string]core.Demand, eventsOf map[string][]core.Event, within func(time.Time) bool) FlowContract {
	out := FlowContract{ByKind: map[string]int{}}
	for id, d := range demands {
		for _, p := range d.Premises {
			if at, err := parseTime(p.At); err == nil && within(at) {
				out.Premises++
				if p.Scope {
					out.ScopeStops++
				}
			}
		}
		c := d.Contract
		if c == nil {
			continue
		}
		at, err := parseTime(c.CreatedAt)
		if err != nil || !within(at) {
			continue
		}
		out.Demands++
		if len(c.Questions) > 0 {
			out.WithQuestions++
		}
		for _, q := range c.Questions {
			out.Questions++
			out.ByKind[q.Kind]++
			if q.Marked != "" {
				out.Marked++
			}
			switch {
			case q.Answer == "":
				out.Pending++
			case q.Kept:
				out.Kept++
			default:
				out.Changed++
			}
		}
		// The stops before the analysis ended: until the contract was answered, or still open.
		end := time.Time{}
		if c.State != core.ContractPending {
			if t, err := parseTime(c.AnsweredAt); err == nil {
				end = t
			}
		}
		stops := 0
		for _, ev := range eventsOf[id] {
			if !core.Contains(core.StopKinds, ev.Kind) {
				continue
			}
			t, err := parseTime(ev.CreatedAt)
			if err != nil || (!end.IsZero() && t.After(end)) {
				continue
			}
			stops++
		}
		out.AnalysisStops += stops
		if stops > out.StopsMax {
			out.StopsMax = stops
		}
	}
	out.StopsMean = ratio(float64(out.AnalysisStops), float64(out.Demands))
	return out
}
