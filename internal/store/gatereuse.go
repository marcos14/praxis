package store

import (
	"encoding/json"
	"errors"
	"time"
)

const MaxGateReuseManifest = 1 << 20
const MaxGateReuseEntries = 256
const GateReuseTTL = 7 * 24 * time.Hour

// GateReuse reads one bounded controller-owned manifest. It contains only
// identifiers and hashes, never workspace data, credentials or unmasked output.
func (s *Store) GateReuse(id string) (json.RawMessage, error) {
	var b []byte
	err := s.DB.QueryRow("SELECT body FROM documents WHERE kind='gate_reuse' AND id=? AND length(CAST(body AS BLOB))<=? AND created>=?", id, MaxGateReuseManifest, time.Now().UTC().Add(-GateReuseTTL).Format(time.RFC3339Nano)).Scan(&b)
	return b, err
}

// A later real testing attempt is a durable barrier, even when deleting stale
// cache metadata failed or the controller stopped before recording gate output.
// Row order is used rather than wall clock timestamps, which can move backwards.
func (s *Store) GateReuseBarrier(demand, origin, current string) (bool, error) {
	var blocked bool
	err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM documents WHERE kind='run'
AND rowid>(SELECT rowid FROM documents WHERE kind='run' AND id=?) AND id<>?
AND json_extract(body,'$.demand_id')=? AND json_extract(body,'$.stage')='testing'
AND NOT (COALESCE(json_extract(body,'$.gate_reuse.status'),'')='reused'
AND COALESCE(json_extract(body,'$.status'),'')='passed'
AND COALESCE(json_extract(body,'$.error'),'')=''
AND COALESCE(json_extract(body,'$.times.interrupted'),0)=0
AND COALESCE(json_extract(body,'$.finished_at'),'')<>''))`, origin, current, demand).Scan(&blocked)
	return blocked, err
}

// PutGateReuse keeps at most one round per demand and 256 rounds per installation.
// Eviction removes only cache metadata, never run evidence or demand history.
func (s *Store) PutGateReuse(id string, b json.RawMessage) error {
	if len(b) > MaxGateReuseManifest || !json.Valid(b) {
		return errors.New("manifesto de reuso inválido ou grande demais")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	_, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES('gate_reuse',?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body,created=excluded.created", id, string(b), now.Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM documents WHERE kind='gate_reuse' AND (created<? OR id NOT IN (SELECT id FROM documents WHERE kind='gate_reuse' ORDER BY created DESC,id LIMIT ?))", now.Add(-GateReuseTTL).Format(time.RFC3339Nano), MaxGateReuseEntries)
	if err != nil {
		return err
	}
	return tx.Commit()
}
