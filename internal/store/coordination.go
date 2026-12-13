package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// The coordinations of the stops (core.CoordinationDoc) are documents like the others; these
// queries read them by a field of their body, so a look at the open ones does not parse every
// coordination ever made.

// Coordinations returns the coordinations of one demand, newest first; with statuses, only the
// ones in them. An empty demand reads every demand.
func (s *Store) Coordinations(demandID string, statuses ...string) ([]core.CoordinationDoc, error) {
	q, args := "SELECT body FROM documents WHERE kind=?", []any{core.CoordinationKind}
	if demandID != "" {
		q += " AND json_extract(body,'$.demand_id')=?"
		args = append(args, demandID)
	}
	if len(statuses) > 0 {
		marks := make([]string, len(statuses))
		for i, st := range statuses {
			marks[i] = "?"
			args = append(args, st)
		}
		q += " AND json_extract(body,'$.status') IN (" + strings.Join(marks, ",") + ")"
	}
	q += " ORDER BY json_extract(body,'$.created_at') DESC, id DESC"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.CoordinationDoc{}
	for rows.Next() {
		var b string
		var c core.CoordinationDoc
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CoordinationsSince counts the coordinations created at or after since (RFC 3339), of one
// demand or, with an empty demand, of all. One superseded or failed before it ran cost nothing and
// does not count, nor one answered by rule, without a model or an account (core.CoordinationDoc.Rule).
func (s *Store) CoordinationsSince(since, demandID string) (int, error) {
	q := "SELECT COUNT(*) FROM documents WHERE kind=? AND COALESCE(NULLIF(json_extract(body,'$.admitted_at'),''),json_extract(body,'$.created_at'))>=? AND NOT (json_extract(body,'$.status') IN (?,?) AND COALESCE(json_extract(body,'$.run_id'),'')='') AND COALESCE(json_extract(body,'$.rule'),'')=''"
	args := []any{core.CoordinationKind, since, core.CoordSuperseded, core.CoordFailed}
	q += " AND (COALESCE(json_extract(body,'$.reevaluation'),'')='' OR COALESCE(json_extract(body,'$.admitted_at'),'')!='')"
	if demandID != "" {
		q += " AND json_extract(body,'$.demand_id')=?"
		args = append(args, demandID)
	}
	var n int
	err := s.DB.QueryRow(q, args...).Scan(&n)
	return n, err
}

// CodeAnalysesSince counts the analyses of code the model commissioned (core.CodeAnalysis) asked at or
// after since (RFC 3339), in every coordination and every turn of the chat: the ceiling per hour of
// the installation, one for both.
func (s *Store) CodeAnalysesSince(since string) (int, error) {
	var n int
	err := s.DB.QueryRow("SELECT COUNT(*) FROM documents c, json_each(c.body,'$.code') j WHERE c.kind IN (?,?) AND json_extract(j.value,'$.asked_at')>=?",
		core.CoordinationKind, core.ChatMessageKind, since).Scan(&n)
	return n, err
}

// CoordinationsWithOpenCode are the coordinations, in any status, with an analysis of code that still
// waits or runs (a restart leaves none so: engine/codeask.go).
func (s *Store) CoordinationsWithOpenCode() ([]core.CoordinationDoc, error) {
	rows, err := s.DB.Query("SELECT body FROM documents c WHERE c.kind=? AND EXISTS (SELECT 1 FROM json_each(c.body,'$.code') j WHERE json_extract(j.value,'$.status') IN (?,?)) ORDER BY id",
		core.CoordinationKind, core.CodeWaiting, core.CodeRunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.CoordinationDoc{}
	for rows.Next() {
		var b string
		var c core.CoordinationDoc
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// EventsBefore are at most n events of the demand id older than the event before (0: the newest), of
// kind (empty: any), the newest first: a page of the history read backwards (engine/tools.go).
func (s *Store) EventsBefore(id string, before int64, kind string, n int) ([]core.Event, error) {
	q, args := "SELECT id,demand_id,kind,message,created,actor,via FROM events WHERE demand_id=?", []any{id}
	if before > 0 {
		q += " AND id<?"
		args = append(args, before)
	}
	if kind != "" {
		q += " AND kind=?"
		args = append(args, kind)
	}
	q += " ORDER BY id DESC LIMIT ?"
	args = append(args, n)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.Event{}
	for rows.Next() {
		var e core.Event
		if err = rows.Scan(&e.ID, &e.DemandID, &e.Kind, &e.Message, &e.CreatedAt, &e.Actor, &e.Via); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LastModelCoordination is the coordination answered by the model that finished last.
func (s *Store) LastModelCoordination() (core.CoordinationDoc, bool, error) {
	return s.lastCoordination("json_extract(body,'$.status')=? AND json_extract(body,'$.answerer')=?", core.CoordDone, core.AnswererModel)
}

// UnanalysedStop is the latest stop of a demand that has no coordination in the statuses asked.
type UnanalysedStop struct {
	DemandID string
	EventID  int64
	Kind     string
	At       string
}

// StopsWithoutCoordination are, in one query, the demands in one of the statuses stopped whose latest
// event of the kinds stops, recorded at or after since, has no coordination in one of held, the
// oldest stop first (engine/health.go). The current stop of a demand is its latest stop event. A
// coordination that failed without a run for the lack of an account (core.CoordNoAccount) is not one
// of held, whatever held says: nobody looked at the stop.
func (s *Store) StopsWithoutCoordination(stopped, stops, held []string, since string) ([]UnanalysedStop, error) {
	marks := func(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }
	args := []any{}
	for _, k := range stops {
		args = append(args, k)
	}
	args = append(args, "demand")
	for _, st := range stopped {
		args = append(args, st)
	}
	args = append(args, since, core.CoordinationKind)
	for _, st := range held {
		args = append(args, st)
	}
	args = append(args, core.CoordFailed, core.CoordNoAccount)
	q := "SELECT d.id, e.id, e.kind, e.created FROM documents d JOIN events e ON e.id=(SELECT MAX(id) FROM events WHERE demand_id=d.id AND kind IN (" + marks(len(stops)) + "))" +
		" WHERE d.kind=? AND json_extract(d.body,'$.status') IN (" + marks(len(stopped)) + ") AND e.created>=?" +
		" AND NOT EXISTS (SELECT 1 FROM documents c WHERE c.kind=? AND json_extract(c.body,'$.demand_id')=d.id AND json_extract(c.body,'$.stop_event_id')=e.id AND json_extract(c.body,'$.status') IN (" + marks(len(held)) + ")" +
		" AND NOT (json_extract(c.body,'$.status')=? AND COALESCE(json_extract(c.body,'$.run_id'),'')='' AND instr(COALESCE(json_extract(c.body,'$.error'),''),?)>0))" +
		" ORDER BY e.id"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UnanalysedStop{}
	for rows.Next() {
		var u UnanalysedStop
		if err = rows.Scan(&u.DemandID, &u.EventID, &u.Kind, &u.At); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// LastCoordination is the coordination in status that finished last; agentOnly leaves out the ones
// answered by rule. False without one.
func (s *Store) LastCoordination(status string, agentOnly bool) (core.CoordinationDoc, bool, error) {
	where := "json_extract(body,'$.status')=?"
	if agentOnly {
		where += " AND COALESCE(json_extract(body,'$.rule'),'')=''"
	}
	return s.lastCoordination(where, status)
}

// LastRuleCoordination is the coordination answered by rule, without a model, that finished last.
func (s *Store) LastRuleCoordination() (core.CoordinationDoc, bool, error) {
	return s.lastCoordination("COALESCE(json_extract(body,'$.rule'),'')<>''")
}

func (s *Store) lastCoordination(where string, args ...any) (core.CoordinationDoc, bool, error) {
	q := "SELECT body FROM documents WHERE kind=? AND " + where + " ORDER BY json_extract(body,'$.finished_at') DESC, id DESC LIMIT 1"
	var b string
	var c core.CoordinationDoc
	err := s.DB.QueryRow(q, append([]any{core.CoordinationKind}, args...)...).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if err = json.Unmarshal([]byte(b), &c); err != nil {
		return c, false, err
	}
	return c, true, nil
}
