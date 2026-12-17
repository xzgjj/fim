package auth_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"github.com/golang-jwt/jwt/v5"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fim/pkg/errno"
	"fim/pkg/jwtx"
)

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return key
}

func TestSignAndParseAccessRoundTrip(t *testing.T) {
	key := testKey(t)
	token, err := jwtx.SignAccess(key, 1001, "dev-1", 9001, time.Minute)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	claims, err := jwtx.ParseAccessWithKey(token, &key.PublicKey)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if claims.UserID != 1001 || claims.DeviceID != "dev-1" || claims.SessionID != 9001 {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if claims.ExpiresAt == nil || claims.IssuedAt == nil {
		t.Fatal("expected iat/exp claims")
	}
}

func TestParseAccessRejectsInvalidTokens(t *testing.T) {
	key := testKey(t)
	otherKey := testKey(t)
	valid, err := jwtx.SignAccess(key, 1, "d", 1, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := jwtx.SignAccess(key, 1, "d", 1, -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	wrongKey, err := jwtx.SignAccess(otherKey, 1, "d", 1, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(valid, ".")
	tampered := parts[0] + "." + parts[1] + "." + strings.Repeat("A", len(parts[2]))

	cases := []struct {
		name  string
		token string
		pub   *rsa.PublicKey
	}{
		{"empty", "", &key.PublicKey},
		{"nil key", valid, nil},
		{"expired", expired, &key.PublicKey},
		{"wrong key", wrongKey, &key.PublicKey},
		{"tampered", tampered, &key.PublicKey},
		{"garbage", "not-a-jwt", &key.PublicKey},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := jwtx.ParseAccessWithKey(c.token, c.pub); errno.CodeOf(err) != errno.Unauthorized {
				t.Fatalf("code=%d want 20001 err=%v", errno.CodeOf(err), err)
			}
		})
	}
}

func TestSignAccessRejectsNilKey(t *testing.T) {
	if _, err := jwtx.SignAccess(nil, 1, "d", 1, time.Minute); err == nil {
		t.Fatal("nil private key should fail")
	}
}

func TestPEMKeyRoundTrip(t *testing.T) {
	key := testKey(t)
	dir := t.TempDir()
	privPath := filepath.Join(dir, "priv.pem")
	pubPath := filepath.Join(dir, "pub.pem")

	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(privPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pubPath, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	loadedPriv, err := jwtx.LoadPrivateKeyPEM(privPath)
	if err != nil {
		t.Fatalf("load private: %v", err)
	}
	loadedPub, err := jwtx.LoadPublicKeyPEM(pubPath)
	if err != nil {
		t.Fatalf("load public: %v", err)
	}
	token, err := jwtx.SignAccess(loadedPriv, 5, "dev", 6, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jwtx.ParseAccessWithKey(token, loadedPub); err != nil {
		t.Fatalf("parse with loaded pub: %v", err)
	}
	pkcs1Priv := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if _, err := jwtx.ParsePrivateKeyPEM(pkcs1Priv); err != nil {
		t.Fatalf("pkcs1 private: %v", err)
	}
	pkcs1Pub := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	if _, err := jwtx.ParsePublicKeyPEM(pkcs1Pub); err != nil {
		t.Fatalf("pkcs1 public: %v", err)
	}
	if _, err := jwtx.ParsePrivateKeyPEM([]byte("bad")); err == nil {
		t.Fatal("bad private PEM should fail")
	}
	if _, err := jwtx.ParsePublicKeyPEM([]byte("bad")); err == nil {
		t.Fatal("bad public PEM should fail")
	}
	if _, err := jwtx.LoadPrivateKeyPEM(filepath.Join(dir, "missing.pem")); err == nil {
		t.Fatal("missing private key file should fail")
	}
	if _, err := jwtx.LoadPublicKeyPEM(filepath.Join(dir, "missing.pem")); err == nil {
		t.Fatal("missing public key file should fail")
	}
}

func TestRefreshTokenGenerationAndHash(t *testing.T) {
	plain1, hash1, err := jwtx.NewRefresh()
	if err != nil {
		t.Fatal(err)
	}
	plain2, hash2, err := jwtx.NewRefresh()
	if err != nil {
		t.Fatal(err)
	}
	if plain1 == plain2 || hash1 == hash2 {
		t.Fatal("refresh tokens must be unique")
	}
	if hash1 != jwtx.HashToken(plain1) || strings.Contains(hash1, plain1) {
		t.Fatal("hash must be sha256 hex of plaintext")
	}
	if len(hash1) != 64 {
		t.Fatalf("hash length=%d want 64", len(hash1))
	}
	p, h := jwtx.HashTokenWithPlain(plain1)
	if p != plain1 || h != hash1 {
		t.Fatal("HashTokenWithPlain mismatch")
	}
}

func TestSessionRefreshTokenCarriesSessionID(t *testing.T) {
	plain, hash, err := jwtx.NewSessionRefresh(123456)
	if err != nil {
		t.Fatal(err)
	}
	sid, ok := jwtx.ParseRefreshSessionID(plain)
	if !ok || sid != 123456 {
		t.Fatalf("sid=%d ok=%v", sid, ok)
	}
	if hash != jwtx.HashToken(plain) {
		t.Fatal("hash mismatch")
	}
	for _, bad := range []string{"", "abc", "0.x", "-1.x", "123.", "12.34"} {
		if _, ok := jwtx.ParseRefreshSessionID(bad); ok && bad != "12.34" {
			t.Fatalf("bad token %q accepted", bad)
		}
	}
}

func TestPEMParseRejectsInvalidAndNonRSAKeys(t *testing.T) {
	if _, err := jwtx.ParsePrivateKeyPEM([]byte("not pem")); err == nil {
		t.Fatal("invalid private PEM should fail")
	}
	badPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: []byte("bad-der")})
	if _, err := jwtx.ParsePrivateKeyPEM(badPEM); err == nil {
		t.Fatal("bad private DER should fail")
	}
	if _, err := jwtx.ParsePublicKeyPEM([]byte("not pem")); err == nil {
		t.Fatal("invalid public PEM should fail")
	}
	badPubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte("bad-der")})
	if _, err := jwtx.ParsePublicKeyPEM(badPubPEM); err == nil {
		t.Fatal("bad public DER should fail")
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecPrivDER, err := x509.MarshalPKCS8PrivateKey(ecKey)
	if err != nil {
		t.Fatal(err)
	}
	ecPrivPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: ecPrivDER})
	if _, err := jwtx.ParsePrivateKeyPEM(ecPrivPEM); err == nil {
		t.Fatal("EC private key should be rejected")
	}
	ecPubDER, err := x509.MarshalPKIXPublicKey(&ecKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	ecPubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: ecPubDER})
	if _, err := jwtx.ParsePublicKeyPEM(ecPubPEM); err == nil {
		t.Fatal("EC public key should be rejected")
	}
}

func TestSignAccessInvalidKeyAndClaimsValidation(t *testing.T) {
	if _, err := jwtx.SignAccess(&rsa.PrivateKey{}, 1, "dev", 1, time.Minute); err == nil {
		t.Fatal("invalid RSA key should fail signing")
	}
	key := testKey(t)
	// Structurally valid RS256 tokens with missing required claims must be rejected.
	for _, claims := range []jwtx.AccessClaims{
		{DeviceID: "dev", SessionID: 1},
		{UserID: 1, DeviceID: "", SessionID: 1},
		{UserID: 1, DeviceID: "dev", SessionID: 0},
	} {
		tok := signedTokenWithClaims(t, key, claims)
		if _, err := jwtx.ParseAccessWithKey(tok, &key.PublicKey); err == nil {
			t.Fatalf("claims %+v should fail validation", claims)
		}
	}
}

func signedTokenWithClaims(t *testing.T, key *rsa.PrivateKey, claims jwtx.AccessClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
