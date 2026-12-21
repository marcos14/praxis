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
	// Decision 102: the restarts and restores, by who made them (the ladder of the controller, a person,
	// the option of restoring before the checks); the ladders of repair and the ones that repaired; and
	// the stops of the service (leaving the queue, and inside restarts and restores) and, of them, the
	// ones that had to kill it.
	Restarts        FlowEnvBy `json:"restarts"`
	Restores        FlowEnvBy `json:"restores"`
	Repairs         int       `json:"repairs"`
	RepairsResolved int       `json:"repairs_resolved"`
	ForcedStops     int       `json:"forced_stops"`
	Stops           int       `json:"stops"`
	DiskGB          float64   `json:"disk_gb"`
	MaxGB           float64   `json:"max_gb"`
	Live            int       `json:"live"`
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

// FlowEnvBy counts operations on the environments by who made them.
type FlowEnvBy struct {
	Repair int `json:"repair"`
	Person int `json:"person"`
	Checks int `json:"checks"`
}

func (b *FlowEnvBy) add(by string) {
	switch by {
	case core.EnvByRepair:
		b.Repair++
	case core.EnvByPerson:
		b.Person++
	case core.EnvByChecks:
		b.Checks++
	}
}

// flowEnvOps counts the operations on the environments in the period (decision 102): from the records,
// each restart, restore and stop; from the runs, each ladder of repair and whether it repaired.
func flowEnvOps(out *FlowEnvironments, demands map[string]core.Demand, runsOf map[string][]core.Run, envs []core.DemandEnv, within func(time.Time) bool) {
	for _, rec := range envs {
		if _, ok := demands[rec.DemandID]; !ok {
			continue
		}
		for _, op := range rec.Ops {
			at, err := parseTime(op.At)
			if err != nil || !within(at) {
				continue
			}
			switch op.Kind {
			case core.EnvOpRestart:
				out.Restarts.add(op.By)
			case core.EnvOpRestore:
				out.Restores.add(op.By)
			}
			// Every stop of the service (leaving the queue, inside a restart or a restore) counts in
			// both, so the forced ones are always a part of the stops.
			if op.StoppedService() {
				out.Stops++
				if op.Forced {
					out.ForcedStops++
				}
			}
		}
	}
	for _, runs := range runsOf {
		for _, r := range runs {
			if r.Environment == nil || len(r.Environment.Repair) == 0 {
				continue
			}
			if started, err := parseTime(r.StartedAt); err != nil || !within(started) {
				continue
			}
			out.Repairs++
			if r.Environment.Repaired {
				out.RepairsResolved++
			}
		}
	}
}
