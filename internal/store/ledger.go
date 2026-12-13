package store

import (
	"database/sql"
	"errors"

	"github.com/marcos14/praxis/internal/core"
)

// The ledgers of the causes of the stops (core.CauseLedger) are documents like the others, one per
// demand; this reads the event the print of a stop starts from.

// LastEventBefore is the latest event of kind of the demand before the event before; false without
// one.
func (s *Store) LastEventBefore(demandID, kind string, before int64) (core.Event, bool, error) {
	var e core.Event
	err := s.DB.QueryRow("SELECT id,demand_id,kind,message,created,actor,via FROM events WHERE demand_id=? AND kind=? AND id<? ORDER BY id DESC LIMIT 1", demandID, kind, before).
		Scan(&e.ID, &e.DemandID, &e.Kind, &e.Message, &e.CreatedAt, &e.Actor, &e.Via)
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}
	return e, err == nil, err
}
