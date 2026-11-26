package engine

import (
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// LoadSettings returns the execution limits saved in the panel, or the given first values
// (the defaults and the environment) while none was saved.
func LoadSettings(s *store.Store, first core.Settings) core.Settings {
	if first == (core.Settings{}) {
		first = core.DefaultSettings
	}
	var saved core.Settings
	if s.Get(core.SettingsKind, core.SettingsID, &saved) == nil && saved.Validate() == nil {
		return saved
	}
	return first
}
