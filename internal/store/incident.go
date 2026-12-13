package store

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
)

// IncidentRunBoundary and IncidentRunAfter use insertion order, not a finish
// timestamp. Updating a run that already existed cannot turn it into a new test.
func (s *Store) IncidentRunBoundary() (int64, error) {
	var n int64
	err := s.DB.QueryRow(`SELECT COALESCE(MAX(rowid),0) FROM documents`).Scan(&n)
	return n, err
}
func (s *Store) IncidentRunAfter(id string, boundary int64) (bool, error) {
	var yes bool
	err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM documents WHERE kind='run' AND id=? AND rowid>?)`, id, boundary).Scan(&yes)
	return yes, err
}

func (s *Store) IncidentRunSequence(id string) (int64, error) {
	var sequence int64
	err := s.DB.QueryRow(`SELECT rowid FROM documents WHERE kind='run' AND id=?`, id).Scan(&sequence)
	return sequence, err
}

// ComponentStops reads only the matching component references in one batch, not every product
// snapshot or every full run with thousands of normalized cases.
func (s *Store) ComponentStops(product string, ids []string, since string) (map[string][]core.RecurringStop, error) {
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(`SELECT d.id,json_extract(st.value,'$.event_id'),json_extract(st.value,'$.print.hash'),json_extract(st.value,'$.at'),json_extract(c.value,'$.id'),json_extract(c.value,'$.evidence')
FROM documents AS l JOIN documents AS d ON d.kind='demand' AND d.id=l.id,
json_each(l.body,'$.stops') AS st,json_each(st.value,'$.components') AS c
WHERE l.kind='cause_ledger' AND json_extract(d.body,'$.product_id')=?
AND json_extract(c.value,'$.id') IN (SELECT value FROM json_each(?)) AND json_extract(st.value,'$.at')>=?
ORDER BY json_extract(st.value,'$.at'),d.id`, product, string(encoded), since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]core.RecurringStop{}
	for rows.Next() {
		st := core.RecurringStop{ProductID: product}
		var evidence string
		if err := rows.Scan(&st.DemandID, &st.EventID, &st.Print, &st.At, &st.ComponentID, &evidence); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(evidence), &st.Evidence); err != nil {
			return nil, err
		}
		out[st.ComponentID] = append(out[st.ComponentID], st)
	}
	return out, rows.Err()
}
