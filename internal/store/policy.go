package store

import (
	"encoding/json"

	"github.com/marcos14/praxis/internal/core"
)

// The authorizations of the coordinator (core.Policy), the actions it took under them
// (core.PolicyUse) and the proofs of preexisting problems (core.ProofDoc) are documents like the
// others, read by a field of their body.

// Policies returns every authorization, the oldest first.
func (s *Store) Policies() ([]core.Policy, error) {
	return documentsWhere[core.Policy](s, core.PolicyKind, "authorized_at")
}

// PolicyUses returns the actions taken under the authorization policyID (empty: any), in the demand
// demandID (empty: any), the oldest first.
func (s *Store) PolicyUses(policyID, demandID string) ([]core.PolicyUse, error) {
	pairs := []string{}
	if policyID != "" {
		pairs = append(pairs, "policy_id", policyID)
	}
	if demandID != "" {
		pairs = append(pairs, "demand_id", demandID)
	}
	return documentsWhere[core.PolicyUse](s, core.PolicyUseKind, "at", pairs...)
}

// PolicyUsesSince counts the actions under the authorization policyID (empty: any) at or after
// since (RFC 3339), in the demand demandID (empty: any).
func (s *Store) PolicyUsesSince(policyID, demandID, since string) (int, error) {
	q, args := "SELECT COUNT(*) FROM documents WHERE kind=? AND json_extract(body,'$.at')>=?", []any{core.PolicyUseKind, since}
	if policyID != "" {
		q += " AND json_extract(body,'$.policy_id')=?"
		args = append(args, policyID)
	}
	if demandID != "" {
		q += " AND json_extract(body,'$.demand_id')=?"
		args = append(args, demandID)
	}
	var n int
	err := s.DB.QueryRow(q, args...).Scan(&n)
	return n, err
}

// PolicyUsesFrom returns every action the coordinator took by itself (under an authorization or under
// the full trust of a product) at or after since (RFC 3339), the oldest first: the ceilings per product
// of full trust count them.
func (s *Store) PolicyUsesFrom(since string) ([]core.PolicyUse, error) {
	rows, err := s.DB.Query("SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.at')>=? ORDER BY json_extract(body,'$.at'), id", core.PolicyUseKind, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.PolicyUse{}
	for rows.Next() {
		var b string
		var u core.PolicyUse
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Proofs returns the proofs of preexisting problems in status (empty: any) of the demand demandID
// (empty: any), the oldest first.
func (s *Store) Proofs(demandID, status string) ([]core.ProofDoc, error) {
	pairs := []string{}
	if demandID != "" {
		pairs = append(pairs, "demand_id", demandID)
	}
	if status != "" {
		pairs = append(pairs, "status", status)
	}
	return documentsWhere[core.ProofDoc](s, core.ProofKind, "requested_at", pairs...)
}
