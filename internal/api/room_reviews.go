package api

import (
	"errors"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

func (s *Server) roomReviewsDTO(r *http.Request, c core.ChatDoc, v *roomView) error {
	list, more, err := s.Store.RoomReviews(c.ID, "", 20)
	if err != nil {
		return err
	}
	v.Reviews = []engine.RoomReviewView{}
	v.ReviewsHasMore = more
	for _, review := range list {
		v.Reviews = append(v.Reviews, s.Engine.RoomReviewView(chatOwner(r), review, v.Audit))
	}
	if more && len(list) > 0 {
		v.ReviewsNextBefore = list[len(list)-1].ID
	}
	return nil
}

func (s *Server) roomReviewHistory(w http.ResponseWriter, r *http.Request) {
	c, _, err := s.Engine.Room(chatOwner(r), r.PathValue("id"), false)
	if err != nil {
		roomProblem(w, err)
		return
	}
	list, more, err := s.Store.RoomReviews(c.ID, r.URL.Query().Get("before"), 20)
	if err != nil {
		roomProblem(w, err)
		return
	}
	out := []engine.RoomReviewView{}
	next := ""
	for _, review := range list {
		out = append(out, s.Engine.RoomReviewView(chatOwner(r), review, false))
		next = review.ID
	}
	if _, _, err = s.Engine.Room(chatOwner(r), c.ID, false); err != nil {
		roomProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"reviews": out, "has_more": more, "next_before": next})
}

func (s *Server) replyRoomReview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientKey string `json:"client_key"`
		Text      string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	review, err := s.Engine.ReplyRoomReview(chatOwner(r), r.PathValue("id"), r.PathValue("review"), in.ClientKey, in.Text)
	if err != nil {
		if errors.Is(err, store.ErrRoomReviewAnswered) || errors.Is(err, store.ErrRoomKeyConflict) {
			respond(w, 409, map[string]any{"error": security.Redact(err.Error()), "review": s.Engine.RoomReviewView(chatOwner(r), review, false)})
		} else {
			roomProblem(w, err)
		}
		return
	}
	respond(w, 200, s.Engine.RoomReviewView(chatOwner(r), review, false))
}

func (s *Server) roomReviewInbox(w http.ResponseWriter, r *http.Request) {
	list, more, err := s.Store.RoomReviewInbox(chatOwner(r), r.URL.Query().Get("before"))
	if err != nil {
		roomProblem(w, err)
		return
	}
	out := []engine.RoomReviewView{}
	next := ""
	for _, review := range list {
		next = review.ID
		if _, _, err := s.Engine.Room(chatOwner(r), review.RoomID, false); err != nil {
			continue
		}
		view := s.Engine.RoomReviewView(chatOwner(r), review, false)
		if view.CanRespond {
			out = append(out, view)
		}
	}
	// Membership, responsibility and incident readability may change while the
	// bounded page is being projected. Recheck before releasing its contents.
	current := out[:0]
	for _, view := range out {
		var review core.RoomReview
		if s.Store.Get(core.RoomReviewKind, view.ID, &review) != nil {
			continue
		}
		if _, _, err := s.Engine.Room(chatOwner(r), review.RoomID, false); err != nil {
			continue
		}
		view = s.Engine.RoomReviewView(chatOwner(r), review, false)
		if view.CanRespond {
			current = append(current, view)
		}
	}
	out = current
	respond(w, 200, map[string]any{"reviews": out, "has_more": more, "next_before": next})
}
