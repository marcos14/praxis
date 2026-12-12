package core

import (
	"testing"
	"time"
)

// The summary of the morning counts the questions by what they ask, with "desde ontem" when one of
// them is older than the day.
func TestMorningSummary(t *testing.T) {
	day := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	yesterday, today := day.Add(-20*time.Hour).Format(time.RFC3339Nano), day.Add(time.Hour).Format(time.RFC3339Nano)
	q := func(s Situation, rec, at string) QuestionDoc {
		return QuestionDoc{Situation: s, Recommendation: rec, CreatedAt: at}
	}
	cases := []struct {
		list []QuestionDoc
		want string
	}{
		{[]QuestionDoc{q(SitStageTimeout, "Aplicar os limites", yesterday), q(SitStageTimeout, "Retomar", yesterday), q(SitCycleLimit, "Permitir 1 ciclo", today), q(SitAwaitingApproval, "", yesterday), q(SitAwaitingApproval, "", today)},
			"5 demandas aguardam você desde ontem: 3 com recomendação pronta, 2 propostas."},
		{[]QuestionDoc{q(SitStageTimeout, "", today)}, "1 demanda aguarda você."},
		{[]QuestionDoc{q(SitAwaitingApproval, "", today), q(SitCycleLimit, "", today)}, "2 demandas aguardam você: 1 proposta, 1 outra decisão."},
	}
	for _, c := range cases {
		if got := MorningSummary(c.list, day); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// The ceiling of the notifications and the hour of the summary: zero keeps the default of the plan
// (an installation that saved its settings before they existed), out of range is refused.
func TestPushSettings(t *testing.T) {
	s := DefaultSettings
	if s.PushInterval() != 10*time.Minute || s.Morning() != "08:00" {
		t.Fatalf("defaults %v %s", s.PushInterval(), s.Morning())
	}
	s.PushEvery, s.PushMorning = 15, "07:30"
	if err := s.Validate(); err != nil || s.PushInterval() != 15*time.Minute || s.Morning() != "07:30" {
		t.Fatalf("set: %v %v %s", err, s.PushInterval(), s.Morning())
	}
	for _, bad := range []Settings{{PushEvery: 241}, {PushEvery: -1}, {PushEvery: 1}, {PushMorning: "8h"}, {PushMorning: "25:00"}} {
		b := DefaultSettings
		b.PushEvery, b.PushMorning = bad.PushEvery, bad.PushMorning
		if b.Validate() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
