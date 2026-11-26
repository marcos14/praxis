package api

import (
	"fmt"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// settings returns the execution limits in force. Reading is open, as the resources page.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	respond(w, 200, engine.LoadSettings(s.Store, s.Defaults))
}

// saveSettings changes the execution limits. They take effect at once, without restarting:
// work in progress is never interrupted, the queue follows the new limits from its next round.
func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in core.Settings
	if !decode(w, r, &in) {
		return
	}
	if err := in.Validate(); err != nil {
		problem(w, 400, err)
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	if err := s.Store.Put(core.SettingsKind, core.SettingsID, in); err != nil {
		problem(w, 500, err)
		return
	}
	if s.Apply != nil {
		s.Apply(in)
	} else {
		s.Engine.SetLimits(in.MaxConcurrent, in.MaxVMs)
	}
	s.Store.Event("", "settings_saved", fmt.Sprintf("%s · até %d demanda(s) e %d VM(s) ao mesmo tempo, reserva de %d%%", who(r).Name, in.MaxConcurrent, in.MaxVMs, in.ReservePercent))
	respond(w, 200, in)
}
