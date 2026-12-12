package store

import (
	"encoding/json"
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
// demand or, with an empty demand, of all. One superseded before it ran cost nothing and does
// not count.
func (s *Store) CoordinationsSince(since, demandID string) (int, error) {
	q := "SELECT COUNT(*) FROM documents WHERE kind=? AND json_extract(body,'$.created_at')>=? AND NOT (json_extract(body,'$.status')=? AND COALESCE(json_extract(body,'$.run_id'),'')='')"
	args := []any{core.CoordinationKind, since, core.CoordSuperseded}
	if demandID != "" {
		q += " AND json_extract(body,'$.demand_id')=?"
		args = append(args, demandID)
	}
	var n int
	err := s.DB.QueryRow(q, args...).Scan(&n)
	return n, err
}
