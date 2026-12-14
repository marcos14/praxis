package core

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Questions and their ladder (decision 41, phase 1.5; docs/COORDENADOR.md 8.4 to 8.8). In a product
// with a responsible person (Product.Owner), every stop that waits for a person becomes a question
// with an owner: the responsible person for the demand or for the product gets it first; when nobody
// answers within the time of the rung, the next rung is reached (the backup, the co-responsible
// people, the webhook of the product, the administrators). A person away, out of the hours of
// attendance or with the product muted is skipped at once. The first answer is the one that counts.
// Without a responsible person nothing of this exists: every wait is "Sua vez" of whoever has the
// permission, as before.

// Kinds of the documents of this file.
const (
	QuestionKind     = "question"
	SubscriptionKind = "subscription"
	AvailabilityKind = "availability"
)

// Statuses of a question.
const (
	QuestionOpen       = "open"       // the stop waits for an answer
	QuestionAnswered   = "answered"   // a person decided the stop (AnsweredBy)
	QuestionSuperseded = "superseded" // a new stop of the demand took its place
	QuestionExpired    = "expired"    // the stop ended without a decision recorded on it
)

// Roles of the rungs of a ladder.
const (
	RungCardOwner     = "card_owner"    // the responsible person for the demand (Demand.Owner)
	RungOwner         = "owner"         // the responsible person for the product
	RungBackup        = "backup"        // the backup of the product (and its owner after a card owner)
	RungCoresponsible = "coresponsible" // the co-responsible people of the product (Subscription)
	RungWebhook       = "webhook"       // the space of the product in the team chat (the notice of before)
	RungAdmins        = "admins"        // the people with coordinator.manage
)

// Ways a rung reaches its people. A person rung of channel push also gets the question in the panel;
// without a device (or before the next part of the phase), the panel is the only way.
const (
	ChannelPush    = "push"
	ChannelPanel   = "panel"
	ChannelWebhook = "webhook"
)

// Groups of ladders: how fast a situation climbs (docs/COORDENADOR.md 8.5).
const (
	LadderShort  = "short"  // operational decisions, quick and reversible
	LadderMedium = "medium" // preexisting problems: reading the evidence takes longer
	LadderLong   = "long"   // business decisions of a person only: nobody should approve in a hurry
)

// LadderTimes are the minutes, from the question, at which each rung after the first is reached.
// Zero: the rung does not exist in this ladder.
type LadderTimes struct {
	Backup        int `json:"backup"`
	Coresponsible int `json:"coresponsible"`
	Webhook       int `json:"webhook"`
	Admins        int `json:"admins"`
}

// Ladder are the times of the three groups; a group left nil takes the one of the installation
// (Settings.Ladder) and, without it, DefaultLadder.
type Ladder struct {
	Short  *LadderTimes `json:"short,omitempty"`
	Medium *LadderTimes `json:"medium,omitempty"`
	Long   *LadderTimes `json:"long,omitempty"`
}

// DefaultLadder are the times of the plan: short 0/5/10/30 min/2 h, medium 0/10/20/60 min/4 h,
// long 0/2 h/4 h/1 day. In the long one the administrators are not called, and nobody after the
// responsible person gets a push (LadderChannel).
var DefaultLadder = Ladder{
	Short:  &LadderTimes{Backup: 5, Coresponsible: 10, Webhook: 30, Admins: 120},
	Medium: &LadderTimes{Backup: 10, Coresponsible: 20, Webhook: 60, Admins: 240},
	Long:   &LadderTimes{Backup: 120, Coresponsible: 240, Webhook: 1440},
}

// MaxLadderMinutes bounds a rung: one week.
const MaxLadderMinutes = 7 * 24 * 60

// LadderGroup is the group of the ladder of a situation.
func LadderGroup(s Situation) string {
	switch {
	case s.HumanOnly():
		return LadderLong
	case s == SitPreexisting || s == SitUnverifiable:
		return LadderMedium
	}
	return LadderShort
}

// Group returns the times of one group of l, or nil when l does not set it.
func (l *Ladder) Group(g string) *LadderTimes {
	if l == nil {
		return nil
	}
	switch g {
	case LadderShort:
		return l.Short
	case LadderMedium:
		return l.Medium
	case LadderLong:
		return l.Long
	}
	return nil
}

// LadderTimesOf are the times in force for group g: the product's, then the installation's, then
// the default.
func LadderTimesOf(g string, product, installation *Ladder) LadderTimes {
	for _, l := range []*Ladder{product, installation, &DefaultLadder} {
		if t := l.Group(g); t != nil {
			return *t
		}
	}
	return LadderTimes{}
}

// ValidateLadder checks the times a product or the installation sets: each rung from 1 minute to a
// week, and the rungs in their order (a later one never before an earlier one).
func ValidateLadder(l *Ladder) error {
	if l == nil {
		return nil
	}
	names := map[string]string{LadderShort: "curta", LadderMedium: "média", LadderLong: "longa"}
	for _, g := range []string{LadderShort, LadderMedium, LadderLong} {
		t := l.Group(g)
		if t == nil {
			continue
		}
		last := 0
		for _, v := range []int{t.Backup, t.Coresponsible, t.Webhook, t.Admins} {
			if v < 0 || v > MaxLadderMinutes {
				return fmt.Errorf("escada %s: cada degrau de 1 minuto a 7 dias (%d minutos)", names[g], MaxLadderMinutes)
			}
			if v == 0 {
				continue
			}
			if v < last {
				return fmt.Errorf("escada %s: os degraus vão do substituto aos administradores, sem voltar no tempo", names[g])
			}
			last = v
		}
	}
	return nil
}

// LadderChannel is how a person rung reaches its people: push for every person in the short and
// medium ladders; in the long one only the first rung, the others by the panel (docs/COORDENADOR.md
// 8.5: no push after the responsible person in a decision of a person only).
func LadderChannel(group, role string, first bool) string {
	switch {
	case role == RungWebhook:
		return ChannelWebhook
	case group == LadderLong && !first:
		return ChannelPanel
	}
	return ChannelPush
}

// QuestionRung is one rung of the ladder of a question, as built at its creation.
type QuestionRung struct {
	AfterMin int    `json:"after_min"`
	Role     string `json:"role"`
	Channel  string `json:"channel"`
	// Due is when the rung is reached: AfterMin after the question or, when the rung of people
	// before it notified nobody, at once.
	Due string `json:"due"`
	// ReachedAt is when the rung was reached (empty: not yet). A rung is reached once.
	ReachedAt string `json:"reached_at,omitempty"`
}

// QuestionNotice is one person a rung reached: notified, or skipped with the reason.
type QuestionNotice struct {
	UserID string `json:"user"`
	Name   string `json:"name"`
	Step   int    `json:"step"`
	Role   string `json:"role"`
	At     string `json:"at"`
	// Channel is how the question reached the person: push (also in the panel) or panel.
	Channel string `json:"channel"`
	// Devices is how many devices received the push (the next part of the phase); 0: the panel only.
	Devices int `json:"devices"`
	// Pushed: the delivery to the devices was tried (Pusher), once.
	Pushed bool `json:"pushed,omitempty"`
	// Skipped is why the person was skipped ("ausente até 15 dez"); empty when notified.
	Skipped string `json:"skipped,omitempty"`
}

// QuestionDoc is the question of one stop of a demand (docs/COORDENADOR.md 8.8).
type QuestionDoc struct {
	// RoomID is present only on the independent room_review document. These
	// questions reuse the notice ladder, never the lifecycle of a demand stop.
	RoomID      string    `json:"room_id,omitempty"`
	ID          string    `json:"id"`
	DemandID    string    `json:"demand_id"`
	ProductID   string    `json:"product_id"`
	Situation   Situation `json:"situation"`
	StopEventID int64     `json:"stop_event_id"`
	StopKind    string    `json:"stop_kind"`
	// CoordinationID is the coordination opened for the same stop, when there is one.
	CoordinationID string `json:"coordination_id,omitempty"`
	// Summary says the stop in a few words, without any text of an agent, of a log or of the card
	// ("Card 1904: tempo da etapa esgotado"): it is what may leave the network in a push.
	Summary string `json:"summary"`
	// Recommendation is the recommendation of the coordinator in one sentence, once ready; Risk its
	// class; QuickAction the action a button of the notification may take (only of the class safe).
	Recommendation string `json:"recommendation,omitempty"`
	Risk           string `json:"risk,omitempty"`
	QuickAction    string `json:"quick_action,omitempty"`
	// Notice is the notice of the stop for the webhook, sent at the rung of the webhook (never at
	// the stop, in a product with a responsible person) and never after the answer.
	Notice *HeldNotice `json:"notice,omitempty"`
	// NoticeLine is the line of the recommendation under the reason in the notice of the webhook.
	NoticeLine string `json:"notice_line,omitempty"`
	// Group is the group of the ladder; Ladder its rungs; Step how many were reached; NextAt when the
	// next one is (empty: none left).
	Group    string           `json:"group"`
	Ladder   []QuestionRung   `json:"ladder"`
	Step     int              `json:"step"`
	NextAt   string           `json:"next_at,omitempty"`
	Notified []QuestionNotice `json:"notified"`
	// HoldUntil: the push of the question waits for the coordination of the stop until then (the
	// panel does not wait). Empty: nothing to wait for.
	HoldUntil string `json:"hold_until,omitempty"`
	// Updated marks a question whose recommendation came after it was pushed: the update goes with
	// the same tag, without a new sound.
	Updated bool `json:"updated,omitempty"`
	// Morning: nobody of the ladder was in hours when it ran out; the question waits for the summary
	// of the morning (sent by the next part of the phase).
	Morning bool `json:"morning,omitempty"`
	// WebhookSent: the notice of the rung of the webhook went out.
	WebhookSent bool   `json:"webhook_sent,omitempty"`
	Status      string `json:"status"`
	// The answer: who (name and user), by which way, the action, at which rung and how long after
	// the question.
	AnsweredBy    string `json:"answered_by,omitempty"`
	AnsweredByID  string `json:"answered_by_id,omitempty"`
	AnsweredVia   string `json:"answered_via,omitempty"`
	AnsweredAt    string `json:"answered_at,omitempty"`
	AnswerAction  string `json:"answer_action,omitempty"`
	AnsweredStep  int    `json:"answered_step,omitempty"`
	AnswerSeconds int64  `json:"answer_seconds,omitempty"`
	// AnsweredInLadder: the person who answered had been reached by the ladder.
	AnsweredInLadder bool   `json:"answered_in_ladder,omitempty"`
	CreatedAt        string `json:"created_at"`
	ClosedAt         string `json:"closed_at,omitempty"`
	// Ask is the objective question of the coordinator for this stop (ask_person, giveup.go): it goes
	// first wherever the stop is shown, and its text answer reopens the analysis. Nil: none.
	Ask *PersonQuestion `json:"ask,omitempty"`
	// NoOwner marks a question opened by ask_person in a product without a responsible person: it went
	// to who manages the coordinator, asking them to define one.
	NoOwner bool `json:"no_owner,omitempty"`
}

// PersonQuestion is a question of the coordinator to a person and its answer in words. The answer
// does not decide the stop: it is read by the next analysis of it.
type PersonQuestion struct {
	Text  string `json:"text"`
	By    string `json:"by"` // who asked: the coordinator under an authorization, or the person who applied it
	At    string `json:"at"`
	Reply string `json:"reply,omitempty"`
	// RepliedBy (name and user) and RepliedAt: who answered and when.
	RepliedBy   string `json:"replied_by,omitempty"`
	RepliedByID string `json:"replied_by_id,omitempty"`
	RepliedAt   string `json:"replied_at,omitempty"`
}

// Reached reports whether the ladder reached the user (notified or skipped).
func (q QuestionDoc) Reached(userID string) bool {
	if userID == "" {
		return false
	}
	for _, n := range q.Notified {
		if n.UserID == userID {
			return true
		}
	}
	return false
}

// Holder is the person the question is with: the first one notified; without one, the first one
// reached (skipped); "" when the ladder reached nobody.
func (q QuestionDoc) Holder() QuestionNotice {
	for _, n := range q.Notified {
		if n.UserID != "" && n.Skipped == "" {
			return n
		}
	}
	for _, n := range q.Notified {
		if n.UserID != "" {
			return n
		}
	}
	return QuestionNotice{}
}

// QuestionPerm is the permission the decision of a stop asks of a person: the business decisions and
// the preexisting problems are decided (demands.decide); the other stops are conducted
// (demands.operate: resume, more cycles, limits).
func QuestionPerm(s Situation) string {
	if s == SitPrerequisites {
		return PermDemandsOperate
	}
	if s.HumanOnly() || s == SitPreexisting || s == SitUnverifiable {
		return PermDemandsDecide
	}
	return PermDemandsOperate
}

// OwnerPerms are the permissions a responsible person for a product must have.
var OwnerPerms = []string{PermDemandsOperate, PermDemandsDecide}

// Subscription is the bell of one person in one product: follow (news only) or co-responsible
// (the questions after the deadline too).
type Subscription struct {
	UserID    string `json:"user_id"`
	ProductID string `json:"product_id"`
	Level     string `json:"level"`
	CreatedAt string `json:"created_at"`
}

// Levels of a subscription.
const (
	SubFollow        = "follow"
	SubCoresponsible = "coresponsible"
)

// SubscriptionID is the id of the subscription of a user in a product.
func SubscriptionID(userID, productID string) string { return userID + ":" + productID }

// Hours are the hours of attendance of a person: days of the week (1 Monday to 7 Sunday) and a
// range of hours, in the zone of the installation.
type Hours struct {
	Days []int  `json:"days"`
	From string `json:"from"`
	To   string `json:"to"`
}

// Availability is when a person may be called (docs/COORDENADOR.md 8.4.2): away until a moment,
// the hours of attendance and the products muted until a moment.
type Availability struct {
	UserID    string            `json:"user_id"`
	AwayUntil string            `json:"away_until,omitempty"`
	Hours     *Hours            `json:"hours,omitempty"`
	Mute      map[string]string `json:"mute,omitempty"`
}

var clock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// ValidateAvailability checks and normalizes what a person sets, dropping what already ended.
func ValidateAvailability(a *Availability, now time.Time) error {
	if a.AwayUntil = strings.TrimSpace(a.AwayUntil); a.AwayUntil != "" {
		t, err := time.Parse(time.RFC3339, a.AwayUntil)
		if err != nil {
			return errors.New("ausente até: informe data e hora")
		}
		if !t.After(now) {
			a.AwayUntil = ""
		} else {
			a.AwayUntil = t.UTC().Format(time.RFC3339)
		}
	}
	if h := a.Hours; h != nil {
		if len(h.Days) == 0 && h.From == "" && h.To == "" {
			a.Hours = nil
		} else {
			seen := map[int]bool{}
			days := []int{}
			for _, d := range h.Days {
				if d < 1 || d > 7 {
					return errors.New("horário de atendimento: dias de 1 (segunda) a 7 (domingo)")
				}
				if !seen[d] {
					seen[d] = true
					days = append(days, d)
				}
			}
			if len(days) == 0 {
				return errors.New("horário de atendimento: marque ao menos um dia")
			}
			if !clock.MatchString(h.From) || !clock.MatchString(h.To) || h.From >= h.To {
				return errors.New("horário de atendimento: informe o início e o fim (HH:MM), o fim depois do início")
			}
			h.Days = days
		}
	}
	mute := map[string]string{}
	for p, until := range a.Mute {
		t, err := time.Parse(time.RFC3339, until)
		if err != nil {
			return errors.New("silenciar produto: informe até quando")
		}
		if t.After(now) {
			mute[p] = t.UTC().Format(time.RFC3339)
		}
	}
	a.Mute = nil
	if len(mute) > 0 {
		a.Mute = mute
	}
	return nil
}

// Unavailable says why the person is not called now for a question of the product (ausente, fora do
// horário, silenciado), or "" when the person is available.
func (a Availability) Unavailable(productID string, now time.Time) string {
	if t, err := time.Parse(time.RFC3339, a.AwayUntil); err == nil && t.After(now) {
		return "ausente até " + ShortMoment(t)
	}
	if t, err := time.Parse(time.RFC3339, a.Mute[productID]); err == nil && t.After(now) {
		return "silenciou o produto até " + ShortMoment(t)
	}
	if !a.InHours(now) {
		return "fora do horário de atendimento"
	}
	return ""
}

// InHours reports whether now is in the hours of attendance (always, without hours).
func (a Availability) InHours(now time.Time) bool {
	h := a.Hours
	if h == nil || len(h.Days) == 0 {
		return true
	}
	local := InZone(now)
	day := int(local.Weekday())
	if day == 0 {
		day = 7
	}
	hm := local.Format("15:04")
	for _, d := range h.Days {
		if d == day {
			return hm >= h.From && hm < h.To
		}
	}
	return false
}

// Away reports whether the person marked itself away until after now.
func (a Availability) Away(now time.Time) bool {
	t, err := time.Parse(time.RFC3339, a.AwayUntil)
	return err == nil && t.After(now)
}

// Muted reports whether the person muted the product until after now.
func (a Availability) Muted(productID string, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, a.Mute[productID])
	return err == nil && t.After(now)
}

// WorkDay reports whether the day of now, in the zone of the installation, is one of the days of the
// hours of attendance (always, without hours): the summary of the morning skips the days off.
func (a Availability) WorkDay(now time.Time) bool {
	h := a.Hours
	if h == nil || len(h.Days) == 0 {
		return true
	}
	day := int(InZone(now).Weekday())
	if day == 0 {
		day = 7
	}
	return slices.Contains(h.Days, day)
}

// Status says the availability in a few words, for the menu: "Disponível", "Ausente até 15 dez",
// "Fora do horário".
func (a Availability) Status(now time.Time) string {
	if t, err := time.Parse(time.RFC3339, a.AwayUntil); err == nil && t.After(now) {
		return "Ausente até " + ShortMoment(t)
	}
	if !a.InHours(now) {
		return "Fora do horário"
	}
	return "Disponível"
}

var shortMonths = []string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}

// ShortDate is a day in the zone of the installation: "15 dez".
func ShortDate(t time.Time) string {
	t = InZone(t)
	return fmt.Sprintf("%d %s", t.Day(), shortMonths[t.Month()-1])
}

// ShortMoment is a moment in the zone of the installation, as short as it can be said: the hour
// today ("15:00"), the day at midnight ("15 dez"), or both ("15 dez, 14:00").
func ShortMoment(t time.Time) string {
	local, now := InZone(t), InZone(time.Now())
	if local.Year() == now.Year() && local.YearDay() == now.YearDay() {
		return local.Format("15:04")
	}
	if local.Hour() == 0 && local.Minute() == 0 {
		return ShortDate(t)
	}
	return ShortDate(t) + ", " + local.Format("15:04")
}

// Elapsed is a duration in words, in minutes up to an hour and in hours after it: "menos de 1 min",
// "12 min", "2 h", "1 h 5 min", "3 d".
func Elapsed(d time.Duration) string {
	m := int(d / time.Minute)
	switch {
	case m < 1:
		return "menos de 1 min"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m < 24*60:
		if m%60 == 0 || m >= 10*60 {
			return fmt.Sprintf("%d h", m/60)
		}
		return fmt.Sprintf("%d h %d min", m/60, m%60)
	}
	return fmt.Sprintf("%d d", m/(24*60))
}

// Names joins names in Portuguese: "Ana", "Ana e Bruno", "Ana, Bruno e Carla".
func Names(list []string) string {
	switch len(list) {
	case 0:
		return ""
	case 1:
		return list[0]
	}
	return strings.Join(list[:len(list)-1], ", ") + " e " + list[len(list)-1]
}

// RungNames name the roles of the rungs for a person ("Ana, responsável pelo produto").
var RungNames = map[string]string{
	RungCardOwner: "responsável pela demanda", RungOwner: "responsável pelo produto", RungBackup: "substituto",
	RungCoresponsible: "corresponsável", RungAdmins: "administrador", RungWebhook: "espaço do produto no chat da equipe",
}

// MorningSummary is the summary of the morning of one person (docs/COORDENADOR.md 8.6), from the
// questions still open that reached the person: "5 demandas aguardam você desde ontem: 3 com
// recomendação pronta, 2 propostas." The words "desde ontem" when one of them is from before the day
// (dayStart). Only numbers: nothing of the cards leaves the network in it.
func MorningSummary(list []QuestionDoc, dayStart time.Time) string {
	rec, proposals, others := 0, 0, 0
	old := false
	for _, q := range list {
		switch {
		case q.Situation == SitAwaitingApproval:
			proposals++
		case q.Recommendation != "":
			rec++
		default:
			others++
		}
		if t, err := time.Parse(time.RFC3339Nano, q.CreatedAt); err == nil && t.Before(dayStart) {
			old = true
		}
	}
	n := len(list)
	head := fmt.Sprintf("%d demandas aguardam você", n)
	if n == 1 {
		head = "1 demanda aguarda você"
	}
	if old {
		head += " desde ontem"
	}
	parts := []string{}
	if rec > 0 {
		parts = append(parts, fmt.Sprintf("%d com recomendação pronta", rec))
	}
	if proposals > 0 {
		parts = append(parts, map[bool]string{true: "1 proposta", false: fmt.Sprintf("%d propostas", proposals)}[proposals == 1])
	}
	if others > 0 && len(parts) > 0 {
		parts = append(parts, map[bool]string{true: "1 outra decisão", false: fmt.Sprintf("%d outras decisões", others)}[others == 1])
	}
	if len(parts) == 0 {
		return head + "."
	}
	return head + ": " + strings.Join(parts, ", ") + "."
}

// QuestionSummary is the stop in a few words for a push: the number of the card and the situation,
// never its title, an error, a log or a report.
func QuestionSummary(d Demand, s Situation) string {
	what := SituationNames[s]
	if what == "" {
		what = SituationNames[SitOther]
	}
	if d.Ref != "" {
		return "Card " + d.Ref + ": " + strings.ToLower(what[:1]) + what[1:]
	}
	return what
}
