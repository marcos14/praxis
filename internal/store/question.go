package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// The questions of the stops, the bells of the products and the availability of the people
// (core/question.go) are documents like the others; these queries read them by a field of their
// body.

// documentsWhere reads the documents of kind whose fields equal the values (field, value pairs),
// ordered by the field order (empty: by id).
func documentsWhere[T any](s *Store, kind, order string, pairs ...string) ([]T, error) {
	q, args := "SELECT body FROM documents WHERE kind=?", []any{kind}
	for i := 0; i+1 < len(pairs); i += 2 {
		q += " AND json_extract(body,'$." + pairs[i] + "')=?"
		args = append(args, pairs[i+1])
	}
	if order != "" {
		q += " ORDER BY json_extract(body,'$." + order + "'), id"
	} else {
		q += " ORDER BY id"
	}
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var b string
		var v T
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Delete removes one document (nothing when there is none).
func (s *Store) Delete(kind, id string) error {
	_, err := s.DB.Exec("DELETE FROM documents WHERE kind=? AND id=?", kind, id)
	s.changes.Add(1)
	return err
}

// Questions returns the questions of one demand, oldest first; an empty demand reads all.
func (s *Store) Questions(demandID string) ([]core.QuestionDoc, error) {
	if demandID == "" {
		return documentsWhere[core.QuestionDoc](s, core.QuestionKind, "created_at")
	}
	return documentsWhere[core.QuestionDoc](s, core.QuestionKind, "created_at", "demand_id", demandID)
}

// OpenQuestions returns the questions still waiting for an answer, oldest first.
func (s *Store) OpenQuestions() ([]core.QuestionDoc, error) {
	return documentsWhere[core.QuestionDoc](s, core.QuestionKind, "created_at", "status", core.QuestionOpen)
}

// QuestionsSince returns the questions created at or after since (RFC 3339), oldest first.
func (s *Store) QuestionsSince(since string) ([]core.QuestionDoc, error) {
	rows, err := s.DB.Query("SELECT body FROM documents WHERE kind=? AND json_extract(body,'$.created_at')>=? ORDER BY json_extract(body,'$.created_at'), id", core.QuestionKind, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []core.QuestionDoc{}
	for rows.Next() {
		var b string
		var q core.QuestionDoc
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(b), &q); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// Subscriptions returns the bells of one product (productID) or of one person (userID).
func (s *Store) Subscriptions(productID, userID string) ([]core.Subscription, error) {
	pairs := []string{}
	if productID != "" {
		pairs = append(pairs, "product_id", productID)
	}
	if userID != "" {
		pairs = append(pairs, "user_id", userID)
	}
	return documentsWhere[core.Subscription](s, core.SubscriptionKind, "created_at", pairs...)
}

// Availability is the availability of a person; none saved: always available.
func (s *Store) Availability(userID string) core.Availability {
	var a core.Availability
	if err := s.Get(core.AvailabilityKind, userID, &a); err != nil {
		return core.Availability{UserID: userID}
	}
	return a
}

// Person is an enabled user as the ladder of the questions sees it: the name and the permissions
// of the role.
type Person struct {
	ID          string
	Name        string
	Permissions []string
}

// Can reports whether the person has the permission.
func (p Person) Can(perm string) bool { return core.Contains(p.Permissions, perm) }

// InProduct uses the same current responsibility check for question services and
// their transactional room admission. Access keys never acquire a person's role.
func (s *Store) InProduct(question core.QuestionDoc, userID string) bool {
	return inProduct(s.DB, question, userID)
}

func inProduct(q actorReader, question core.QuestionDoc, userID string) bool {
	if userID == "" {
		return false
	}
	get := func(kind, id string, v any) bool {
		var b []byte
		return q.QueryRow("SELECT body FROM documents WHERE kind=? AND id=?", kind, id).Scan(&b) == nil && json.Unmarshal(b, v) == nil
	}
	var p core.Product
	if get("product", question.ProductID, &p) && (p.Owner == userID || p.OwnerBackup == userID) {
		return true
	}
	var d core.Demand
	if get("demand", question.DemandID, &d) && d.Owner == userID {
		return true
	}
	var subscription core.Subscription
	if get(core.SubscriptionKind, core.SubscriptionID(userID, question.ProductID), &subscription) && subscription.Level == core.SubCoresponsible {
		a, err := ownerActor(q, userID)
		return err == nil && a.Kind == "user" && a.Can(core.PermCoresponsible)
	}
	return false
}

// People are the enabled users by id. A disabled or removed user is not in it, so leaves every
// list of the questions.
func (s *Store) People() (map[string]Person, error) {
	rows, err := s.DB.Query("SELECT id,name,role_id FROM users WHERE enabled=1 ORDER BY name,email")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type row struct{ id, name, role string }
	list := []row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name, &r.role); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	perms := map[string][]string{}
	out := map[string]Person{}
	for _, r := range list {
		if _, ok := perms[r.role]; !ok {
			perms[r.role] = s.Permissions(r.role)
		}
		out[r.id] = Person{ID: r.id, Name: r.name, Permissions: perms[r.role]}
	}
	return out, nil
}

// UserName is the name of a user, enabled or not ("" when there is none).
func (s *Store) UserName(id string) string {
	if id == "" {
		return ""
	}
	var name string
	if err := s.DB.QueryRow("SELECT name FROM users WHERE id=?", id).Scan(&name); err != nil {
		return ""
	}
	return name
}

// ForgetUser takes a user that was disabled or removed out of every list of the questions: the
// bells and the availability are deleted, the user stops being the owner of the demands and the
// backup of the products, and each product it owned keeps the name in OwnerGone until another
// owner is chosen. It returns the products whose owner it was: with OwnerGone set, left without
// one; otherwise the backup became the owner.
func (s *Store) ForgetUser(id, name string) ([]core.Product, error) {
	if id == "" {
		return nil, nil
	}
	if _, err := s.DB.Exec("DELETE FROM documents WHERE kind=? AND json_extract(body,'$.user_id')=?", core.SubscriptionKind, id); err != nil {
		return nil, err
	}
	if _, err := s.DB.Exec("DELETE FROM documents WHERE kind=? AND id=?", core.AvailabilityKind, id); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	gone := []core.Product{}
	products, err := List[core.Product](s, "product")
	if err != nil {
		return nil, err
	}
	for _, p := range products {
		changed := false
		if p.OwnerBackup == id {
			p.OwnerBackup, changed = "", true
		}
		if p.Owner == id {
			// The backup, when there is one, becomes the owner: the product keeps someone to
			// answer; without one the product goes back to "Sua vez" of whoever has the permission.
			p.Owner, p.OwnerBackup, changed = p.OwnerBackup, "", true
			if p.Owner == "" {
				p.OwnerGone = &core.OwnerGone{Name: strings.TrimSpace(name), At: core.Now()}
			}
			gone = append(gone, p)
		}
		if changed {
			if err := s.Put("product", p.ID, p); err != nil {
				return gone, err
			}
		}
	}
	demands, err := documentsWhere[core.Demand](s, "demand", "", "owner", id)
	if err != nil {
		return gone, err
	}
	for _, d := range demands {
		d.Owner = ""
		if err := s.Put("demand", d.ID, d); err != nil {
			return gone, err
		}
	}
	return gone, nil
}

// EventsOf returns the events of the kinds created at or after since (RFC 3339), newest first, at
// most limit: the news of a person (api/news.go).
func (s *Store) EventsOf(kinds []string, since string, limit int) ([]core.Event, error) {
	if len(kinds) == 0 {
		return []core.Event{}, nil
	}
	marks := make([]string, len(kinds))
	args := []any{}
	for i, k := range kinds {
		marks[i] = "?"
		args = append(args, k)
	}
	args = append(args, since, limit)
	rows, err := s.DB.Query("SELECT id,demand_id,kind,message,created,actor,via FROM events WHERE kind IN ("+strings.Join(marks, ",")+") AND created>=? ORDER BY id DESC LIMIT ?", args...)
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
