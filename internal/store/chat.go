package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// The conversations of the chat (core.ChatDoc) and their messages (core.ChatMessage) are documents
// like the others; these queries read them by a field of their body.

func scanDocs[T any](s *Store, q string, args ...any) ([]T, error) {
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var b string
		var v T
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Chats returns the conversations of one owner, the most recent first; an empty owner reads every
// conversation (the audit). With demandID, only the ones tied to that demand.
func (s *Store) Chats(owner, demandID string) ([]core.ChatDoc, error) {
	q, args := "SELECT body FROM documents WHERE kind=? AND COALESCE(json_extract(body,'$.scope'),'')=''", []any{core.ChatKind}
	if owner != "" {
		q += " AND json_extract(body,'$.owner')=?"
		args = append(args, owner)
	}
	if demandID != "" {
		q += " AND json_extract(body,'$.demand_id')=?"
		args = append(args, demandID)
	}
	q += " ORDER BY json_extract(body,'$.updated_at') DESC, id DESC"
	return scanDocs[core.ChatDoc](s, q, args...)
}

// ChatMessages returns the messages of one conversation in the order they were written.
func (s *Store) ChatMessages(chatID string) ([]core.ChatMessage, error) {
	return scanDocs[core.ChatMessage](s, "SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.chat_id')=? ORDER BY created, rowid", core.ChatMessageKind, chatID)
}

// Turns returns the turns (messages of the assistant) in the given statuses, of every
// conversation, oldest first.
func (s *Store) Turns(statuses ...string) ([]core.ChatMessage, error) {
	q, args := "SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.role')=?", []any{core.ChatMessageKind, core.ChatAssistant}
	q += " AND NOT EXISTS(SELECT 1 FROM documents c WHERE c.kind='chat' AND c.id=json_extract(documents.body,'$.chat_id') AND json_extract(c.body,'$.scope')='shared')"
	if len(statuses) > 0 {
		marks := make([]string, len(statuses))
		for i, st := range statuses {
			marks[i] = "?"
			args = append(args, st)
		}
		q += " AND json_extract(body,'$.status') IN (" + strings.Join(marks, ",") + ")"
	}
	q += " ORDER BY created, rowid"
	return scanDocs[core.ChatMessage](s, q, args...)
}

// TurnsSince counts the turns asked at or after since (RFC 3339), of one owner or, with an empty
// owner, of all. A turn cancelled before it ran cost nothing and does not count.
func (s *Store) TurnsSince(since, owner string) (int, error) {
	q := "SELECT COUNT(*) FROM documents m WHERE m.kind=? AND json_extract(m.body,'$.role')=? AND json_extract(m.body,'$.created_at')>=? AND NOT (json_extract(m.body,'$.status')=? AND COALESCE(json_extract(m.body,'$.run_id'),'')='')"
	args := []any{core.ChatMessageKind, core.ChatAssistant, since, core.TurnCancelled}
	q += " AND NOT EXISTS(SELECT 1 FROM documents c WHERE c.kind='chat' AND c.id=json_extract(m.body,'$.chat_id') AND json_extract(c.body,'$.scope')='shared')"
	if owner != "" {
		q += " AND json_extract(m.body,'$.chat_id') IN (SELECT id FROM documents WHERE kind=? AND json_extract(body,'$.owner')=?)"
		args = append(args, core.ChatKind, owner)
	}
	var n int
	err := s.DB.QueryRow(q, args...).Scan(&n)
	return n, err
}

// TurnAskedSince is when the turn counted by TurnsSince at position k (0: the oldest) was asked
// (empty without one): with n turns and a limit l, the limit of the hour comes back one hour after
// the turn at n-l.
func (s *Store) TurnAskedSince(since, owner string, k int) (string, error) {
	q := "SELECT json_extract(m.body,'$.created_at') FROM documents m WHERE m.kind=? AND json_extract(m.body,'$.role')=? AND json_extract(m.body,'$.created_at')>=? AND NOT (json_extract(m.body,'$.status')=? AND COALESCE(json_extract(m.body,'$.run_id'),'')='')"
	args := []any{core.ChatMessageKind, core.ChatAssistant, since, core.TurnCancelled}
	q += " AND NOT EXISTS(SELECT 1 FROM documents c WHERE c.kind='chat' AND c.id=json_extract(m.body,'$.chat_id') AND json_extract(c.body,'$.scope')='shared')"
	if owner != "" {
		q += " AND json_extract(m.body,'$.chat_id') IN (SELECT id FROM documents WHERE kind=? AND json_extract(body,'$.owner')=?)"
		args = append(args, core.ChatKind, owner)
	}
	q += " ORDER BY json_extract(m.body,'$.created_at') LIMIT 1 OFFSET ?"
	args = append(args, k)
	var at string
	err := s.DB.QueryRow(q, args...).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return at, err
}

// DeleteChatsBefore deletes the conversations not touched since before (RFC 3339) and their
// messages and runs, and returns the runs that went (their folders are the caller's). A
// conversation with a turn still open stays.
func (s *Store) DeleteChatsBefore(before string) (chats int, runs []string, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT id FROM documents c WHERE c.kind=? AND COALESCE(json_extract(c.body,'$.scope'),'')='' AND json_extract(c.body,'$.updated_at')<? AND NOT EXISTS (SELECT 1 FROM documents m WHERE m.kind=? AND json_extract(m.body,'$.chat_id')=c.id AND json_extract(m.body,'$.status') IN (?,?))",
		core.ChatKind, before, core.ChatMessageKind, core.TurnQueued, core.TurnRunning)
	if err != nil {
		return 0, nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		list, err := tx.Query("SELECT id FROM documents WHERE kind='run' AND json_extract(body,'$.demand_id')=?", id)
		if err != nil {
			return 0, nil, err
		}
		for list.Next() {
			var run string
			if err = list.Scan(&run); err != nil {
				list.Close()
				return 0, nil, err
			}
			runs = append(runs, run)
		}
		list.Close()
		if _, err = tx.Exec("DELETE FROM documents WHERE kind='run' AND json_extract(body,'$.demand_id')=?", id); err != nil {
			return 0, nil, err
		}
		if _, err = tx.Exec("DELETE FROM documents WHERE kind=? AND json_extract(body,'$.chat_id')=?", core.ChatMessageKind, id); err != nil {
			return 0, nil, err
		}
		if _, err = tx.Exec("DELETE FROM documents WHERE kind=? AND id=?", core.ChatKind, id); err != nil {
			return 0, nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, nil, err
	}
	s.changes.Add(1)
	return len(ids), runs, nil
}

// EventsSince returns the events of the given kinds of every demand created at or after since
// (RFC 3339), oldest first, at most limit (the stops of the latest days for the general chat).
func (s *Store) EventsSince(since string, limit int, kinds ...string) ([]core.Event, error) {
	q, args := "SELECT id,demand_id,kind,message,created,actor,via FROM events WHERE created>=?", []any{since}
	if len(kinds) > 0 {
		marks := make([]string, len(kinds))
		for i, k := range kinds {
			marks[i] = "?"
			args = append(args, k)
		}
		q += " AND kind IN (" + strings.Join(marks, ",") + ")"
	}
	q += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)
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
		out = append([]core.Event{e}, out...)
	}
	return out, rows.Err()
}

// EventByID reads one event by its id (a citation of the chat).
func (s *Store) EventByID(id int64) (core.Event, error) {
	var e core.Event
	err := s.DB.QueryRow("SELECT id,demand_id,kind,message,created,actor,via FROM events WHERE id=?", id).Scan(&e.ID, &e.DemandID, &e.Kind, &e.Message, &e.CreatedAt, &e.Actor, &e.Via)
	return e, err
}
