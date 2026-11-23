package security

import (
	"errors"
	"golang.org/x/crypto/bcrypt"
	"sync"
	"unicode/utf8"
)

// PasswordCost is the bcrypt cost of new password hashes; tests lower it to bcrypt.MinCost.
var PasswordCost = 12

func ValidatePassword(p string) error {
	if utf8.RuneCountInString(p) < 10 || len(p) > 72 {
		return errors.New("a senha deve ter ao menos 10 caracteres e no máximo 72 bytes")
	}
	return nil
}
func HashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), PasswordCost)
	return string(b), err
}
func CheckPassword(hash, p string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil
}

var dummyOnce sync.Once
var dummyHash string

// CheckNoUser spends the time of a real comparison against a fixed hash, so a login for an
// e-mail that does not exist cannot be told apart by the response time.
func CheckNoUser(p string) {
	dummyOnce.Do(func() { dummyHash, _ = HashPassword("praxis-no-such-user-password") })
	CheckPassword(dummyHash, p)
}
