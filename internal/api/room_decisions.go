package api

import (
	"errors"
	"net/http"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

type roomDecisionView struct {
	CanRequestReview   bool                `json:"can_request_review"`
	ReviewReason       string              `json:"review_reason,omitempty"`
	ID                 string              `json:"id"`
	RoomID             string              `json:"room_id"`
	Revision           int                 `json:"revision"`
	Status             string              `json:"status"`
	Kind               string              `json:"kind"`
	DemandID           string              `json:"demand_id"`
	QuestionID         string              `json:"question_id,omitempty"`
	CoordinationID     string              `json:"coordination_id,omitempty"`
	Scope              string              `json:"scope"`
	Effect             string              `json:"effect"`
	Targets            []string            `json:"targets"`
	Text               string              `json:"text,omitempty"`
	Stages             []core.Stage        `json:"stages,omitempty"`
	ExpiresAt          string              `json:"expires_at,omitempty"`
	ConfirmUntil       string              `json:"confirm_until"`
	CreatedBy          string              `json:"created_by"`
	CreatedByID        string              `json:"created_by_id"`
	CreatedAt          string              `json:"created_at"`
	ConfirmedBy        string              `json:"confirmed_by,omitempty"`
	ConfirmedByID      string              `json:"confirmed_by_id,omitempty"`
	ConfirmedAt        string              `json:"confirmed_at,omitempty"`
	FinishedAt         string              `json:"finished_at,omitempty"`
	Result             string              `json:"result,omitempty"`
	Error              string              `json:"error,omitempty"`
	ResultID           string              `json:"result_id,omitempty"`
	ReviewOf           string              `json:"review_of,omitempty"`
	ReviewSummary      string              `json:"review_summary,omitempty"`
	Action             *core.CoordAction   `json:"action,omitempty"`
	CanConfirm         bool                `json:"can_confirm"`
	Reason             string              `json:"reason,omitempty"`
	ConfirmationAuthor roomParticipantView `json:"confirmation_author"`
	PreexistingContext *exactDecisionView  `json:"preexisting_context,omitempty"`
	ActionLabel        string              `json:"action_label,omitempty"`
}

type roomQuestionDetail struct {
	engine.RoomQuestionView
	Preexisting *exactDecisionsView `json:"preexisting,omitempty"`
}

func (s *Server) roomDecisionDTO(r *http.Request, x core.RoomDecision, audit bool) roomDecisionView {
	v := roomDecisionView{ID: x.ID, RoomID: x.RoomID, Revision: x.Revision, Status: x.Status, Kind: x.Kind, DemandID: x.DemandID, QuestionID: x.QuestionID, CoordinationID: x.CoordinationID, Scope: x.Scope, Effect: x.Effect, Targets: x.Targets, Text: x.Text, Stages: x.Stages, ExpiresAt: x.ExpiresAt, ConfirmUntil: x.ConfirmUntil, CreatedBy: x.CreatedBy, CreatedByID: x.CreatedByID, CreatedAt: x.CreatedAt, ConfirmedBy: x.ConfirmedBy, ConfirmedByID: x.ConfirmedByID, ConfirmedAt: x.ConfirmedAt, FinishedAt: x.FinishedAt, Result: x.Result, Error: x.Error, ResultID: x.ResultID, Action: x.Action, ConfirmationAuthor: roomParticipantView{ID: chatOwner(r), Name: who(r).Name, Kind: who(r).Kind, Active: true}}
	v.ReviewOf = x.ReviewOf
	v.ReviewSummary = x.ReviewSummary
	// Only the canonical, permission-checked evidence projection reaches the UI.
	if x.ExactPreview != nil {
		var d core.Demand
		if s.Store.Get("demand", x.DemandID, &d) == nil {
			pv := s.exactDecisionView(withIncidentProjection(r), d, *x.ExactPreview, exactDecisionUses{}, false)
			v.PreexistingContext = &pv
			v.ActionLabel = core.PreexistingNames[x.ExactPreview.Action]
		}
	}
	if !audit {
		v.CanConfirm, v.Reason = s.Engine.RoomDecisionCanConfirm(chatOwner(r), x)
		v.CanRequestReview, v.ReviewReason = s.Engine.RoomDecisionCanReview(chatOwner(r), x)
	} else {
		v.Reason = "Leitura de auditoria."
		v.ReviewReason = v.Reason
	}
	return v
}

func (s *Server) roomDecisionsDTO(r *http.Request, c core.ChatDoc, v *roomView) error {
	questions, next, err := s.Engine.RoomQuestionsPage(chatOwner(r), c.ID, v.Audit, "", "")
	if err != nil {
		return err
	}
	v.Questions, v.QuestionsTruncated, v.QuestionsNextAfter = questions, next != "", next
	decisions, more, err := s.Store.RoomDecisions(c.ID, "", 20)
	if err != nil {
		return err
	}
	v.Decisions = []roomDecisionView{}
	v.DecisionsHasMore = more
	for _, x := range decisions {
		v.Decisions = append(v.Decisions, s.roomDecisionDTO(r, x, v.Audit))
	}
	if more && len(decisions) > 0 {
		v.DecisionsNextBefore = decisions[len(decisions)-1].ID
	}
	return s.roomReviewsDTO(r, c, v)
}

func (s *Server) roomDecisionProblem(w http.ResponseWriter, r *http.Request, x core.RoomDecision, err error) {
	code := 409
	switch {
	case errors.Is(err, store.ErrRoomForbidden), errors.Is(err, engine.ErrForbidden), errors.Is(err, engine.ErrNotInLadder):
		code = 403
	case errors.Is(err, store.ErrRoomNotFound):
		code = 404
	case errors.Is(err, store.ErrRoomInput), errors.Is(err, engine.ErrUnknownAction):
		code = 400
	}
	out := map[string]any{"error": security.Redact(err.Error())}
	if x.ID != "" && code == 409 {
		out["decision"] = s.roomDecisionDTO(r, x, false)
	}
	respond(w, code, out)
}

func (s *Server) prepareRoomDecision(w http.ResponseWriter, r *http.Request) {
	var in core.RoomDecisionInput
	if !decode(w, r, &in) {
		return
	}
	x, err := s.Engine.PrepareRoomDecision(chatOwner(r), r.PathValue("id"), in)
	if err != nil {
		s.roomDecisionProblem(w, r, x, err)
		return
	}
	respond(w, 201, s.roomDecisionDTO(r, x, false))
}

func (s *Server) confirmRoomDecision(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision int `json:"revision"`
	}
	if !decode(w, r, &in) {
		return
	}
	var x core.RoomDecision
	if s.Store.Get(core.RoomDecisionKind, r.PathValue("decision"), &x) != nil || x.RoomID != r.PathValue("id") {
		roomProblem(w, store.ErrRoomNotFound)
		return
	}
	var validate func(*core.Product) error
	if x.Kind == "registry" {
		// Reuse exactly the registration form's validator and save serialization.
		s.productMu.Lock()
		defer s.productMu.Unlock()
		products, err := store.List[core.Product](s.Store, "product")
		if err != nil {
			problem(w, 500, err)
			return
		}
		validate = func(p *core.Product) error { return s.validateProduct(p, products) }
	}
	x, err := s.Engine.ConfirmRoomDecision(r.Context(), chatOwner(r), r.PathValue("id"), x.ID, in.Revision, validate)
	if err != nil {
		s.roomDecisionProblem(w, r, x, err)
		return
	}
	respond(w, 200, s.roomDecisionDTO(r, x, false))
}

func (s *Server) roomDecisionHistory(w http.ResponseWriter, r *http.Request) {
	c, _, err := s.Engine.Room(chatOwner(r), r.PathValue("id"), false)
	if err != nil {
		roomProblem(w, err)
		return
	}
	list, more, err := s.Store.RoomDecisions(c.ID, r.URL.Query().Get("before"), 20)
	if err != nil {
		roomProblem(w, err)
		return
	}
	out := []roomDecisionView{}
	next := ""
	for _, x := range list {
		out = append(out, s.roomDecisionDTO(r, x, false))
		next = x.ID
	}
	if _, _, err = s.Engine.Room(chatOwner(r), c.ID, false); err != nil {
		roomProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"decisions": out, "has_more": more, "next_before": next})
}

func (s *Server) roomQuestionDetail(w http.ResponseWriter, r *http.Request) {
	c, _, err := s.Engine.Room(chatOwner(r), r.PathValue("id"), false)
	if err != nil {
		roomProblem(w, err)
		return
	}
	qs, _, err := s.Engine.RoomQuestionsPage(chatOwner(r), c.ID, false, "", r.PathValue("demand"))
	if err != nil {
		roomProblem(w, err)
		return
	}
	for _, q := range qs {
		if q.DemandID != r.PathValue("demand") {
			continue
		}
		out := roomQuestionDetail{RoomQuestionView: q}
		var d core.Demand
		if s.Store.Get("demand", q.DemandID, &d) == nil && d.Preexisting != nil {
			exact, err := s.exactDecisions(r, d)
			if err != nil {
				s.roomDecisionProblem(w, r, core.RoomDecision{}, err)
				return
			}
			out.Preexisting = &exact
		}
		if _, _, err = s.Engine.Room(chatOwner(r), c.ID, false); err != nil {
			roomProblem(w, err)
			return
		}
		respond(w, 200, out)
		return
	}
	roomProblem(w, store.ErrRoomNotFound)
}

func (s *Server) roomQuestionsPage(w http.ResponseWriter, r *http.Request) {
	qs, next, err := s.Engine.RoomQuestionsPage(chatOwner(r), r.PathValue("id"), false, r.URL.Query().Get("after"), "")
	if err != nil {
		roomProblem(w, err)
		return
	}
	if _, _, err = s.Engine.Room(chatOwner(r), r.PathValue("id"), false); err != nil {
		roomProblem(w, err)
		return
	}
	respond(w, 200, map[string]any{"questions": qs, "has_more": next != "", "next_after": next})
}
