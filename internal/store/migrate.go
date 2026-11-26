package store

import (
	"database/sql"
	"encoding/json"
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
