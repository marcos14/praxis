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
	// Baseline measures decision 96: the comparisons of failed official checks with the base.
	Baseline FlowBaseline `json:"baseline"`
}

// FlowBaseline are the comparisons with the base of the period (decision 96): how many, the checks run
// on the base and the ones answered by a result already observed, the hours the base took, the cases it
// covered, the checks that stopped returning the demand (covered by cases and whole) and the ones that
// still returned it, and the comparisons that could not be made.
type FlowBaseline struct {
	Rounds      int     `json:"rounds"`
	Executed    int     `json:"executed"`
	Reused      int     `json:"reused"`
	Hours       float64 `json:"hours"`
	Cases       int     `json:"cases"`
	Covered     int     `json:"covered"`
	Whole       int     `json:"whole"`
	NotCovered  int     `json:"not_covered"`
	Unavailable int     `json:"unavailable"`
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
				out.Reserved += max(1, len(x.Criteria)) // one decision per entry and problem since 20/12/2026
			case core.AutoReservePending:
				out.Pending += max(1, len(x.Criteria))
			}
		}
	}
	for _, runs := range runsOf {
		for _, r := range runs {
			if r.Baseline != nil {
				for _, x := range r.Baseline.Rounds {
					at, err := parseTime(x.At)
					if err != nil || !within(at) {
						continue
					}
					b := &out.Baseline
					b.Rounds++
					b.Executed += len(x.Executed)
					b.Reused += len(x.Reused)
					b.Hours += float64(x.DurationMS) / 3_600_000
					b.Cases += x.Cases
					b.Covered += len(x.Covered)
					b.Whole += len(x.Whole)
					b.NotCovered += len(x.NotCovered)
					if x.Unavailable != "" {
						b.Unavailable++
					}
				}
			}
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
