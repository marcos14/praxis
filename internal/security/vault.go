package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Vault struct {
	s    *store.Store
	aead cipher.AEAD
}

func NewVault(s *store.Store, dir, encoded string) (*Vault, error) {
	var key []byte
	var err error
	if encoded != "" {
		key, err = base64.StdEncoding.DecodeString(encoded)
	} else {
		p := filepath.Join(dir, "master.key")
		key, err = os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			var n int
			s.DB.QueryRow("SELECT count(*) FROM secrets").Scan(&n)
			if n > 0 {
				return nil, errors.New("chave mestra ausente; restaure master.key do backup")
			}
			key = make([]byte, 32)
			if _, err = rand.Read(key); err == nil {
				err = os.WriteFile(p, key, 0600)
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("chave mestra deve ter 32 bytes")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCM(b)
	return &Vault{s, a}, err
}
func (v *Vault) Put(id, value string) (string, error) {
	if id == "" {
		id = core.ID()
	}
	sealed, err := v.seal(id, value)
	if err != nil {
		return "", err
	}
	_, err = v.s.DB.Exec("INSERT INTO secrets(id,cipher) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET cipher=excluded.cipher", id, sealed)
	return id, err
}

func (v *Vault) seal(id, value string) ([]byte, error) {
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return v.aead.Seal(nonce, nonce, []byte(value), []byte(id)), nil
}

// PutDocumentSecrets publishes a registration and its secret changes together.
// The caller assigns references before building doc; a failed commit leaves both
// the old registration and old secret values intact. Plaintext stays in memory.
func (v *Vault) PutDocumentSecrets(kind, id string, doc any, values map[string]string) error {
	sealed := make(map[string][]byte, len(values))
	for key, value := range values {
		if key == "" {
			return errors.New("referência de segredo ausente")
		}
		b, err := v.seal(key, value)
		if err != nil {
			return err
		}
		sealed[key] = b
	}
	return v.s.PutWithSecrets(kind, id, doc, sealed)
}
func (v *Vault) Get(id string) (string, error) {
	if id == "" {
		return "", nil
	}
	var sealed []byte
	if err := v.s.DB.QueryRow("SELECT cipher FROM secrets WHERE id=?", id).Scan(&sealed); err != nil {
		return "", err
	}
	n := v.aead.NonceSize()
	if len(sealed) < n {
		return "", errors.New("credencial corrompida")
	}
	b, err := v.aead.Open(nil, sealed[:n], sealed[n:], []byte(id))
	return string(b), err
}

// Delete removes a secret; an empty or unknown ID is not an error.
func (v *Vault) Delete(id string) error {
	_, err := v.s.DB.Exec("DELETE FROM secrets WHERE id=?", id)
	return err
}
func Hash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func Token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "praxis_" + base64.RawURLEncoding.EncodeToString(b)
}

// Keys issued before the project was renamed start with oh_ and stay valid, so they are
// still masked.
var secretPattern = regexp.MustCompile(`(?i)(?:sk-ant-[a-z0-9_-]+|sk-[a-z0-9_-]{16,}|(?:praxis|oh)_[a-z0-9_-]{20,}|(?:authorization|access_token|refresh_token|api_key|oauth_token)\s*["']?\s*[:=]\s*["']?[^"'\s,}]+)`)

func Redact(text string, secrets ...string) string {
	return secretPattern.ReplaceAllString(RedactValues(text, secrets...), "[REDACTED]")
}

// RedactValues masks only the exact values given, with the same floor as Redact (more than 4
// characters), and not the generic patterns of keys: for a text that holds content a provider
// verifies, where a chance match of a pattern would destroy it (the conversation a harness keeps,
// decision 89).
func RedactValues(text string, secrets ...string) string {
	for _, s := range secrets {
		if len(s) > 4 {
			text = strings.ReplaceAll(text, s, "[REDACTED]")
		}
	}
	return text
}

func CredentialValues(value string) []string {
	values := []string{value}
	var data any
	if json.Unmarshal([]byte(value), &data) == nil {
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case string:
				if len(x) > 12 {
					values = append(values, x)
				}
			case map[string]any:
				for _, v := range x {
					walk(v)
				}
			case []any:
				for _, v := range x {
					walk(v)
				}
			}
		}
		walk(data)
	}
	return values
}
