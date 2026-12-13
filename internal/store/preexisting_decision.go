package store

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
)

func (s *Store) PreexistingDecisions(productID string) ([]core.PreexistingDecision, error) {
	return documentsWhere[core.PreexistingDecision](s, core.PreexistingDecisionKind, "at", "product_id", productID)
}

// SavePreexistingDecision commits the decision, declaration link and audit event
// together. The engine holds its scheduling/decision lock for CAS checks.
func (s *Store) SavePreexistingDecision(x core.PreexistingDecision, d *core.Demand, message string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	put := func(kind, id string, v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if err = documentFact(tx, kind, id, b); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", kind, id, string(b), core.Now())
		return err
	}
	if err = put(core.PreexistingDecisionKind, x.ID, x); err != nil {
		return err
	}
	if d != nil {
		if err = put("demand", d.ID, d); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("INSERT INTO events(demand_id,kind,message,created) VALUES(?,?,?,?)", x.DemandID, "preexisting_decision", message, core.Now()); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return err
}
