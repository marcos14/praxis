package engine

import (
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowEnvironments measures decision 101 in the period: the stages that created the environment of their
// demand from the reference, recreated it after a removal, started it again with its data or found it
// up, with the median seconds until the service was ready (of a creation and of a start) and of the copy;
// the gigabytes copied; the rounds on the base in a temporary environment; the waits for disk; and the
// stops because the reference was missing or incomplete. DiskGB, MaxGB and Live are the disk of the
// environments now, its ceiling and how many have data, which the API adds.
type FlowEnvironments struct {
	Created             int      `json:"created"`
	Recreated           int      `json:"recreated"`
	Started             int      `json:"started"`
	Kept                int      `json:"kept"`
	CreateMedianSeconds *float64 `json:"create_median_seconds"`
	CopyMedianSeconds   *float64 `json:"copy_median_seconds"`
	StartMedianSeconds  *float64 `json:"start_median_seconds"`
	CopiedGB            float64  `json:"copied_gb"`
	BaseRounds          int      `json:"base_rounds"`
	BaseMedianSeconds   *float64 `json:"base_median_seconds"`
	DiskWaits           int      `json:"disk_waits"`
	ConfigStops         int      `json:"config_stops"`
	DiskGB              float64  `json:"disk_gb"`
	MaxGB               float64  `json:"max_gb"`
	Live                int      `json:"live"`
}

func flowEnvironments(demands map[string]core.Demand, runsOf map[string][]core.Run, waits []core.Event, within func(time.Time) bool) FlowEnvironments {
	out := FlowEnvironments{}
	var create, copies, start, base []float64
	for _, runs := range runsOf {
		for _, r := range runs {
			env := r.Environment
			if env == nil {
				continue
			}
			started, err := parseTime(r.StartedAt)
			if err != nil || !within(started) {
				continue
			}
			switch env.Action {
			case core.EnvCreated, core.EnvRecreated:
				if env.Action == core.EnvCreated {
					out.Created++
				} else {
					out.Recreated++
				}
				create = append(create, float64(env.MS)/1000)
				copies = append(copies, float64(env.CopyMS)/1000)
				out.CopiedGB += float64(env.Bytes) / (1 << 30)
			case core.EnvStarted:
				out.Started++
				start = append(start, float64(env.MS)/1000)
			case core.EnvKept:
				out.Kept++
			}
			if env.BaseMS > 0 {
				out.BaseRounds++
				base = append(base, float64(env.BaseMS)/1000)
			}
		}
	}
	for _, ev := range waits {
		if _, ok := demands[ev.DemandID]; !ok {
			continue
		}
		if at, err := parseTime(ev.CreatedAt); err == nil && within(at) {
			out.DiskWaits++
		}
	}
	for _, d := range demands {
		if d.Recovery == nil {
			continue
		}
		for _, l := range d.Recovery.Lines {
			if at, err := parseTime(l.At); err == nil && within(at) && l.Class == core.RecoverEnvConfig {
				out.ConfigStops++
			}
		}
	}
	out.CreateMedianSeconds, out.CopyMedianSeconds, out.StartMedianSeconds, out.BaseMedianSeconds = median(create), median(copies), median(start), median(base)
	return out
}
