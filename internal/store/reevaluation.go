package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

const ReevaluationBatch = 32
const ReevaluationResults = 64

var ErrFactClaim = errors.New("a recomendação mudou ou já teve uma ação iniciada; analise os fatos atuais")

// FactsAfterCoordination returns a bounded set of potentially relevant facts
// and the watermark of that read. A claim fails if another fact arrived since.
func (s *Store) FactsAfterCoordination(c core.CoordinationDoc, d core.Demand) ([]core.Reevaluation, int64, error) {
	var boundary int64
	if err := s.DB.QueryRow("SELECT COALESCE(MAX(rowid),0) FROM documents WHERE kind=?", core.ReevaluationKind).Scan(&boundary); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.Query("SELECT body FROM documents WHERE kind=? AND rowid>(SELECT rowid FROM documents WHERE kind=? AND id=?) AND rowid<=? AND (COALESCE(json_extract(body,'$.product_id'),'')='' OR json_extract(body,'$.product_id')=?) AND (COALESCE(json_extract(body,'$.demand_id'),'')='' OR json_extract(body,'$.demand_id')=?) ORDER BY rowid LIMIT 65", core.ReevaluationKind, core.CoordinationKind, c.ID, boundary, d.ProductID, d.ID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []core.Reevaluation{}
	for rows.Next() {
		var b []byte
		var r core.Reevaluation
		if err = rows.Scan(&b); err != nil {
			return nil, 0, err
		}
		if err = json.Unmarshal(b, &r); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, boundary, rows.Err()
}

// ClaimCoordination is the action's linearization point. Source commits and the
// claim share SQLite's transaction boundary. Facts committed afterwards are
// concurrent with an action already started, never a license for replay.
func (s *Store) ClaimCoordination(c core.CoordinationDoc, boundary int64) (string, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var current int64
	if err = tx.QueryRow("SELECT COALESCE(MAX(rowid),0) FROM documents WHERE kind=?", core.ReevaluationKind).Scan(&current); err != nil {
		return "", err
	}
	if current != boundary {
		return "", ErrFactClaim
	}
	var b []byte
	var fresh core.CoordinationDoc
	if err = tx.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", core.CoordinationKind, c.ID).Scan(&b); err != nil {
		return "", err
	}
	if err = json.Unmarshal(b, &fresh); err != nil {
		return "", err
	}
	if fresh.Status != core.CoordDone || fresh.InvalidatedBy != "" || fresh.Outcome != nil || fresh.ActionClaim != "" || fresh.StopEventID != c.StopEventID || fresh.CandidateSHA != c.CandidateSHA {
		return "", ErrFactClaim
	}
	var latest string
	if err = tx.QueryRow("SELECT id FROM documents WHERE kind=? AND json_extract(body,'$.demand_id')=? AND json_extract(body,'$.stop_event_id')=? ORDER BY json_extract(body,'$.created_at') DESC,rowid DESC LIMIT 1", core.CoordinationKind, c.DemandID, c.StopEventID).Scan(&latest); err != nil {
		return "", err
	}
	if latest != c.ID {
		return "", ErrFactClaim
	}
	var demand core.Demand
	if err = tx.QueryRow("SELECT body FROM documents WHERE kind='demand' AND id=?", c.DemandID).Scan(&b); err != nil {
		return "", err
	}
	if err = json.Unmarshal(b, &demand); err != nil {
		return "", err
	}
	if !core.Stopped(demand) || demand.CandidateSHA != c.CandidateSHA {
		return "", ErrFactClaim
	}
	marks := make([]string, len(core.StopKinds))
	args := []any{c.DemandID}
	for i, kind := range core.StopKinds {
		marks[i] = "?"
		args = append(args, kind)
	}
	var stop int64
	if err = tx.QueryRow("SELECT COALESCE(MAX(id),0) FROM events WHERE demand_id=? AND kind IN ("+strings.Join(marks, ",")+")", args...).Scan(&stop); err != nil {
		return "", err
	}
	if stop != c.StopEventID {
		return "", ErrFactClaim
	}
	fresh.ActionClaim, fresh.ActionStartedAt, fresh.ActionFactBoundary = core.ID(), core.Now(), boundary
	if err = putFactDocument(tx, core.CoordinationKind, fresh.ID, fresh); err != nil {
		return "", err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return fresh.ActionClaim, err
}

// A deterministic answer may use only the semantic source revision that
// produced its fact. Later configuration facts still schedule fresh analysis,
// but cannot turn an old delta into evidence for a different automatic action.
func (s *Store) ReevaluationSourceMatches(r core.Reevaluation) bool {
	if r.SourceKind == "" || r.SourceID == "" || r.SourceVersion == "" {
		return false
	}
	var latest string
	if s.DB.QueryRow("SELECT id FROM documents WHERE kind=? AND json_extract(body,'$.source_kind')=? AND json_extract(body,'$.source_id')=? ORDER BY rowid DESC LIMIT 1", core.ReevaluationKind, r.SourceKind, r.SourceID).Scan(&latest) != nil || latest != r.ID {
		return false
	}
	var body json.RawMessage
	if s.Get(r.SourceKind, r.SourceID, &body) != nil {
		return false
	}
	projection, _ := factProjection(r.SourceKind, body)
	return projection != nil && core.CaseDigest(projection) == r.SourceVersion
}

func (s *Store) FinishCoordinationClaim(id, claim string) error {
	_, err := s.DB.Exec("UPDATE documents SET body=json_set(body,'$.action_finished_at',?) WHERE kind=? AND id=? AND json_extract(body,'$.action_claim')=?", core.Now(), core.CoordinationKind, id, claim)
	if err == nil {
		s.changes.Add(1)
	}
	return err
}

func (s *Store) RecoverCoordinationClaims() error {
	_, err := s.DB.Exec("UPDATE documents SET body=json_set(body,'$.action_finished_at',?) WHERE kind=? AND COALESCE(json_extract(body,'$.action_claim'),'')!='' AND COALESCE(json_extract(body,'$.action_finished_at'),'')=''", core.Now(), core.CoordinationKind)
	if err == nil {
		s.changes.Add(1)
	}
	return err
}

// factProjection excludes descriptions, logs, secrets and incidental counters.
// Only semantic changes can wake stops; a diagnosis saving its incident must not
// produce another diagnosis indefinitely.
func factProjection(kind string, b []byte) (any, core.Reevaluation) {
	r := core.Reevaluation{SourceKind: kind}
	switch kind {
	case "product":
		var p core.Product
		if json.Unmarshal(b, &p) != nil {
			return nil, r
		}
		r.ProductID, r.SourceID, r.Event = p.ID, p.ID, core.ReevalRegistry
		projection := []any{p.StageTimeoutMinutes, p.Checks, p.SharedResources, p.TestEnvironmentRevision, p.TestEnv, p.Health, p.Trust, p.TrustCeilings, p.RepoURL, p.Owner, p.RunnerImage, p.VMImage, p.Platform, p.SetupCommand, p.Sources, p.BaseBranch, p.TargetBranch, p.StageHarness, p.Routes, p.AttemptsPerCause}
		if len(p.DatabaseProfiles) != 0 {
			projection = append(projection, "database-profiles-v1", core.DatabaseCatalogIdentity(p.DatabaseProfiles))
		}
		return projection, r
	case core.PolicyKind:
		var p core.Policy
		if json.Unmarshal(b, &p) != nil {
			return nil, r
		}
		r.SourceID, r.PolicyID, r.Event = p.ID, p.ID, core.ReevalPolicy
		p.UsedAt = ""
		return p, r
	case "agent":
		var a core.Agent
		if json.Unmarshal(b, &a) != nil {
			return nil, r
		}
		r.SourceID, r.Event, r.NotBefore = a.ID, core.ReevalAccount, a.CooldownUntil
		return []any{a.Enabled, a.CredentialID, a.Quarantine, a.CooldownUntil, a.Roles, a.Harness, a.Model}, r
	case core.ProofKind:
		var p core.ProofDoc
		if json.Unmarshal(b, &p) != nil || p.Status != core.ProofDone {
			return nil, r
		}
		r.SourceID, r.DemandID, r.ProductID, r.StopEventID, r.Event = p.ID, p.DemandID, p.ProductID, p.StopEventID, core.ReevalProof
		return []any{p.ID, p.FinishedAt}, r
	case core.HealthKind:
		var p core.HealthJob
		if json.Unmarshal(b, &p) != nil || !core.Contains([]string{"complete", "incomplete", "unavailable"}, p.Status) {
			return nil, r
		}
		r.SourceID, r.ProductID, r.Event = p.ID, p.ProductID, core.ReevalHealth
		return []any{p.ID, p.Status, p.FinishedAt}, r
	case core.RecurringKind:
		var p core.RecurringCause
		if json.Unmarshal(b, &p) != nil || p.Version != core.IncidentContract || p.Component == nil || p.Recovery == nil {
			return nil, r
		}
		r.SourceID, r.ProductID, r.Event = p.ID, p.ProductID, core.ReevalIncident
		return []any{p.Status, p.Recovery.Target, p.Recovery.Evidence}, r
	case core.PreexistingDecisionKind:
		var p core.PreexistingDecision
		if json.Unmarshal(b, &p) != nil {
			return nil, r
		}
		r.SourceID, r.ProductID, r.Event = p.ID, p.ProductID, core.ReevalDecision
		if p.Scope == "demand" {
			r.DemandID = p.DemandID
		}
		return []any{p.Revision, p.RevokedAt}, r
	case core.QuestionKind:
		var q core.QuestionDoc
		if json.Unmarshal(b, &q) != nil || q.Ask == nil || q.Ask.Reply == "" {
			return nil, r
		}
		r.SourceID, r.ProductID, r.Event = q.ID, q.ProductID, core.ReevalDecision
		return []any{q.Ask.At, q.Ask.RepliedAt}, r
	}
	return nil, r
}

func factKind(kind string) bool {
	return core.Contains([]string{"product", "agent", core.PolicyKind, core.ProofKind, core.HealthKind, core.RecurringKind, core.PreexistingDecisionKind, core.QuestionKind}, kind)
}

// documentFact is called before the document changes in the same transaction.
// The derived event contains references and bounded deltas only, never the body.
func documentFact(tx *sql.Tx, kind, id string, body []byte) error {
	if !factKind(kind) {
		return nil
	}
	var old []byte
	err := tx.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", kind, id).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	projection, r := factProjection(kind, body)
	before, _ := factProjection(kind, old)
	if projection == nil || core.CaseDigest(projection) == core.CaseDigest(before) {
		return nil
	}
	if kind == "product" && len(old) == 0 {
		return nil
	}
	if kind == "agent" {
		var a core.Agent
		_ = json.Unmarshal(body, &a)
		if !a.Enabled || a.CredentialID == "" || a.Quarantine != nil {
			return nil
		}
	}
	if kind == "product" {
		var a, b core.Product
		_ = json.Unmarshal(old, &a)
		_ = json.Unmarshal(body, &b)
		r.Limits, r.Resources = core.RegistryChanges(a, b)
		aa, bb := a, b
		aa.StageTimeoutMinutes = bb.StageTimeoutMinutes
		for i := range aa.Checks {
			aa.Checks = append([]core.Check(nil), aa.Checks...)
			if c, ok := core.FindCheck(bb, aa.Checks[i].Name); ok {
				aa.Checks[i].TimeoutSeconds = c.TimeoutSeconds
			}
		}
		aa.SharedResources, aa.Trust = bb.SharedResources, bb.Trust
		pa, _ := json.Marshal(aa)
		pb, _ := json.Marshal(bb)
		xa, _ := factProjection(kind, pa)
		xb, _ := factProjection(kind, pb)
		r.General = core.CaseDigest(xa) != core.CaseDigest(xb)
		if b.StageTimeoutMinutes < a.StageTimeoutMinutes {
			r.General = true
		}
		for _, resource := range a.SharedResources {
			found := false
			for _, current := range b.SharedResources {
				if core.ResourceKey(resource.Name) == core.ResourceKey(current.Name) {
					found = true
					break
				}
			}
			if !found {
				r.General = true
			}
		}
		for _, check := range b.Checks {
			if oldCheck, ok := core.FindCheck(a, check.Name); ok && core.CurrentLimit(check) < core.CurrentLimit(oldCheck) {
				r.General = true
			}
		}
		if core.CaseDigest(a.Trust) != core.CaseDigest(b.Trust) {
			r.Event = core.ReevalTrust
			if b.Trust != nil {
				r.TrustAt = b.Trust.SetAt
			}
		}
	}
	r.SourceVersion = core.CaseDigest(projection)
	r.Text = "Novo fato registrado: " + r.Event + "."
	return insertReevaluation(tx, &r)
}

func insertReevaluation(tx *sql.Tx, r *core.Reevaluation) error {
	if r.ID == "" {
		r.ID = core.ID()
	}
	r.Status, r.CreatedAt, r.Results = core.ReevalQueued, core.Now(), []core.ReevalResult{}
	if err := tx.QueryRow("SELECT COALESCE(MAX(rowid),0) FROM documents WHERE kind='demand'").Scan(&r.Boundary); err != nil {
		return err
	}
	if r.Boundary == 0 && !(r.Event == core.ReevalAccount && r.NotBefore != "") {
		return nil
	}
	if err := tx.QueryRow("SELECT COALESCE(MAX(id),0) FROM events").Scan(&r.EventBoundary); err != nil {
		return err
	}
	if r.EventBoundary == 0 && !(r.Event == core.ReevalAccount && r.NotBefore != "") {
		return nil
	}
	if r.Event == core.ReevalAccount && r.NotBefore != "" {
		r.Boundary, r.EventBoundary = 0, 0
	}
	return putFactDocument(tx, core.ReevaluationKind, r.ID, *r)
}

func putFactDocument(tx *sql.Tx, kind, id string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", kind, id, string(b), core.Now())
	return err
}

func (s *Store) EnqueueReevaluation(r core.Reevaluation) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = insertReevaluation(tx, &r); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return err
}

// PlatformFacts changes only when a controller contract relevant to stop
// analysis changes. Restarting the same binary never rescans the installation.
func (s *Store) PlatformFacts(version string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var body string
	err = tx.QueryRow("SELECT body FROM documents WHERE kind='fact_contract' AND id='platform'").Scan(&body)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	encoded, _ := json.Marshal(version)
	if body == string(encoded) {
		return nil
	}
	if _, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES('fact_contract','platform',?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", string(encoded), core.Now()); err != nil {
		return err
	}
	r := core.Reevaluation{Event: core.ReevalPlatform, SourceKind: "fact_contract", SourceID: "platform", SourceVersion: version, Text: "O contrato da plataforma para analisar paradas foi atualizado."}
	if err = insertReevaluation(tx, &r); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return err
}

type ReevalCandidate struct {
	Sequence int64
	ID       string
}

// The cursor advances in insertion order, independent of mutable timestamps.
func (s *Store) ReevaluationCandidates(r core.Reevaluation) ([]ReevalCandidate, error) {
	q := "SELECT rowid,id FROM documents WHERE kind='demand' AND rowid>? AND rowid<=?"
	args := []any{r.Cursor, r.Boundary}
	if r.ProductID != "" {
		q += " AND json_extract(body,'$.product_id')=?"
		args = append(args, r.ProductID)
	}
	if r.DemandID != "" {
		q += " AND id=?"
		args = append(args, r.DemandID)
	}
	marks := make([]string, len(core.StoppedStatuses))
	for i, st := range core.StoppedStatuses {
		marks[i] = "?"
		args = append(args, st)
	}
	q += " AND json_extract(body,'$.status') IN (" + strings.Join(marks, ",") + ") ORDER BY rowid LIMIT ?"
	args = append(args, ReevaluationBatch)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReevalCandidate{}
	for rows.Next() {
		var c ReevalCandidate
		if err = rows.Scan(&c.Sequence, &c.ID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) NextReevaluation(now time.Time) (core.Reevaluation, error) {
	var b []byte
	err := s.DB.QueryRow("SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.status')=? AND COALESCE(json_extract(body,'$.not_before'),'')<=? ORDER BY created,rowid LIMIT 1", core.ReevaluationKind, core.ReevalQueued, now.UTC().Format(time.RFC3339Nano)).Scan(&b)
	var r core.Reevaluation
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	return r, err
}

// CommitReevaluation atomically invalidates stale analyses, creates a new one
// and advances the event cursor. The analysis ID is also its per-stop receipt:
// a crash on either side of this transaction cannot create it twice.
func (s *Store) CommitReevaluation(r core.Reevaluation, stale []core.CoordinationDoc, fresh *core.CoordinationDoc) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range stale {
		c.Status, c.InvalidatedBy, c.Notice = core.CoordSuperseded, r.ID, nil
		if err = putFactDocument(tx, core.CoordinationKind, c.ID, c); err != nil {
			return err
		}
	}
	if fresh != nil {
		if err = putFactDocument(tx, core.CoordinationKind, fresh.ID, *fresh); err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO events(demand_id,kind,message,created) VALUES(?,?,?,?)", fresh.DemandID, "coordination_reevaluated", "Novo fato registrado: diagnóstico anterior invalidado; nova análise agendada com os fatos atuais.", core.Now()); err != nil {
			return err
		}
	}
	if err = putFactDocument(tx, core.ReevaluationKind, r.ID, r); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return err
}

// CurrentStopCoordination bounds a fact's read to the current stop, not the
// complete history of every answered stop in the installation.
func (s *Store) CurrentStopCoordination(id string, stop int64) (core.CoordinationDoc, error) {
	var b []byte
	err := s.DB.QueryRow("SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.demand_id')=? AND json_extract(body,'$.stop_event_id')=? ORDER BY json_extract(body,'$.created_at') DESC,rowid DESC LIMIT 1", core.CoordinationKind, id, stop).Scan(&b)
	var c core.CoordinationDoc
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	return c, err
}

func (s *Store) InitReevaluation(r *core.Reevaluation) error {
	if err := s.DB.QueryRow("SELECT COALESCE(MAX(rowid),0) FROM documents WHERE kind='demand'").Scan(&r.Boundary); err != nil {
		return err
	}
	if err := s.DB.QueryRow("SELECT COALESCE(MAX(id),0) FROM events").Scan(&r.EventBoundary); err != nil {
		return err
	}
	return s.Put(core.ReevaluationKind, r.ID, *r)
}

func (s *Store) AnnotateReevaluation(kind, id, by, proposal string) {
	_, err := s.DB.Exec("UPDATE documents SET body=json_set(body,'$.by',?,'$.proposal_id',?) WHERE kind=? AND rowid=(SELECT rowid FROM documents WHERE kind=? AND json_extract(body,'$.source_kind')=? AND json_extract(body,'$.source_id')=? ORDER BY rowid DESC LIMIT 1)", by, proposal, core.ReevaluationKind, core.ReevaluationKind, kind, id)
	if err == nil {
		s.changes.Add(1)
	}
}

func (s *Store) ReevaluationsRecent(limit int) ([]core.Reevaluation, int, error) {
	if limit < 1 || limit > 100 {
		limit = 20
	}
	var total int
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM documents WHERE kind=?", core.ReevaluationKind).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.Query("SELECT body FROM documents WHERE kind=? ORDER BY created DESC,rowid DESC LIMIT ?", core.ReevaluationKind, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []core.Reevaluation{}
	for rows.Next() {
		var b []byte
		var r core.Reevaluation
		if err = rows.Scan(&b); err != nil {
			return nil, 0, err
		}
		if err = json.Unmarshal(b, &r); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Store) CurrentStopCoordinations() ([]core.CoordinationDoc, error) {
	rows, err := s.DB.Query("SELECT body FROM (SELECT c.body,ROW_NUMBER() OVER(PARTITION BY json_extract(c.body,'$.demand_id') ORDER BY json_extract(c.body,'$.created_at') DESC,c.rowid DESC) n FROM documents c JOIN documents d ON d.kind='demand' AND d.id=json_extract(c.body,'$.demand_id') WHERE c.kind=? AND json_extract(d.body,'$.status') IN ('failed','awaiting_approval','rule_blocked','link_pending','preexisting_pending','unverifiable_pending') AND json_extract(c.body,'$.stop_event_id')=(SELECT MAX(id) FROM events WHERE demand_id=d.id AND kind IN ('awaiting_approval','rule_blocked','link_pending','preexisting_pending','unverifiable_pending','cycle_limit','error','impasse'))) WHERE n=1", core.CoordinationKind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.CoordinationDoc{}
	for rows.Next() {
		var b []byte
		var c core.CoordinationDoc
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(b, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SaveProofResult(doc core.ProofDoc, d core.Demand) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if err = documentFact(tx, core.ProofKind, doc.ID, b); err != nil {
		return err
	}
	if err = putFactDocument(tx, core.ProofKind, doc.ID, doc); err != nil {
		return err
	}
	if err = putFactDocument(tx, "demand", d.ID, d); err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.changes.Add(1)
	}
	return err
}

func (s *Store) CoordinationAfterFact(coord, fact string) (bool, error) {
	var after bool
	err := s.DB.QueryRow("SELECT c.rowid>f.rowid FROM documents c,documents f WHERE c.kind=? AND c.id=? AND f.kind=? AND f.id=?", core.CoordinationKind, coord, core.ReevaluationKind, fact).Scan(&after)
	return after, err
}

// StopFactsForReevaluation reconstructs only the current stop of a legacy card.
// It projects gate summaries from the latest run; case arrays and other runs
// are never loaded. Missing case identity cannot invent an incident match.
func (s *Store) StopFactsForReevaluation(demand string, stop int64) (core.LedgerStop, error) {
	var ev core.Event
	err := s.DB.QueryRow("SELECT id,kind,message,created FROM events WHERE demand_id=? AND id=?", demand, stop).Scan(&ev.ID, &ev.Kind, &ev.Message, &ev.CreatedAt)
	if err != nil {
		return core.LedgerStop{}, err
	}
	f := core.StopFacts{Kind: ev.Kind, Message: ev.Message}
	var runID string
	err = s.DB.QueryRow("SELECT id,json_extract(body,'$.stage') FROM documents WHERE kind='run' AND json_extract(body,'$.demand_id')=? AND json_extract(body,'$.started_at')<=? AND json_extract(body,'$.stage') IN ('analysis','development','testing','review') ORDER BY rowid DESC LIMIT 1", demand, ev.CreatedAt).Scan(&runID, &f.Stage)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return core.LedgerStop{}, err
	}
	if runID != "" {
		rows, err := s.DB.Query("SELECT json_extract(j.value,'$.name'),COALESCE(json_extract(j.value,'$.timed_out'),0) FROM documents d,json_each(d.body,'$.checks') j WHERE d.kind='run' AND d.id=? AND NOT COALESCE(json_extract(j.value,'$.passed'),0) AND NOT COALESCE(json_extract(j.value,'$.waived'),0) AND NOT COALESCE(json_extract(j.value,'$.skipped'),0) LIMIT 256", runID)
		if err != nil {
			return core.LedgerStop{}, err
		}
		for rows.Next() {
			var name string
			var timed bool
			if err = rows.Scan(&name, &timed); err != nil {
				rows.Close()
				return core.LedgerStop{}, err
			}
			f.Failed = append(f.Failed, name)
			if timed {
				f.TimedOut = append(f.TimedOut, name)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return core.LedgerStop{}, err
		}
	}
	return core.LedgerStop{EventID: stop, Kind: ev.Kind, At: ev.CreatedAt, Print: core.PrintStop(f), Rebuilt: true}, nil
}
