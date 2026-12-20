package engine

import (
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowCost measures decisions 97 and 98: the stops at the cost ceiling of the period (how many, how
// many still wait, the hours they waited), the extensions a person gave, and the arbitrations of
// findings by result and by trigger, with the hours the arbiters took.
type FlowCost struct {
	Stops        FlowStopKind   `json:"stops"`
	Extensions   int            `json:"extensions"`
	Arbitrations map[string]int `json:"arbitrations"`
	Triggers     map[string]int `json:"triggers"`
	ArbiterHours float64        `json:"arbiter_hours"`
}

// costStopEvent says that ev is a stop at the cost ceiling.
func costStopEvent(ev core.Event) bool {
	return ev.Kind == "cycle_limit" && strings.HasPrefix(ev.Message, "Teto de custo atingido")
}

// flowCost measures the period.
func flowCost(demands map[string]core.Demand, eventsOf map[string][]core.Event, within func(time.Time) bool) FlowCost {
	out := FlowCost{Arbitrations: map[string]int{}, Triggers: map[string]int{}}
	waited := []float64{}
	for _, list := range eventsOf {
		for i, ev := range list {
			at, err := parseTime(ev.CreatedAt)
			if err != nil || !within(at) {
				continue
			}
			if ev.Kind == "cycles" && strings.Contains(ev.Message, "ampliou o teto de custo") {
				out.Extensions++
			}
			if !costStopEvent(ev) {
				continue
			}
			out.Stops.Count++
			ended := false
			for _, next := range list[i+1:] {
				if !core.Contains(stopEnders, next.Kind) {
					continue
				}
				if end, err := parseTime(next.CreatedAt); err == nil && !end.Before(at) {
					waited = append(waited, end.Sub(at).Hours())
					ended = true
				}
				break
			}
			if !ended {
				out.Stops.Open++
			}
		}
	}
	out.Stops.MedianHours, out.Stops.MaxHours = median(waited), maximum(waited)
	for _, d := range demands {
		for _, a := range d.Arbitrations {
			at, err := parseTime(a.At)
			if err != nil || !within(at) {
				continue
			}
			out.Arbitrations[a.Result]++
			out.Triggers[a.Trigger]++
			out.ArbiterHours += float64(a.DurationMS) / 3_600_000
		}
	}
	return out
}
