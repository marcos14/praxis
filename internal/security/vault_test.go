package security

import (
	"bytes"
	"github.com/marcos14/praxis/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVaultAndMissingKey(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := NewVault(s, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	id, err := v.Put("", "super-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	value, err := v.Get(id)
	if err != nil || value != "super-secret-value" {
		t.Fatal(err, value)
	}
	var encrypted []byte
	s.DB.QueryRow("SELECT cipher FROM secrets WHERE id=?", id).Scan(&encrypted)
	if bytes.Contains(encrypted, []byte(value)) {
		t.Fatal("plaintext secret")
	}
	if _, err = v.Put(id, "rotated-value"); err != nil {
		t.Fatal(err)
	}
	value, _ = v.Get(id)
	if value != "rotated-value" {
		t.Fatal("rotation failed")
	}
	os.Remove(filepath.Join(dir, "master.key"))
	if _, err = NewVault(s, dir, ""); err == nil {
		t.Fatal("silently regenerated key")
	}
}
func TestControllerLock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "lock")
	unlock, err := Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := Lock(p); err == nil {
		other()
		unlock()
		t.Fatal("second controller acquired lock")
	}
	unlock()
	again, err := Lock(p)
	if err != nil {
		t.Fatal(err)
	}
	again()
}

func TestRedactMasksAccessKeysOfBothPrefixes(t *testing.T) {
	now, old := Token(), "oh_"+strings.Repeat("a1B-", 8)
	if !strings.HasPrefix(now, "praxis_") {
		t.Fatalf("prefixo da chave: %s", now[:8])
	}
	got := Redact("chave nova " + now + " e chave antiga " + old + " no mesmo log")
	if strings.Contains(got, now) || strings.Contains(got, old) || !strings.Contains(got, "no mesmo log") {
		t.Fatalf("chave à mostra: %s", got)
	}
}
