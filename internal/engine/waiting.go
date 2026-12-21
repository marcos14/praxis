package engine

import (
	"sort"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// The stops that already waited when the coordinator was turned on (or whose analysis failed) get
// no coordination by themselves: a coordination is opened when a stop is recorded. A person with
// the permission asks for them, all at once, on the screen of the coordinator. Each one is an
// ordinary coordination, under the same ceilings, marked Waited: it holds no notice (the notice of
// the stop went long ago), waits its turn behind the stops that have just happened, and its time
// counts from the start of the run. In the mode that acts, an authorization applies to it as to
// any other.

// WaitingStop is a stop that waits for a person without an analysis of the coordinator.
type WaitingStop struct {
	Demand core.Demand
	Event  core.Event
}

// WaitingStops lists them, the one that waits the longest first: the demand is stopped, in a
// situation the coordinator analyses, and its current stop has no coordination queued, running or
// answered.
func (e *Engine) WaitingStops() ([]WaitingStop, error) {
	demands, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		return nil, err
	}
	out := []WaitingStop{}
	for _, d := range demands {
		if !core.Stopped(d) || !core.Classify(d, "", nil).Coordinated() || core.PlatformStopped(d) {
			continue
		}
		stop := e.currentStop(d.ID)
		if stop == 0 {
			continue
		}
		list, err := e.Store.Coordinations(d.ID, core.CoordQueued, core.CoordRunning, core.CoordDone)
		if err != nil {
			return nil, err
		}
		analysed := false
		for _, c := range list {
			analysed = analysed || c.StopEventID == stop
		}
		if analysed {
			continue
		}
		ev, err := e.Store.EventByID(stop)
		if err != nil || ev.Kind == "pr_open" {
			continue
		}
		out = append(out, WaitingStop{Demand: d, Event: ev})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Event.ID < out[j].Event.ID })
	return out, nil
}

// WaitingAsked is what asking for the stops that wait gave: how many went to the queue, how many
// stayed out and why (the first reason; empty when none stayed).
type WaitingAsked struct {
	Queued int    `json:"queued"`
	Left   int    `json:"left"`
	Reason string `json:"reason,omitempty"`
}

// AnalyzeWaiting opens a coordination for each stop that waits without one, in the name of who
// asked. The ceilings hold: past the one of the hour the rest stays for a later click.
func (e *Engine) AnalyzeWaiting(askedBy string) (WaitingAsked, error) {
	stops, err := e.WaitingStops()
	if err != nil {
		return WaitingAsked{}, err
	}
	if askedBy == "" {
		askedBy = "uma pessoa"
	}
	out := WaitingAsked{}
	why := func(reason string) {
		out.Left++
		if out.Reason == "" {
			out.Reason = reason
		}
	}
	for i, w := range stops {
		switch e.openCoordination(w.Demand, w.Event.Kind, "", "", w.Event.ID, askedBy) {
		case coordOpened:
			out.Queued++
		case coordDemandCeiling:
			why("o teto de coordenações por demanda por dia foi atingido")
		case coordHourCeiling:
			// The ceiling of the installation: none of the rest fits either.
			out.Left += len(stops) - i
			if out.Reason == "" {
				out.Reason = "o teto de coordenações por hora foi atingido"
			}
			return out, nil
		case coordOff:
			out.Left += len(stops) - i
			out.Reason = "o coordenador está desligado"
			return out, nil
		case coordNoAccount:
			out.Left += len(stops) - i
			out.Reason = "nenhuma conta ativa tem o papel Coordenação"
			return out, nil
		case coordNotForIt:
			// Changed since it was listed: it no longer waits for an analysis.
		default:
			why("não foi possível gravar a análise")
		}
	}
	return out, nil
}
