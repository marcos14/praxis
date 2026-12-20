package engine

import (
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowRecovery measures decision 100: the re-entries by class (queued, resolved, run out, time limits
// that became cost), the hours from the first failure of a streak to its end, the stops for a failure
// of the Praxis with the hours they waited, the demands that came back by themselves when the cause
// passed, and the errors without a class with their texts, from which the list of classes grows.
type FlowRecovery struct {
	ByClass      map[string]FlowRecoveryClass `json:"by_class"`
	Tried        int                          `json:"tried"`
	Resolved     int                          `json:"resolved"`
	Exhausted    int                          `json:"exhausted"`
	Cost         int                          `json:"cost"`
	Hours        float64                      `json:"hours"`
	MedianHours  *float64                     `json:"median_hours"`
	Stops        FlowStopKind                 `json:"stops"`
	Resumed      int                          `json:"resumed"`
	Unclassified int                          `json:"unclassified"`
	Texts        []FlowText                   `json:"texts"`
}

type FlowRecoveryClass struct {
	Tried     int `json:"tried"`
	Resolved  int `json:"resolved"`
	Exhausted int `json:"exhausted"`
	Cost      int `json:"cost"`
}

// FlowText is a text and how many times it was seen.
type FlowText struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

// maxFlowTexts bounds the texts of the errors without a class.
const maxFlowTexts = 10

// unclassifiedMark separates, in the event of an error without a class, the stage from the text.
const unclassifiedMark = "erro sem classe conhecida; a demanda para como antes. "

func flowRecovery(demands map[string]core.Demand, eventsOf map[string][]core.Event, unclassified []core.Event, within func(time.Time) bool) FlowRecovery {
	out := FlowRecovery{ByClass: map[string]FlowRecoveryClass{}, Texts: []FlowText{}}
	spans := []float64{}
	for _, d := range demands {
		if d.Recovery == nil {
			continue
		}
		for _, l := range d.Recovery.Lines {
			at, err := parseTime(l.At)
			if err != nil || !within(at) {
				continue
			}
			c := out.ByClass[l.Class]
			switch l.Result {
			case core.RecoveryRetried:
				c.Tried++
				out.Tried++
			case core.RecoveryResolved:
				c.Tried++
				c.Resolved++
				out.Tried++
				out.Resolved++
			case core.RecoveryExhausted:
				c.Exhausted++
				out.Exhausted++
			case core.RecoveryCost:
				c.Cost++
				out.Cost++
			}
			out.ByClass[l.Class] = c
			if l.Result == core.RecoveryRetried || l.EndedAt == "" {
				continue
			}
			// The streak ended here: from its first failure to now.
			since, err1 := parseTime(l.Since)
			end, err2 := parseTime(l.EndedAt)
			if err1 == nil && err2 == nil && !end.Before(since) {
				h := end.Sub(since).Hours()
				out.Hours += h
				spans = append(spans, h)
			}
		}
	}
	out.MedianHours = median(spans)
	waited := []float64{}
	texts := map[string]int{}
	for _, list := range eventsOf {
		for i, ev := range list {
			at, err := parseTime(ev.CreatedAt)
			if err != nil || !within(at) {
				continue
			}
			switch {
			case ev.Kind == "auto_retry_resumed":
				out.Resumed++
			case ev.Kind == "auto_retry_unclassified":
				out.Unclassified++
			case ev.Kind == core.NoticePraxisFailure:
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
	}
	out.Stops.MedianHours, out.Stops.MaxHours = median(waited), maximum(waited)
	for _, ev := range unclassified {
		if _, ok := demands[ev.DemandID]; !ok {
			continue
		}
		if at, err := parseTime(ev.CreatedAt); err != nil || !within(at) {
			continue
		}
		text := ev.Message
		if _, after, ok := strings.Cut(text, unclassifiedMark); ok {
			text = after
		}
		texts[lineClip(text, 160)]++
	}
	for text, n := range texts {
		out.Texts = append(out.Texts, FlowText{Text: text, Count: n})
	}
	sort.Slice(out.Texts, func(i, j int) bool {
		if out.Texts[i].Count != out.Texts[j].Count {
			return out.Texts[i].Count > out.Texts[j].Count
		}
		return out.Texts[i].Text < out.Texts[j].Text
	})
	if len(out.Texts) > maxFlowTexts {
		out.Texts = out.Texts[:maxFlowTexts]
	}
	return out
}
