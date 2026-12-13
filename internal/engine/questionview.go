package engine

import (
	"fmt"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// The question as one person sees it (docs/COORDENADOR.md 4.1): with whom it is and since when,
// whether it is the turn of the person, and the ladder in words (component Escada). Every phrase is
// written here; the panel shows them as they come.

// Viewer is the person who looks: the user of the session (empty for an access key) and the
// permissions of the role.
type Viewer struct {
	UserID      string
	Permissions []string
}

func (v Viewer) can(perm string) bool { return core.Contains(v.Permissions, perm) }

// LadderRow is one line of the ladder of a question. State: now (waiting for this person), done
// (reached), skip, answer, or empty for a rung still to come.
type LadderRow struct {
	When  string `json:"when"`
	At    string `json:"at,omitempty"`
	Who   string `json:"who"`
	Role  string `json:"role,omitempty"`
	Text  string `json:"text"`
	State string `json:"state"`
}

// QuestionView is a question for the panel and for the route of the questions.
type QuestionView struct {
	ID             string `json:"id"`
	DemandID       string `json:"demand_id"`
	ProductID      string `json:"product_id"`
	Status         string `json:"status"`
	Situation      string `json:"situation"`
	Summary        string `json:"summary"`
	Recommendation string `json:"recommendation,omitempty"`
	Risk           string `json:"risk,omitempty"`
	QuickAction    string `json:"quick_action,omitempty"`
	// With is the person the question is with, Since since when; Phrase says it ("Com Ana há
	// 12 min"), as the board, the list, Sua vez and the page show it.
	With   string `json:"with"`
	WithID string `json:"with_id,omitempty"`
	Since  string `json:"since"`
	Phrase string `json:"phrase"`
	// Mine: the ladder reached the viewer, who has the permission of the decision: the question is
	// in their turn. CanAnswer: the viewer may answer by the route of the question.
	Mine      bool        `json:"mine"`
	CanAnswer bool        `json:"can_answer"`
	NextAt    string      `json:"next_at,omitempty"`
	Morning   bool        `json:"morning,omitempty"`
	Ladder    []LadderRow `json:"ladder"`
	Answer    string      `json:"answer,omitempty"`
	CreatedAt string      `json:"created_at"`
	ClosedAt  string      `json:"closed_at,omitempty"`
	// Ask is the question of the coordinator to a person (ask_person), shown first; CanReply: the
	// viewer may answer it in words (AnswerPerson). NoOwner says the product has no responsible person.
	Ask      *AskView `json:"ask,omitempty"`
	CanReply bool     `json:"can_reply,omitempty"`
	NoOwner  string   `json:"no_owner,omitempty"`
}

// AskView is the question of the coordinator to a person as the panel shows it, with its answer.
type AskView struct {
	Text    string `json:"text"`
	By      string `json:"by"`
	At      string `json:"at"`
	Reply   string `json:"reply,omitempty"`
	Replied string `json:"replied,omitempty"` // "Respondida por Ana às 14:07."
	// Waiting says how many other demands of the same recurring cause wait for this answer
	// (recurringask.go); empty when none.
	Waiting string `json:"waiting,omitempty"`
}

// askView is the question of the coordinator of q for the panel (nil without one).
func askView(q core.QuestionDoc) *AskView {
	if q.Ask == nil {
		return nil
	}
	a := &AskView{Text: q.Ask.Text, By: q.Ask.By, At: q.Ask.At, Reply: q.Ask.Reply}
	if q.Ask.Reply != "" {
		a.Replied = fmt.Sprintf("Respondida por %s às %s.", q.Ask.RepliedBy, clockOf(parseStamp(q.Ask.RepliedAt), questionClock()))
	}
	return a
}

// QuestionView writes q for the viewer at now.
func (e *Engine) QuestionView(q core.QuestionDoc, v Viewer, now time.Time) QuestionView {
	out := QuestionView{ID: q.ID, DemandID: q.DemandID, ProductID: q.ProductID, Status: q.Status, Situation: core.SituationNames[q.Situation], Summary: q.Summary,
		Recommendation: q.Recommendation, Risk: q.Risk, QuickAction: q.QuickAction, NextAt: q.NextAt, Morning: q.Morning, CreatedAt: q.CreatedAt, ClosedAt: q.ClosedAt, Ladder: []LadderRow{}}
	var p core.Product
	e.Store.Get("product", q.ProductID, &p)
	var d core.Demand
	e.Store.Get("demand", q.DemandID, &d)
	holder := q.Holder()
	out.With, out.WithID, out.Since = holder.Name, holder.UserID, holder.At
	if out.With == "" {
		out.With, out.WithID, out.Since = e.Store.UserName(p.Owner), p.Owner, q.CreatedAt
	}
	out.Phrase = WithPhrase(out.With, parseStamp(out.Since), now)
	perm := q.Situation != "" && v.can(core.QuestionPerm(q.Situation))
	open := q.Status == core.QuestionOpen
	out.Mine = open && perm && q.Reached(v.UserID)
	out.CanAnswer = open && perm && (v.can(core.PermCoordinator) || e.InProduct(q, v.UserID))
	out.Ladder = e.ladderRows(q, d, p, now)
	if out.Ask = askView(q); out.Ask != nil {
		out.Ask.Waiting = e.RecurringWaitingText(q)
		out.CanReply = open && q.Ask.Reply == "" && (v.can(core.PermCoordinator) || e.InProduct(q, v.UserID) || q.Reached(v.UserID))
	}
	if q.NoOwner {
		out.NoOwner = noOwnerLine
	}
	if q.Status == core.QuestionAnswered {
		way := map[string]string{core.ViaNotification: ", pela notificação", core.ViaChat: ", pelo chat", core.ViaMCP: ", por MCP"}[q.AnsweredVia]
		out.Answer = fmt.Sprintf("Respondida por %s às %s%s.", q.AnsweredBy, core.InZone(parseStamp(q.AnsweredAt)).Format("15:04"), way)
	}
	return out
}

// WithPhrase says with whom a question is: "Com Ana há 12 min"; after a day, "Com Ana desde 9 dez".
func WithPhrase(name string, since, now time.Time) string {
	if name == "" {
		name = "o responsável"
	}
	if since.IsZero() {
		return "Com " + name
	}
	if now.Sub(since) >= 24*time.Hour {
		return "Com " + name + " desde " + core.ShortDate(since)
	}
	return "Com " + name + " há " + core.Elapsed(now.Sub(since))
}

// clockOf is the hour of a moment in the zone of the installation, with the day when not today.
func clockOf(t, now time.Time) string {
	l, n := core.InZone(t), core.InZone(now)
	if l.Year() == n.Year() && l.YearDay() == n.YearDay() {
		return l.Format("15:04")
	}
	return core.ShortDate(t)
}

// ladderRows are the lines of the ladder: who was called and how, who was skipped and why, who
// answered, and, while the question is open, who comes next and when.
func (e *Engine) ladderRows(q core.QuestionDoc, d core.Demand, p core.Product, now time.Time) []LadderRow {
	rows := []LadderRow{}
	open := q.Status == core.QuestionOpen
	latest := -1
	for _, n := range q.Notified {
		if n.Skipped == "" && n.Step > latest {
			latest = n.Step
		}
	}
	type reached struct {
		at  time.Time
		row LadderRow
	}
	list := []reached{}
	for _, n := range q.Notified {
		at := parseStamp(n.At)
		row := LadderRow{When: clockOf(at, now), At: n.At, Who: n.Name, Role: core.RungNames[n.Role]}
		switch {
		case n.Skipped != "":
			row.State, row.Text = "skip", "Pulado: "+n.Skipped+"."
		case q.Status == core.QuestionAnswered && n.UserID == q.AnsweredByID:
			continue
		default:
			// By where it really went: the devices that received the push (notify.Pusher), or only the
			// panel (no device, a question still waiting for the next alert, or a rung of the panel).
			row.State, row.Text = "done", "Recebeu a pergunta no painel."
			if n.Devices == 1 {
				row.Text = "Recebeu a pergunta em 1 aparelho e no painel."
			} else if n.Devices > 1 {
				row.Text = fmt.Sprintf("Recebeu a pergunta em %d aparelhos e no painel.", n.Devices)
			}
			if open && n.Step == latest {
				row.State = "now"
				row.Text += " Ainda sem resposta."
			}
		}
		list = append(list, reached{at, row})
	}
	for _, r := range q.Ladder {
		if r.Role == core.RungWebhook && r.ReachedAt != "" && q.WebhookSent {
			at := parseStamp(r.ReachedAt)
			list = append(list, reached{at, LadderRow{When: clockOf(at, now), At: r.ReachedAt, Who: "Espaço do produto no chat da equipe", Text: "Aviso enviado.", State: "done"}})
		}
	}
	// In the order things happened.
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && list[j].at.Before(list[j-1].at); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	for _, r := range list {
		rows = append(rows, r.row)
	}
	switch q.Status {
	case core.QuestionAnswered:
		at := parseStamp(q.AnsweredAt)
		way := map[string]string{core.ViaNotification: " pela notificação", core.ViaChat: " pelo chat", core.ViaMCP: " por MCP"}[q.AnsweredVia]
		text := fmt.Sprintf("Respondeu%s, %s depois.", way, core.Elapsed(time.Duration(q.AnswerSeconds)*time.Second))
		if !q.AnsweredInLadder {
			text = fmt.Sprintf("Respondeu%s no lugar de quem foi chamado, %s depois.", way, core.Elapsed(time.Duration(q.AnswerSeconds)*time.Second))
		}
		rows = append(rows, LadderRow{When: clockOf(at, now), At: q.AnsweredAt, Who: q.AnsweredBy, Text: text, State: "answer"})
	case core.QuestionExpired:
		at := parseStamp(q.ClosedAt)
		rows = append(rows, LadderRow{When: clockOf(at, now), At: q.ClosedAt, Who: "Pergunta encerrada", Text: "A parada terminou por outro caminho.", State: "done"})
	case core.QuestionSuperseded:
		at := parseStamp(q.ClosedAt)
		rows = append(rows, LadderRow{When: clockOf(at, now), At: q.ClosedAt, Who: "Pergunta encerrada", Text: "A demanda parou de novo, com outra pergunta.", State: "done"})
	}
	if !open {
		return rows
	}
	if q.Morning {
		rows = append(rows, LadderRow{Who: "Ninguém em horário de atendimento", Text: "A pergunta entra no resumo da manhã, às " + LoadSettings(e.Store, core.DefaultSettings).Morning() + ".", State: "skip"})
	}
	// A decision only a person takes (proposal, rule, link) shows only with whom it is and since when:
	// nobody should approve a proposal in a hurry (Praxis 2 DS, Escada).
	if q.Group == core.LadderLong {
		return rows
	}
	people, _ := e.Store.People()
	first := true
	for _, r := range q.Ladder {
		if r.ReachedAt != "" {
			continue
		}
		due := parseStamp(r.Due)
		row := LadderRow{When: clockOf(due, now), At: r.Due}
		if r.Role == core.RungWebhook {
			row.Who = "Espaço do produto no chat da equipe"
		} else {
			names := []string{}
			for _, rp := range e.rungPeople(&q, r.Role, d, p, people) {
				if !q.Reached(rp.id) {
					names = append(names, people[rp.id].Name)
				}
			}
			if len(names) == 0 {
				continue
			}
			row.Who, row.Role = core.Names(names), plural(len(names), core.RungNames[r.Role], rolePlural[r.Role])
		}
		if first {
			wait := due.Sub(now)
			if wait < time.Minute {
				row.Text = "Próximo aviso, em instantes."
			} else {
				row.Text = "Próximo aviso, em " + core.Elapsed(wait) + "."
			}
			first = false
		} else {
			row.Text = "Se ninguém responder antes."
		}
		rows = append(rows, row)
	}
	return rows
}

// OpenQuestions are the open questions by demand, for the board.
func (e *Engine) OpenQuestions() map[string]core.QuestionDoc {
	out := map[string]core.QuestionDoc{}
	list, err := e.Store.OpenQuestions()
	if err != nil {
		return out
	}
	for _, q := range list {
		out[q.DemandID] = q
	}
	return out
}

// People are the enabled users, for the views of the questions.
func (e *Engine) People() map[string]store.Person {
	people, _ := e.Store.People()
	return people
}

// Turn is a question as a card of the board shows it to the viewer: with whom, since when, in one
// phrase, and whether it is the turn of the viewer.
type Turn struct {
	ID        string `json:"id"`
	With      string `json:"with"`
	Since     string `json:"since"`
	Phrase    string `json:"phrase"`
	Mine      bool   `json:"mine"`
	CanAnswer bool   `json:"can_answer"`
	NextAt    string `json:"next_at,omitempty"`
	// Ask is the question of the coordinator to a person, shown first on the card and in Sua vez.
	Ask string `json:"ask,omitempty"`
	// AskWaiting says how many other demands of the same recurring cause wait for its answer.
	AskWaiting string `json:"ask_waiting,omitempty"`
}

// TurnOf is the question q for the viewer at now; ok is false when the ladder reached nobody (the
// stop is then the turn of whoever has the permission, as without an owner).
func (e *Engine) TurnOf(q core.QuestionDoc, v Viewer, now time.Time) (Turn, bool) {
	if len(q.Notified) == 0 {
		return Turn{}, false
	}
	holder := q.Holder()
	perm := v.can(core.QuestionPerm(q.Situation))
	t := Turn{ID: q.ID, With: holder.Name, Since: holder.At, NextAt: q.NextAt}
	if q.Ask != nil && q.Ask.Reply == "" {
		t.Ask = q.Ask.Text
		t.AskWaiting = e.RecurringWaitingText(q)
	}
	t.Phrase = WithPhrase(t.With, parseStamp(t.Since), now)
	t.Mine = perm && q.Reached(v.UserID)
	t.CanAnswer = perm && (v.can(core.PermCoordinator) || e.InProduct(q, v.UserID))
	return t, true
}
