package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/store"
)

type roomParticipantView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Active bool   `json:"active"`
}

type roomMessageView struct {
	ID         string `json:"id"`
	Sequence   int64  `json:"sequence"`
	Role       string `json:"role"`
	AuthorID   string `json:"author_id"`
	AuthorName string `json:"author_name"`
	AuthorKind string `json:"author_kind"`
	Text       string `json:"text"`
	ReplyTo    string `json:"reply_to,omitempty"`
	At         string `json:"at"`
}

type roomRelatedView struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	RoomID string `json:"room_id,omitempty"`
}

type roomView struct {
	Reviews             []engine.RoomReviewView   `json:"reviews"`
	ReviewsHasMore      bool                      `json:"reviews_has_more,omitempty"`
	ReviewsNextBefore   string                    `json:"reviews_next_before,omitempty"`
	Questions           []engine.RoomQuestionView `json:"questions"`
	QuestionsTruncated  bool                      `json:"questions_truncated,omitempty"`
	QuestionsNextAfter  string                    `json:"questions_next_after,omitempty"`
	Decisions           []roomDecisionView        `json:"decisions"`
	DecisionsHasMore    bool                      `json:"decisions_has_more,omitempty"`
	DecisionsNextBefore string                    `json:"decisions_next_before,omitempty"`
	ID                  string                    `json:"id"`
	Scope               string                    `json:"scope"`
	Title               string                    `json:"title"`
	DemandID            string                    `json:"demand_id,omitempty"`
	IncidentID          string                    `json:"incident_id,omitempty"`
	Revision            int                       `json:"revision"`
	CanSend             bool                      `json:"can_send"`
	CanManage           bool                      `json:"can_manage"`
	Audit               bool                      `json:"audit"`
	Participants        []roomParticipantView     `json:"participants"`
	Messages            []roomMessageView         `json:"messages"`
	HasMore             bool                      `json:"has_more"`
	FirstSequence       int64                     `json:"first_sequence"`
	LastSequence        int64                     `json:"last_sequence"`
	Related             []roomRelatedView         `json:"related"`
	RelatedTruncated    bool                      `json:"related_truncated,omitempty"`
}

func roomIdentityKind(id string) string {
	if strings.HasPrefix(id, "key:") {
		return "key"
	}
	return "user"
}

func roomMessage(m core.ChatMessage) roomMessageView {
	return roomMessageView{ID: m.ID, Sequence: m.Sequence, Role: m.Role, AuthorID: m.AuthorID, AuthorName: m.AuthorName, AuthorKind: roomIdentityKind(m.AuthorID), Text: m.Text, ReplyTo: m.ReplyTo, At: m.CreatedAt}
}

func roomProblem(w http.ResponseWriter, err error) {
	code := 500
	switch {
	case errors.Is(err, store.ErrRoomNotFound):
		code = 404
	case errors.Is(err, store.ErrRoomForbidden):
		code = 403
	case errors.Is(err, store.ErrRoomConflict), errors.Is(err, store.ErrRoomKeyConflict):
		code = 409
	case errors.Is(err, store.ErrRoomInput):
		code = 400
	case errors.Is(err, store.ErrRoomLimit):
		code = 429
	}
	problem(w, code, err)
}

func roomPagination(r *http.Request) (before, after int64, limit int, err error) {
	q := r.URL.Query()
	limit = 50
	if x := q.Get("limit"); x != "" {
		limit, err = strconv.Atoi(x)
		if err != nil {
			return 0, 0, 0, store.ErrRoomInput
		}
	}
	if x := q.Get("before"); x != "" {
		before, err = strconv.ParseInt(x, 10, 64)
		if err != nil || before <= 0 {
			return 0, 0, 0, store.ErrRoomInput
		}
	}
	if x := q.Get("after"); x != "" {
		after, err = strconv.ParseInt(x, 10, 64)
		if err != nil || after <= 0 {
			return 0, 0, 0, store.ErrRoomInput
		}
	}
	if limit < 1 || limit > core.RoomMaxPage || before > 0 && after > 0 {
		err = store.ErrRoomInput
	}
	return
}

func (s *Server) roomParticipants(c core.ChatDoc) []roomParticipantView {
	out := []roomParticipantView{}
	for _, p := range c.Participants {
		a, err := s.Store.OwnerActor(p.ID)
		name := p.Name
		if err == nil {
			name = a.Name
		}
		out = append(out, roomParticipantView{ID: p.ID, Name: name, Kind: roomIdentityKind(p.ID), Active: err == nil && !a.MustChange && a.Can(core.PermChat)})
	}
	return out
}

func (s *Server) roomDTO(r *http.Request, c core.ChatDoc, a store.Actor, audit bool, before, after int64, limit int) (roomView, error) {
	v := roomView{ID: c.ID, Scope: core.ChatShared, Title: c.Title, DemandID: c.DemandID, IncidentID: c.IncidentID, Revision: c.Revision, Audit: audit, Participants: s.roomParticipants(c), Messages: []roomMessageView{}, Related: []roomRelatedView{}}
	v.CanSend = !audit && a.Can(core.PermChat) && c.HasParticipant(chatOwner(r))
	v.CanManage = !audit && s.Store.RoomManager(c, chatOwner(r), a)
	if !audit && !v.CanSend {
		return v, nil
	} // successful self-removal returns no history
	msgs, more, err := s.Store.RoomMessages(c.ID, before, after, limit)
	if err != nil {
		return v, err
	}
	v.HasMore = more
	for _, m := range msgs {
		v.Messages = append(v.Messages, roomMessage(m))
	}
	if len(msgs) > 0 {
		v.FirstSequence, v.LastSequence = msgs[0].Sequence, msgs[len(msgs)-1].Sequence
	}
	s.roomRelated(r, c, &v)
	if err = s.roomDecisionsDTO(r, c, &v); err != nil {
		return v, err
	}
	// Recheck after projecting a page: a removal or permission revocation cannot
	// turn a slow read into continuing access to later messages.
	if _, _, err = s.Engine.Room(chatOwner(r), c.ID, audit); err != nil {
		return roomView{}, err
	}
	return v, nil
}

func (s *Server) roomRelated(r *http.Request, c core.ChatDoc, v *roomView) {
	add := func(kind, id, title string) {
		if len(v.Related) >= core.RoomMaxPage {
			v.RelatedTruncated = true
			return
		}
		demand, incident := "", ""
		if kind == "demand" {
			demand = id
		} else {
			incident = id
		}
		if _, _, err := s.Engine.RoomSubject(chatOwner(r), demand, incident); err != nil {
			return
		}
		link := roomRelatedView{Kind: kind, ID: id, Title: title}
		if rc, _, err := s.Engine.Room(chatOwner(r), core.SharedRoomID(demand, incident), false); err == nil {
			link.RoomID = rc.ID
		}
		v.Related = append(v.Related, link)
	}
	if c.IncidentID != "" {
		var it core.RecurringCause
		if s.Store.Get(core.RecurringKind, c.IncidentID, &it) == nil {
			for _, id := range it.Demands {
				var d core.Demand
				if s.Store.Get("demand", id, &d) == nil {
					add("demand", id, d.Title)
				}
				if v.RelatedTruncated {
					break
				}
			}
		}
		return
	}
	items, err := s.Store.RoomIncidents(c.DemandID, core.RoomMaxPage+1)
	if err != nil {
		return
	}
	for _, it := range items {
		add("incident", it.ID, it.Text)
	}
}

// Context is read-only; viewing a card never creates a room or adds participants.
func (s *Server) roomContext(w http.ResponseWriter, r *http.Request) {
	demand, incident := r.URL.Query().Get("demand_id"), r.URL.Query().Get("incident_id")
	if _, _, err := s.Engine.RoomSubject(chatOwner(r), demand, incident); err != nil {
		roomProblem(w, err)
		return
	}
	var c core.ChatDoc
	if err := s.Store.Get(core.ChatKind, core.SharedRoomID(demand, incident), &c); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			roomProblem(w, err)
			return
		}
		respond(w, 200, map[string]any{"can_open": true, "can_create": true})
		return
	}
	if !c.Shared() {
		roomProblem(w, store.ErrRoomConflict)
		return
	}
	ok := c.HasParticipant(chatOwner(r))
	reason := ""
	if !ok {
		reason = "Peça a um participante autorizado para convidar você à sala."
	}
	respond(w, 200, map[string]any{"id": c.ID, "can_open": ok, "can_create": false, "can_audit": who(r).Can(core.PermUsers), "reason": reason})
}

func (s *Server) openRoom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DemandID   string `json:"demand_id"`
		IncidentID string `json:"incident_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	c, err := s.Engine.OpenRoom(chatOwner(r), in.DemandID, in.IncidentID)
	if err != nil {
		roomProblem(w, err)
		return
	}
	v, err := s.roomDTO(r, c, who(r), false, 0, 0, 50)
	if err != nil {
		roomProblem(w, err)
		return
	}
	respond(w, 201, v)
}

func (s *Server) room(w http.ResponseWriter, r *http.Request)      { s.readRoom(w, r, false) }
func (s *Server) roomAudit(w http.ResponseWriter, r *http.Request) { s.readRoom(w, r, true) }

func (s *Server) readRoom(w http.ResponseWriter, r *http.Request, audit bool) {
	before, after, limit, err := roomPagination(r)
	if err != nil {
		roomProblem(w, err)
		return
	}
	c, a, err := s.Engine.Room(chatOwner(r), r.PathValue("id"), audit)
	if err != nil {
		if !audit && errors.Is(err, store.ErrRoomForbidden) && who(r).Can(core.PermUsers) {
			respond(w, 403, map[string]any{"error": err.Error(), "can_audit": true})
			return
		}
		roomProblem(w, err)
		return
	}
	v, err := s.roomDTO(r, c, a, audit, before, after, limit)
	if err != nil {
		roomProblem(w, err)
		return
	}
	if audit {
		// No message content is copied to events or to another room.
		if err = s.Store.RecordRoomAudit(c.ID, chatOwner(r)); err != nil {
			roomProblem(w, err)
			return
		}
	}
	respond(w, 200, v)
}

func (s *Server) sendRoomMessage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text      string `json:"text"`
		ClientKey string `json:"client_key"`
		ReplyTo   string `json:"reply_to"`
	}
	if !decode(w, r, &in) {
		return
	}
	m, replayed, err := s.Engine.SendRoomMessage(chatOwner(r), r.PathValue("id"), in.Text, in.ClientKey, in.ReplyTo)
	if err != nil {
		roomProblem(w, err)
		return
	}
	code := 201
	if replayed {
		code = 200
	}
	respond(w, code, map[string]any{"message": roomMessage(m), "replayed": replayed})
}

func (s *Server) getRoomParticipants(w http.ResponseWriter, r *http.Request) {
	c, a, err := s.Engine.Room(chatOwner(r), r.PathValue("id"), false)
	if err != nil {
		roomProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"revision": c.Revision, "can_manage": s.Store.RoomManager(c, chatOwner(r), a), "participants": s.roomParticipants(c)})
}

func (s *Server) setRoomParticipants(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision     int      `json:"revision"`
		Participants []string `json:"participants"`
	}
	if !decode(w, r, &in) {
		return
	}
	c, err := s.Engine.SetRoomParticipants(chatOwner(r), r.PathValue("id"), in.Revision, in.Participants)
	if errors.Is(err, store.ErrRoomConflict) {
		respond(w, 409, map[string]any{"error": err.Error(), "revision": c.Revision, "participants": s.roomParticipants(c), "can_manage": s.Store.RoomManager(c, chatOwner(r), who(r))})
		return
	}
	if err != nil {
		roomProblem(w, err)
		return
	}
	v, err := s.roomDTO(r, c, who(r), false, 0, 0, 50)
	if err != nil {
		roomProblem(w, err)
		return
	}
	respond(w, 200, v)
}

func (s *Server) roomCandidates(w http.ResponseWriter, r *http.Request) {
	c, a, err := s.Engine.Room(chatOwner(r), r.PathValue("id"), false)
	if err != nil {
		roomProblem(w, err)
		return
	}
	if !s.Store.RoomManager(c, chatOwner(r), a) {
		roomProblem(w, store.ErrRoomForbidden)
		return
	}
	limit := 100
	if x := r.URL.Query().Get("limit"); x != "" {
		limit, err = strconv.Atoi(x)
		if err != nil {
			roomProblem(w, store.ErrRoomInput)
			return
		}
	}
	items, more, err := s.Store.RoomCandidates(r.URL.Query().Get("after"), limit)
	if err != nil {
		roomProblem(w, err)
		return
	}
	out := []core.ChatParticipant{}
	for _, p := range items {
		if _, _, err = s.Engine.RoomSubject(p.ID, c.DemandID, c.IncidentID); err == nil {
			out = append(out, p)
		}
	}
	next := ""
	if more && len(items) > 0 {
		next = items[len(items)-1].ID
	}
	respond(w, 200, map[string]any{"candidates": out, "has_more": more, "next_after": next})
}
