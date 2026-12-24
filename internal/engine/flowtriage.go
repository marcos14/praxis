package engine

import (
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowTriage measures the deep triages (decision 114) finished in the period, to compare with the time
// the same research takes a person: Rounds, and of them the ones that failed, the ones a person
// stopped and the ones delivered in part when the time ended; the median of the minutes of a delivered
// round and of its estimated cost. By card, over its whole life: how many cards got an opinion in the
// period, and the medians of their rounds and of the minutes of all of them. CostUSD is the sum of
// what the harness estimated, at the prices of the API; CostKnown says in how many rounds it did.
type FlowTriage struct {
	Rounds               int      `json:"rounds"`
	Failed               int      `json:"failed"`
	Stopped              int      `json:"stopped"`
	Partial              int      `json:"partial"`
	MinutesMedian        *float64 `json:"minutes_median"`
	CostKnown            int      `json:"cost_known"`
	CostUSD              *float64 `json:"cost_usd"`
	CostUSDMedian        *float64 `json:"cost_usd_median"`
	Cards                int      `json:"cards"`
	RoundsPerCardMedian  *float64 `json:"rounds_per_card_median"`
	MinutesPerCardMedian *float64 `json:"minutes_per_card_median"`
}

func flowTriage(in FlowInput, within func(time.Time) bool) FlowTriage {
	cards := map[string]bool{}
	for _, c := range in.Intakes {
		if in.Product == "" || c.ProductID == in.Product {
			cards[c.ID] = true
		}
	}
	var out FlowTriage
	var minutes, costs, rounds, perCard []float64
	total := 0.0
	life := map[string][]float64{}
	answered := map[string]bool{}
	for _, r := range in.Runs {
		if r.TriageMode != core.TriageDeep || r.Status == "running" || !cards[r.DemandID] {
			continue
		}
		started, err1 := parseTime(r.StartedAt)
		finished, err2 := parseTime(r.FinishedAt)
		if err1 != nil || err2 != nil {
			continue
		}
		spent := max(finished.Sub(started).Minutes(), 0)
		life[r.DemandID] = append(life[r.DemandID], spent)
		if !within(finished) {
			continue
		}
		out.Rounds++
		_, cost := core.UsageTotal(r.Usage)
		if cost != nil {
			out.CostKnown++
			total += *cost
		}
		switch {
		case r.Status == "passed":
			answered[r.DemandID] = true
			minutes = append(minutes, spent)
			if cost != nil {
				costs = append(costs, *cost)
			}
			if r.Partial != nil {
				out.Partial++
			}
		case strings.HasPrefix(r.Error, stoppedPrefix):
			out.Stopped++
		default:
			out.Failed++
		}
	}
	for id := range answered {
		rounds = append(rounds, float64(len(life[id])))
		perCard = append(perCard, sum(life[id]))
	}
	out.Cards = len(answered)
	if out.CostKnown > 0 {
		total = round2(total)
		out.CostUSD = &total
	}
	out.MinutesMedian, out.CostUSDMedian = median(minutes), median(costs)
	out.RoundsPerCardMedian, out.MinutesPerCardMedian = median(rounds), median(perCard)
	return out
}
