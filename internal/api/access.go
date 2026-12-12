package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// mustChangeOpen are the only routes open to a user who must change the password.
var mustChangeOpen = map[string]bool{"GET /api/v1/me": true, "PUT /api/v1/me/password": true, "DELETE /api/v1/session": true}

// auth authenticates the request (bearer access key, or session cookie of a key or a user)
// and requires the permission perm: "" is anyone authenticated, "a|b" either one.
func (s *Server) auth(perm string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var a store.Actor
		var err error
		if value := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); value != "" {
			a, err = s.Store.KeyActor(security.Hash(value))
		} else if c, cerr := r.Cookie("praxis_session"); cerr == nil && c.Value != "" {
			a, err = s.Store.SessionActor(security.Hash(c.Value))
		} else {
			problem(w, 401, errors.New("autenticação necessária"))
			return
		}
		if err != nil {
			problem(w, 401, errors.New("acesso expirado ou inválido"))
			return
		}
		if a.MustChange && !mustChangeOpen[r.Method+" "+r.URL.Path] {
			problem(w, 403, errors.New("troque a senha para continuar"))
			return
		}
		if perm != "" && !slices.ContainsFunc(strings.Split(perm, "|"), a.Can) {
			problem(w, 403, errors.New("seu acesso não permite esta ação"))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authKey{}, a)))
	})
}

// login opens a session with an access key ({"token"}) or a user ({"email","password"}).
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	now := time.Now()
	s.loginMu.Lock()
	recent := []time.Time{}
	for _, t := range s.attempts[ip] {
		if now.Sub(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= 10 {
		s.loginMu.Unlock()
		problem(w, 429, errors.New("aguarde alguns minutos antes de tentar novamente"))
		return
	}
	s.attempts[ip] = append(recent, now)
	s.loginMu.Unlock()
	var in struct {
		Token    string `json:"token"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	var a store.Actor
	user := in.Email != "" || in.Password != ""
	if user {
		if in.Token != "" {
			problem(w, 400, errors.New("informe a chave de acesso ou e-mail e senha, não os dois"))
			return
		}
		// One answer for an unknown e-mail, a disabled user and a wrong password; an unknown
		// e-mail still spends the time of a comparison.
		u, err := s.Store.UserByEmail(normalEmail(in.Email))
		ok := false
		switch {
		case err == nil:
			ok = security.CheckPassword(u.Password, in.Password) && u.Enabled
		case errors.Is(err, sql.ErrNoRows):
			security.CheckNoUser(in.Password)
		default:
			problem(w, 500, err)
			return
		}
		if !ok {
			problem(w, 401, errors.New("e-mail ou senha inválidos"))
			return
		}
		a = s.Store.UserActor(u)
	} else {
		var err error
		if a, err = s.Store.KeyActor(security.Hash(in.Token)); err != nil {
			problem(w, 401, errors.New("chave de acesso inválida"))
			return
		}
	}
	s.loginMu.Lock()
	delete(s.attempts, ip)
	s.loginMu.Unlock()
	value := security.Token()
	expires := time.Now().Add(12 * time.Hour).UTC().Format(time.RFC3339)
	var err error
	if user {
		if _, err = s.Store.DB.Exec("INSERT INTO user_sessions(hash,user_id,expires) VALUES(?,?,?)", security.Hash(value), a.ID, expires); err == nil {
			_, err = s.Store.DB.Exec("UPDATE users SET last_login=? WHERE id=?", core.Now(), a.ID)
		}
	} else {
		_, err = s.Store.DB.Exec("INSERT INTO sessions(hash,token_id,expires) VALUES(?,?,?)", security.Hash(value), a.ID, expires)
	}
	if err != nil {
		problem(w, 500, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "praxis_session", Value: value, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(s.PublicURL, "https://"), SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	respond(w, 200, a)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("praxis_session"); err == nil {
		s.Store.DB.Exec("DELETE FROM sessions WHERE hash=?", security.Hash(c.Value))
		s.Store.DB.Exec("DELETE FROM user_sessions WHERE hash=?", security.Hash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: "praxis_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	respond(w, 200, map[string]bool{"ok": true})
}

// changePassword lets a user replace the own password; the other sessions of the user end.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	a := who(r)
	if a.Kind != "user" {
		problem(w, 400, errors.New("chave de acesso não tem senha"))
		return
	}
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decode(w, r, &in) {
		return
	}
	u, err := s.Store.User(a.ID)
	if err != nil {
		problem(w, 500, err)
		return
	}
	if !security.CheckPassword(u.Password, in.Current) {
		problem(w, 400, errors.New("senha atual incorreta"))
		return
	}
	if err = security.ValidatePassword(in.New); err == nil && in.New == in.Current {
		err = errors.New("a nova senha deve ser diferente da atual")
	}
	if err != nil {
		problem(w, 400, err)
		return
	}
	hash, err := security.HashPassword(in.New)
	if err != nil {
		problem(w, 500, err)
		return
	}
	current := ""
	if c, err := r.Cookie("praxis_session"); err == nil {
		current = security.Hash(c.Value)
	}
	err = s.Store.Guard(func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE users SET password=?,must_change=0 WHERE id=?", hash, a.ID); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM user_sessions WHERE user_id=? AND hash<>?", a.ID, current)
		return err
	})
	if !guarded(w, err) {
		return
	}
	s.Store.Event("", "password_changed", a.Name+" trocou a própria senha")
	a.MustChange = false
	respond(w, 200, a)
}

// conflict marks an error answered with 409.
type conflict struct{ error }

// guarded answers the error of a change of users, roles or keys; true when there was none.
func guarded(w http.ResponseWriter, err error) bool {
	var c conflict
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrLockout), errors.As(err, &c):
		problem(w, 409, err)
	default:
		problem(w, 500, err)
	}
	return false
}

var (
	errNotYours  = errors.New("você só pode alterar ou remover quem tem apenas permissões que o seu acesso também tem")
	errNotGrant  = errors.New("você só pode conceder permissões que o seu acesso também tem")
	errAdminRole = conflict{errors.New("o papel Administrador não pode ser alterado nem apagado")}
)

func normalEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func (s *Server) roles(w http.ResponseWriter, r *http.Request) {
	rs, err := s.Store.Roles()
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, map[string]any{"roles": rs, "permissions": core.Permissions})
}

// roleView is a role as GET /roles lists it.
func (s *Server) roleView(w http.ResponseWriter, status int, id string) {
	rs, err := s.Store.Roles()
	if err != nil {
		problem(w, 500, err)
		return
	}
	for _, x := range rs {
		if x.ID == id {
			respond(w, status, x)
			return
		}
	}
	problem(w, 404, errors.New("papel não encontrado"))
}
func (s *Server) saveRole(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	if !decode(w, r, &in) {
		return
	}
	me, id := who(r), r.PathValue("id")
	if id == core.AdminRole {
		problem(w, 409, errAdminRole)
		return
	}
	var old store.Role
	if id != "" {
		var err error
		if old, err = s.Store.Role(id); err != nil {
			problem(w, 404, errors.New("papel não encontrado"))
			return
		}
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if in.Name == "" || len(in.Name) > 80 || len(in.Description) > 500 {
		problem(w, 400, errors.New("informe o nome do papel (até 80 caracteres) e uma descrição de até 500 caracteres"))
		return
	}
	perms, err := core.NormalizePermissions(in.Permissions)
	if err != nil {
		problem(w, 400, err)
		return
	}
	if id != "" && !core.Subset(old.Permissions, me.Permissions) {
		problem(w, 403, errNotYours)
		return
	}
	if !core.Subset(perms, me.Permissions) {
		problem(w, 403, errNotGrant)
		return
	}
	status := 200
	err = s.Store.Guard(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM roles WHERE lower(name)=lower(?) AND id<>?", in.Name, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return conflict{errors.New("já existe um papel com este nome")}
		}
		if id == "" {
			id, status = core.ID(), 201
			_, err := tx.Exec("INSERT INTO roles(id,name,description,permissions,created) VALUES(?,?,?,?,?)", id, in.Name, in.Description, core.JSON(perms), core.Now())
			return err
		}
		_, err := tx.Exec("UPDATE roles SET name=?,description=?,permissions=? WHERE id=?", in.Name, in.Description, core.JSON(perms), id)
		return err
	})
	if !guarded(w, err) {
		return
	}
	s.Store.Event("", "role_saved", me.Name+" · "+in.Name+" ("+permissionList(perms)+")")
	s.roleView(w, status, id)
}
func permissionList(perms []string) string {
	if len(perms) == 0 {
		return "somente leitura"
	}
	return strings.Join(perms, ", ")
}
func (s *Server) deleteRole(w http.ResponseWriter, r *http.Request) {
	me, id := who(r), r.PathValue("id")
	if id == core.AdminRole {
		problem(w, 409, errAdminRole)
		return
	}
	role, err := s.Store.Role(id)
	if err != nil {
		problem(w, 404, errors.New("papel não encontrado"))
		return
	}
	if !core.Subset(role.Permissions, me.Permissions) {
		problem(w, 403, errNotYours)
		return
	}
	err = s.Store.Guard(func(tx *sql.Tx) error {
		var users, keys int
		if err := tx.QueryRow("SELECT (SELECT count(*) FROM users WHERE role_id=?),(SELECT count(*) FROM tokens WHERE role=?)", id, id).Scan(&users, &keys); err != nil {
			return err
		}
		if users+keys > 0 {
			return conflict{fmt.Errorf("o papel está em uso por %d usuário(s) e %d chave(s) de acesso", users, keys)}
		}
		_, err := tx.Exec("DELETE FROM roles WHERE id=?", id)
		return err
	})
	if !guarded(w, err) {
		return
	}
	s.Store.Event("", "role_deleted", me.Name+" · "+role.Name)
	respond(w, 200, map[string]bool{"ok": true})
}

func (s *Server) users(w http.ResponseWriter, r *http.Request) {
	us, err := s.Store.Users()
	if err != nil {
		problem(w, 500, err)
		return
	}
	// With how many devices each one receives the notifications (never which ones).
	type withDevices struct {
		store.User
		Devices int `json:"devices"`
	}
	counts := notify.CountDevices(s.Store)
	out := make([]withDevices, 0, len(us))
	for _, u := range us {
		out = append(out, withDevices{u, counts[u.ID]})
	}
	respond(w, 200, out)
}

// saveUser creates or changes a user. A password set here is temporary: the user must change
// it on the next access, and the sessions of the user end.
func (s *Server) saveUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Role     string `json:"role"`
		Enabled  *bool  `json:"enabled"` // absent: unchanged (enabled on creation)
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	me, id := who(r), r.PathValue("id")
	old := store.User{Enabled: true}
	if id != "" {
		var err error
		if old, err = s.Store.User(id); err != nil {
			problem(w, 404, errors.New("usuário não encontrado"))
			return
		}
	}
	in.Name, in.Email = strings.TrimSpace(in.Name), normalEmail(in.Email)
	if at := strings.Index(in.Email, "@"); in.Name == "" || len(in.Name) > 120 || at < 1 || at == len(in.Email)-1 || len(in.Email) > 254 || strings.ContainsAny(in.Email, " \t\r\n") {
		problem(w, 400, errors.New("informe o nome (até 120 caracteres) e um e-mail válido"))
		return
	}
	if in.Role == "" {
		in.Role = old.Role
	}
	role, err := s.Store.Role(in.Role)
	if err != nil {
		problem(w, 400, errors.New("papel não encontrado"))
		return
	}
	enabled := old.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if id == "" || in.Password != "" {
		if err = security.ValidatePassword(in.Password); err != nil {
			problem(w, 400, err)
			return
		}
	}
	if id != "" && !core.Subset(s.Store.Permissions(old.Role), me.Permissions) {
		problem(w, 403, errNotYours)
		return
	}
	if !core.Subset(role.Permissions, me.Permissions) {
		problem(w, 403, errNotGrant)
		return
	}
	if me.Kind == "user" && id == me.ID && (!enabled || in.Role != old.Role) {
		problem(w, 409, errors.New("você não pode desativar o próprio usuário nem trocar o próprio papel"))
		return
	}
	hash := ""
	if in.Password != "" {
		if hash, err = security.HashPassword(in.Password); err != nil {
			problem(w, 500, err)
			return
		}
	}
	status := 200
	err = s.Store.Guard(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM users WHERE email=? AND id<>?", in.Email, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return conflict{errors.New("já existe um usuário com este e-mail")}
		}
		if id == "" {
			id, status = core.ID(), 201
			_, err := tx.Exec("INSERT INTO users(id,name,email,password,role_id,enabled,must_change,created) VALUES(?,?,?,?,?,?,1,?)", id, in.Name, in.Email, hash, role.ID, enabled, core.Now())
			return err
		}
		if _, err := tx.Exec("UPDATE users SET name=?,email=?,role_id=?,enabled=? WHERE id=?", in.Name, in.Email, role.ID, enabled, id); err != nil {
			return err
		}
		if hash != "" {
			if _, err := tx.Exec("UPDATE users SET password=?,must_change=1 WHERE id=?", hash, id); err != nil {
				return err
			}
		}
		if hash != "" || !enabled {
			_, err := tx.Exec("DELETE FROM user_sessions WHERE user_id=?", id)
			return err
		}
		return nil
	})
	if !guarded(w, err) {
		return
	}
	detail := in.Email + ", " + role.Name
	if !enabled {
		detail += ", desativado"
	}
	if hash != "" {
		detail += ", senha provisória definida"
	}
	s.Store.Event("", "user_saved", me.Name+" · "+in.Name+" ("+detail+")")
	if !enabled {
		s.forgetUser(id, in.Name)
	}
	u, err := s.Store.User(id)
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, status, u)
}
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	me, id := who(r), r.PathValue("id")
	if me.Kind == "user" && id == me.ID {
		problem(w, 409, errors.New("você não pode apagar o próprio usuário"))
		return
	}
	u, err := s.Store.User(id)
	if err != nil {
		problem(w, 404, errors.New("usuário não encontrado"))
		return
	}
	if !core.Subset(s.Store.Permissions(u.Role), me.Permissions) {
		problem(w, 403, errNotYours)
		return
	}
	err = s.Store.Guard(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM user_sessions WHERE user_id=?", id); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM users WHERE id=?", id)
		return err
	})
	if !guarded(w, err) {
		return
	}
	s.Store.Event("", "user_deleted", me.Name+" · "+u.Name+" ("+u.Email+")")
	s.forgetUser(id, u.Name)
	respond(w, 200, map[string]bool{"ok": true})
}

func (s *Server) tokens(w http.ResponseWriter, r *http.Request) {
	ts, err := s.Store.Tokens()
	if err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, ts)
}
func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	role, err := s.Store.Role(in.Role)
	if in.Name == "" || err != nil {
		problem(w, 400, errors.New("nome e papel válidos são obrigatórios"))
		return
	}
	me := who(r)
	if !core.Subset(role.Permissions, me.Permissions) {
		problem(w, 403, errNotGrant)
		return
	}
	t := store.Token{ID: core.ID(), Name: in.Name, Role: role.ID, RoleName: role.Name, Created: core.Now()}
	value := security.Token()
	_, err = s.Store.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", t.ID, t.Name, security.Hash(value), t.Role, t.Created)
	if err != nil {
		problem(w, 500, err)
		return
	}
	s.Store.Event("", "token_created", me.Name+" · "+t.Name+" ("+role.Name+")")
	respond(w, 201, map[string]any{"token": value, "access": t})
}
func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) {
	me, id := who(r), r.PathValue("id")
	if id == me.ID {
		problem(w, 409, errors.New("não revogue o acesso que está usando"))
		return
	}
	var name, role string
	if err := s.Store.DB.QueryRow("SELECT name,role FROM tokens WHERE id=?", id).Scan(&name, &role); err != nil {
		problem(w, 404, errors.New("chave de acesso não encontrada"))
		return
	}
	if !core.Subset(s.Store.Permissions(role), me.Permissions) {
		problem(w, 403, errNotYours)
		return
	}
	err := s.Store.Guard(func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM tokens WHERE id=?", id)
		return err
	})
	if !guarded(w, err) {
		return
	}
	s.Store.Event("", "token_deleted", me.Name+" · "+name)
	respond(w, 200, map[string]bool{"ok": true})
}
