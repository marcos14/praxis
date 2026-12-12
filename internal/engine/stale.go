package engine

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
)

// Old stops (decision 41, phase 0): a demand failed or paused without activity for days or more
// (core.Stale, the age in the settings) is marked on the board and, once a day, listed in a summary
// sent through the webhook of its product. Nothing is cancelled by itself. The day of the latest
// summary of each product is kept in the store, so a restart never sends it twice.

var (
	// staleEvery is between two looks at the old stops; staleHour is the hour, in the zone of the
	// installation (core.Zone), from which the summary of the day goes out. Tests change them and
	// the clock.
	staleEvery = 5 * time.Minute
	staleHour  = 8
	staleClock = time.Now
)

// digestKind keeps the day of the latest summary of a product (id: the product).
const digestKind = "stale_digest"

type digestDay struct {
	Day string `json:"day"`
}

// staleTick sends the summary of the day of each product that has old stops. The caller holds mu.
func (e *Engine) staleTick(ds []core.Demand) {
	now := staleClock()
	// The day and its hour are those of the installation, not of the server (UTC in a container).
	local := core.InZone(now)
	if now.Sub(e.staleLooked) < staleEvery || local.Hour() < staleHour {
		return
	}
	e.staleLooked = now
	day := local.Format("2006-01-02")
	days := LoadSettings(e.Store, core.DefaultSettings).Stale()
	byProduct := map[string][]staleDemand{}
	for _, d := range ds {
		if d.Status != "failed" && d.Status != "paused" {
			continue
		}
		last := e.lastActivity(d)
		if core.Stale(d, last, days, now) {
			byProduct[d.ProductID] = append(byProduct[d.ProductID], staleDemand{d, last})
		}
	}
	for productID, list := range byProduct {
		var sent digestDay
		if e.Store.Get(digestKind, productID, &sent) == nil && sent.Day == day {
			continue
		}
		// Recorded before it goes: a failed send waits for the next day, never repeats today.
		if err := e.Store.Put(digestKind, productID, digestDay{Day: day}); err != nil {
			slog.Warn("resumo de paradas antigas não registrado", "produto", productID, "erro", err)
			continue
		}
		p := e.currentProduct(list[0].Demand)
		e.staleDigest(p, list, days, now)
	}
}

type staleDemand struct {
	core.Demand
	last time.Time
}

// lastActivity is the latest moment a demand changed: its update or the end of one of its runs.
func (e *Engine) lastActivity(d core.Demand) time.Time {
	moments := []string{d.CreatedAt, d.UpdatedAt}
	if runs, err := e.Store.Runs(d.ID); err == nil {
		for _, r := range runs {
			moments = append(moments, r.FinishedAt)
		}
	}
	return core.LastActivity(moments...)
}

// staleDigest sends one summary of the old stops of a product, the oldest first; the result goes to
// the log of the installation, not to each demand.
func (e *Engine) staleDigest(p core.Product, list []staleDemand, days int, now time.Time) {
	if len(p.NotifyStates) > 0 && !core.Contains(p.NotifyStates, core.NoticeStaleDigest) {
		return
	}
	label := core.NoticeNames[core.NoticeStaleDigest]
	hook, _, err := e.webhook(p)
	if err != nil {
		e.Store.Event("", "notice_failed", fmt.Sprintf("Aviso de “%s” não enviado (%s): %s.", label, p.Name, err))
		return
	}
	if hook == "" {
		return
	}
	e.deliver([]string{""}, label+" · "+p.Name, notify.GoogleChat{URL: hook, Client: e.NotifyClient}, staleDigestText(p.Name, list, days, now, e.PublicURL), []string{hook, e.NotifyDefault})
}

// staleDigestText is the plain text of the summary: how many, each one by number, title, status and
// age, and the way to "Sua vez".
func staleDigestText(product string, list []staleDemand, days int, now time.Time, public string) string {
	sort.SliceStable(list, func(i, j int) bool { return list[i].last.Before(list[j].last) })
	var b strings.Builder
	n := len(list)
	what := fmt.Sprintf("%d demandas paradas", n)
	if n == 1 {
		what = "1 demanda parada"
	}
	fmt.Fprintf(&b, "*%s*: %s sem atividade há %d dias ou mais\nProduto: %s", core.NoticeNames[core.NoticeStaleDigest], what, days, notify.Plain(product))
	for i, d := range list {
		if i == maxNoticeCards {
			fmt.Fprintf(&b, "\n• e mais %d", n-maxNoticeCards)
			break
		}
		ref := ""
		if d.Ref != "" {
			ref = "#" + notify.Plain(d.Ref) + " · "
		}
		state := "parada"
		if d.Status == "paused" {
			state = "pausada"
		}
		age := int(now.Sub(d.last).Hours() / 24)
		fmt.Fprintf(&b, "\n• %s%s · %s há %d dias", ref, notify.Clip(notify.Plain(strings.TrimSpace(d.Title)), maxNoticeTitle), state, age)
	}
	b.WriteString("\nNada foi cancelado: cada uma espera uma decisão de quem cuida do produto.")
	if public = strings.TrimRight(public, "/"); public != "" {
		fmt.Fprintf(&b, "\n<%s/#/sua-vez|Abrir Sua vez>", public)
	} else {
		b.WriteString("\nVeja a página Sua vez do Praxis 2.")
	}
	return b.String()
}
