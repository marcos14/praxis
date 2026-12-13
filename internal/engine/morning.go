package engine

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The summary of the morning on the devices (decision 41, phase 1.5; docs/COORDENADOR.md 8.6): once a
// day, from the hour of the settings (Settings.PushMorning, 08:00 by default) in the zone of the
// installation, each person gets one notification with how many questions still wait for them: the
// open questions the ladder reached them with (notified, or skipped because out of hours, which are the
// ones marked Morning). Whoever is away, or on a day off of the hours of attendance, gets none; a
// product muted leaves the summary. The day of the latest summary of each person is kept in the store
// before it goes, so a restart never sends it twice; a controller off at the hour sends it when it
// starts, up to morningLate after the hour.

// morningKind keeps the day of the latest summary of each person (id: the user), and of the latest
// round (morningRound).
const (
	morningKind  = "push_morning"
	morningRound = "_round"
	// morningLate: a controller that starts later than this after the hour skips the summary of the day.
	morningLate = 4 * time.Hour
)

// morningEvery is between two looks at the summary; tests change it.
var morningEvery = time.Minute

// noPermission is the reason a person without the permission of the decision was skipped: the
// question is not theirs, not even in the morning.
const noPermission = "sem a permissão desta decisão"

// morningTick sends the summary of the morning of the day to each person who has questions waiting.
// The caller holds mu.
func (e *Engine) morningTick() {
	if e.Push == nil {
		return
	}
	now := questionClock()
	if !e.morningLooked.IsZero() && now.Sub(e.morningLooked) < morningEvery && !now.Before(e.morningLooked) {
		return
	}
	e.morningLooked = now
	h, m := LoadSettings(e.Store, core.DefaultSettings).MorningAt()
	local := core.InZone(now)
	from := time.Date(local.Year(), local.Month(), local.Day(), h, m, 0, 0, local.Location())
	day := local.Format("2006-01-02")
	// One round a day: at the hour, or at the start of a controller that was off at the hour, until
	// morningLate after it; a question of the afternoon is not a summary of the morning.
	var round digestDay
	if local.Before(from) || local.Sub(from) > morningLate || e.Store.Get(morningKind, morningRound, &round) == nil && round.Day == day {
		return
	}
	list, err := e.Store.OpenQuestions()
	if err != nil {
		return
	}
	reviews, err := e.Store.OpenRoomReviews()
	if err != nil {
		return
	}
	for _, review := range reviews {
		list = append(list, review.QuestionDoc)
	}
	people, err := e.Store.People()
	if err != nil {
		return
	}
	defer e.Store.Put(morningKind, morningRound, digestDay{Day: day})
	byPerson := map[string][]core.QuestionDoc{}
	order := []string{}
	for _, q := range list {
		// What waited through the night: a question of the day after the hour already went on its own.
		if t, err := time.Parse(time.RFC3339Nano, q.CreatedAt); err != nil || !t.Before(from) {
			continue
		}
		seen := map[string]bool{}
		for _, n := range q.Notified {
			if q.RoomID != "" && e.Store.RoomReviewCanReply(core.RoomReview{QuestionDoc: q}, n.UserID) != nil {
				continue
			}
			// Only a rung that goes to the devices (core.LadderChannel): in the long ladder only the
			// responsible person gets a push, in the morning too.
			if _, ok := people[n.UserID]; !ok || seen[n.UserID] || n.Skipped == noPermission || n.Channel != core.ChannelPush {
				continue
			}
			seen[n.UserID] = true
			if _, ok := byPerson[n.UserID]; !ok {
				order = append(order, n.UserID)
			}
			byPerson[n.UserID] = append(byPerson[n.UserID], q)
		}
	}
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	for _, id := range order {
		var sent digestDay
		if e.Store.Get(morningKind, id, &sent) == nil && sent.Day == day {
			continue
		}
		// Recorded before it goes, and also when nothing goes today: a person away at the hour does
		// not get the summary of the morning in the afternoon.
		if err := e.Store.Put(morningKind, id, digestDay{Day: day}); err != nil {
			slog.Warn("resumo da manhã não registrado", "erro", err)
			continue
		}
		a := e.Store.Availability(id)
		if a.Away(now) || !a.WorkDay(now) {
			continue
		}
		mine := []core.QuestionDoc{}
		for _, q := range byPerson[id] {
			if !a.Muted(q.ProductID, now) {
				mine = append(mine, q)
			}
		}
		if len(mine) == 0 {
			continue
		}
		body, url := core.MorningSummary(mine, start), "/#/sua-vez"
		for _, q := range mine {
			if q.RoomID != "" {
				body = fmt.Sprintf("%d pendências aguardam você, incluindo revisões de decisões nas salas.", len(mine))
				break
			}
		}
		e.push(PushMessage{UserID: id, Tag: "praxis-morning", Title: "", Body: body, URL: url, Morning: true}, "")
	}
}
