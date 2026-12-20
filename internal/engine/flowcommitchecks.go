package engine

import (
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowCommitChecks measures the rounds of the official checks of the runs finished in the period
// (decision 93): Recorded are the rounds of the runs with the checks once per commit; Unrecorded, the
// rounds of the testing runs before it or with it off ("sem registro"), one per run that ran its checks.
type FlowCommitChecks struct {
	Recorded   FlowCommitFigures `json:"recorded"`
	Unrecorded FlowCommitFigures `json:"unrecorded"`
}

// FlowCommitFigures: Executed and Reused are rounds by trigger (development, testing_start,
// testing_end); ExecutedHours the time of the checks executed, by trigger; SavedHours the time the
// reused rounds took where they ran. ReturnedWithoutTester are the failures of the code that sent the
// demand back to development before any tester (after development, and ChecksOnly at the start of
// testing, counted apart in ChecksOnly). Operational and Environment are the rounds that did not
// become the result of the commit.
type FlowCommitFigures struct {
	Rounds                int                `json:"rounds"`
	Executed              map[string]int     `json:"executed"`
	Reused                map[string]int     `json:"reused"`
	ExecutedHours         map[string]float64 `json:"executed_hours"`
	SavedHours            float64            `json:"saved_hours"`
	ReturnedWithoutTester int                `json:"returned_without_tester"`
	ChecksOnly            int                `json:"checks_only"`
	Operational           int                `json:"operational"`
	Environment           int                `json:"environment"`
}

func flowCommitChecks(runsOf map[string][]core.Run, within func(time.Time) bool) FlowCommitChecks {
	out := FlowCommitChecks{}
	for _, f := range []*FlowCommitFigures{&out.Recorded, &out.Unrecorded} {
		f.Executed, f.Reused, f.ExecutedHours = map[string]int{}, map[string]int{}, map[string]float64{}
	}
	for _, runs := range runsOf {
		for _, r := range runs {
			if r.Status == "running" {
				continue
			}
			finished, err := parseTime(r.FinishedAt)
			if err != nil || !within(finished) {
				continue
			}
			if c := r.CommitChecks; c != nil {
				f := &out.Recorded
				if r.ChecksOnly {
					f.ChecksOnly++
				}
				for _, round := range c.Rounds {
					f.Rounds++
					if round.Reused {
						f.Reused[round.Trigger]++
						f.SavedHours += float64(round.SavedMS) / 3.6e6
						continue
					}
					f.Executed[round.Trigger]++
					f.ExecutedHours[round.Trigger] += float64(round.DurationMS) / 3.6e6
					switch round.Outcome {
					case core.RoundFunctional:
						if round.Trigger != core.TriggerTestingEnd {
							f.ReturnedWithoutTester++
						}
					case core.RoundOperational:
						f.Operational++
					case core.RoundEnvironment:
						f.Environment++
					}
				}
				continue
			}
			if r.Stage != core.Testing || len(r.Checks) == 0 {
				continue
			}
			f := &out.Unrecorded
			f.Rounds++
			reused, ms := false, int64(0)
			for _, ch := range r.Checks {
				reused = reused || ch.Reused != nil
				ms += ch.DurationMS
			}
			if reused {
				f.Reused[core.TriggerTestingEnd]++
				continue
			}
			f.Executed[core.TriggerTestingEnd]++
			f.ExecutedHours[core.TriggerTestingEnd] += float64(ms) / 3.6e6
		}
	}
	for _, f := range []*FlowCommitFigures{&out.Recorded, &out.Unrecorded} {
		for k, h := range f.ExecutedHours {
			f.ExecutedHours[k] = round2(h)
		}
		f.SavedHours = round2(f.SavedHours)
	}
	return out
}
