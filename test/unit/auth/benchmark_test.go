package auth_test

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"fim/pkg/jwtx"
)

// BenchmarkParseAccessToken tracks gateway JWT verification cost.
func BenchmarkParseAccessToken(b *testing.B) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		b.Fatal(err)
	}
	tok, err := jwtx.SignAccess(key, 1, "dev", 1, time.Hour)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := jwtx.ParseAccessWithKey(tok, &key.PublicKey); err != nil {
			b.Fatal(err)
		}
	}
}
