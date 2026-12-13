package store

import (
	"database/sql"
	"encoding/json"

	"github.com/marcos14/praxis/internal/core"
)

func (s *Store) DecisionObservationRun(id string, budget int) (core.Run, int, error) {
	var raw string
	err := s.DB.QueryRow(`SELECT body FROM documents WHERE kind='run' AND id=? AND length(CAST(body AS BLOB))<=?`, id, budget).Scan(&raw)
	if err == sql.ErrNoRows {
		return core.Run{}, 0, nil
	}
	if err != nil {
		return core.Run{}, 0, err
	}
	var r core.Run
	err = json.Unmarshal([]byte(raw), &r)
	return r, len(raw), err
}

// DecisionObservationRuns bounds interactive reads before decoding large case
// reports. The authoritative create/apply paths still read their exact run IDs.
func (s *Store) DecisionObservationRuns(demandID, sha string) ([]core.Run, bool, error) {
	rows, err := s.DB.Query(`SELECT id,length(CAST(body AS BLOB)) FROM documents
WHERE kind='run' AND json_extract(body,'$.demand_id')=? AND json_extract(body,'$.stage')='testing'
AND COALESCE(NULLIF(json_extract(body,'$.output_sha'),''),json_extract(body,'$.input_sha'))=?
AND COALESCE(json_extract(body,'$.finished_at'),'')<>''
ORDER BY rowid DESC LIMIT 9`, demandID, sha)
	if err != nil {
		return nil, false, err
	}
	type entry struct {
		id   string
		size int
	}
	entries := []entry{}
	for rows.Next() {
		var x entry
		if err = rows.Scan(&x.id, &x.size); err != nil {
			rows.Close()
			return nil, false, err
		}
		entries = append(entries, x)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, false, err
	}
	out := []core.Run{}
	truncated := len(entries) > 8
	budget := 64 << 20
	for i, x := range entries {
		if i == 8 {
			break
		}
		if x.size > budget {
			truncated = true
			continue
		}
		budget -= x.size
		var run core.Run
		if err = s.Get("run", x.id, &run); err != nil {
			return nil, truncated, err
		}
		out = append(out, run)
	}
	return out, truncated, nil
}

// DecisionBaselineIDs returns only documentary references, not product snapshots
// or full runs. Ownership and comparability are checked by the engine on use.
func (s *Store) DecisionBaselineIDs(d core.Demand) ([]string, bool, error) {
	rows, err := s.DB.Query(`SELECT CASE WHEN kind=? THEN COALESCE(NULLIF(json_extract(body,'$.run_id'),''),id) ELSE id END
FROM documents WHERE json_extract(body,'$.demand_id')=? AND (
(kind=? AND json_extract(body,'$.status')=? AND json_extract(body,'$.target_sha')=?) OR
(kind=? AND json_extract(body,'$.status')='complete' AND json_extract(body,'$.product_id')=?
 AND COALESCE(json_extract(body,'$.measurement_proposal_id'),'')=''
 AND ((json_extract(body,'$.role')='origin' AND json_extract(body,'$.commit_sha')=?) OR (json_extract(body,'$.role')='target' AND json_extract(body,'$.commit_sha')=?))))
ORDER BY rowid DESC LIMIT 17`, core.HealthKind, d.ID, core.ProofKind, core.ProofDone, d.TargetSHA, core.HealthKind, d.ProductID, d.BaseSHA, d.TargetSHA)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, false, err
		}
		out = append(out, id)
	}
	truncated := len(out) > 16
	if truncated {
		out = out[:16]
	}
	return out, truncated, rows.Err()
}

// DecisionUseRuns projects only acceptance metadata. A panel read must not load
// every normalized case in every run of the installation just to list usages.
func (s *Store) DecisionUseRuns(demandID string) ([]core.Run, bool, error) {
	rows, err := s.DB.Query(`SELECT r.id,json_extract(r.body,'$.stage'),COALESCE(json_extract(r.body,'$.input_sha'),''),COALESCE(json_extract(r.body,'$.output_sha'),''),COALESCE(json_extract(r.body,'$.finished_at'),''),
json_object('name',json_extract(c.value,'$.name'),'passed',COALESCE(json_extract(c.value,'$.passed'),0),'waived',COALESCE(json_extract(c.value,'$.waived'),0),
'effective_passed',json_extract(c.value,'$.effective_passed'),'decision_applications',json_extract(c.value,'$.decision_applications'),'environment',json_extract(c.value,'$.environment'))
FROM documents AS r,json_each(r.body,'$.checks') AS c
WHERE r.kind='run' AND json_extract(r.body,'$.demand_id')=? AND json_array_length(c.value,'$.decision_applications')>0
ORDER BY r.rowid DESC,CAST(c.key AS INTEGER) LIMIT 201`, demandID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []core.Run{}
	indexes := map[string]int{}
	count := 0
	for rows.Next() {
		var r core.Run
		var raw string
		if err = rows.Scan(&r.ID, &r.Stage, &r.InputSHA, &r.OutputSHA, &r.FinishedAt, &raw); err != nil {
			return nil, false, err
		}
		count++
		if count > 200 {
			continue
		}
		var c core.CheckResult
		// SQLite json_extract returns JSON booleans as integers. Decode this small
		// projection explicitly, preserving the optional effective result.
		var v struct {
			Name         string                       `json:"name"`
			Passed       int                          `json:"passed"`
			Waived       int                          `json:"waived"`
			Effective    *int                         `json:"effective_passed"`
			Applications []core.DecisionApplication   `json:"decision_applications"`
			Environment  *core.ObservationEnvironment `json:"environment"`
		}
		if err = json.Unmarshal([]byte(raw), &v); err != nil {
			return nil, false, err
		}
		c.Name, c.Passed, c.Waived, c.DecisionApplications, c.Environment = v.Name, v.Passed != 0, v.Waived != 0, v.Applications, v.Environment
		if v.Effective != nil {
			effective := *v.Effective != 0
			c.EffectivePassed = &effective
		}
		if i, ok := indexes[r.ID]; ok {
			out[i].Checks = append(out[i].Checks, c)
		} else {
			r.DemandID = demandID
			r.Checks = []core.CheckResult{c}
			indexes[r.ID] = len(out)
			out = append(out, r)
		}
	}
	return out, count > 200, rows.Err()
}
