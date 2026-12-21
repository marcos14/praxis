package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
)

type Store struct {
	DB *sql.DB
	// changes counts the writes of documents and events in this process (Changes).
	changes atomic.Uint64
	// runMu guards what RunsShared keeps: the runs it decoded, by id (runCache), their list in the
	// order of List (runList) and the generation of the runs it was read at (runGen).
	runMu    sync.Mutex
	runCache map[string]sharedRun
	runList  []core.Run
	runGen   int64
}

// sharedRun is a run as RunsShared decoded it, with the stored text it came from.
type sharedRun struct {
	body string
	run  core.Run
}

// Changes grows whenever a document or an event is written. Whoever shows stored data (the
// stream of a demand's page) reads it again only when this number moved, instead of
// querying the database on a timer. One controller owns the data directory, so every
// write passes here.
func (s *Store) Changes() uint64 { return s.changes.Load() }

func Open(file string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{DB: db}
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS documents(kind TEXT NOT NULL,id TEXT NOT NULL,body TEXT NOT NULL,created TEXT NOT NULL,PRIMARY KEY(kind,id));
CREATE INDEX IF NOT EXISTS reevaluation_queue ON documents(json_extract(body,'$.status'),created) WHERE kind='reevaluation';
CREATE INDEX IF NOT EXISTS coordination_stop ON documents(json_extract(body,'$.demand_id'),json_extract(body,'$.stop_event_id'),json_extract(body,'$.created_at')) WHERE kind='coordination';
CREATE INDEX IF NOT EXISTS room_messages ON documents(json_extract(body,'$.chat_id'),json_extract(body,'$.sequence')) WHERE kind='chat_message';
CREATE INDEX IF NOT EXISTS room_review_open ON documents(json_extract(body,'$.status'),id) WHERE kind='room_review';
CREATE INDEX IF NOT EXISTS room_review_room ON documents(json_extract(body,'$.room_id')) WHERE kind='room_review';
CREATE INDEX IF NOT EXISTS run_demand ON documents(json_extract(body,'$.demand_id')) WHERE kind='run';
CREATE INDEX IF NOT EXISTS run_status ON documents(json_extract(body,'$.status')) WHERE kind='run';
CREATE TABLE IF NOT EXISTS generations(kind TEXT PRIMARY KEY,n INTEGER NOT NULL);
INSERT OR IGNORE INTO generations(kind,n) VALUES('run',0);
CREATE TRIGGER IF NOT EXISTS run_inserted AFTER INSERT ON documents WHEN NEW.kind='run' BEGIN UPDATE generations SET n=n+1 WHERE kind='run'; END;
CREATE TRIGGER IF NOT EXISTS run_updated AFTER UPDATE ON documents WHEN NEW.kind='run' OR OLD.kind='run' BEGIN UPDATE generations SET n=n+1 WHERE kind='run'; END;
CREATE TRIGGER IF NOT EXISTS run_deleted AFTER DELETE ON documents WHEN OLD.kind='run' BEGIN UPDATE generations SET n=n+1 WHERE kind='run'; END;
CREATE UNIQUE INDEX IF NOT EXISTS room_message_key ON documents(json_extract(body,'$.chat_id'),json_extract(body,'$.author_id'),json_extract(body,'$.client_key')) WHERE kind='chat_message' AND json_extract(body,'$.client_key') IS NOT NULL;
CREATE TABLE IF NOT EXISTS secrets(id TEXT PRIMARY KEY,cipher BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY AUTOINCREMENT,demand_id TEXT NOT NULL,kind TEXT NOT NULL,message TEXT NOT NULL,created TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_demand ON events(demand_id,id);
CREATE TABLE IF NOT EXISTS tokens(id TEXT PRIMARY KEY,name TEXT NOT NULL,hash TEXT NOT NULL UNIQUE,role TEXT NOT NULL,created TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(hash TEXT PRIMARY KEY,token_id TEXT NOT NULL,expires TEXT NOT NULL,FOREIGN KEY(token_id) REFERENCES tokens(id) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS idempotency(key TEXT PRIMARY KEY,request_hash TEXT NOT NULL,demand_id TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS roles(id TEXT PRIMARY KEY,name TEXT NOT NULL UNIQUE,description TEXT NOT NULL DEFAULT '',permissions TEXT NOT NULL,created TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS users(id TEXT PRIMARY KEY,name TEXT NOT NULL,email TEXT NOT NULL UNIQUE,password TEXT NOT NULL,role_id TEXT NOT NULL REFERENCES roles(id),enabled INTEGER NOT NULL DEFAULT 1,must_change INTEGER NOT NULL DEFAULT 0,created TEXT NOT NULL,last_login TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS user_sessions(hash TEXT PRIMARY KEY,user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,expires TEXT NOT NULL);
PRAGMA user_version=1;`)
	if err == nil {
		err = seedRoles(db)
	}
	if err == nil {
		err = migrateSlugs(db)
	}
	if err == nil {
		err = migrateRefs(db)
	}
	if err == nil {
		err = migrateEventActor(db)
	}
	if err == nil {
		err = migrateChatPermission(db)
	}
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
	if factKind(kind) {
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err = documentFact(tx, kind, id, b); err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", kind, id, string(b), core.Now()); err != nil {
			return err
		}
		if err = tx.Commit(); err == nil {
			s.changes.Add(1)
		}
		return err
	}
	_, err = s.DB.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body", kind, id, string(b), core.Now())
	s.changes.Add(1)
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
	_, err := s.EventID(id, kind, message)
	return err
}

// EventID records an event and returns its id: a stop is tied to its coordination by it.
// A message never reaches the database as broken UTF-8: whatever cut it upstream (a tool output
// at a byte limit), the invalid bytes become the replacement character, so the dossier, the
// panel and the notices read it whole.
func (s *Store) EventID(id, kind, message string) (int64, error) {
	res, err := s.DB.Exec("INSERT INTO events(demand_id,kind,message,created) VALUES(?,?,?,?)", id, kind, strings.ToValidUTF8(message, "�"), core.Now())
	s.changes.Add(1)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// MarkEvents records who ran an action and by which way (core.Event Actor and Via) in the events
// of the given kinds that the action wrote for the demand after the event after.
func (s *Store) MarkEvents(id string, after int64, kinds []string, actor, via string) error {
	if len(kinds) == 0 {
		return nil
	}
	args := []any{actor, via, id, after}
	marks := make([]string, len(kinds))
	for i, k := range kinds {
		marks[i] = "?"
		args = append(args, k)
	}
	_, err := s.DB.Exec("UPDATE events SET actor=?,via=? WHERE demand_id=? AND id>? AND kind IN ("+strings.Join(marks, ",")+")", args...)
	s.changes.Add(1)
	return err
}

// LastEventID is the id of the latest event of the demand (0 without one); with kinds, of the
// latest one of those kinds.
func (s *Store) LastEventID(id string, kinds ...string) (int64, error) {
	q, args := "SELECT COALESCE(MAX(id),0) FROM events WHERE demand_id=?", []any{id}
	if len(kinds) > 0 {
		marks := make([]string, len(kinds))
		for i, k := range kinds {
			marks[i] = "?"
			args = append(args, k)
		}
		q += " AND kind IN (" + strings.Join(marks, ",") + ")"
	}
	var n int64
	err := s.DB.QueryRow(q, args...).Scan(&n)
	return n, err
}

// LastEvents returns the latest n events of the demand, oldest first.
func (s *Store) LastEvents(id string, n int) ([]core.Event, error) {
	rows, err := s.DB.Query("SELECT id,demand_id,kind,message,created,actor,via FROM (SELECT * FROM events WHERE demand_id=? ORDER BY id DESC LIMIT ?) ORDER BY id", id, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.Event{}
	for rows.Next() {
		var e core.Event
		if err = rows.Scan(&e.ID, &e.DemandID, &e.Kind, &e.Message, &e.CreatedAt, &e.Actor, &e.Via); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// EventsOfKinds returns every event of the given kinds, of any demand, oldest first, without its
// message: the flow metrics (engine.Flow) read only when and of which kind each one was.
func (s *Store) EventsOfKinds(kinds ...string) ([]core.Event, error) {
	out := []core.Event{}
	if len(kinds) == 0 {
		return out, nil
	}
	marks, args := make([]string, len(kinds)), make([]any, len(kinds))
	for i, k := range kinds {
		marks[i], args[i] = "?", k
	}
	rows, err := s.DB.Query("SELECT id,demand_id,kind,created FROM events WHERE kind IN ("+strings.Join(marks, ",")+") ORDER BY id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e core.Event
		if err = rows.Scan(&e.ID, &e.DemandID, &e.Kind, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
func (s *Store) Events(id string, after int64) ([]core.Event, error) {
	rows, err := s.DB.Query("SELECT id,demand_id,kind,message,created,actor,via FROM events WHERE demand_id=? AND id>? ORDER BY id LIMIT 1000", id, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.Event{}
	for rows.Next() {
		var e core.Event
		if err = rows.Scan(&e.ID, &e.DemandID, &e.Kind, &e.Message, &e.CreatedAt, &e.Actor, &e.Via); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

var ErrIdempotency = errors.New("Idempotency-Key já utilizada com outro conteúdo")

// IdempotentDemand returns the demand an Idempotency-Key already created; empty when none.
func (s *Store) IdempotentDemand(key string) (string, error) {
	var id string
	err := s.DB.QueryRow("SELECT demand_id FROM idempotency WHERE key=?", key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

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
	err = tx.Commit()
	s.changes.Add(1)
	return d, false, err
}

// CreateLinked creates a linked demand and saves its demand of origin, which records the link, in
// one transaction: neither exists without the other.
func (s *Store) CreateLinked(linked, origin core.Demand) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES('demand',?,?,?)", linked.ID, core.JSON(linked), linked.CreatedAt); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE documents SET body=? WHERE kind='demand' AND id=?", core.JSON(origin), origin.ID); err != nil {
		return err
	}
	err = tx.Commit()
	s.changes.Add(1)
	return err
}

// Runs are the runs of one demand, in the order of List. The query reads only the documents of
// that demand (index run_demand): the page of a demand asks for them every second while a stage
// runs, and decoding every run of the installation each time kept the only connection busy.
func (s *Store) Runs(id string) ([]core.Run, error) {
	return s.runsWhere("json_extract(body,'$.demand_id')=?", id)
}

// RunsWithStatus are the runs in one status (index run_status), in the order of List.
func (s *Store) RunsWithStatus(status string) ([]core.Run, error) {
	return s.runsWhere("json_extract(body,'$.status')=?", status)
}

// runsWhere reads the runs a condition on the document selects. kind='run' is written in the
// query, not bound: SQLite only uses a partial index when it can see that its condition holds.
func (s *Store) runsWhere(where string, arg any) ([]core.Run, error) {
	rows, err := s.DB.Query("SELECT body FROM documents WHERE kind='run' AND "+where+" ORDER BY created DESC,id", arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.Run{}
	for rows.Next() {
		var b string
		var r core.Run
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RunsShared is List of the runs for whoever only reads them (the board, every few seconds for
// each open panel). While no run was written it reads nothing but a number: the triggers of
// Open count in generations every insert, update and delete of a run, whatever wrote it, so no
// way of writing a run can leave an old one here. When the number moved, a run whose stored text
// is the one already decoded is not decoded again. The runs are shared between the calls: the
// caller may reorder the list it gets, but must not change a run, nor what one points to.
func (s *Store) RunsShared() ([]core.Run, error) {
	// The generation first: a run written between the two readings leaves the list newer than the
	// number kept with it, and the next call only reads again.
	var gen int64
	if err := s.DB.QueryRow("SELECT n FROM generations WHERE kind='run'").Scan(&gen); err != nil {
		return nil, err
	}
	s.runMu.Lock()
	if s.runList != nil && s.runGen == gen {
		out := append([]core.Run{}, s.runList...)
		s.runMu.Unlock()
		return out, nil
	}
	s.runMu.Unlock()
	rows, err := s.DB.Query("SELECT id,body FROM documents WHERE kind='run' ORDER BY created DESC,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	s.runMu.Lock()
	defer s.runMu.Unlock()
	next := make(map[string]sharedRun, len(s.runCache))
	out := []core.Run{}
	for rows.Next() {
		var id string
		var b sql.RawBytes
		if err = rows.Scan(&id, &b); err != nil {
			return nil, err
		}
		c, ok := s.runCache[id]
		if !ok || c.body != string(b) {
			c = sharedRun{body: string(b)}
			if err = json.Unmarshal(b, &c.run); err != nil {
				return nil, err
			}
		}
		next[id] = c
		out = append(out, c.run)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	s.runCache, s.runList, s.runGen = next, append([]core.Run{}, out...), gen
	return out, nil
}
