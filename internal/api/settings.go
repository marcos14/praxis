package api

import (
	"fmt"
	"net/http"
	"strings"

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
