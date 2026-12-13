package store

import (
	"encoding/json"
	"errors"
	"sort"

	"github.com/marcos14/praxis/internal/core"
)

// PutWithSecrets atomically publishes a document and already encrypted values.
// Readers never see a new environment with the old resource registration. The
// caller must not query this Store while the transaction owns its connection.
func (s *Store) PutWithSecrets(kind, id string, doc any, sealed map[string][]byte) error {
	if kind == "" || id == "" {
		return errors.New("identidade do documento ausente")
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(sealed))
	for key, cipher := range sealed {
		if key == "" || len(cipher) == 0 {
			return errors.New("segredo cifrado sem referência ou conteúdo")
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = documentFact(tx, kind, id, b); err != nil {
		return err
	}
	for _, key := range keys {
		if _, err = tx.Exec("INSERT INTO secrets(id,cipher) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET cipher=excluded.cipher", key, sealed[key]); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", kind, id, string(b), core.Now()); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.changes.Add(1)
	return nil
}
