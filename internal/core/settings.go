package core

import "errors"

// Settings are the execution limits of the installation, changed in the panel while the
// controller runs. They are kept in the database; the environment only gives the first values.
type Settings struct {
	MaxConcurrent  int `json:"max_concurrent"`  // demands in execution at once, of all products
	MaxVMs         int `json:"max_vms"`         // Windows VMs at once, working or waiting
	ReservePercent int `json:"reserve_percent"` // memory, processor and disk kept free when a VM boots
}

// DefaultSettings are the limits of an installation that never saved its own.
var DefaultSettings = Settings{MaxConcurrent: 4, MaxVMs: 2, ReservePercent: 10}

const SettingsKind, SettingsID = "settings", "limits"

func (s Settings) Validate() error {
	if s.MaxConcurrent < 1 || s.MaxConcurrent > 64 {
		return errors.New("demandas simultâneas: informe de 1 a 64")
	}
	if s.MaxVMs < 1 || s.MaxVMs > 64 {
		return errors.New("VMs Windows simultâneas: informe de 1 a 64")
	}
	if s.ReservePercent < 0 || s.ReservePercent > 50 {
		return errors.New("reserva do servidor: informe de 0 a 50%")
	}
	return nil
}
