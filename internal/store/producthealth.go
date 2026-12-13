package store

import (
	"database/sql"
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
)

type ProofDuration struct {
	DemandID, RunID, At, Name, Command string
	Attempt                            int
	DurationMS                         int64
	Passed, TimedOut                   bool
	DurationComplete                   *bool
}

// ProofDurations reads the canonical observations without materializing case
// reports. A prerequisite or an older proof replaced in an item is still a real
// measurement; summaries are only a fallback for pre-document legacy data.
func (s *Store) ProofDurations(product, name, since string) ([]ProofDuration, error) {
	rows, err := s.DB.Query(`SELECT json_extract(p.body,'$.demand_id'), r.id, json_extract(r.body,'$.started_at'),
COALESCE(json_extract(c.value,'$.name'),''),COALESCE(json_extract(c.value,'$.command'),''),
COALESCE(json_extract(c.value,'$.attempt'),0),COALESCE(json_extract(c.value,'$.duration_ms'),0),
COALESCE(json_extract(c.value,'$.passed'),0),
(COALESCE(json_extract(c.value,'$.timed_out'),0) OR COALESCE(json_extract(c.value,'$.failure.reason'),'')='timeout' OR instr(COALESCE(json_extract(c.value,'$.output'),''),?)>0),
json_extract(c.value,'$.duration_complete')
FROM documents p JOIN documents r ON r.kind='run' AND r.id=p.id JOIN json_each(r.body,'$.checks') c
WHERE p.kind=? AND (json_extract(p.body,'$.product_id')=? OR EXISTS(SELECT 1 FROM documents d WHERE d.kind='demand' AND d.id=json_extract(p.body,'$.demand_id') AND json_extract(d.body,'$.product_id')=?))
AND json_extract(r.body,'$.started_at')>=? AND lower(trim(json_extract(c.value,'$.name')))=lower(trim(?))
ORDER BY json_extract(r.body,'$.started_at') DESC,r.id DESC,c.key LIMIT 200`, core.GateLimitWords, core.ProofKind, product, product, since, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProofDuration{}
	for rows.Next() {
		var d ProofDuration
		var complete sql.NullBool
		if err = rows.Scan(&d.DemandID, &d.RunID, &d.At, &d.Name, &d.Command, &d.Attempt, &d.DurationMS, &d.Passed, &d.TimedOut, &complete); err != nil {
			return nil, err
		}
		if complete.Valid {
			value := complete.Bool
			d.DurationComplete = &value
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) HasRun(id string) bool {
	var n int
	return s.DB.QueryRow("SELECT 1 FROM documents WHERE kind='run' AND id=?", id).Scan(&n) == nil
}

func (s *Store) HealthJobs(product, status string, limit int) ([]core.HealthJob, error) {
	q, args := "SELECT body FROM documents WHERE kind=?", []any{core.HealthKind}
	if product != "" {
		q += " AND json_extract(body,'$.product_id')=?"
		args = append(args, product)
	}
	if status != "" {
		q += " AND json_extract(body,'$.status')=?"
		args = append(args, status)
	}
	if limit < 1 || limit > 1000 {
		limit = 100
	}
	if status == "" {
		q += " ORDER BY created DESC,id DESC LIMIT ?"
	} else {
		q += " ORDER BY created,id LIMIT ?"
	}
	args = append(args, limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.HealthJob{}
	for rows.Next() {
		var b string
		var j core.HealthJob
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &j); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) CreateHealth(j core.HealthJob) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec("INSERT OR IGNORE INTO documents(kind,id,body,created) VALUES(?,?,?,?)", core.HealthKind, j.ID, string(b), core.Now())
	if err == nil {
		s.changes.Add(1)
	}
	return err
}

// BaselineUsage includes independent proofs once per document, never per item.
func (s *Store) BaselineUsage(product, since string) (runs, seconds int, err error) {
	q := "SELECT COUNT(*), COALESCE(SUM(json_extract(body,'$.charge_seconds')),0) FROM documents WHERE kind IN (?,?) AND json_extract(body,'$.charge_seconds')>0 AND json_extract(body,'$.started_at')>=?"
	args := []any{core.HealthKind, core.ProofKind, since}
	if product != "" {
		q += " AND json_extract(body,'$.product_id')=?"
		args = append(args, product)
	}
	err = s.DB.QueryRow(q, args...).Scan(&runs, &seconds)
	return
}

func (s *Store) HealthProducts(after string, limit int) ([]core.Product, error) {
	rows, err := s.DB.Query("SELECT body FROM documents WHERE kind='product' AND id>? ORDER BY id LIMIT ?", after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.Product{}
	for rows.Next() {
		var b string
		var p core.Product
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) LatestPreparedDemand(product string) (core.Demand, error) {
	var b string
	var d core.Demand
	err := s.DB.QueryRow("SELECT body FROM documents WHERE kind='demand' AND json_extract(body,'$.product_id')=? AND COALESCE(json_extract(body,'$.workspace'),'')<>'' AND COALESCE(json_extract(body,'$.base_sha'),'')<>'' ORDER BY created DESC,id DESC LIMIT 1", product).Scan(&b)
	if err == nil {
		err = json.Unmarshal([]byte(b), &d)
	}
	return d, err
}

func (s *Store) AuthorizeMeasurement(r core.RegistryProposal, j core.HealthJob) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, entry := range []struct {
		kind, id string
		value    any
	}{{core.RegistryProposalKind, r.ID, r}, {core.HealthKind, j.ID, j}} {
		b, err := json.Marshal(entry.value)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", entry.kind, entry.id, string(b), core.Now()); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return err
}
