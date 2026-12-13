package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

// Chat of the coordinator (decision 41, phase 3; docs/COORDENADOR.md 10.5). The routes of a person
// with chat.use: open a conversation (tied to a demand or general), list the own ones, read one
// (the panel asks every 2 s only while a turn runs), ask, cancel, try again and execute an action
// of an answer, which asks the permission of the action itself. Only the owner reads a
// conversation; users.manage reads every one by the routes of the audit. Nothing of the chat exists
// without an account with the role chat: the routes answer 503 and the board does not announce it.

// chatOwner is the owner key of the conversations of the request: the user, or "key:<id>" for an
// access key.
func chatOwner(r *http.Request) string {
	a := who(r)
	if a.Kind == "user" {
		return a.ID
	}
	return "key:" + a.ID
}

// chatFor reports whether the chat exists for the person of the request: the permission and an
// account with the role.
func (s *Server) chatFor(r *http.Request) bool {
	return who(r).Can(core.PermChat) && s.Engine.ChatReady()
}

// runReadable keeps the runs of the chat to the owner of their conversation and to the audit: the
// activity of a turn shows what the person asked.
func (s *Server) runReadable(r *http.Request, run core.Run) bool {
	if run.Stage == core.HealthStage {
		job, ok := s.healthRunJob(run)
		return ok && s.readableHealth(r, job)
	}
	if run.Stage == core.ProofStage {
		id := s.runDemandID(run)
		var d core.Demand
		return id != "" && s.Store.Get("demand", id, &d) == nil && s.Engine.Readable(chatOwner(r), d)
	}
	if run.Stage != core.Chat {
		return true
	}
	var c core.ChatDoc
	if s.Store.Get(core.ChatKind, run.DemandID, &c) != nil {
		return false
	}
	return !c.Shared() && (c.Owner == chatOwner(r) || who(r).Can(core.PermUsers))
}

// Proof runs belong to a proof document, so they do not enter the demand's
// execution history. Resolve their real demand before presenting a link or ACL.
func (s *Server) runDemandID(run core.Run) string {
	if run.Stage == core.HealthStage {
		if job, ok := s.healthRunJob(run); ok {
			return job.DemandID
		}
		return ""
	}
	if run.Stage != core.ProofStage {
		return run.DemandID
	}
	var proof core.ProofDoc
	if s.Store.Get(core.ProofKind, run.DemandID, &proof) != nil || proof.ID != run.ID || proof.ID != run.DemandID {
		return ""
	}
	return proof.DemandID
}

// chatSettings are the limits of the chat as the screen Coordenador edits them, and, sent by the page,
// who answers it (model or agents; empty keeps the saved one; the answers carry it as chat_answerer).
type chatSettings struct {
	PerUser       int    `json:"per_user"`
	PerHour       int    `json:"per_hour"`
	Minutes       int    `json:"minutes"`
	HistoryKiB    int    `json:"history_kib"`
	RetentionDays int    `json:"retention_days"`
	Answerer      string `json:"answerer,omitempty"`
}

func chatSettingsOf(set core.Settings) chatSettings {
	l := set.ChatLimits()
	return chatSettings{PerUser: l.PerUser, PerHour: l.PerHour, Minutes: l.Minutes, HistoryKiB: l.HistoryKiB, RetentionDays: l.RetentionDays}
}

// chatProblem answers an error of the chat.
func chatProblem(w http.ResponseWriter, err error) {
	var limit engine.ChatLimitError
	var answered engine.AnsweredError
	switch {
	case errors.Is(err, engine.ErrChatUnavailable):
		problem(w, 503, err)
	case errors.Is(err, engine.ErrChatNotFound), errors.Is(err, sql.ErrNoRows):
		problem(w, 404, engine.ErrChatNotFound)
	case errors.As(err, &limit):
		problem(w, 429, err)
	case errors.Is(err, engine.ErrForbidden):
		problem(w, 403, errors.New("sem permissão para esta ação: ela pede a permissão da própria ação, não a da conversa"))
	case errors.Is(err, engine.ErrOpenDecision), errors.Is(err, engine.ErrNotChatAction), errors.Is(err, engine.ErrUnknownAction):
		problem(w, 400, err)
	case errors.As(err, &answered):
		problem(w, 409, err)
	default:
		problem(w, 409, err)
	}
}

// chatDemand is the demand of a conversation, for its head.
type chatDemand struct {
	ID      string `json:"id"`
	Ref     string `json:"ref,omitempty"`
	Title   string `json:"title"`
	Product string `json:"product"`
}

// chatPinned is the question of the demand of a conversation, fixed on top: its situation, with
// whom it is and since when, and whether the person may answer.
type chatPinned struct {
	Situation string `json:"situation"`
	Summary   string `json:"summary,omitempty"`
	Phrase    string `json:"phrase"`
	CanAnswer bool   `json:"can_answer"`
}

// chatCite is a citation of an answer: Href opens what it points to (with Run, the run in the tab
// Execuções); without Href, the citation did not resolve to something real and shows as text.
type chatCite struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Href  string `json:"href,omitempty"`
	Run   string `json:"run,omitempty"`
}

type chatMessageView struct {
	ID      string              `json:"id"`
	Role    string              `json:"role"`
	Text    string              `json:"text,omitempty"`
	At      string              `json:"at"`
	When    string              `json:"when"`
	Status  string              `json:"status,omitempty"`
	Wait    string              `json:"wait,omitempty"`
	Error   string              `json:"error,omitempty"`
	Answer  string              `json:"answer,omitempty"`
	Cites   []chatCite          `json:"cites,omitempty"`
	Actions []engine.ChatAction `json:"actions,omitempty"`
	Retry   bool                `json:"retry,omitempty"`
	// Policy is the card "Autorizar sempre" of a suggestion of the answer (policy.go), for who may
	// save an authorization; the dialog opens from GET /chat/{id}/policy/{msg}.
	Policy *chatPolicyCard `json:"policy,omitempty"`
	// Answerer: model or agent, who answers (or answered) the turn; ByModel says it in words. Ran: the
	// actions the turn executed in the name of the person (chatmodel.go), each one already done.
	// Activity and Partial: what a turn the model answers is doing and the text of its answer so far
	// (the stream of the conversation sends them as they change).
	Answerer string         `json:"answerer,omitempty"`
	ByModel  string         `json:"by_model,omitempty"`
	Ran      []core.ChatRan `json:"ran,omitempty"`
	Activity string         `json:"activity,omitempty"`
	Partial  string         `json:"partial,omitempty"`
}

type chatView struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	OwnerName   string            `json:"owner_name"`
	Mine        bool              `json:"mine"`
	Demand      *chatDemand       `json:"demand"`
	FreeNow     bool              `json:"free_now"`
	Limit       string            `json:"limit,omitempty"`
	Open        bool              `json:"open"`
	Pinned      *chatPinned       `json:"pinned,omitempty"`
	Suggestions []string          `json:"suggestions,omitempty"`
	Messages    []chatMessageView `json:"messages"`
	// ModelAnswers: the model answers the conversation now (engine/chatmodel.go), so it may also run,
	// when the person asks, the safe actions in the person's name.
	ModelAnswers bool `json:"model_answers,omitempty"`
	// After echoes the message the view starts after (?after=): the panel keeps the ones up to it.
	After string `json:"after,omitempty"`
}

// chatView writes the conversation c for the request: mine, when the person is its owner (only
// then the actions may be clicked). after, when given, leaves out the messages up to it.
func (s *Server) chatView(r *http.Request, c core.ChatDoc, after string, mine bool) (chatView, error) {
	msgs, err := s.Store.ChatMessages(c.ID)
	if err != nil {
		return chatView{}, err
	}
	now := time.Now()
	v := chatView{ID: c.ID, Title: c.Title, OwnerName: c.OwnerName, Mine: mine, FreeNow: s.Engine.ChatFreeNow(), Messages: []chatMessageView{}, ModelAnswers: s.Engine.ChatModelAnswers()}
	if v.Title == "" {
		v.Title = "Conversa nova"
	}
	if mine {
		if l := s.Engine.ChatLimit(c.Owner); l != nil {
			v.Limit = l.Error()
		}
	}
	var d core.Demand
	if c.DemandID != "" && s.Store.Get("demand", c.DemandID, &d) == nil {
		v.Demand = &chatDemand{ID: d.ID, Ref: d.Ref, Title: d.Title, Product: d.Product.Name}
		if mine {
			v.Pinned = s.chatPinned(r, d, now)
		}
	}
	lastTurn := ""
	for _, m := range msgs {
		if m.Role == core.ChatAssistant {
			lastTurn = m.ID
			if m.Status == core.TurnQueued || m.Status == core.TurnRunning {
				v.Open = true
			}
		}
	}
	if len(msgs) == 0 && mine {
		if v.Demand != nil {
			sit := core.Situation("")
			if core.Stopped(d) {
				sit = core.Classify(d, "", nil)
			}
			v.Suggestions = core.ChatSuggestions(&d, sit)
		} else {
			v.Suggestions = core.ChatSuggestions(nil, "")
		}
	}
	perms := who(r).Permissions
	skip := after != ""
	for _, m := range msgs {
		if skip {
			if m.ID == after {
				skip = false
				v.After = after
			}
			continue
		}
		mv := chatMessageView{ID: m.ID, Role: m.Role, Text: m.Text, At: m.CreatedAt, When: core.ShortMoment(turnTime(m.CreatedAt)), Status: m.Status}
		if m.Role == core.ChatAssistant {
			mv.Answerer, mv.Ran = m.Answerer, m.Ran
			if m.Answerer == core.ChatByModel {
				mv.ByModel = "Respondida pelo modelo, sem conta de agente."
			}
			switch m.Status {
			case core.TurnQueued:
				mv.Wait = "Na fila: começa em instantes."
				if !v.FreeNow || m.ToAgent != "" {
					mv.Wait = "O Praxis responde assim que uma conta ficar livre. A pergunta fica na fila."
				}
				if m.ToAgent != "" {
					mv.Wait = "Uma conta de agente responde: " + m.ToAgent + ". " + mv.Wait
				}
			case core.TurnRunning:
				if live, ok := s.Engine.TurnLive(m.ID); ok {
					mv.Activity, mv.Partial = live.Activity, live.Text
					mv.Wait = fmt.Sprintf("%s, há %s.", live.Activity, seconds(now.Sub(turnTime(m.StartedAt))))
					break
				}
				doing := s.Engine.ChatActivity(m.RunID)
				if doing == "" {
					doing = "Começando a ler o contexto"
				}
				mv.Activity = doing
				mv.Wait = fmt.Sprintf("%s, há %s. Costuma levar de 20 a 90 s.", doing, seconds(now.Sub(turnTime(m.StartedAt))))
			case core.TurnFailed, core.TurnCancelled:
				mv.Retry = mine && m.ID == lastTurn
				if m.Status == core.TurnCancelled {
					mv.Error = "Pergunta cancelada."
				}
			case core.TurnDone:
				if m.Answer != nil {
					mv.Answer = m.Answer.Answer
					mv.Cites = s.chatCites(m.Answer.Cites, c.Owner)
					mv.Actions = s.Engine.ChatActionsOf(m, perms)
					mv.Policy = s.chatPolicyCardOf(r, m, mine)
					if !mine {
						for i := range mv.Actions {
							if mv.Actions[i].Done == "" {
								mv.Actions[i].Enabled, mv.Actions[i].Reason = false, "Só quem fez a pergunta executa as ações da conversa."
							}
						}
					}
				}
			}
		}
		v.Messages = append(v.Messages, mv)
	}
	return v, nil
}

// seconds is a short wait in words: "25 s", then the minutes.
func seconds(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d/time.Second))
	}
	return core.Elapsed(d)
}

// turnTime reads a moment of the chat; now when unreadable.
func turnTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Now()
	}
	return t
}

// chatPinned is the question of the demand, when it has one open, or its stop, for the person.
func (s *Server) chatPinned(r *http.Request, d core.Demand, now time.Time) *chatPinned {
	if !core.Stopped(d) {
		return nil
	}
	if q, ok := s.Engine.CurrentQuestion(d); ok && q.Status == core.QuestionOpen {
		qv := s.Engine.QuestionView(q, viewer(r), now)
		p := &chatPinned{Situation: qv.Situation, Summary: qv.Summary, Phrase: qv.Phrase, CanAnswer: qv.Mine || qv.CanAnswer}
		if p.CanAnswer {
			p.Phrase += "; você pode responder"
		}
		return p
	}
	sit := core.Classify(d, "", nil)
	p := &chatPinned{Situation: core.SituationNames[sit], Phrase: "Esperando uma decisão", CanAnswer: who(r).Can(core.QuestionPerm(sit))}
	if p.CanAnswer {
		p.Phrase += "; você pode decidir"
	}
	return p
}

// runRef finds a run id, or its first 8 characters, at the start of a reference.
var runRef = regexp.MustCompile(`^(?:runs/)?([0-9a-f]{8,24})`)

// mentionDir is the folder of the dossier of a demand named in a question.
var mentionDir = regexp.MustCompile(`^demandas/([^/]+)/`)

// chatCites resolves the citations of an answer to what the panel opens, among what the owner may
// read; one that resolves to nothing real stays as text.
func (s *Server) chatCites(cites []core.ChatCite, owner string) []chatCite {
	out := []chatCite{}
	readable := func(id string) (core.Demand, bool) {
		var d core.Demand
		if s.Store.Get("demand", id, &d) != nil || !s.Engine.Readable(owner, d) {
			return d, false
		}
		return d, true
	}
	run := func(ref string) (core.Run, bool) {
		m := runRef.FindStringSubmatch(strings.ToLower(ref))
		if m == nil {
			return core.Run{}, false
		}
		var r core.Run
		if len(m[1]) == 24 && s.Store.Get("run", m[1], &r) == nil {
			return r, true
		}
		// The first 8 characters, as the agents usually write a run: only when one run has them.
		var body string
		rows, err := s.Store.DB.Query("SELECT body FROM documents WHERE kind='run' AND id LIKE ? LIMIT 2", m[1][:8]+"%")
		if err != nil {
			return core.Run{}, false
		}
		defer rows.Close()
		count := 0
		for rows.Next() {
			count++
			rows.Scan(&body)
		}
		if count == 1 && json.Unmarshal([]byte(body), &r) == nil {
			return r, true
		}
		return core.Run{}, false
	}
	for _, c := range cites {
		v := chatCite{Kind: c.Kind, Label: c.Label}
		switch c.Kind {
		case "demand":
			ref := strings.TrimPrefix(strings.TrimSpace(c.Ref), "#")
			if d, ok := readable(ref); ok {
				v.Href = "#/demands/" + d.ID
			} else if d, ok := s.demandByRef(ref, owner); ok {
				v.Href = "#/demands/" + d.ID
			}
		case "run", "gate", "evidence", "file":
			if r, ok := run(c.Ref); ok && r.Stage != core.Chat && r.Stage != core.Coordination && r.Stage != core.Triage {
				if d, ok := readable(s.runDemandID(r)); ok {
					if r.Stage == core.ProofStage || r.Stage == core.HealthStage {
						v.Href = "#/demands/" + d.ID + "/pedido"
					} else {
						v.Href, v.Run = "#/demands/"+d.ID+"/execucoes", r.ID
					}
				}
			} else if c.Kind == "file" {
				if m := mentionDir.FindStringSubmatch(c.Ref); m != nil {
					if d, ok := s.demandByRef(m[1], owner); ok {
						v.Href = "#/demands/" + d.ID
					}
				}
			}
		case "event":
			if n, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(c.Ref), "#"), 10, 64); err == nil {
				if ev, err := s.Store.EventByID(n); err == nil && ev.DemandID != "" {
					if d, ok := readable(ev.DemandID); ok {
						v.Href = "#/demands/" + d.ID + "/historico"
					}
				}
			}
		}
		out = append(out, v)
	}
	return out
}

// demandByRef is the demand with that ref (the number of its card) the owner may read: the one
// still at work first, else the latest. Cancelled ones are left out.
func (s *Server) demandByRef(ref, owner string) (core.Demand, bool) {
	if ref == "" {
		return core.Demand{}, false
	}
	ds, err := store.List[core.Demand](s.Store, "demand")
	if err != nil {
		return core.Demand{}, false
	}
	var best core.Demand
	found := false
	for _, d := range ds {
		if d.Ref != ref || d.Status == "cancelled" || !s.Engine.Readable(owner, d) {
			continue
		}
		if !found || (core.Finished(best) && !core.Finished(d)) || (core.Finished(best) == core.Finished(d) && d.CreatedAt > best.CreatedAt) {
			best, found = d, true
		}
	}
	return best, found
}

// chatMentions are the demands a question names that the owner may read, at most core.ChatMaxMentions.
func (s *Server) chatMentions(text, owner, except string) []string {
	out := []string{}
	for _, ref := range core.ChatMentions(text) {
		if len(out) == core.ChatMaxMentions {
			break
		}
		if d, ok := s.demandByRef(ref, owner); ok && d.ID != except && !core.Contains(out, d.ID) {
			out = append(out, d.ID)
		}
	}
	return out
}

// chatOf reads a conversation of the person of the request.
func (s *Server) chatOf(r *http.Request) (core.ChatDoc, error) {
	var c core.ChatDoc
	if err := s.Store.Get(core.ChatKind, r.PathValue("id"), &c); err != nil || c.Shared() || c.Owner != chatOwner(r) {
		return c, engine.ErrChatNotFound
	}
	return c, nil
}

// openChat: POST /chat opens a conversation, tied to a demand ({"demand_id"}) or general. Tied to a
// demand, the one the person already has there goes on.
func (s *Server) openChat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DemandID string `json:"demand_id"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	if !s.Engine.ChatReady() {
		chatProblem(w, engine.ErrChatUnavailable)
		return
	}
	if in.DemandID != "" {
		var d core.Demand
		if s.Store.Get("demand", in.DemandID, &d) != nil || !s.Engine.Readable(chatOwner(r), d) {
			problem(w, 404, errors.New("demanda não encontrada"))
			return
		}
	}
	c, err := s.Engine.OpenChat(chatOwner(r), who(r).Name, in.DemandID)
	if err != nil {
		chatProblem(w, err)
		return
	}
	v, err := s.chatView(r, c, "", true)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 201, v)
}

// chatRow is one conversation in a list: the own recent ones, or the audit.
type chatRow struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	OwnerName string `json:"owner_name,omitempty"`
	DemandID  string `json:"demand_id,omitempty"`
	DemandRef string `json:"demand_ref,omitempty"`
	Demand    string `json:"demand,omitempty"`
	When      string `json:"when"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Turns     int    `json:"turns"`
	Actions   int    `json:"actions"`
}

func (s *Server) chatRows(list []core.ChatDoc, owners bool) []chatRow {
	out := []chatRow{}
	for _, c := range list {
		row := chatRow{ID: c.ID, Title: c.Title, DemandID: c.DemandID, When: core.ShortMoment(turnTime(c.UpdatedAt)), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, Turns: c.Turns, Actions: c.Actions}
		if row.Title == "" {
			row.Title = "Conversa sem pergunta"
		}
		if owners {
			row.OwnerName = c.OwnerName
		}
		if c.DemandID != "" {
			var d core.Demand
			if s.Store.Get("demand", c.DemandID, &d) == nil {
				row.DemandRef, row.Demand = d.Ref, d.Title
			} else {
				row.Demand = "Demanda removida"
			}
		}
		out = append(out, row)
	}
	return out
}

// chats: GET /chat, the conversations of the person, the most recent first.
func (s *Server) chats(w http.ResponseWriter, r *http.Request) {
	if !s.Engine.ChatReady() {
		chatProblem(w, engine.ErrChatUnavailable)
		return
	}
	list, err := s.Store.Chats(chatOwner(r), "")
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, map[string]any{"chats": s.chatRows(list, false), "free_now": s.Engine.ChatFreeNow()})
}

// chat: GET /chat/{id}?after=<message>, one conversation of the person.
func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	if !s.Engine.ChatReady() {
		chatProblem(w, engine.ErrChatUnavailable)
		return
	}
	c, err := s.chatOf(r)
	if err != nil {
		chatProblem(w, err)
		return
	}
	v, err := s.chatView(r, c, r.URL.Query().Get("after"), true)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, v)
}

// ask: POST /chat/{id}/messages {"text"}, a question; its turn goes to the queue.
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	text, err := core.CleanQuestion(in.Text)
	if err != nil {
		problem(w, 400, err)
		return
	}
	c, err := s.chatOf(r)
	if err != nil {
		chatProblem(w, err)
		return
	}
	if _, _, err = s.Engine.Ask(c.ID, c.Owner, text, s.chatMentions(text, c.Owner, c.DemandID)); err != nil {
		chatProblem(w, err)
		return
	}
	s.Store.Get(core.ChatKind, c.ID, &c)
	v, err := s.chatView(r, c, "", true)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 201, v)
}

// cancelTurn: POST /chat/{id}/cancel, cancels the turn in progress.
func (s *Server) cancelTurn(w http.ResponseWriter, r *http.Request) {
	s.turnAction(w, r, func(c core.ChatDoc) error {
		_, err := s.Engine.Cancel(c.ID, c.Owner)
		return err
	})
}

// retryTurn: POST /chat/{id}/retry, asks again the question of the turn that failed.
func (s *Server) retryTurn(w http.ResponseWriter, r *http.Request) {
	s.turnAction(w, r, func(c core.ChatDoc) error {
		_, err := s.Engine.Retry(c.ID, c.Owner)
		return err
	})
}

func (s *Server) turnAction(w http.ResponseWriter, r *http.Request, run func(core.ChatDoc) error) {
	c, err := s.chatOf(r)
	if err != nil {
		chatProblem(w, err)
		return
	}
	if err = run(c); err != nil {
		chatProblem(w, err)
		return
	}
	s.Store.Get(core.ChatKind, c.ID, &c)
	v, err := s.chatView(r, c, "", true)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, v)
}

// chatAction: POST /chat/{id}/actions/{msg}/{n} executes an action of the class safe of an answer,
// with the permission of the action itself (403 without it) and by the way of the chat ("Ana, pelo
// chat"). One of the class judgment answers 400: it is decided in the decision of the demand. An
// action whose stop was already resolved answers 409 with who resolved it.
func (s *Server) chatAction(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		problem(w, 400, engine.ErrNotChatAction)
		return
	}
	id, msg := r.PathValue("id"), r.PathValue("msg")
	d, _, err := s.Engine.ExecuteChat(context.WithoutCancel(r.Context()), id, msg, chatOwner(r), n, actor(r))
	if err != nil {
		chatProblem(w, err)
		return
	}
	var c core.ChatDoc
	s.Store.Get(core.ChatKind, id, &c)
	v, err := s.chatView(r, c, "", true)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, map[string]any{"demand": d, "chat": v})
}

// decisionActor is the actor of a decision of a demand (more cycles, guide, preexisting) and, when
// the decision was opened from an action of the chat (?chat=&msg=&n=), the way of the chat: the
// reference must name an action of that kind for that demand in a conversation of the person, not
// executed yet and of the same stop. done records the result in the conversation; ok is false when
// the reference was refused (the answer is already written).
func (s *Server) decisionActor(w http.ResponseWriter, r *http.Request, kind string) (a engine.Actor, done func(core.CoordAction), ok bool) {
	a, done = actor(r), func(core.CoordAction) {}
	q := r.URL.Query()
	chatID := q.Get("chat")
	if chatID == "" {
		return a, done, true
	}
	n, err := strconv.Atoi(q.Get("n"))
	if err != nil {
		problem(w, 400, engine.ErrNotChatAction)
		return a, done, false
	}
	msg := q.Get("msg")
	act, err := s.Engine.ChatSuggestion(chatID, msg, chatOwner(r), n)
	if err != nil {
		chatProblem(w, err)
		return a, done, false
	}
	if act.Action != kind || act.DemandID != r.PathValue("id") {
		problem(w, 400, errors.New("esta decisão não é a ação sugerida na conversa: abra a decisão pela própria conversa"))
		return a, done, false
	}
	a.Via = core.ViaChat
	return a, func(taken core.CoordAction) { s.Engine.ChatActionDone(chatID, msg, n, a, taken) }, true
}

// chatAudit: GET /chat/audit, every conversation (users.manage): who, when, which demand, how many
// questions and actions executed. The text opens by GET /chat/audit/{id}.
func (s *Server) chatAudit(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Chats("", "")
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, map[string]any{"chats": s.chatRows(list, true), "retention_days": engine.LoadSettings(s.Store, s.Defaults).ChatLimits().RetentionDays})
}

// chatAuditOne: GET /chat/audit/{id}, the text of one conversation for the audit (users.manage):
// read only, its actions never clickable here.
func (s *Server) chatAuditOne(w http.ResponseWriter, r *http.Request) {
	var c core.ChatDoc
	if err := s.Store.Get(core.ChatKind, r.PathValue("id"), &c); err != nil || c.Shared() {
		chatProblem(w, engine.ErrChatNotFound)
		return
	}
	v, err := s.chatView(r, c, "", c.Owner == chatOwner(r))
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, v)
}
