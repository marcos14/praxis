package engine

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// morningAt looks at the summary of the morning at the moment at (UTC), as after a restart (no look
// kept in memory), and returns the summaries sent so far.
func morningAt(s questionSetup, at time.Time) []PushMessage {
	*s.now = at
	s.e.mu.Lock()
	s.e.morningLooked = time.Time{}
	s.e.morningTick()
	s.e.mu.Unlock()
	s.e.noticeWG.Wait()
	out := []PushMessage{}
	for _, m := range s.push.sent() {
		if m.Morning {
			out = append(out, m)
		}
	}
	return out
}

// The summary of the morning goes once a day per person, at the hour in the zone of the installation
// (08:00 in São Paulo is 11:00 UTC), with the questions still open that reached the person; again
// after a restart it does not repeat, a person away gets none, and a controller started long after the
// hour skips the day.
func TestMorningSummaryOnceADayInTheZone(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	s.at(5) // Ana and Bruno
	if got := reached(s.question(t)); got != "Ana,Bruno" {
		t.Fatal(got)
	}
	// Carla is away until the 16th: skipped now (and the administrators reached at once), and out of
	// the summary of the 15th.
	s.e.Store.Put(core.AvailabilityKind, "carla", core.Availability{UserID: "carla", AwayUntil: "2026-12-16T00:00:00Z"})
	s.at(10)
	if got := reached(s.question(t)); got != "Ana,Bruno,Carla-,Eva" {
		t.Fatal(got)
	}

	// 07:59 in São Paulo (10:59 UTC, past 8 in UTC): not yet.
	if got := morningAt(s, time.Date(2026, 12, 15, 10, 59, 0, 0, time.UTC)); len(got) != 0 {
		t.Fatalf("before the hour of the zone: %+v", got)
	}
	got := morningAt(s, time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC))
	if names(got) != "ana,bruno,eva" {
		t.Fatalf("want Ana, Bruno and Eva: %+v", got)
	}
	for _, m := range got {
		if !strings.HasPrefix(m.Body, "1 demanda aguarda você desde ontem") || m.URL != "/#/sua-vez" || m.Tag != "praxis-morning" || m.QuickAction != "" || m.QuestionID != "" {
			t.Fatalf("%+v", m)
		}
	}
	// Later the same day, and after a restart in the middle of the round: nothing again.
	if got := morningAt(s, time.Date(2026, 12, 15, 11, 30, 0, 0, time.UTC)); len(got) != 3 {
		t.Fatalf("twice the same day: %+v", got)
	}
	s.e.Store.Delete(morningKind, morningRound)
	if got := morningAt(s, time.Date(2026, 12, 15, 11, 31, 0, 0, time.UTC)); len(got) != 3 {
		t.Fatalf("again after a restart: %+v", got)
	}
	// The next day the controller starts at 13:00 (5 h after the hour): no summary that day.
	if got := morningAt(s, time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)); len(got) != 3 {
		t.Fatalf("a summary of the morning in the afternoon: %+v", got)
	}
	// The hour comes from the settings; Carla is back.
	set := LoadSettings(s.e.Store, core.DefaultSettings)
	set.PushMorning = "07:00"
	s.e.Store.Put(core.SettingsKind, core.SettingsID, set)
	if got := morningAt(s, time.Date(2026, 12, 17, 9, 59, 0, 0, time.UTC)); len(got) != 3 {
		t.Fatalf("before 07:00: %+v", got)
	}
	if got := morningAt(s, time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)); len(got) != 7 || names(got[3:]) != "ana,bruno,carla,eva" {
		t.Fatalf("at 07:00 of the settings: %+v", got)
	}
}

// A question of the day, after the hour, already went on its own: no summary for it.
func TestMorningSummaryLeavesOutTheQuestionsOfTheDay(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)") // Monday 11:00
	s.e.noticeWG.Wait()
	if got := morningAt(s, time.Date(2026, 12, 14, 14, 30, 0, 0, time.UTC)); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func names(list []PushMessage) string {
	out := []string{}
	for _, m := range list {
		out = append(out, m.UserID)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// Without devices (Push nil) there is no summary, and nothing is recorded.
func TestMorningSummaryNeedsThePusher(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	s.e.noticeWG.Wait()
	s.e.Push = nil
	morningAt(s, time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC))
	var day digestDay
	if s.e.Store.Get(morningKind, "ana", &day) == nil {
		t.Fatal("recorded without a pusher")
	}
}

// The devices that received a question are on the ladder of the person ("em 2 aparelhos"); a later
// delivery (the next group of the person) updates them; a person without a device counts as reached
// by the panel.
func TestPushDeliveredShowsOnTheLadder(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	s.e.noticeWG.Wait()
	q := s.question(t)
	s.e.PushDelivered(q.ID, "ana", 2)
	q = s.question(t)
	if q.Notified[0].Devices != 2 {
		t.Fatalf("%+v", q.Notified)
	}
	view := s.e.QuestionView(q, Viewer{UserID: "ana", Permissions: []string{core.PermDemandsDecide}}, *s.now)
	found := false
	for _, r := range view.Ladder {
		if r.Who == "Ana" && strings.HasPrefix(r.Text, "Recebeu a pergunta em 2 aparelhos e no painel.") {
			found = true
		}
	}
	if !found {
		t.Fatalf("%+v", view.Ladder)
	}
	s.e.PushDelivered(q.ID, "ana", 0) // nothing delivered: keeps what was
	s.e.PushDelivered(q.ID, "ninguem", 3)
	if q = s.question(t); q.Notified[0].Devices != 2 || len(q.Notified) != 1 {
		t.Fatalf("%+v", q.Notified)
	}
}

// A later rung says for whom the question waited and that the person may answer.
func TestPushOfALaterRungSaysWhoItWaitedFor(t *testing.T) {
	s := questionFixture(t)
	stop(t, s.e, s.d, "limite de tempo da etapa esgotado (5 min)")
	s.at(5)
	got := s.push.sent()
	if len(got) != 2 || got[1].UserID != "bruno" || got[1].Body != "Aguardando Ana há 5 min. Tempo da etapa esgotado. Você pode responder." || got[1].ProductID != s.d.ProductID {
		t.Fatalf("%+v", got)
	}
	if got[0].Body != "Tempo da etapa esgotado." {
		t.Fatalf("the first rung: %+v", got[0])
	}
}
