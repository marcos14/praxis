package core

import (
	"strings"
	"testing"
	"time"
)

// The hours written by the server are in the zone of the installation, whatever the zone of the
// server: a fixed instant in UTC reads in the hour of São Paulo, and on its own day.
func TestHoursAreInTheZoneOfTheInstallation(t *testing.T) {
	before := Zone()
	t.Cleanup(func() { SetZone(before) })
	sp, err := LoadZone("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	SetZone(sp)
	now := time.Date(2026, 12, 11, 23, 30, 0, 0, time.UTC) // 20:30 in São Paulo, still the 11th
	if got := AccountWait(time.Date(2026, 12, 12, 0, 46, 0, 0, time.UTC), now); got != "Aguardando conta até 21:46" {
		t.Fatal(got)
	}
	if got := NoQuota(time.Date(2026, 12, 12, 12, 10, 0, 0, time.UTC), now); got != "Sem cota até 12 dez, 09:10" {
		t.Fatal(got)
	}
	SetZone(time.UTC)
	if got := ClockText(time.Date(2026, 12, 12, 0, 46, 0, 0, time.UTC), now); got != "12 dez, 00:46" {
		t.Fatal(got)
	}
	if InZone(now).Location() != time.UTC {
		t.Fatal(InZone(now))
	}
}

func TestTimezoneOfTheSettings(t *testing.T) {
	s := DefaultSettings
	if s.TZ() != "America/Sao_Paulo" || s.Validate() != nil {
		t.Fatal(s)
	}
	s.Timezone = ""
	if s.TZ() != DefaultTimezone || s.Validate() != nil {
		t.Fatal("empty zone is the default")
	}
	for _, bad := range []string{"Brasil/Recife", "Local", "../etc/passwd", "America/Nowhere"} {
		s.Timezone = bad
		if err := s.Validate(); err == nil || !strings.HasPrefix(err.Error(), "fuso horário:") {
			t.Fatal(bad, err)
		}
	}
	for _, good := range []string{"UTC", "America/Manaus", "Europe/Lisbon"} {
		s.Timezone = good
		if err := s.Validate(); err != nil {
			t.Fatal(good, err)
		}
	}
}
