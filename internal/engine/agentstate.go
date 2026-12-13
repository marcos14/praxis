package engine

import (
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// AgentsSnapshot is one observation of account configuration, reservations and quota
// checks. Reading these separately can combine an old cooldown with a completed check.
type AgentsSnapshot struct {
	Agents []core.Agent
	Busy   map[string]bool
	Quota  map[string]QuotaState
}

func (e *Engine) SnapshotAgents() (AgentsSnapshot, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	agents, err := store.List[core.Agent](e.Store, "agent")
	if err != nil {
		return AgentsSnapshot{}, err
	}
	out := AgentsSnapshot{Agents: agents, Busy: map[string]bool{}, Quota: e.quotaStates()}
	for _, a := range e.active {
		if a.agent != "" {
			out.Busy[a.agent] = true
		}
	}
	return out, nil
}
