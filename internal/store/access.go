package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"strings"
	"time"
)

// Role is a named set of permissions given to users and access keys. The admin role always
// has every permission, whatever the table says.
type Role struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	Locked      bool     `json:"locked"` // admin only: cannot be edited or deleted
	Users       int      `json:"users"`
	Keys        int      `json:"keys"`
}

// Actor is the authenticated identity of a request: a user (session) or an access key (bearer
// or session). Permissions come from the database on every request.
type Actor struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`  // user or key
	Email       string   `json:"email"` // empty for keys
	Role        string   `json:"role"`
	RoleName    string   `json:"role_name"`
	Permissions []string `json:"permissions"`
	MustChange  bool     `json:"must_change"`
}

func (a Actor) Can(perm string) bool { return core.Contains(a.Permissions, perm) }

type User struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	RoleName   string `json:"role_name"`
	Enabled    bool   `json:"enabled"`
	MustChange bool   `json:"must_change"`
	Created    string `json:"created_at"`
	LastLogin  string `json:"last_login"`
	Password   string `json:"-"` // bcrypt hash, never leaves the store through JSON
}

type Token struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	RoleName string `json:"role_name"`
	Created  string `json:"created_at"`
}

// Factory roles. Only admin is guaranteed on every start; the others are seeded into an empty
// table and are ordinary roles afterwards. Their ids match the roles of the access keys issued
// before the roles table existed.
var factoryRoles = []Role{
	{ID: core.AdminRole, Name: "Administrador", Description: "Acesso total, inclusive usuários, papéis e chaves de acesso."},
	{ID: "manager", Name: "Gestor", Description: "Cadastra produtos e agentes e conduz as demandas.", Permissions: []string{core.PermProducts, core.PermAgents, core.PermDemandsCreate, core.PermDemandsOperate, core.PermDemandsDecide, core.PermScreen, core.PermChat}},
	{ID: "requester", Name: "Solicitante", Description: "Abre, conduz e decide demandas.", Permissions: []string{core.PermDemandsCreate, core.PermDemandsOperate, core.PermDemandsDecide, core.PermScreen, core.PermChat}},
	{ID: "viewer", Name: "Leitor", Description: "Acompanha demandas, quadro e time sem alterar nada."},
}

func seedRoles(db *sql.DB) error {
	var n int
	if err := db.QueryRow("SELECT count(*) FROM roles").Scan(&n); err != nil {
		return err
	}
	roles := factoryRoles[:1]
	if n == 0 {
		roles = factoryRoles
	}
	for _, r := range roles {
		perms := core.KnownPermissions(r.Permissions)
		if r.ID == core.AdminRole {
			perms = core.AllPermissions()
		}
		if _, err := db.Exec("INSERT OR IGNORE INTO roles(id,name,description,permissions,created) VALUES(?,?,?,?,?)", r.ID, r.Name, r.Description, core.JSON(perms), core.Now()); err != nil {
			return err
		}
	}
	return nil
}

func scanRole(scan func(...any) error, extra ...any) (Role, error) {
	var r Role
	var perms string
	err := scan(append([]any{&r.ID, &r.Name, &r.Description, &perms}, extra...)...)
	var list []string
	json.Unmarshal([]byte(perms), &list)
	r.Permissions = core.KnownPermissions(list)
	if r.ID == core.AdminRole {
		r.Permissions, r.Locked = core.AllPermissions(), true
	}
	return r, err
}
func (s *Store) Role(id string) (Role, error) {
	return scanRole(s.DB.QueryRow("SELECT id,name,description,permissions FROM roles WHERE id=?", id).Scan)
}

// Roles lists every role with how many users and access keys have it.
func (s *Store) Roles() ([]Role, error) {
	rows, err := s.DB.Query("SELECT id,name,description,permissions,(SELECT count(*) FROM users WHERE role_id=roles.id),(SELECT count(*) FROM tokens WHERE role=roles.id) FROM roles ORDER BY id<>?,rowid", core.AdminRole)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Role{}
	for rows.Next() {
		var users, keys int
		r, err := scanRole(rows.Scan, &users, &keys)
		if err != nil {
			return nil, err
		}
		r.Users, r.Keys = users, keys
		out = append(out, r)
	}
	return out, rows.Err()
}

// Permissions of a role id: every one for admin, none for a role that does not exist.
func (s *Store) Permissions(role string) []string {
	if role == core.AdminRole {
		return core.AllPermissions()
	}
	if r, err := s.Role(role); err == nil {
		return r.Permissions
	}
	return []string{}
}
func (s *Store) actor(a Actor) Actor {
	r, _ := s.Role(a.Role)
	a.RoleName, a.Permissions = r.Name, s.Permissions(a.Role)
	return a
}

// OwnerActor is the owner of a conversation of the chat as it is now (core.ChatDoc.Owner): an enabled
// user by its id, or the access key "key:<id>", with the permissions of its role read now. A user
// disabled or removed, or a key revoked, is sql.ErrNoRows.
func (s *Store) OwnerActor(owner string) (Actor, error) {
	return ownerActor(s.DB, owner)
}

// The same identity resolution is used inside a room transaction so membership
// and current account permissions are checked at the write's linearization point.
type actorReader interface{ QueryRow(string, ...any) *sql.Row }

func ownerActor(q actorReader, owner string) (Actor, error) {
	resolve := func(a Actor) (Actor, error) {
		r, err := scanRole(q.QueryRow("SELECT id,name,description,permissions FROM roles WHERE id=?", a.Role).Scan)
		if err != nil {
			return a, err
		}
		a.RoleName, a.Permissions = r.Name, r.Permissions
		return a, nil
	}
	if id, ok := strings.CutPrefix(owner, "key:"); ok {
		a := Actor{Kind: "key"}
		if err := q.QueryRow("SELECT id,name,role FROM tokens WHERE id=?", id).Scan(&a.ID, &a.Name, &a.Role); err != nil {
			return a, err
		}
		return resolve(a)
	}
	a := Actor{Kind: "user"}
	if err := q.QueryRow("SELECT id,name,email,role_id,must_change FROM users WHERE id=? AND enabled=1", owner).Scan(&a.ID, &a.Name, &a.Email, &a.Role, &a.MustChange); err != nil {
		return a, err
	}
	return resolve(a)
}

// KeyActor is the access key with this hash, sent as a bearer token.
func (s *Store) KeyActor(hash string) (Actor, error) {
	a := Actor{Kind: "key"}
	if err := s.DB.QueryRow("SELECT id,name,role FROM tokens WHERE hash=?", hash).Scan(&a.ID, &a.Name, &a.Role); err != nil {
		return a, err
	}
	return s.actor(a), nil
}

// SessionActor is the owner of a valid session cookie: an access key or an enabled user.
func (s *Store) SessionActor(hash string) (Actor, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	a := Actor{Kind: "key"}
	err := s.DB.QueryRow("SELECT t.id,t.name,t.role FROM sessions s JOIN tokens t ON s.token_id=t.id WHERE s.hash=? AND s.expires>?", hash, now).Scan(&a.ID, &a.Name, &a.Role)
	if errors.Is(err, sql.ErrNoRows) {
		a.Kind = "user"
		err = s.DB.QueryRow("SELECT u.id,u.name,u.email,u.role_id,u.must_change FROM user_sessions s JOIN users u ON s.user_id=u.id WHERE s.hash=? AND s.expires>? AND u.enabled=1", hash, now).Scan(&a.ID, &a.Name, &a.Email, &a.Role, &a.MustChange)
	}
	if err != nil {
		return a, err
	}
	return s.actor(a), nil
}

// UserActor is the identity of a user, as the login answers it.
func (s *Store) UserActor(u User) Actor {
	return s.actor(Actor{ID: u.ID, Name: u.Name, Kind: "user", Email: u.Email, Role: u.Role, MustChange: u.MustChange})
}

const userQuery = "SELECT u.id,u.name,u.email,u.role_id,coalesce(r.name,''),u.enabled,u.must_change,u.created,u.last_login,u.password FROM users u LEFT JOIN roles r ON r.id=u.role_id "

func scanUser(scan func(...any) error) (User, error) {
	var u User
	err := scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.RoleName, &u.Enabled, &u.MustChange, &u.Created, &u.LastLogin, &u.Password)
	return u, err
}
func (s *Store) User(id string) (User, error) {
	return scanUser(s.DB.QueryRow(userQuery+"WHERE u.id=?", id).Scan)
}
func (s *Store) UserByEmail(email string) (User, error) {
	return scanUser(s.DB.QueryRow(userQuery+"WHERE u.email=?", email).Scan)
}
func (s *Store) Users() ([]User, error) {
	rows, err := s.DB.Query(userQuery + "ORDER BY u.name,u.email")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// Tokens lists the access keys, newest first.
func (s *Store) Tokens() ([]Token, error) {
	rows, err := s.DB.Query("SELECT t.id,t.name,t.role,coalesce(r.name,''),t.created FROM tokens t LEFT JOIN roles r ON r.id=t.role ORDER BY t.created DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var t Token
		if err = rows.Scan(&t.ID, &t.Name, &t.Role, &t.RoleName, &t.Created); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ErrLockout refuses a change that would leave nobody able to manage users.
var ErrLockout = errors.New("a operação deixaria o sistema sem nenhum usuário ativo ou chave de acesso capaz de administrar usuários")

// grantsUsers is the SQL condition of a role column that grants users.manage.
func grantsUsers(column string) string {
	return "(" + column + "='" + core.AdminRole + "' OR EXISTS(SELECT 1 FROM roles r, json_each(r.permissions) j WHERE r.id=" + column + " AND j.value='" + core.PermUsers + "'))"
}

var managersQuery = "SELECT (SELECT count(*) FROM users WHERE enabled=1 AND " + grantsUsers("role_id") + ")+(SELECT count(*) FROM tokens WHERE " + grantsUsers("role") + ")"

// Guard runs a change of users, roles or keys in a transaction and refuses it when it leaves
// the system without an enabled user or a key that can manage users. Inside change, use only
// the transaction (the store has a single connection).
func (s *Store) Guard(change func(tx *sql.Tx) error) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var before, after int
	if err = tx.QueryRow(managersQuery).Scan(&before); err != nil {
		return err
	}
	if err = change(tx); err != nil {
		return err
	}
	if err = tx.QueryRow(managersQuery).Scan(&after); err != nil {
		return err
	}
	if before > 0 && after == 0 {
		return ErrLockout
	}
	return tx.Commit()
}
