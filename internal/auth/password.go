package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	passwordMin = 10
	passwordMax = 200
	passwordTag = "argon2id-19456-2-1"
)

// hashing keeps many sign-ins at once from filling the memory.
var hashing = make(chan struct{}, 2)

func derive(password string, salt []byte) []byte {
	hashing <- struct{}{}
	defer func() { <-hashing }()
	return argon2.IDKey([]byte(password), salt, 2, 19456, 1, 32)
}

func hashPassword(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	e := base64.RawStdEncoding
	return strings.Join([]string{passwordTag, e.EncodeToString(salt), e.EncodeToString(derive(password, salt))}, "$")
}

// checkPassword takes equally long when there is no password to compare with.
func checkPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != passwordTag {
		derive(password, make([]byte, 16))
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[1])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[2])
	return err1 == nil && err2 == nil && len(want) == 32 && subtle.ConstantTimeCompare(derive(password, salt), want) == 1
}
