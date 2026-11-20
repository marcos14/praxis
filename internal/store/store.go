package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/junsoft/orquestrador-harness/internal/core"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"time"
)

type Store struct{ DB *sql.DB }

func Open(file string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db}
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS documents(kind TEXT NOT NULL,id TEXT NOT NULL,body TEXT NOT NULL,created TEXT NOT NULL,PRIMARY KEY(kind,id));
CREATE TABLE IF NOT EXISTS secrets(id TEXT PRIMARY KEY,cipher BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY AUTOINCREMENT,demand_id TEXT NOT NULL,kind TEXT NOT NULL,message TEXT NOT NULL,created TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_demand ON events(demand_id,id);
CREATE TABLE IF NOT EXISTS tokens(id TEXT PRIMARY KEY,name TEXT NOT NULL,hash TEXT NOT NULL UNIQUE,role TEXT NOT NULL,created TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(hash TEXT PRIMARY KEY,token_id TEXT NOT NULL,expires TEXT NOT NULL,FOREIGN KEY(token_id) REFERENCES tokens(id) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS idempotency(key TEXT PRIMARY KEY,request_hash TEXT NOT NULL,demand_id TEXT NOT NULL);
PRAGMA user_version=1;`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
func (s *Store) Close() error { return s.DB.Close() }
func (s *Store) Put(kind, id string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", kind, id, string(b), core.Now())
	return err
}
func (s *Store) Get(kind, id string, v any) error {
	var b string
	if err := s.DB.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", kind, id).Scan(&b); err != nil {
		return err
	}
	return json.Unmarshal([]byte(b), v)
}
func List[T any](s *Store, kind string) ([]T, error) {
	rows, err := s.DB.Query("SELECT body FROM documents WHERE kind=? ORDER BY created DESC,id", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []T{}
	for rows.Next() {
		var b string
		var v T
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &v); err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}
func (s *Store) Event(id, kind, message string) error {
	_, err := s.DB.Exec("INSERT INTO events(demand_id,kind,message,created) VALUES(?,?,?,?)", id, kind, message, core.Now())
	return err
}
func (s *Store) Events(id string, after int64) ([]core.Event, error) {
	rows, err := s.DB.Query("SELECT id,demand_id,kind,message,created FROM events WHERE demand_id=? AND id>? ORDER BY id LIMIT 1000", id, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.Event{}
	for rows.Next() {
		var e core.Event
		if err = rows.Scan(&e.ID, &e.DemandID, &e.Kind, &e.Message, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

var ErrIdempotency = errors.New("Idempotency-Key já utilizada com outro conteúdo")

func (s *Store) CreateDemand(d core.Demand, key, hash string) (core.Demand, bool, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return d, false, err
	}
	defer tx.Rollback()
	if key != "" {
		var oldHash, id string
		err = tx.QueryRow("SELECT request_hash,demand_id FROM idempotency WHERE key=?", key).Scan(&oldHash, &id)
		if err == nil {
			if oldHash != hash {
				return d, false, ErrIdempotency
			}
			var body string
			if err = tx.QueryRow("SELECT body FROM documents WHERE kind='demand' AND id=?", id).Scan(&body); err != nil {
				return d, false, err
			}
			err = json.Unmarshal([]byte(body), &d)
			return d, true, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return d, false, err
		}
	}
	_, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES('demand',?,?,?)", d.ID, core.JSON(d), d.CreatedAt)
	if err != nil {
		return d, false, err
	}
	if key != "" {
		_, err = tx.Exec("INSERT INTO idempotency(key,request_hash,demand_id) VALUES(?,?,?)", key, hash, d.ID)
		if err != nil {
			return d, false, err
		}
	}
	return d, false, tx.Commit()
}
func (s *Store) Runs(id string) ([]core.Run, error) {
	all, err := List[core.Run](s, "run")
	if err != nil {
		return nil, err
	}
	out := []core.Run{}
	for _, r := range all {
		if r.DemandID == id {
			out = append(out, r)
		}
	}
	return out, nil
}

type Token struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Created string `json:"created_at"`
}

func (s *Store) Token(hash string, session bool) (Token, error) {
	var t Token
	var err error
	if session {
		err = s.DB.QueryRow("SELECT t.id,t.name,t.role,t.created FROM sessions s JOIN tokens t ON s.token_id=t.id WHERE s.hash=? AND s.expires>?", hash, time.Now().UTC().Format(time.RFC3339)).Scan(&t.ID, &t.Name, &t.Role, &t.Created)
	} else {
		err = s.DB.QueryRow("SELECT id,name,role,created FROM tokens WHERE hash=?", hash).Scan(&t.ID, &t.Name, &t.Role, &t.Created)
	}
	return t, err
}
