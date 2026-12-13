package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

var ErrRoomDecisionConflict = errors.New("a decisão ou os fatos mudaram; reveja o estado atual antes de confirmar")

func (s *Store) RoomFactBoundary(d core.Demand) (int64, error) {
	var n int64
	err := s.DB.QueryRow("SELECT COALESCE(MAX(rowid),0) FROM documents WHERE kind=?", core.ReevaluationKind).Scan(&n)
	return n, err
}

func (s *Store) RoomFactsAfter(boundary int64, d core.Demand) ([]core.Reevaluation, int64, error) {
	n, err := s.RoomFactBoundary(d)
	if err != nil {
		return nil, 0, err
	}
	list, err := scanDocs[core.Reevaluation](s, "SELECT body FROM documents WHERE kind=? AND rowid>? AND rowid<=? AND (COALESCE(json_extract(body,'$.product_id'),'')='' OR json_extract(body,'$.product_id')=?) AND (COALESCE(json_extract(body,'$.demand_id'),'')='' OR json_extract(body,'$.demand_id')=?) ORDER BY rowid LIMIT 65", core.ReevaluationKind, boundary, n, d.ProductID, d.ID)
	return list, n, err
}

func (s *Store) RoomContextFacts(d core.Demand, stop int64, coord string, boundary int64) ([]core.Reevaluation, error) {
	return scanDocs[core.Reevaluation](s, "SELECT body FROM documents WHERE kind=? AND rowid<=? AND (COALESCE(json_extract(body,'$.product_id'),'')='' OR json_extract(body,'$.product_id')=?) AND (COALESCE(json_extract(body,'$.demand_id'),'')='' OR json_extract(body,'$.demand_id')=?) AND ((?='' AND COALESCE(json_extract(body,'$.event_boundary'),0)>=?) OR (?!='' AND rowid>(SELECT rowid FROM documents WHERE kind=? AND id=?))) ORDER BY rowid DESC LIMIT 65", core.ReevaluationKind, boundary, d.ProductID, d.ID, coord, stop, coord, core.CoordinationKind, coord)
}

func roomFactWatermark(q actorReader, expected int64) error {
	var current int64
	if err := q.QueryRow("SELECT COALESCE(MAX(rowid),0) FROM documents WHERE kind=?", core.ReevaluationKind).Scan(&current); err != nil {
		return err
	}
	if current != expected {
		return ErrRoomDecisionConflict
	}
	return nil
}

func roomDecisionSources(q actorReader, x core.RoomDecision) error {
	if x.Kind == "review" && x.ReviewVersion != "" {
		return roomReviewSource(q, x)
	}
	get := func(kind, id string, v any) error {
		var b []byte
		if err := q.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", kind, id).Scan(&b); err != nil {
			return err
		}
		return json.Unmarshal(b, v)
	}
	var d core.Demand
	if get("demand", x.DemandID, &d) != nil || !core.Stopped(d) || core.CaseDigest(d) != x.DemandVersion {
		return ErrRoomDecisionConflict
	}
	var stop int64
	args := []any{x.DemandID}
	marks := []string{}
	for _, k := range core.StopKinds {
		args = append(args, k)
		marks = append(marks, "?")
	}
	if err := q.QueryRow("SELECT COALESCE(MAX(id),0) FROM events WHERE demand_id=? AND kind IN ("+strings.Join(marks, ",")+")", args...).Scan(&stop); err != nil {
		return err
	}
	if stop != x.StopEventID {
		return ErrRoomDecisionConflict
	}
	for _, v := range []struct {
		kind, id string
		open     bool
	}{{core.QuestionKind, x.QuestionID, true}, {core.CoordinationKind, x.CoordinationID, false}} {
		query := "SELECT id FROM documents WHERE kind=? AND json_extract(body,'$.demand_id')=? AND json_extract(body,'$.stop_event_id')=?"
		if v.open {
			query += " AND json_extract(body,'$.status')='open'"
		}
		query += " ORDER BY json_extract(body,'$.created_at') DESC,rowid DESC LIMIT 1"
		var current string
		err := q.QueryRow(query, v.kind, x.DemandID, x.StopEventID).Scan(&current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if current != v.id {
			return ErrRoomDecisionConflict
		}
	}
	if x.QuestionID != "" {
		var question core.QuestionDoc
		if get(core.QuestionKind, x.QuestionID, &question) != nil || core.RoomQuestionVersion(question) != x.QuestionVersion {
			return ErrRoomDecisionConflict
		}
	}
	if x.CoordinationID != "" {
		var c core.CoordinationDoc
		if get(core.CoordinationKind, x.CoordinationID, &c) != nil || core.CaseDigest(c) != x.CoordinationVersion {
			return ErrRoomDecisionConflict
		}
		var latest string
		if q.QueryRow("SELECT id FROM documents WHERE kind=? AND json_extract(body,'$.demand_id')=? AND json_extract(body,'$.stop_event_id')=? ORDER BY json_extract(body,'$.created_at') DESC,rowid DESC LIMIT 1", core.CoordinationKind, x.DemandID, x.StopEventID).Scan(&latest) != nil || latest != c.ID {
			return ErrRoomDecisionConflict
		}
	}
	if x.RegistryID != "" {
		var r core.RegistryProposal
		if get(core.RegistryProposalKind, x.RegistryID, &r) != nil || core.CaseDigest(r) != x.RegistryVersion {
			return ErrRoomDecisionConflict
		}
	}
	return nil
}

func (s *Store) RoomDecisionCurrent(x core.RoomDecision) error { return roomDecisionSources(s.DB, x) }

func roomDecisionActor(tx *sql.Tx, x core.RoomDecision, owner string) (Actor, error) {
	c, err := roomGet(tx, x.RoomID)
	if err != nil {
		return Actor{}, err
	}
	a, err := roomActor(tx, owner)
	if err != nil || !c.HasParticipant(owner) || !a.Can(x.Permission) {
		return a, ErrRoomForbidden
	}
	if x.Kind == "clarification" && !a.Can(core.PermCoordinator) {
		var question core.QuestionDoc
		var b []byte
		if a.Kind != "user" || tx.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", core.QuestionKind, x.QuestionID).Scan(&b) != nil || json.Unmarshal(b, &question) != nil || (!inProduct(tx, question, a.ID) && !question.Reached(a.ID)) {
			return a, ErrRoomForbidden
		}
	}
	if x.Preexisting != nil && x.Preexisting.Scope == "product" && !a.Can(core.PermCoordinator) {
		var productOwner string
		if a.Kind != "user" || tx.QueryRow("SELECT json_extract(p.body,'$.owner') FROM documents p JOIN documents d ON d.kind='demand' AND d.id=? WHERE p.kind='product' AND p.id=json_extract(d.body,'$.product_id')", x.DemandID).Scan(&productOwner) != nil || productOwner != a.ID {
			return a, ErrRoomForbidden
		}
	}
	if c.DemandID != "" && c.DemandID != x.DemandID {
		return a, ErrRoomNotFound
	}
	if c.IncidentID != "" {
		var b []byte
		var it core.RecurringCause
		if tx.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", core.RecurringKind, c.IncidentID).Scan(&b) != nil || json.Unmarshal(b, &it) != nil || !core.Contains(it.Demands, x.DemandID) {
			return a, ErrRoomNotFound
		}
	}
	return a, nil
}

func (s *Store) PrepareRoomDecision(x core.RoomDecision) (core.RoomDecision, error) {
	if !roomClientKey.MatchString(x.ClientKey) {
		return x, ErrRoomInput
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	a, err := roomDecisionActor(tx, x, x.CreatedByID)
	if err != nil {
		return x, err
	}
	var b []byte
	if err = tx.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", core.RoomDecisionKind, x.ID).Scan(&b); err == nil {
		var old core.RoomDecision
		err = json.Unmarshal(b, &old)
		if err == nil && old.InputDigest != x.InputDigest {
			return old, ErrRoomKeyConflict
		}
		return old, err
	} else if !errors.Is(err, sql.ErrNoRows) {
		return x, err
	}
	if err = roomDecisionSources(tx, x); err != nil {
		return x, err
	}
	if x.ReviewVersion == "" {
		if err = roomFactWatermark(tx, x.FactBoundary); err != nil {
			return x, err
		}
	}
	x.CreatedBy = a.Name
	if err = roomPut(tx, core.RoomDecisionKind, x.ID, x); err != nil {
		return x, err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return x, err
}

func (s *Store) RoomRegistryProposals(demand, incident string) ([]core.RegistryProposal, error) {
	return scanDocs[core.RegistryProposal](s, "SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.status')=? AND (json_extract(body,'$.demand_id')=? OR (?!='' AND json_extract(body,'$.recurring_id')=?)) ORDER BY rowid DESC LIMIT 20", core.RegistryProposalKind, core.ProposalPending, demand, incident, incident)
}

// This is the durable admission boundary. No Git, model or HTTP runs in it.
// Retries see the same record even if the process died after admission.
func (s *Store) ClaimRoomDecision(id, owner string, revision int, expected Actor, observedBoundary int64) (core.RoomDecision, error) {
	var x core.RoomDecision
	tx, err := s.DB.Begin()
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	var b []byte
	if err = tx.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", core.RoomDecisionKind, id).Scan(&b); err != nil {
		return x, err
	}
	if err = json.Unmarshal(b, &x); err != nil {
		return x, err
	}
	a, err := roomDecisionActor(tx, x, owner)
	if err != nil {
		return x, err
	}
	// The service may already have authorized using this actor. Reject a changed
	// principal or permission set instead of running with that stale authority.
	if a.ID != expected.ID || a.Kind != expected.Kind || a.Name != expected.Name || !core.Subset(a.Permissions, expected.Permissions) || !core.Subset(expected.Permissions, a.Permissions) {
		return x, ErrRoomDecisionConflict
	}
	if x.Revision != revision || x.Status != "prepared" || !time.Now().Before(parseRoomTime(x.ConfirmUntil)) {
		return x, ErrRoomDecisionConflict
	}
	if x.ExpiresAt != "" && !time.Now().Before(parseRoomTime(x.ExpiresAt)) {
		return x, ErrRoomDecisionConflict
	}
	if err = roomDecisionSources(tx, x); err != nil {
		return x, err
	}
	if err = roomFactWatermark(tx, observedBoundary); err != nil {
		return x, err
	}
	x.Status, x.Revision, x.ConfirmedBy, x.ConfirmedByID, x.ConfirmedAt = "running", x.Revision+1, a.Name, owner, core.Now()
	if err = roomPut(tx, core.RoomDecisionKind, x.ID, x); err != nil {
		return x, err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return x, err
}

func parseRoomTime(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }

func (s *Store) FinishRoomDecision(id, status, result, failure, resultID string) (core.RoomDecision, error) {
	var x core.RoomDecision
	tx, err := s.DB.Begin()
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	var b []byte
	if err = tx.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", core.RoomDecisionKind, id).Scan(&b); err != nil {
		return x, err
	}
	if err = json.Unmarshal(b, &x); err != nil {
		return x, err
	}
	if x.Status != "running" {
		return x, ErrRoomDecisionConflict
	}
	x.Status, x.Result, x.Error, x.ResultID, x.FinishedAt, x.Revision = status, result, failure, resultID, core.Now(), x.Revision+1
	if err = roomPut(tx, core.RoomDecisionKind, x.ID, x); err != nil {
		return x, err
	}
	c, err := roomGet(tx, x.RoomID)
	if err != nil {
		return x, err
	}
	c.Sequence++
	c.UpdatedAt = x.FinishedAt
	m := core.ChatMessage{ID: core.ID(), ChatID: c.ID, Sequence: c.Sequence, Role: core.ChatSystem, AuthorID: x.ConfirmedByID, AuthorName: x.ConfirmedBy, Text: result, CreatedAt: x.FinishedAt}
	if failure != "" {
		m.Text += " " + failure
	}
	if err = roomPut(tx, core.ChatMessageKind, m.ID, m); err != nil {
		return x, err
	}
	if err = roomPut(tx, core.ChatKind, c.ID, c); err != nil {
		return x, err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return x, err
}

func (s *Store) RoomDecisions(id, before string, limit int) ([]core.RoomDecision, bool, error) {
	if limit < 1 || limit > core.RoomMaxPage {
		return nil, false, ErrRoomInput
	}
	query := "SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.room_id')=?"
	args := []any{core.RoomDecisionKind, id}
	if before != "" {
		query += " AND rowid < (SELECT rowid FROM documents WHERE kind=? AND id=? AND json_extract(body,'$.room_id')=?)"
		args = append(args, core.RoomDecisionKind, before, id)
	}
	query += " ORDER BY rowid DESC LIMIT ?"
	args = append(args, limit+1)
	list, err := scanDocs[core.RoomDecision](s, query, args...)
	more := len(list) > limit
	if more {
		list = list[:limit]
	}
	return list, more, err
}

func (s *Store) RecoverRoomDecisions() error {
	list, err := scanDocs[core.RoomDecision](s, "SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.status')='running'", core.RoomDecisionKind)
	if err != nil {
		return err
	}
	for _, x := range list {
		if _, err = s.FinishRoomDecision(x.ID, "unknown", "O controlador reiniciou depois da confirmação. Confira o estado da demanda; esta decisão não será executada novamente.", "", ""); err != nil {
			return err
		}
	}
	return nil
}
