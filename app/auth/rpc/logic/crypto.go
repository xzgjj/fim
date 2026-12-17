package logic

import (
	"crypto/rand"
	"encoding/base64"

	"golang.org/x/crypto/bcrypt"
)

func bcryptHash(password string, cost int) ([]byte, error) {
	return bcrypt.GenerateFromPassword([]byte(password), cost)
}

func base64RawURL(buf []byte) string {
	return base64.RawURLEncoding.EncodeToString(buf)
}

// defaultRandReader keeps crypto/rand referenced even when tests inject a reader.
var _ = rand.Reader
