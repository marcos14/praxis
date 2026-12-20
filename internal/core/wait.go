package core

import (
	"fmt"
	"time"
)

// Waits that resolve by themselves (decision 41, phase 0), in the words every screen uses: the board
// card, the row of the list, "Seguem sozinhas" of "Sua vez", the next step of the page, the team and
// the events. The panel shows them as they come; it never writes them.

var monthNames = [...]string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}

// ClockText is a moment in the zone of the installation (zone.go), short: the hour on the same
// day, "12 dez, 09:10" on another one.
func ClockText(t, now time.Time) string {
	t, now = InZone(t), InZone(now)
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return fmt.Sprintf("%d %s, %s", t.Day(), monthNames[t.Month()-1], t.Format("15:04"))
}

// AccountWait is the wait of a demand whose every account that could take the stage is out of
// use for now.
func AccountWait(until, now time.Time) string {
	return "Aguardando conta até " + ClockText(until, now)
}

// EnvironmentWaitText is the wait of a demand whose stage waits for the next check of the test
// environment of its product.
func EnvironmentWaitText(until, now time.Time) string {
	return "Aguardando o ambiente de teste até " + ClockText(until, now)
}

// NoQuota is the state of an account paused by its usage limit.
func NoQuota(until, now time.Time) string { return "Sem cota até " + ClockText(until, now) }

// ResourceWait is the wait of a demand whose shared resource is at its capacity.
func ResourceWait(name string, inUse int) string {
	return fmt.Sprintf("Aguardando a base %s (%d em uso)", name, inUse)
}
