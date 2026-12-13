package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

var ErrRoomReviewAnswered = errors.New("esta revisão já foi respondida; confira a resposta registrada")

func roomRead(q actorReader, kind, id string, v any) error {
	var b []byte
	if err := q.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", kind, id).Scan(&b); err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// A request to reconsider has no operational effect. Bind its immutable source,
// not the execution status, stop, current question or reevaluation watermark.
func roomReviewSource(q actorReader, x core.RoomDecision) error {
	var previous core.RoomDecision
	var d core.Demand
	if roomRead(q, "demand", x.DemandID, &d) != nil ||
		roomRead(q, core.RoomDecisionKind, x.ReviewOf, &previous) != nil ||
		previous.RoomID != x.RoomID || previous.DemandID != x.DemandID ||
		!core.Contains([]string{"succeeded", "unknown"}, previous.Status) ||
		core.CaseDigest(previous) != x.ReviewVersion {
		return ErrRoomDecisionConflict
	}
	return nil
}

func roomReviewMessage(tx *sql.Tx, room, author, name, text, at string) error {
	c, err := roomGet(tx, room)
	if err != nil {
		return err
	}
	c.Sequence++
	c.UpdatedAt = at
	m := core.ChatMessage{ID: core.ID(), ChatID: room, Sequence: c.Sequence, Role: core.ChatSystem,
		AuthorID: author, AuthorName: name, Text: text, CreatedAt: at}
	if err = roomPut(tx, core.ChatMessageKind, m.ID, m); err != nil {
		return err
	}
	return roomPut(tx, core.ChatKind, room, c)
}

// ConfirmRoomReview commits the request, its envelope result and the room entry
// together. There is no running/unknown interval and nothing to replay on boot.
func (s *Store) ConfirmRoomReview(id, owner string, revision int, draft core.RoomReview) (core.RoomDecision, core.RoomReview, error) {
	var x core.RoomDecision
	var review core.RoomReview
	tx, err := s.DB.Begin()
	if err != nil {
		return x, review, err
	}
	defer tx.Rollback()
	if err = roomRead(tx, core.RoomDecisionKind, id, &x); err != nil {
		return x, review, err
	}
	a, err := roomDecisionActor(tx, x, owner)
	if err != nil {
		return x, review, err
	}
	if x.Kind != "review" || x.ReviewVersion == "" {
		return x, review, ErrRoomInput
	}
	if x.Status != "prepared" {
		err = roomRead(tx, core.RoomReviewKind, x.ResultID, &review)
		return x, review, err
	}
	if x.Revision != revision || !time.Now().Before(parseRoomTime(x.ConfirmUntil)) {
		return x, review, ErrRoomDecisionConflict
	}
	if err = roomReviewSource(tx, x); err != nil {
		return x, review, err
	}
	var d core.Demand
	if err = roomRead(tx, "demand", x.DemandID, &d); err != nil {
		return x, review, err
	}
	at := core.Now()
	review = draft
	review.ID = core.CaseDigest([]string{core.RoomReviewKind, x.ID})
	review.RoomID, review.DemandID, review.ProductID = x.RoomID, x.DemandID, d.ProductID
	review.ReviewOf, review.ReviewSummary, review.RequestDecisionID = x.ReviewOf, x.ReviewSummary, x.ID
	review.CreatedBy, review.CreatedByID, review.CreatedAt = x.CreatedBy, x.CreatedByID, at
	review.Status = core.QuestionOpen
	review.Ask = &core.PersonQuestion{Text: x.Text, By: x.CreatedBy, At: at}
	x.Status, x.Revision, x.ConfirmedBy, x.ConfirmedByID = "succeeded", x.Revision+1, a.Name, owner
	x.ConfirmedAt, x.FinishedAt, x.ResultID = at, at, review.ID
	x.Result = "Solicitação de revisão registrada e encaminhada pela escada de responsáveis. A decisão anterior permanece vigente até decisão formal."
	if err = roomPut(tx, core.RoomReviewKind, review.ID, review); err != nil {
		return x, review, err
	}
	if err = roomPut(tx, core.RoomDecisionKind, x.ID, x); err != nil {
		return x, review, err
	}
	if err = roomReviewMessage(tx, x.RoomID, owner, a.Name, x.Result, at); err != nil {
		return x, review, err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return x, review, err
}

func roomReviewActor(q actorReader, r core.RoomReview, owner string) (Actor, error) {
	c, err := roomGet(q, r.RoomID)
	if err != nil {
		return Actor{}, err
	}
	a, err := roomActor(q, owner)
	if err != nil || !c.HasParticipant(owner) || !a.Can(core.PermDemandsOperate) {
		return a, ErrRoomForbidden
	}
	if c.DemandID != "" && c.DemandID != r.DemandID {
		return a, ErrRoomNotFound
	}
	if c.IncidentID != "" {
		var incident core.RecurringCause
		if roomRead(q, core.RecurringKind, c.IncidentID, &incident) != nil || !core.Contains(incident.Demands, r.DemandID) {
			return a, ErrRoomNotFound
		}
	}
	// Historical delivery is not current authority, nor is mere membership.
	if !a.Can(core.PermCoordinator) && (a.Kind != "user" || !inProduct(q, r.QuestionDoc, a.ID)) {
		return a, ErrRoomForbidden
	}
	return a, nil
}

func (s *Store) RoomReviewCanReply(r core.RoomReview, owner string) error {
	_, err := roomReviewActor(s.DB, r, owner)
	return err
}

// ReplyRoomReview uses current authority and first-answer semantics in the same
// transaction. A transport retry sees its own result, never a second room entry.
func (s *Store) ReplyRoomReview(room, id, owner, key, text string) (core.RoomReview, error) {
	var r core.RoomReview
	if !roomClientKey.MatchString(key) {
		return r, ErrRoomInput
	}
	clean, err := core.CleanDecisionText(text, true)
	if err != nil {
		return r, ErrRoomInput
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if roomRead(tx, core.RoomReviewKind, id, &r) != nil || r.RoomID != room {
		return core.RoomReview{}, ErrRoomNotFound
	}
	a, err := roomReviewActor(tx, r, owner)
	if err != nil {
		return core.RoomReview{}, err
	}
	digest := core.CaseDigest([]string{owner, key, clean})
	if r.Status != core.QuestionOpen {
		if r.ReplyDigest == digest {
			return r, nil
		}
		if r.ReplyKey == key && r.AnsweredByID == owner {
			return r, ErrRoomKeyConflict
		}
		return r, ErrRoomReviewAnswered
	}
	if r.Ask == nil {
		return r, ErrRoomInput
	}
	now := time.Now()
	r.Status, r.ClosedAt, r.NextAt, r.HoldUntil, r.Morning = core.QuestionAnswered, core.Now(), "", "", false
	r.AnsweredAt, r.AnsweredBy, r.AnsweredByID, r.AnsweredVia = r.ClosedAt, a.Name, owner, core.ViaChat
	r.AnswerAction, r.AnsweredStep, r.AnsweredInLadder = "room_review_reply", r.Step, r.Reached(a.ID)
	r.AnswerSeconds = max(0, int64(now.Sub(parseRoomTime(r.CreatedAt)).Seconds()))
	r.Ask.Reply, r.Ask.RepliedBy, r.Ask.RepliedByID, r.Ask.RepliedAt = clean, a.Name, owner, r.ClosedAt
	r.ReplyKey, r.ReplyDigest = key, digest
	if err = roomPut(tx, core.RoomReviewKind, r.ID, r); err != nil {
		return r, err
	}
	if err = roomReviewMessage(tx, room, owner, a.Name, "Revisão respondida por "+a.Name+". A resposta não altera a decisão nem autoriza ação operacional.", r.ClosedAt); err != nil {
		return r, err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return r, err
}

func (s *Store) OpenRoomReviews() ([]core.RoomReview, error) {
	return documentsWhere[core.RoomReview](s, core.RoomReviewKind, "created_at", "status", core.QuestionOpen)
}

func (s *Store) OpenRoomReviewsPage(after string) ([]core.RoomReview, bool, error) {
	list, err := scanDocs[core.RoomReview](s, "SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.status')=? AND id>? ORDER BY id LIMIT 65", core.RoomReviewKind, core.QuestionOpen, after)
	more := len(list) > 64
	if more {
		list = list[:64]
	}
	return list, more, err
}

func (s *Store) RoomReviews(room, before string, limit int) ([]core.RoomReview, bool, error) {
	if limit < 1 || limit > core.RoomMaxPage || len(before) > 128 {
		return nil, false, ErrRoomInput
	}
	query := "SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.room_id')=?"
	args := []any{core.RoomReviewKind, room}
	if before != "" {
		query += " AND rowid < (SELECT rowid FROM documents WHERE kind=? AND id=? AND json_extract(body,'$.room_id')=?)"
		args = append(args, core.RoomReviewKind, before, room)
	}
	query += " ORDER BY rowid DESC LIMIT ?"
	args = append(args, limit+1)
	list, err := scanDocs[core.RoomReview](s, query, args...)
	more := len(list) > limit
	if more {
		list = list[:limit]
	}
	return list, more, err
}

// The inbox filters current room membership and responsibility before LIMIT.
// Projection rechecks access, including the installation's demand reader.
func (s *Store) RoomReviewInbox(owner, before string) ([]core.RoomReview, bool, error) {
	if len(before) > 128 {
		return nil, false, ErrRoomInput
	}
	a, err := roomActor(s.DB, owner)
	if err != nil {
		return nil, false, err
	}
	if !a.Can(core.PermDemandsOperate) {
		return []core.RoomReview{}, false, nil
	}
	query := `SELECT r.body FROM documents r
JOIN documents c ON c.kind='chat' AND c.id=json_extract(r.body,'$.room_id')
JOIN documents d ON d.kind='demand' AND d.id=json_extract(r.body,'$.demand_id')
LEFT JOIN documents p ON p.kind='product' AND p.id=json_extract(r.body,'$.product_id')
WHERE r.kind='room_review' AND json_extract(r.body,'$.status')='open'
AND json_extract(c.body,'$.scope')='shared'
AND EXISTS(SELECT 1 FROM json_each(c.body,'$.participants') member WHERE json_extract(member.value,'$.id')=?)
AND (? OR (? AND (json_extract(d.body,'$.owner')=? OR json_extract(p.body,'$.owner')=? OR json_extract(p.body,'$.owner_backup')=?
OR (? AND EXISTS(SELECT 1 FROM documents sub WHERE sub.kind=? AND json_extract(sub.body,'$.user_id')=? AND json_extract(sub.body,'$.product_id')=json_extract(r.body,'$.product_id') AND json_extract(sub.body,'$.level')=?)))))`
	args := []any{owner, a.Can(core.PermCoordinator), a.Kind == "user", a.ID, a.ID, a.ID, a.Can(core.PermCoresponsible), core.SubscriptionKind, a.ID, core.SubCoresponsible}
	if before != "" {
		query += " AND r.rowid < (SELECT rowid FROM documents WHERE kind=? AND id=?)"
		args = append(args, core.RoomReviewKind, before)
	}
	query += " ORDER BY r.rowid DESC LIMIT 21"
	list, err := scanDocs[core.RoomReview](s, query, args...)
	more := len(list) > 20
	if more {
		list = list[:20]
	}
	return list, more, err
}
