package api

import (
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/runner"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// Live views are read-only and answered by polling: each response is short, which
// keeps them within the server's write timeout.

const activityPage = 500

// activity returns the events of a run with seq greater than ?after=.
func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	var run core.Run
	if err := s.Store.Get("run", r.PathValue("id"), &run); err != nil || !s.runReadable(r, run) {
		problem(w, 404, errors.New("execução não encontrada"))
		return
	}
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	after = max(after, 0)
	events, err := runner.ReadActivity(runner.ActivityPath(s.Engine.Root, run.ID), after, activityPage)
	if err != nil {
		problem(w, 500, err)
		return
	}
	next := after
	if len(events) > 0 {
		next = events[len(events)-1].Seq
	}
	var agent core.Agent
	s.Store.Get("agent", run.AgentID, &agent)
	out := map[string]any{"run_id": run.ID, "demand_id": s.runDemandID(run), "stage": run.Stage, "harness": run.Harness, "agent": agent.Name, "status": run.Status, "started_at": run.StartedAt, "finished_at": run.FinishedAt, "events": events, "next": next, "more": len(events) == activityPage}
	if job, ok := s.healthRunJob(run); ok {
		var p core.Product
		s.Store.Get("product", job.ProductID, &p)
		out["product_id"], out["product"], out["context_kind"] = p.ID, p.Name, "health"
	}
	respond(w, 200, out)
}

type teamDemand struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Product string `json:"product"`
}
type teamAgent struct {
	ID            string                `json:"id"`
	Name          string                `json:"name"`
	Harness       string                `json:"harness"`
	Model         string                `json:"model"`
	RoleModels    map[core.Stage]string `json:"role_models,omitempty"`
	Roles         []core.Stage          `json:"roles"`
	State         string                `json:"state"` // working, preparing, idle, quarantined, paused, disabled
	CooldownUntil string                `json:"cooldown_until,omitempty"`
	Note          string                `json:"note,omitempty"`
	// Wait is the pause of an account without use left, in words ("Sem cota até 21:46").
	Wait string `json:"wait,omitempty"`
	// QuotaCheck is the check of the franchise of the account a person asked (engine/quota.go):
	// running, or how the latest one ended.
	QuotaCheck *engine.QuotaState `json:"quota_check,omitempty"`
	// Quarantine is why and since when a refused credential took the account out of the draw.
	Quarantine *core.AgentQuarantine `json:"quarantine,omitempty"`
	Demand     *teamDemand           `json:"demand,omitempty"`
	Stage      core.Stage            `json:"stage,omitempty"`
	RunID      string                `json:"run_id,omitempty"`
	StartedAt  string                `json:"started_at,omitempty"`
	Last       *runner.Activity      `json:"last,omitempty"`
	// Screen is the VM of the run (stage or gate) to watch, while it exists.
	Screen *runner.ScreenInfo `json:"screen,omitempty"`
}
type teamGate struct {
	engine.LiveGate
	Demand      *teamDemand        `json:"demand"`
	Screen      *runner.ScreenInfo `json:"screen,omitempty"`
	ProductID   string             `json:"product_id,omitempty"`
	Product     string             `json:"product,omitempty"`
	ContextKind string             `json:"context_kind,omitempty"`
}

// team summarizes what every registered agent is doing now, plus running gates.
// It exposes no credential reference.
func (s *Server) team(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.Engine.SnapshotAgents()
	if err != nil {
		problem(w, 500, err)
		return
	}
	// Only the runs in progress (the panel asks every two seconds), not every run of the installation.
	runs, err := s.Store.RunsWithStatus("running")
	if err != nil {
		problem(w, 500, err)
		return
	}
	// Recovery marks interrupted runs at startup, so a running run is in progress.
	running := map[string]core.Run{}
	for _, run := range runs {
		running[run.AgentID] = run
	}
	demands, gates := s.Engine.Live()
	cache := map[string]*core.Demand{}
	demand := func(id string) *core.Demand {
		if d, ok := cache[id]; ok {
			return d
		}
		var d core.Demand
		if s.Store.Get("demand", id, &d) != nil {
			cache[id] = nil
			return nil
		}
		cache[id] = &d
		return &d
	}
	summary := func(d *core.Demand) *teamDemand {
		if d == nil {
			return nil
		}
		return &teamDemand{ID: d.ID, Title: d.Title, Product: d.Product.Name}
	}
	working := map[string]string{}
	for demandID, agentID := range demands {
		if agentID != "" {
			working[agentID] = demandID
		}
	}
	now := time.Now()
	out := []teamAgent{}
	checks := snapshot.Quota
	for _, a := range snapshot.Agents {
		t := teamAgent{ID: a.ID, Name: a.Name, Harness: a.Harness, Model: a.Model, RoleModels: a.RoleModels, Roles: a.Roles, State: "idle", Note: a.LastError}
		if c, ok := checks[a.ID]; ok {
			t.QuotaCheck = &c
		}
		if until, err := time.Parse(time.RFC3339Nano, a.CooldownUntil); err == nil && until.After(now) {
			t.State, t.CooldownUntil, t.Wait = "paused", a.CooldownUntil, core.NoQuota(until, now)
		}
		if a.Quarantine != nil {
			t.State, t.Quarantine, t.Wait = "quarantined", a.Quarantine, ""
		}
		if !a.Enabled {
			t.State = "disabled"
		}
		if run, ok := running[a.ID]; ok {
			t.State, t.Stage, t.RunID, t.StartedAt = "working", run.Stage, run.ID, run.StartedAt
			t.Demand = summary(demand(run.DemandID))
			if run.Stage == core.Triage {
				// The triage of a card (triage.go): there is no demand yet.
				var in core.Intake
				if s.Store.Get("intake", run.DemandID, &in) == nil {
					t.Demand = &teamDemand{Title: "Card " + strconv.Itoa(in.Card.ID) + ": " + in.Card.Title, Product: in.ProductName}
				}
			}
			t.Last = runner.LastActivity(runner.ActivityPath(s.Engine.Root, run.ID))
			t.Screen = s.Screens.ForDemand(run.DemandID)
			if run.Stage == core.Chat {
				// A turn of the chat: what the person asked and what the agent reads are theirs only.
				t.Demand, t.RunID, t.Last, t.Screen = &teamDemand{Title: "Conversa com o Praxis"}, "", nil, nil
			}
		} else if demandID, ok := working[a.ID]; ok {
			// Reserved by the scheduler; the workspace or snapshot is still being prepared.
			if d := demand(demandID); d != nil {
				t.State, t.Stage, t.StartedAt, t.Demand = "preparing", d.Stage, d.UpdatedAt, summary(d)
			}
		}
		out = append(out, t)
	}
	// A refused credential needs a person: it comes first among the accounts that do not work.
	order := map[string]int{"working": 0, "preparing": 1, "quarantined": 2, "idle": 3, "paused": 4, "disabled": 5}
	sort.SliceStable(out, func(i, j int) bool {
		if order[out[i].State] != order[out[j].State] {
			return order[out[i].State] < order[out[j].State]
		}
		return out[i].Name < out[j].Name
	})
	liveGates := []teamGate{}
	for _, g := range gates {
		owner := g.DemandID
		v := teamGate{LiveGate: g}
		var run core.Run
		if s.Store.Get("run", g.RunID, &run) == nil && (run.Stage == core.HealthStage || run.Stage == core.ProofStage) {
			if !s.runReadable(r, run) {
				continue
			}
			v.DemandID = s.runDemandID(run)
			if job, ok := s.healthRunJob(run); ok {
				var p core.Product
				s.Store.Get("product", job.ProductID, &p)
				v.ProductID, v.Product, v.ContextKind = p.ID, p.Name, "health"
			} else {
				v.ContextKind = "proof"
			}
		}
		if v.DemandID != "" {
			v.Demand = summary(demand(v.DemandID))
		}
		v.Screen = gateScreen(s.Screens.ForDemand(owner))
		liveGates = append(liveGates, v)
	}
	sort.Slice(liveGates, func(i, j int) bool { return liveGates[i].StartedAt < liveGates[j].StartedAt })
	respond(w, 200, map[string]any{"now": now.UTC().Format(time.RFC3339Nano), "agents": out, "gates": liveGates, "resources": s.Engine.Resources()})
}
