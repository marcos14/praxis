package engine

import (
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The account of a role (decision 89). The role keeps the account that started its conversation
// for the life of the demand: a stage of the role takes it whenever it can. When it cannot for a
// short while (busy in another demand, or in a usage limit that ends within the wait), the demand
// waits for it, up to the wait in the settings; past that, or when it cannot at all (disabled,
// quarantined, no longer with the role, no longer independent), the stage goes to another account,
// drawn as before, and the role starts a new conversation with notes of passage.

// chooseFor chooses the account of the stage of d. wait, when not nil, says the demand waits for
// the account of its role instead.
func (e *Engine) chooseFor(agents []core.Agent, d core.Demand, busy map[string]bool, now time.Time) (core.Agent, bool, *core.RoleAccountWait) {
	s := e.settings()
	role := core.RoleOf(d.Stage)
	if role == "" || !s.RoleSessionsOn() {
		a, ok := Choose(agents, d, busy)
		return a, ok, nil
	}
	var rs *core.RoleSession
	if d.Bench != nil {
		rs = d.Bench.Roles[role]
	}
	if rs != nil && !stageIn(d.RouteFresh, d.Stage) {
		for _, a := range agents {
			if a.ID != rs.AgentID {
				continue
			}
			if Eligible(a, d, busy) && teamPossible(agents, d, a) {
				return a, true, nil
			}
			if w := roleWait(a, d, agents, busy, rs, s.RoleAccountWait(), now); w != nil {
				return core.Agent{}, false, w
			}
		}
	}
	var prefer func(core.Agent) bool
	if d.Stage == core.Analysis && rs == nil {
		// The analysis and the development are one conversation: the analysis prefers an account
		// that can go on into the development.
		dev := d
		dev.Stage = core.Development
		prefer = func(a core.Agent) bool { return Eligible(a, dev, busy) && teamPossible(agents, dev, a) }
	}
	a, ok := choose(agents, d, busy, prefer)
	return a, ok, nil
}

// roleWait is the wait of d for the account of its role, when it can take the stage soon: busy in
// another demand, or in a usage limit that ends within the wait. Nil when it cannot (the stage goes
// to another account) or when the wait is over.
func roleWait(a core.Agent, d core.Demand, agents []core.Agent, busy map[string]bool, rs *core.RoleSession, wait time.Duration, now time.Time) *core.RoleAccountWait {
	free := a
	free.CooldownUntil = ""
	if !Eligible(free, d, nil) || !teamPossible(agents, d, free) {
		return nil
	}
	since := now
	if w := d.RoleWait; w != nil && w.AgentID == a.ID && w.Role == core.RoleOf(d.Stage) {
		if t, err := time.Parse(time.RFC3339Nano, w.Since); err == nil {
			since = t
		}
	}
	end := since.Add(wait)
	if !now.Before(end) {
		return nil
	}
	w := &core.RoleAccountWait{Role: core.RoleOf(d.Stage), AgentID: a.ID, Name: a.Name, Since: since.UTC().Format(time.RFC3339Nano), Until: end.UTC().Format(time.RFC3339Nano)}
	if cooldown, err := time.Parse(time.RFC3339Nano, a.CooldownUntil); err == nil && cooldown.After(now) {
		if cooldown.After(end) {
			return nil
		}
		w.Why, w.Until = "cooldown", cooldown.UTC().Format(time.RFC3339Nano)
		return w
	}
	if busy[a.ID] {
		w.Why = "busy"
		return w
	}
	return nil
}
