package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// settings returns the execution limits in force. Reading is open, as the resources page.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	set := engine.LoadSettings(s.Store, s.Defaults)
	// Settings saved before the age of an old stop existed have it at zero: the default is in force.
	set.StaleDays, set.Timezone = set.Stale(), set.TZ()
	respond(w, 200, set)
}

// drain puts the controller in drain for a deployment (engine/drain.go): nothing new starts and what
// runs ends, waiting at most the minutes asked; exit ends the controller when the drain is over. The
// API keeps answering. GET /system shows the drain and what still runs.
func (s *Server) drain(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Minutes int  `json:"minutes"`
		Exit    bool `json:"exit"`
	}
	if !decode(w, r, &in) {
		return
	}
	status, err := s.Engine.Drain(time.Duration(in.Minutes)*time.Minute, in.Exit, who(r).Name)
	if err != nil {
		problem(w, 400, err)
		return
	}
	respond(w, 200, status)
}

// resumeDrain cancels a drain in course: the controller starts work again.
func (s *Server) resumeDrain(w http.ResponseWriter, r *http.Request) {
	if err := s.Engine.ResumeDrain(who(r).Name); err != nil {
		problem(w, 409, err)
		return
	}
	respond(w, 200, s.Engine.Draining())
}

// saveSettings changes the execution limits. They take effect at once, without restarting:
// work in progress is never interrupted, the queue follows the new limits from its next round.
func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in core.Settings
	if !decode(w, r, &in) {
		return
	}
	in.Timezone = strings.TrimSpace(in.Timezone)
	if err := in.Validate(); err != nil {
		problem(w, 400, err)
		return
	}
	// A client that does not know the age of an old stop sends none: the default.
	in.StaleDays, in.Timezone = in.Stale(), in.TZ()
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	// The coordinator keeps its mode, which only PUT /coordinator changes (coordination.go).
	saved := engine.LoadSettings(s.Store, s.Defaults)
	keepCoordinator(&in, saved)
	// The same with the ladder of the questions: a form that does not know it keeps the saved one.
	if in.Ladder == nil {
		in.Ladder = saved.Ladder
	}
	// A client that does not know the sessions per role (decision 89) keeps the saved ones.
	keepBench(&in, saved)
	// The endpoint MCP changes only by PUT /integrations/mcp (mcp.go).
	in.MCPEnabled, in.MCPOrigins = saved.MCPEnabled, saved.MCPOrigins
	if err := s.Store.Put(core.SettingsKind, core.SettingsID, in); err != nil {
		problem(w, 500, err)
		return
	}
	if s.Apply != nil {
		s.Apply(in)
	} else {
		s.Engine.SetLimits(in.MaxConcurrent, in.MaxVMs)
		in.ApplyZone()
	}
	s.Store.Event("", "settings_saved", fmt.Sprintf("%s · até %d demanda(s) e %d VM(s) ao mesmo tempo, reserva de %d%%, parada antiga a partir de %d dia(s), fuso horário %s", who(r).Name, in.MaxConcurrent, in.MaxVMs, in.ReservePercent, in.StaleDays, in.Timezone))
	respond(w, 200, in)
}

// keepBench keeps the saved settings of the sessions per role and of the bench that a request does
// not carry.
func keepBench(in *core.Settings, saved core.Settings) {
	if in.RoleSessions == "" {
		in.RoleSessions = saved.RoleSessions
	}
	if in.Convergence == "" {
		in.Convergence = saved.Convergence
	}
	if in.CommitChecks == "" {
		in.CommitChecks = saved.CommitChecks
	}
	if in.EvidenceBook == "" {
		in.EvidenceBook = saved.EvidenceBook
	}
	if in.PreexistingSeparate == "" {
		in.PreexistingSeparate = saved.PreexistingSeparate
	}
	if in.CostCeiling == "" {
		in.CostCeiling = saved.CostCeiling
	}
	if in.Arbitration == "" {
		in.Arbitration = saved.Arbitration
	}
	if in.AnalysisContract == "" {
		in.AnalysisContract = saved.AnalysisContract
	}
	if in.AutoRetry == "" {
		in.AutoRetry = saved.AutoRetry
	}
	if in.DemandEnvironments == "" {
		in.DemandEnvironments = saved.DemandEnvironments
	}
	for _, f := range []struct{ in, saved *int }{{&in.SessionMaxEntries, &saved.SessionMaxEntries}, {&in.SessionMaxMB, &saved.SessionMaxMB}, {&in.RoleAccountWaitMinutes, &saved.RoleAccountWaitMinutes}, {&in.BenchMaxGB, &saved.BenchMaxGB}, {&in.BenchIdleDays, &saved.BenchIdleDays}, {&in.EnvironmentMaxGB, &saved.EnvironmentMaxGB}, {&in.EnvironmentKeepHours, &saved.EnvironmentKeepHours}, {&in.EnvironmentIdleDays, &saved.EnvironmentIdleDays}} {
		if *f.in == 0 {
			*f.in = *f.saved
		}
	}
}
