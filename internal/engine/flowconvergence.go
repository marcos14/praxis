package engine

import (
	"sort"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowConvergence measures the entries of testing and review finished in the period by the rule of
// what returns a demand (decision 92): Recorded are the ones the rule judged; Unrecorded, the ones
// before it or with it off ("sem registro", never zero), counted only by what they already had.
type FlowConvergence struct {
	Recorded   FlowConvergenceFigures `json:"recorded"`
	Unrecorded FlowConvergenceFigures `json:"unrecorded"`
}

// FlowConvergenceFigures: Entries are the entries with a report or lost to the rule; Returned, the
// ones that sent the demand back to development. NewDefects are the findings of kind defect the
// demand never had before, as FlowSessions counts them; under the rule a finding the controller made
// an observation is not one. Blocking (by basis), Observations (declared new), Demoted (by why;
// outside_usage are the possible regressions outside the known use of the product), Reopened and
// Refused (entries lost after the corrections in the session) exist only with the rule. The rates
// are per entry; the minutes of the agent are the median of each stage.
type FlowConvergenceFigures struct {
	Entries              int                     `json:"entries"`
	Returned             int                     `json:"returned"`
	NewDefects           int                     `json:"new_defects"`
	Blocking             int                     `json:"blocking"`
	BlockingByBasis      map[string]int          `json:"blocking_by_basis"`
	Observations         int                     `json:"observations"`
	Demoted              map[string]int          `json:"demoted"`
	Reopened             int                     `json:"reopened"`
	Refused              int                     `json:"refused"`
	ReturnedPerEntry     *float64                `json:"returned_per_entry"`
	NewDefectsPerEntry   *float64                `json:"new_defects_per_entry"`
	BlockingPerEntry     *float64                `json:"blocking_per_entry"`
	ObservationsPerEntry *float64                `json:"observations_per_entry"`
	AgentMinutesMedian   map[core.Stage]*float64 `json:"agent_minutes_median"`
}

func flowConvergence(runsOf map[string][]core.Run, within func(time.Time) bool) FlowConvergence {
	out := FlowConvergence{}
	figures := map[bool]*FlowConvergenceFigures{true: &out.Recorded, false: &out.Unrecorded}
	minutes := map[bool]map[core.Stage][]float64{true: {}, false: {}}
	for _, f := range figures {
		f.BlockingByBasis, f.Demoted, f.AgentMinutesMedian = map[string]int{}, map[string]int{}, map[core.Stage]*float64{}
	}
	for _, runs := range runsOf {
		list := append([]core.Run{}, runs...)
		sort.SliceStable(list, func(i, j int) bool { return earlier(list[i].StartedAt, list[j].StartedAt) })
		seen := map[string]bool{}
		for _, r := range list {
			fresh := 0
			if r.Report != nil {
				for _, f := range r.Report.FindingDetails {
					if !seen[f.ID] && f.Kind == "defect" {
						fresh++
					}
					seen[f.ID] = true
				}
			}
			if (r.Stage != core.Testing && r.Stage != core.Review) || r.Status == "running" || (r.Report == nil && r.Convergence == nil) {
				continue
			}
			finished, err := parseTime(r.FinishedAt)
			if err != nil || !within(finished) {
				continue
			}
			c := r.Convergence
			f := figures[c != nil]
			f.Entries++
			f.NewDefects += fresh
			if r.Status == "changes_requested" {
				f.Returned++
			}
			if r.Times.AgentMS > 0 {
				minutes[c != nil][r.Stage] = append(minutes[c != nil][r.Stage], float64(r.Times.AgentMS)/60000)
			}
			if c == nil {
				continue
			}
			if c.Refused != "" && r.Report == nil {
				f.Refused++
				continue
			}
			for basis, n := range c.Blocking {
				f.BlockingByBasis[basis] += n
				f.Blocking += n
			}
			for why, n := range c.Demoted {
				f.Demoted[why] += n
			}
			f.Observations += c.Observations
			f.Reopened += c.Reopened
		}
	}
	for recorded, f := range figures {
		if f.Entries > 0 {
			n := float64(f.Entries)
			f.ReturnedPerEntry, f.NewDefectsPerEntry = ratio(float64(f.Returned), n), ratio(float64(f.NewDefects), n)
			if recorded {
				f.BlockingPerEntry, f.ObservationsPerEntry = ratio(float64(f.Blocking), n), ratio(float64(f.Observations), n)
			}
		}
		for _, stage := range []core.Stage{core.Testing, core.Review} {
			f.AgentMinutesMedian[stage] = median(minutes[recorded][stage])
		}
	}
	return out
}
