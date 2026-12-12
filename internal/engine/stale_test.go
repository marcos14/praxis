package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func staleNow(t *testing.T, e *Engine) {
	t.Helper()
	ds, err := store.List[core.Demand](e.Store, "demand")
	if err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.staleTick(ds)
	e.mu.Unlock()
	e.noticeWG.Wait()
}

// A demand failed or paused without activity for the days of the settings enters one summary a day,
// through the webhook of its product; a restart does not send it again, a recent stop does not
// enter it, and nothing is cancelled.
func TestStaleDigestGoesOncePerDay(t *testing.T) {
	hour, every := staleHour, staleEvery
	staleHour, staleEvery = 0, 0
	t.Cleanup(func() { staleHour, staleEvery = hour, every })
	e, d, _, _, c := notifyFixture(t)
	old := time.Now().Add(-10 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	d.Status, d.Ref, d.Title, d.CreatedAt, d.UpdatedAt, d.Error = "failed", "412", "Corrigir o cálculo do frete", old, old, "falhou"
	e.Store.Put("demand", d.ID, d)
	paused := *d
	paused.ID, paused.Ref, paused.Title, paused.Status = core.ID(), "", "Ajustar o relatório de vendas", "paused"
	e.Store.Put("demand", paused.ID, paused)
	recent := *d
	recent.ID, recent.Title, recent.UpdatedAt = core.ID(), "Parada de ontem", time.Now().Add(-24*time.Hour).UTC().Format(time.RFC3339Nano)
	e.Store.Put("demand", recent.ID, recent)
	staleNow(t, e)
	got := c.messages()
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	text := got[0].text
	for _, want := range []string{"Resumo diário de demandas paradas", "2 demandas paradas sem atividade há 7 dias ou mais", "#412 · Corrigir o cálculo do frete · parada há 10 dias", "Ajustar o relatório de vendas · pausada há 10 dias", "Nada foi cancelado"} {
		if !strings.Contains(text, want) {
			t.Fatalf("%q without %q", text, want)
		}
	}
	if strings.Contains(text, "Parada de ontem") || strings.Contains(text, "chave-secreta") {
		t.Fatal(text)
	}
	// Again the same day, and after a restart: nothing more.
	staleNow(t, e)
	e.staleLooked = time.Time{}
	staleNow(t, e)
	if n := len(c.messages()); n != 1 {
		t.Fatal("sent", n)
	}
	if load(t, e, d.ID).Status != "failed" || load(t, e, paused.ID).Status != "paused" {
		t.Fatal("a stop was changed")
	}
	// The next day it goes again.
	e.Store.Put(digestKind, d.ProductID, digestDay{Day: "2000-01-01"})
	e.staleLooked = time.Time{}
	staleNow(t, e)
	if n := len(c.messages()); n != 2 {
		t.Fatal("sent", n)
	}
	// A product whose states leave the summary out gets none.
	setHook(t, e, d.ProductID, testHook, core.NoticeAgentInvalid)
	e.Store.Put(digestKind, d.ProductID, digestDay{Day: "2000-01-01"})
	e.staleLooked = time.Time{}
	staleNow(t, e)
	if n := len(c.messages()); n != 2 {
		t.Fatal("sent", n)
	}
	// The age is the one of the settings.
	set := core.DefaultSettings
	set.StaleDays = 30
	e.Store.Put(core.SettingsKind, core.SettingsID, set)
	setHook(t, e, d.ProductID, testHook)
	e.Store.Put(digestKind, d.ProductID, digestDay{Day: "2000-01-01"})
	e.staleLooked = time.Time{}
	staleNow(t, e)
	if n := len(c.messages()); n != 2 {
		t.Fatal("a stop of 10 days entered a summary of 30", n)
	}
}

// The summary goes from 08:00 in the zone of the installation, not of the server (UTC in the
// container), and the day it records is the day there.
func TestStaleDigestFollowsTheZoneOfTheInstallation(t *testing.T) {
	every, clock, zone := staleEvery, staleClock, core.Zone()
	t.Cleanup(func() { staleEvery, staleClock = every, clock; core.SetZone(zone) })
	sp, err := core.LoadZone("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	core.SetZone(sp)
	staleEvery = 0
	e, d, _, _, c := notifyFixture(t)
	at := time.Date(2026, 12, 11, 10, 30, 0, 0, time.UTC) // 07:30 in São Paulo
	staleClock = func() time.Time { return at }
	old := at.Add(-10 * 24 * time.Hour).Format(time.RFC3339Nano)
	d.Status, d.CreatedAt, d.UpdatedAt = "failed", old, old
	e.Store.Put("demand", d.ID, d)
	staleNow(t, e)
	if n := len(c.messages()); n != 0 {
		t.Fatal("sent before 08:00 of the installation:", n)
	}
	at = time.Date(2026, 12, 11, 11, 5, 0, 0, time.UTC) // 08:05 in São Paulo
	staleNow(t, e)
	if n := len(c.messages()); n != 1 {
		t.Fatal("sent", n)
	}
	// 23:30 of the same day in São Paulo is already the 12th in UTC: still the day of the summary.
	at = time.Date(2026, 12, 12, 2, 30, 0, 0, time.UTC)
	staleNow(t, e)
	var sent digestDay
	if e.Store.Get(digestKind, d.ProductID, &sent); sent.Day != "2026-12-11" || len(c.messages()) != 1 {
		t.Fatal(sent, len(c.messages()))
	}
}
