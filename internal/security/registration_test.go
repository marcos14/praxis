package security

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func TestRegistrationAndSecretsCommitTogether(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := NewVault(s, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	old := core.Product{ID: "example", TestEnvID: "a-env", SharedResources: []core.SharedResource{{Name: "old-base", Capacity: 1}}}
	if err = v.PutDocumentSecrets("product", old.ID, old, map[string]string{"a-env": "old-environment-value"}); err != nil {
		t.Fatal(err)
	}
	next := old
	next.CredentialID = "b-git"
	next.SharedResources = []core.SharedResource{{Name: "new-base", Capacity: 1}}
	values := map[string]string{"a-env": "new-environment-value", "b-git": "new-git-credential"}
	assertOld := func(t *testing.T, changes uint64) {
		t.Helper()
		var got core.Product
		if err := s.Get("product", old.ID, &got); err != nil || core.JSON(got) != core.JSON(old) {
			t.Fatal("registration changed after failed publication", err)
		}
		if got, err := v.Get("a-env"); err != nil || got != "old-environment-value" {
			t.Fatal("environment changed after failed publication", err)
		}
		if _, err := v.Get("b-git"); err == nil {
			t.Fatal("new secret survived rollback")
		}
		if s.Changes() != changes {
			t.Fatal("failed publication announced a committed change")
		}
	}
	for _, tc := range []struct{ name, trigger string }{
		{"document", "CREATE TRIGGER reject_registration BEFORE UPDATE ON documents WHEN NEW.kind='product' BEGIN SELECT RAISE(ABORT,'forced registration failure'); END"},
		{"later_secret", "CREATE TRIGGER reject_registration BEFORE INSERT ON secrets WHEN NEW.id='b-git' BEGIN SELECT RAISE(ABORT,'forced secret failure'); END"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := s.DB.Exec(tc.trigger); err != nil {
				t.Fatal(err)
			}
			changes := s.Changes()
			if err := v.PutDocumentSecrets("product", next.ID, next, values); err == nil {
				t.Fatal("fault was not propagated")
			}
			assertOld(t, changes)
			if _, err := s.DB.Exec("DROP TRIGGER reject_registration"); err != nil {
				t.Fatal(err)
			}
		})
	}
	changes := s.Changes()
	if err := v.PutDocumentSecrets("product", next.ID, next, map[string]string{"": "invalid"}); err == nil {
		t.Fatal("empty secret reference accepted")
	}
	assertOld(t, changes)
	if err := v.PutDocumentSecrets("product", next.ID, make(chan int), values); err == nil {
		t.Fatal("unserializable registration accepted")
	}
	assertOld(t, changes)
	if err := v.PutDocumentSecrets("product", next.ID, next, values); err != nil {
		t.Fatal(err)
	}
	var got core.Product
	if err := s.Get("product", next.ID, &got); err != nil || core.JSON(got) != core.JSON(next) || s.Changes() != changes+1 {
		t.Fatal("registration not committed with secrets", err)
	}
	for id, value := range values {
		if got, err := v.Get(id); err != nil || got != value {
			t.Fatal("secret not committed", err)
		}
		var cipher []byte
		if err := s.DB.QueryRow("SELECT cipher FROM secrets WHERE id=?", id).Scan(&cipher); err != nil || bytes.Contains(cipher, []byte(value)) {
			t.Fatal("secret not encrypted at rest", err)
		}
	}
}
