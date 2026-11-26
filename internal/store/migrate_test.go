package store

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"path/filepath"
	"testing"
)

// Products registered before the slug existed get one from the name when the database opens:
// unique, oldest first, without touching the rest of the document; a slug already there stays.
func TestOpenGivesOldProductsASlug(t *testing.T) {
	file := filepath.Join(t.TempDir(), "praxis.db")
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range [][3]string{
		{"a", `{"id":"a","name":"ERP Desktop","repo_url":"https://example.com/a.git","campo_futuro":{"x":1}}`, "2026-01-01T00:00:00Z"},
		{"b", `{"id":"b","name":"ERP  desktop!","repo_url":"https://example.com/b.git"}`, "2026-01-02T00:00:00Z"},
		{"c", `{"id":"c","name":"Chat","slug":"erp-desktop-2","repo_url":"https://example.com/c.git"}`, "2026-01-03T00:00:00Z"},
		{"d", `{"id":"d","name":"Integração Ações","repo_url":"https://example.com/d.git"}`, "2026-01-04T00:00:00Z"},
	} {
		if _, err := s.DB.Exec("INSERT INTO documents(kind,id,body,created) VALUES('product',?,?,?)", row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if s, err = Open(file); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	want := map[string]string{"a": "erp-desktop", "b": "erp-desktop-3", "c": "erp-desktop-2", "d": "integracao-acoes"}
	for id, slug := range want {
		var p core.Product
		if err := s.Get("product", id, &p); err != nil || p.Slug != slug || p.RepoURL == "" {
			t.Fatalf("%s: %+v %v", id, p, err)
		}
	}
	var raw string
	s.DB.QueryRow("SELECT body FROM documents WHERE kind='product' AND id='a'").Scan(&raw)
	var body map[string]any
	json.Unmarshal([]byte(raw), &body)
	if extra, _ := body["campo_futuro"].(map[string]any); extra["x"] != float64(1) {
		t.Fatal("unknown field lost:", raw)
	}
}
