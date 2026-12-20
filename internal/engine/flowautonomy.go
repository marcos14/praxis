package engine

import (
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowAutonomy measures decision 95 (separate.go): the stops after the analysis by cause (only scope,
// access and cost are kept by the phase; platform is a failure of the Praxis; other is what is still
// to remove), the decisions taken without a person by kind, the follow-up cards opened and cited, the
// criteria with a reservation and the entries of testing and review that ended blocked by a problem
// older than the demand, with the rule recorded against the entries before it or with it off.
type FlowAutonomy struct {
	After      FlowStops            `json:"after"`
	Decisions  map[string]int       `json:"decisions"`
	Cards      int                  `json:"cards"`
	Cited      int                  `json:"cited"`
	Reserved   int                  `json:"reserved"`
	Pending    int                  `json:"pending"`
	Recorded   FlowSeparatedEntries `json:"recorded"`
	Unrecorded FlowSeparatedEntries `json:"unrecorded"`
}

// FlowSeparatedEntries are the entries of testing and review finished in the period: how many, how
// many ended blocked by a problem older than the demand, how many such problems they declared and, with
// the rule, how many had stopped and went on, corrected in their session.
type FlowSeparatedEntries struct {
	Entries    int `json:"entries"`
	Blocked    int `json:"blocked"`
	Declared   int `json:"declared"`
	NotStopped int `json:"not_stopped"`
}

// afterAnalysis says whether demand d had a stage after the analysis started at or before at.
func afterAnalysis(runs []core.Run, at time.Time) bool {
	for _, r := range runs {
		if r.Stage != core.Development && r.Stage != core.Testing && r.Stage != core.Review {
			continue
		}
		if started, err := parseTime(r.StartedAt); err == nil && !started.After(at) {
			return true
		}
	}
	return false
}

// flowAutonomy measures the decisions and the entries of the period; the stops by cause are added by
// Flow, which reads the events.
func flowAutonomy(demands map[string]core.Demand, runsOf map[string][]core.Run, within func(time.Time) bool) FlowAutonomy {
	out := FlowAutonomy{Decisions: map[string]int{}, After: FlowStops{ByKind: map[string]FlowStopKind{}}}
	for _, d := range demands {
		if d.Autonomy == nil {
			continue
		}
		for _, x := range d.Autonomy.Decisions {
			at, err := parseTime(x.At)
			if err != nil || !within(at) {
				continue
			}
			out.Decisions[x.Kind]++
			switch x.Kind {
			case core.AutoSeparate:
				out.Cards++
			case core.AutoSeparateCited:
				out.Cited++
			case core.AutoReserve:
				out.Reserved++
			case core.AutoReservePending:
				out.Pending++
			}
		}
	}
	for _, runs := range runsOf {
		for _, r := range runs {
			if r.Report == nil || r.Status == "running" || r.ChecksOnly || (r.Stage != core.Testing && r.Stage != core.Review) {
				continue
			}
			finished, err := parseTime(r.FinishedAt)
			if err != nil || !within(finished) {
				continue
			}
			f := &out.Unrecorded
			if r.Autonomy != nil {
				f = &out.Recorded
				if r.Autonomy.NotStopped {
					f.NotStopped++
				}
			}
			f.Entries++
			f.Declared += len(r.Report.Preexisting)
			if r.Status == "blocked" && len(r.Report.Preexisting) > 0 {
				f.Blocked++
			}
		}
	}
	return out
}
