package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

// migrateSlugs gives every product registered before the slug existed (decision 31) a slug
// generated from its name, unique in the installation, oldest product first. Only the slug is
// added: the rest of the document is written back as it was, unknown fields included.
func migrateSlugs(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT id,body FROM documents WHERE kind='product' ORDER BY created,id")
	if err != nil {
		return err
	}
	type doc struct {
		id   string
		body map[string]any
	}
	var missing []doc
	taken := map[string]bool{}
	for rows.Next() {
		var id, raw string
		if err = rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		var body map[string]any
		if err = json.Unmarshal([]byte(raw), &body); err != nil {
			rows.Close()
			return err
		}
		if slug, _ := body["slug"].(string); slug != "" {
			taken[slug] = true
			continue
		}
		missing = append(missing, doc{id, body})
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if len(missing) == 0 {
		return nil
	}
	for _, d := range missing {
		name, _ := d.body["name"].(string)
		slug := core.UniqueSlug(name, taken)
		taken[slug] = true
		d.body["slug"] = slug
		b, err := json.Marshal(d.body)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE documents SET body=? WHERE kind='product' AND id=?", string(b), d.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// titleCard is the card number a demand created by hand before the import of cards carried at the
// start of its title ("[Azure #1674] ...").
var titleCard = regexp.MustCompile(`^\s*\[Azure\s*#(\d{1,9})\]`)

// migrateRefs gives the demands imported from a board card before the ref existed (decision 33),
// and the ones whose title starts with "[Azure #N]", the card number as ref, and the branch name that comes with it (core.BranchName), when nothing
// was published yet: not finished, not at the publication (the push may have happened there) and
// without a PR. A ref another demand of the product already uses (not cancelled) is left out.
// Only ref and branch change; the rest of the document is written back as it was, and an event
// says what changed.
func migrateRefs(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT id,body FROM documents WHERE kind='demand' ORDER BY created,id")
	if err != nil {
		return err
	}
	type doc struct {
		body   map[string]any
		demand core.Demand
	}
	var docs []doc
	for rows.Next() {
		var id, raw string
		var x doc
		if err = rows.Scan(&id, &raw); err == nil {
			if err = json.Unmarshal([]byte(raw), &x.body); err == nil {
				err = json.Unmarshal([]byte(raw), &x.demand)
			}
		}
		if err != nil {
			rows.Close()
			return err
		}
		docs = append(docs, x)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	used := map[string]bool{} // product + ref, of the demands that are not cancelled
	key := func(d core.Demand) string { return d.ProductID + "\x00" + strings.ToLower(d.Ref) }
	for _, x := range docs {
		if x.demand.Ref != "" && x.demand.Status != "cancelled" {
			used[key(x.demand)] = true
		}
	}
	for _, x := range docs {
		d := x.demand
		if d.Ref != "" || core.Finished(d) || d.Stage == core.Publish || d.PRURL != "" {
			continue
		}
		if d.External != nil && d.External.ID > 0 {
			d.Ref = strconv.Itoa(d.External.ID)
		} else if m := titleCard.FindStringSubmatch(d.Title); m != nil {
			d.Ref = strings.TrimLeft(m[1], "0")
		}
		if d.Ref == "" {
			continue
		}
		if used[key(d)] {
			continue
		}
		used[key(d)] = true
		d.NameBranch()
		x.body["ref"], x.body["branch"] = d.Ref, d.Branch
		b, err := json.Marshal(x.body)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE documents SET body=? WHERE kind='demand' AND id=?", string(b), d.ID); err != nil {
			return err
		}
		message := fmt.Sprintf("ID %s preenchido pelo número do card (decisão 33): a branch publicada passa a ser %s.", d.Ref, d.Branch)
		if _, err = tx.Exec("INSERT INTO events(demand_id,kind,message,created) VALUES(?,?,?,?)", d.ID, "ref", message, core.Now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// migrateEventActor adds to the events who ran an action of the catalog and by which way
// (core.Event Actor and Via, decision 41). Older events keep both empty. Idempotent: the
// columns are added only when missing.
func migrateEventActor(db *sql.DB) error {
	rows, err := db.Query("PRAGMA table_info(events)")
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for rows.Next() {
		var (
			cid          int
			name, typ    string
			notNull, pk  int
			defaultValue sql.NullString
		)
		if err = rows.Scan(&cid, &name, &typ, &notNull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		have[name] = true
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, column := range []string{"actor", "via"} {
		if !have[column] {
			if _, err = db.Exec("ALTER TABLE events ADD COLUMN " + column + " TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
	}
	return nil
}

// migrateChatPermission gives the permission of the chat (core.PermChat) once to the factory roles
// that conduct and decide demands (manager, requester), in an installation that had them before
// the permission existed. A marker document records that it ran: a person who later takes the
// permission away from one of them is not overruled by the next start.
func migrateChatPermission(db *sql.DB) error {
	const kind, id = "migration", "chat_permission"
	var n int
	if err := db.QueryRow("SELECT count(*) FROM documents WHERE kind=? AND id=?", kind, id).Scan(&n); err != nil || n > 0 {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, role := range []string{"manager", "requester"} {
		var raw string
		err := tx.QueryRow("SELECT permissions FROM roles WHERE id=?", role).Scan(&raw)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		var perms []string
		json.Unmarshal([]byte(raw), &perms)
		if core.Contains(perms, core.PermChat) {
			continue
		}
		perms = core.KnownPermissions(append(perms, core.PermChat))
		if _, err = tx.Exec("UPDATE roles SET permissions=? WHERE id=?", core.JSON(perms), role); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES(?,?,?,?)", kind, id, `{"done":true}`, core.Now()); err != nil {
		return err
	}
	return tx.Commit()
}
