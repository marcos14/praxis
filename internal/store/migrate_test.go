package store

import (
	"encoding/json"
	"github.com/marcos14/praxis/internal/core"
	"path/filepath"
	"strconv"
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

// Demands imported from a card before the ref existed get the card number as ref and the branch
// that comes with it, unless something may have been published or another demand of the product
// uses the number; the rest of the document stays, and an event says what changed.
func TestOpenGivesImportedDemandsTheCardRef(t *testing.T) {
	file := filepath.Join(t.TempDir(), "praxis.db")
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	card := func(id int) string {
		return `"external":{"provider":"azure","base":"https://dev.azure.com/org","id":` + strconv.Itoa(id) + `}`
	}
	for _, row := range [][3]string{
		{"bug", `{"id":"bug","product_id":"p","kind":"bug","status":"failed","stage":"review","branch":"codex/demand-bug","campo_futuro":1,` + card(1674) + `}`, "2026-01-01T00:00:00Z"},
		{"melhoria", `{"id":"melhoria","product_id":"p","kind":"improvement","status":"queued","stage":"analysis",` + card(1700) + `}`, "2026-01-02T00:00:00Z"},
		{"publicando", `{"id":"publicando","product_id":"p","kind":"bug","status":"failed","stage":"publish","branch":"codex/demand-publicando",` + card(1701) + `}`, "2026-01-03T00:00:00Z"},
		{"pr", `{"id":"pr","product_id":"p","kind":"bug","status":"pr_open","stage":"publish",` + card(1702) + `}`, "2026-01-04T00:00:00Z"},
		{"manual", `{"id":"manual","product_id":"p","kind":"bug","status":"queued","stage":"analysis","ref":"1703"}`, "2026-01-05T00:00:00Z"},
		{"repetido", `{"id":"repetido","product_id":"p","kind":"bug","status":"queued","stage":"analysis",` + card(1703) + `}`, "2026-01-06T00:00:00Z"},
		{"sem-card", `{"id":"sem-card","product_id":"p","kind":"bug","status":"queued","stage":"analysis","title":"Azure #5 no meio [Azure #6]"}`, "2026-01-07T00:00:00Z"},
		{"titulo", `{"id":"titulo","product_id":"q","kind":"bug","status":"failed","stage":"review","title":"[Azure #1674] P#3 - Impressão MDFe"}`, "2026-01-08T00:00:00Z"},
		{"titulo-repetido", `{"id":"titulo-repetido","product_id":"p","kind":"bug","status":"queued","stage":"analysis","title":"[Azure #1674] outra"}`, "2026-01-09T00:00:00Z"},
	} {
		if _, err := s.DB.Exec("INSERT INTO documents(kind,id,body,created) VALUES('demand',?,?,?)", row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	for range 2 { // a second start changes nothing more
		if s, err = Open(file); err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
	s, _ = Open(file)
	defer s.Close()
	want := map[string][2]string{"bug": {"1674", "hotfix/T_1674"}, "melhoria": {"1700", "T_1700"}, "publicando": {"", "codex/demand-publicando"}, "pr": {"", ""}, "manual": {"1703", ""}, "repetido": {"", ""}, "sem-card": {"", ""}, "titulo": {"1674", "hotfix/T_1674"}, "titulo-repetido": {"", ""}}
	for id, w := range want {
		var d core.Demand
		if err := s.Get("demand", id, &d); err != nil || d.Ref != w[0] || d.Branch != w[1] {
			t.Fatalf("%s: ref %q branch %q %v", id, d.Ref, d.Branch, err)
		}
	}
	var raw string
	s.DB.QueryRow("SELECT body FROM documents WHERE id='bug'").Scan(&raw)
	var body map[string]any
	if json.Unmarshal([]byte(raw), &body); body["campo_futuro"] == nil {
		t.Fatal("unknown field lost", raw)
	}
	var events int
	s.DB.QueryRow("SELECT count(*) FROM events WHERE kind='ref'").Scan(&events)
	if events != 3 {
		t.Fatal("events", events)
	}
}
