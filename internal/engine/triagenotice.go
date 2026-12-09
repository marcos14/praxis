package engine

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/store"
)

// Notices of the triage (decision 39): the same webhook (the product's own or the installation's)
// and the same filter of states as the notices of demands (notify.go), no other channel. A triage
// that ends records in its card the notice to send (core.IntakeNotice: waiting for a decision, or
// failed). The notices of a product go grouped, one message per round of triages: when no card of
// the product is in triage and none waits for a triage that can start today, or, in a long round,
// triageNoticeWait after the oldest notice not sent. With the daily limit of 30 triages that is a
// handful of messages a day per product, never one per card. The message carries only the number,
// the title and the score of each card: never the opinion, the text of the card nor an error.

const (
	// triageNoticeWait is the most a notice of a triage waits for the round of its product to end.
	triageNoticeWait = time.Hour
	// maxNoticeCards bounds the cards listed in one notice; the rest are counted.
	maxNoticeCards = 10
	// maxNoticeTitle bounds the title of a card in a notice, in characters.
	maxNoticeTitle = 120
)

// triageNoticeTick sends the notices of the triage whose round ended. The caller holds mu.
func (e *Engine) triageNoticeTick() {
	if time.Since(e.noticeLooked) < triageQueueEvery {
		return
	}
	e.noticeLooked = time.Now()
	intakes, err := store.List[core.Intake](e.Store, "intake")
	if err != nil {
		slog.Warn("avisos da triagem: cards não lidos", "erro", err)
		return
	}
	pending, running, queued := map[string][]core.Intake{}, map[string]bool{}, map[string]bool{}
	for _, in := range intakes {
		switch in.Status {
		case core.IntakeRunning:
			running[in.ProductID] = true
		case core.IntakeNew:
			queued[in.ProductID] = true
		}
		if in.Notice != nil {
			pending[in.ProductID] = append(pending[in.ProductID], in)
		}
	}
	for productID, list := range pending {
		var p core.Product
		found := e.Store.Get("product", productID, &p) == nil
		over := !running[productID] && (!queued[productID] || !found || !p.Triaging() || e.triagesToday(productID) >= p.Triage.DailyLimit)
		if !over && time.Since(oldestNotice(list)) < triageNoticeWait {
			continue
		}
		e.triageNotice(p, found, list)
	}
}

// oldestNotice is when the oldest notice of the list was recorded.
func oldestNotice(list []core.Intake) time.Time {
	oldest := time.Now()
	for _, in := range list {
		if t, err := time.Parse(time.RFC3339Nano, in.Notice.At); err == nil && t.Before(oldest) {
			oldest = t
		}
	}
	return oldest
}

// triageNotice sends one notice with the cards of a product whose notices are due, and marks them
// as handled: a card decided or sent back to the queue since its triage ended is left out. The
// caller holds mu.
func (e *Engine) triageNotice(p core.Product, found bool, list []core.Intake) {
	ready, failed := []core.Intake{}, []core.Intake{}
	for _, in := range list {
		switch {
		case in.Notice.Kind == core.NoticeTriageReady && in.Status == core.IntakeTriaged && in.Triage != nil:
			ready = append(ready, in)
		case in.Notice.Kind == core.NoticeTriageFailed && in.Status == core.IntakeFailed:
			failed = append(failed, in)
		}
		in.Notice = nil
		if err := e.Store.Put("intake", in.ID, in); err != nil {
			slog.Error("persistência do aviso da triagem", "id", in.ID, "erro", err)
		}
	}
	if !found {
		return
	}
	if len(p.NotifyStates) > 0 {
		if !core.Contains(p.NotifyStates, core.NoticeTriageReady) {
			ready = nil
		}
		if !core.Contains(p.NotifyStates, core.NoticeTriageFailed) {
			failed = nil
		}
	}
	if len(ready)+len(failed) == 0 {
		return
	}
	ids := []string{}
	for _, in := range append(append([]core.Intake{}, ready...), failed...) {
		ids = append(ids, in.ID)
	}
	label := "Triagem de cards"
	if len(failed) == 0 {
		label = core.NoticeNames[core.NoticeTriageReady]
	} else if len(ready) == 0 {
		label = core.NoticeNames[core.NoticeTriageFailed]
	}
	hook, _, err := e.webhook(p)
	if err != nil {
		for _, id := range ids {
			e.Store.Event(id, "notice_failed", fmt.Sprintf("Aviso de “%s” não enviado: %s.", label, err))
		}
		return
	}
	if hook == "" {
		return
	}
	text := triageNoticeText(p.Name, ready, failed, e.PublicURL)
	e.deliver(ids, label, notify.GoogleChat{URL: hook, Client: e.NotifyClient}, text, []string{hook, e.NotifyDefault})
}

// triageNoticeText is the plain text of a notice of the triage: how many cards wait for a decision
// (by score, the highest first) and how many triages failed, each card by number, title and score,
// and the link to the page of the triage.
func triageNoticeText(product string, ready, failed []core.Intake, public string) string {
	var b strings.Builder
	plural := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	lines := func(list []core.Intake, score bool) {
		for i, in := range list {
			if i == maxNoticeCards {
				fmt.Fprintf(&b, "\n• e mais %d", len(list)-maxNoticeCards)
				break
			}
			fmt.Fprintf(&b, "\n• Card %d · %s", in.Card.ID, notify.Clip(notify.Plain(strings.TrimSpace(in.Card.Title)), maxNoticeTitle))
			if score {
				b.WriteString(" · score " + scoreText(in.Triage.Score))
			}
		}
	}
	sort.SliceStable(ready, func(i, j int) bool { return ready[i].Triage.Score > ready[j].Triage.Score })
	sort.SliceStable(failed, func(i, j int) bool { return failed[i].Card.ID < failed[j].Card.ID })
	if len(ready) > 0 {
		fmt.Fprintf(&b, "*%s*: %s", core.NoticeNames[core.NoticeTriageReady], plural(len(ready), "card triado aguarda decisão", "cards triados aguardam decisão"))
	} else {
		fmt.Fprintf(&b, "*%s*: %s", core.NoticeNames[core.NoticeTriageFailed], plural(len(failed), "card", "cards"))
	}
	b.WriteString("\nProduto: " + notify.Plain(product))
	if len(ready) > 0 {
		lines(ready, true)
		if len(failed) > 0 {
			fmt.Fprintf(&b, "\n*%s*: %s", core.NoticeNames[core.NoticeTriageFailed], plural(len(failed), "card", "cards"))
		}
	}
	lines(failed, false)
	if public = strings.TrimRight(public, "/"); public != "" {
		fmt.Fprintf(&b, "\n<%s/#/triage|Abrir a triagem>", public)
	} else {
		b.WriteString("\nVeja a página Triagem do Praxis 2.")
	}
	return b.String()
}
