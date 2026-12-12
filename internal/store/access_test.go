package store

import (
	"database/sql"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// The schema of store.Open before users and roles existed (commit 3be2ab0).
const oldSchema = `PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;
CREATE TABLE IF NOT EXISTS documents(kind TEXT NOT NULL,id TEXT NOT NULL,body TEXT NOT NULL,created TEXT NOT NULL,PRIMARY KEY(kind,id));
CREATE TABLE IF NOT EXISTS secrets(id TEXT PRIMARY KEY,cipher BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY AUTOINCREMENT,demand_id TEXT NOT NULL,kind TEXT NOT NULL,message TEXT NOT NULL,created TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_demand ON events(demand_id,id);
CREATE TABLE IF NOT EXISTS tokens(id TEXT PRIMARY KEY,name TEXT NOT NULL,hash TEXT NOT NULL UNIQUE,role TEXT NOT NULL,created TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(hash TEXT PRIMARY KEY,token_id TEXT NOT NULL,expires TEXT NOT NULL,FOREIGN KEY(token_id) REFERENCES tokens(id) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS idempotency(key TEXT PRIMARY KEY,request_hash TEXT NOT NULL,demand_id TEXT NOT NULL);
PRAGMA user_version=1;`

func TestDatabaseFromBeforeRolesOpensWithTheKeysValid(t *testing.T) {
	file := filepath.Join(t.TempDir(), "praxis.db")
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "requester", "viewer"} {
		if _, err = db.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", role, "Chave "+role, "hash-"+role, role, core.Now()); err != nil {
			t.Fatal(err)
		}
	}
	db.Exec("INSERT INTO sessions(hash,token_id,expires) VALUES('session-requester','requester',?)", time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	db.Close()

	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	roles, err := s.Roles()
	if err != nil || len(roles) != 4 {
		t.Fatal(roles, err)
	}
	want := map[string][]string{
		"admin":     core.AllPermissions(),
		"requester": {core.PermDemandsCreate, core.PermDemandsOperate, core.PermDemandsDecide, core.PermScreen, core.PermChat},
		"viewer":    {},
	}
	names := map[string]string{"admin": "Administrador", "requester": "Solicitante", "viewer": "Leitor"}
	for role, perms := range want {
		a, err := s.KeyActor("hash-" + role)
		if err != nil || a.Kind != "key" || a.Role != role || a.RoleName != names[role] || !slices.Equal(a.Permissions, perms) {
			t.Fatal(role, a, err)
		}
	}
	if a, err := s.SessionActor("session-requester"); err != nil || a.ID != "requester" || !a.Can(core.PermDemandsCreate) || a.Can(core.PermProducts) {
		t.Fatal("old session", a, err)
	}
	for _, r := range roles {
		if r.Keys != 1 && r.ID != "manager" || r.Locked != (r.ID == "admin") {
			t.Fatal(r)
		}
	}
	// Seeded once: a factory role removed later stays removed; admin always comes back.
	s.DB.Exec("DELETE FROM roles WHERE id IN ('viewer','admin')")
	s.Close()
	if s, err = Open(file); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.Role("viewer"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("viewer seeded again", err)
	}
	if r, err := s.Role("admin"); err != nil || !r.Locked || len(r.Permissions) != len(core.Permissions) {
		t.Fatal("admin not guaranteed", r, err)
	}
	// A key whose role no longer exists keeps working, with no permission beyond reading.
	if a, err := s.KeyActor("hash-viewer"); err != nil || len(a.Permissions) != 0 || a.Permissions == nil || a.RoleName != "" {
		t.Fatal(a, err)
	}
}

func TestGuardKeepsSomeoneAbleToManageUsers(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES('k1','Chave','h1','admin',?)", core.Now())
	s.DB.Exec("INSERT INTO roles(id,name,permissions,created) VALUES('r1','Usuários','[\"users.manage\"]',?)", core.Now())
	s.DB.Exec("INSERT INTO users(id,name,email,password,role_id,enabled,created) VALUES('u1','Ana','ana@x','x','r1',0,?)", core.Now())
	del := func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM tokens WHERE id='k1'"); return err }
	// The disabled user does not count.
	if err := s.Guard(del); !errors.Is(err, ErrLockout) {
		t.Fatal("last manager removed", err)
	}
	var n int
	if s.DB.QueryRow("SELECT count(*) FROM tokens").Scan(&n); n != 1 {
		t.Fatal("change not rolled back")
	}
	// An enabled user whose custom role grants users.manage does.
	s.DB.Exec("UPDATE users SET enabled=1 WHERE id='u1'")
	if err := s.Guard(del); err != nil {
		t.Fatal(err)
	}
	if err := s.Guard(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE roles SET permissions='[\"products.manage\"]' WHERE id='r1'")
		return err
	}); !errors.Is(err, ErrLockout) {
		t.Fatal("role edit left nobody", err)
	}
}
