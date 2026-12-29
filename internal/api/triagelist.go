package api

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The listing of the triage, filtered and in pages (decision 120). GET /intakes answered every card
// whole, and the page of the triage drew all of them at once: with a few hundred cards the answer
// passed 1 MB and the list of the cards waiting for a decision no longer fit a screen. The filters
// and the pages are of the server, so the free text reads what the listing never carried (the
// request of the card) and the answer has the size of one page.
//
// Without a parameter the answer is the one of before, plus the new keys: every card, in one page.

// maxIntakePage is the most cards one page of the listing carries.
const maxIntakePage = 200

// maxIntakeSearch bounds the free text of a search, in bytes: the field of the page takes 100
// characters, which are at most this many bytes.
const maxIntakeSearch = 400

// The dates a period of the listing can read.
const (
	intakeDateEntered = "entered" // the card entered the triage
	intakeDateTriaged = "triaged" // the latest triage ended
	intakeDateDecided = "decided" // a person approved, rejected or concluded
)

var intakeStatuses = []string{core.IntakeNew, core.IntakeRunning, core.IntakeTriaged, core.IntakeFailed, core.IntakeApproved, core.IntakeRejected, core.IntakeConcluded}

// intakeQuery is what a listing of the triage asks. The zero value asks every card.
type intakeQuery struct {
	Product string
	// Statuses empty: every status.
	Statuses map[string]bool
	// Terms are the words of the free text, folded (core.Fold): the card has all of them.
	Terms []string
	// Tags, folded: the card has every one. Type, folded: the type of the card.
	Tags []string
	Type string
	// Classification is the suggestion of the deep triage (core.ClassCancel and the others).
	Classification string
	// Date is the date the period reads; From and To are its ends, both included (zero: open).
	Date     string
	From, To time.Time
	// Size zero: every card in one page.
	Page, Size int
}

// intakeDay reads an end of a period: an instant (RFC 3339) or a day (2006-01-02), which is taken
// whole in UTC, from its first instant (start) or to its last.
func intakeDay(raw string, start bool) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, nil
	}
	day, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("data inválida: %q; use AAAA-MM-DD ou um instante RFC 3339", raw)
	}
	if !start {
		day = day.AddDate(0, 0, 1).Add(-time.Nanosecond)
	}
	return day, nil
}

// parseIntakeQuery reads the parameters of GET /intakes. A value it does not know is an error the
// person fixes, never a filter silently ignored.
func parseIntakeQuery(v url.Values) (intakeQuery, error) {
	q := intakeQuery{Product: v.Get("product"), Type: core.Fold(strings.TrimSpace(v.Get("type"))), Classification: strings.TrimSpace(v.Get("classification")), Date: v.Get("date")}
	for _, raw := range v["status"] {
		for _, s := range strings.Split(raw, ",") {
			if s = strings.TrimSpace(s); s == "" {
				continue
			}
			if !core.Contains(intakeStatuses, s) {
				return q, fmt.Errorf("situação desconhecida: %q; use %s", s, strings.Join(intakeStatuses, ", "))
			}
			if q.Statuses == nil {
				q.Statuses = map[string]bool{}
			}
			q.Statuses[s] = true
		}
	}
	text := strings.TrimSpace(v.Get("q"))
	if len(text) > maxIntakeSearch {
		return q, fmt.Errorf("busca longa demais: no máximo %d bytes", maxIntakeSearch)
	}
	q.Terms = strings.Fields(core.Fold(text))
	for _, raw := range v["tag"] {
		if t := core.Fold(strings.TrimSpace(raw)); t != "" {
			q.Tags = append(q.Tags, t)
		}
	}
	if q.Classification != "" && !core.Contains([]string{core.ClassCancel, core.ClassQuote, core.ClassBacklog}, q.Classification) {
		return q, fmt.Errorf("sugestão desconhecida: %q; use %s, %s ou %s", q.Classification, core.ClassCancel, core.ClassQuote, core.ClassBacklog)
	}
	switch q.Date {
	case "":
		q.Date = intakeDateEntered
	case intakeDateEntered, intakeDateTriaged, intakeDateDecided:
	default:
		return q, fmt.Errorf("data desconhecida: %q; use %s, %s ou %s", q.Date, intakeDateEntered, intakeDateTriaged, intakeDateDecided)
	}
	var err error
	if raw := strings.TrimSpace(v.Get("from")); raw != "" {
		if q.From, err = intakeDay(raw, true); err != nil {
			return q, err
		}
	}
	if raw := strings.TrimSpace(v.Get("to")); raw != "" {
		if q.To, err = intakeDay(raw, false); err != nil {
			return q, err
		}
	}
	if !q.From.IsZero() && !q.To.IsZero() && q.To.Before(q.From) {
		return q, errors.New("período inválido: o fim é anterior ao início")
	}
	if raw := v.Get("size"); raw != "" {
		if q.Size, err = strconv.Atoi(raw); err != nil || q.Size < 1 || q.Size > maxIntakePage {
			return q, fmt.Errorf("tamanho de página inválido: de 1 a %d", maxIntakePage)
		}
	}
	q.Page = 1
	if raw := v.Get("page"); raw != "" {
		if q.Page, err = strconv.Atoi(raw); err != nil || q.Page < 1 {
			return q, errors.New("página inválida: a primeira é a 1")
		}
	}
	return q, nil
}

// intakeDate is the date of in that the period of q reads; false: the card does not have it.
func (q intakeQuery) intakeDate(in core.Intake) (time.Time, bool) {
	raw := in.CreatedAt
	switch q.Date {
	case intakeDateTriaged:
		if raw = ""; in.Triage != nil {
			raw = in.Triage.At
		}
	case intakeDateDecided:
		if raw = ""; in.Decision != nil {
			raw = in.Decision.At
		}
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	return t, err == nil
}

// intakeText is everything of a card the free text searches, folded: its number (also as #N), what
// the card says (the long texts included, though the listing does not carry them), its tags and
// what the triage and the person who decided wrote.
func intakeText(in core.Intake) string {
	c := in.Card
	parts := []string{"#" + strconv.Itoa(c.ID), c.Title, c.Type, c.State, strings.Join(c.Tags, "\n"), c.Description, c.Acceptance, in.Error}
	if t := in.Triage; t != nil {
		parts = append(parts, t.Summary, strings.Join(t.Findings, "\n"), t.Alternative.What, t.Alternative.Where, t.Alternative.How, t.Alternative.Gaps)
	}
	if d := in.Decision; d != nil {
		parts = append(parts, d.By, d.Text)
	}
	return core.Fold(strings.Join(parts, "\n"))
}

// match reports whether in passes every filter of q but the one of the status, which the counts of
// the listing leave out.
func (q intakeQuery) match(in core.Intake) bool {
	if q.Product != "" && in.ProductID != q.Product {
		return false
	}
	if q.Type != "" && core.Fold(in.Card.Type) != q.Type {
		return false
	}
	if q.Classification != "" && (in.Triage == nil || in.Triage.Classification != q.Classification) {
		return false
	}
	for _, want := range q.Tags {
		has := false
		for _, t := range in.Card.Tags {
			has = has || core.Fold(t) == want
		}
		if !has {
			return false
		}
	}
	if !q.From.IsZero() || !q.To.IsZero() {
		at, ok := q.intakeDate(in)
		if !ok || !q.From.IsZero() && at.Before(q.From) || !q.To.IsZero() && at.After(q.To) {
			return false
		}
	}
	if len(q.Terms) > 0 {
		text := intakeText(in)
		for _, term := range q.Terms {
			if !strings.Contains(text, term) {
				return false
			}
		}
	}
	return true
}

// intakeQuartiles is the quartile (1 the highest) of each card with an opinion among the cards with
// an opinion of its product: information for whoever decides, never a cut. Cards with the same score
// share the quartile of the first of them. With fewer than four cards there is no quartile.
func intakeQuartiles(list []core.Intake) map[string]int {
	groups, out := map[string][]core.Intake{}, map[string]int{}
	for _, in := range list {
		if in.Triage != nil {
			groups[in.ProductID] = append(groups[in.ProductID], in)
		}
	}
	for _, g := range groups {
		if len(g) < 4 {
			continue
		}
		sort.SliceStable(g, func(i, j int) bool { return g[i].Triage.Score > g[j].Triage.Score })
		for n, in := range g {
			if n > 0 && g[n-1].Triage.Score == in.Triage.Score {
				out[in.ID] = out[g[n-1].ID]
				continue
			}
			out[in.ID] = n*4/len(g) + 1
		}
	}
	return out
}

// intakeRow is a card as the listing answers it: without the long texts of the card, which stay in
// its page, and with its quartile.
type intakeRow struct {
	core.Intake
	// Quartile absent: the product has fewer than four cards with an opinion, or the card has none.
	Quartile int `json:"quartile,omitempty"`
}

// intakeFacet is one value a filter can take and how many cards have it.
type intakeFacet struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// intakeFacets are the values the filters of the listing offer: the ones the cards of the product
// asked (every product, without one) have, whatever the other filters select, so a choice made
// does not take the others away.
type intakeFacets struct {
	Tags            []intakeFacet `json:"tags"`
	Types           []intakeFacet `json:"types"`
	Classifications []intakeFacet `json:"classifications"`
}

// facetCounter counts the values of one filter. Two spellings that fold to the same text are one
// value, shown as first seen.
type facetCounter struct {
	shown map[string]string
	count map[string]int
}

func newFacetCounter() *facetCounter {
	return &facetCounter{shown: map[string]string{}, count: map[string]int{}}
}

func (f *facetCounter) add(value string) {
	key := core.Fold(strings.TrimSpace(value))
	if key == "" {
		return
	}
	if _, ok := f.shown[key]; !ok {
		f.shown[key] = strings.TrimSpace(value)
	}
	f.count[key]++
}

func (f *facetCounter) list() []intakeFacet {
	keys := make([]string, 0, len(f.count))
	for k := range f.count {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]intakeFacet, 0, len(keys))
	for _, k := range keys {
		out = append(out, intakeFacet{Value: f.shown[k], Count: f.count[k]})
	}
	return out
}

// intakeListing is one page of the listing of the triage.
type intakeListing struct {
	Intakes []intakeRow `json:"intakes"`
	// Total counts the cards the filters select; Counts, by status, the ones every filter but the
	// status selects: what each tab of the page holds.
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
	// Page is the page answered: the last one when the page asked no longer exists.
	Page   int          `json:"page"`
	Pages  int          `json:"pages"`
	Size   int          `json:"size"`
	Facets intakeFacets `json:"facets"`
}

// listIntakes filters, orders (core.SortIntakes) and cuts the page q asks of list.
func listIntakes(list []core.Intake, q intakeQuery) intakeListing {
	out := intakeListing{Intakes: []intakeRow{}, Counts: map[string]int{}, Page: 1, Pages: 1}
	tags, types, classes := newFacetCounter(), newFacetCounter(), newFacetCounter()
	selected := []core.Intake{}
	for _, in := range list {
		if q.Product == "" || in.ProductID == q.Product {
			seen := map[string]bool{}
			for _, t := range in.Card.Tags {
				// A tag written twice in a card counts the card once.
				if key := core.Fold(strings.TrimSpace(t)); !seen[key] {
					seen[key] = true
					tags.add(t)
				}
			}
			types.add(in.Card.Type)
			if in.Triage != nil {
				classes.add(in.Triage.Classification)
			}
		}
		if !q.match(in) {
			continue
		}
		out.Counts[in.Status]++
		if len(q.Statuses) == 0 || q.Statuses[in.Status] {
			selected = append(selected, in)
		}
	}
	out.Facets = intakeFacets{Tags: tags.list(), Types: types.list(), Classifications: classes.list()}
	core.SortIntakes(selected)
	out.Total, out.Size = len(selected), q.Size
	if q.Size > 0 {
		out.Pages = max(1, (len(selected)+q.Size-1)/q.Size)
		out.Page = min(max(q.Page, 1), out.Pages)
		selected = selected[min((out.Page-1)*q.Size, len(selected)):min(out.Page*q.Size, len(selected))]
	}
	quartiles := intakeQuartiles(list)
	for _, in := range selected {
		in.Card.Description, in.Card.Acceptance = "", ""
		out.Intakes = append(out.Intakes, intakeRow{Intake: in, Quartile: quartiles[in.ID]})
	}
	return out
}
