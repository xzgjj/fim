// Package jwtx issues and verifies FIM access tokens (RS256 JWT) and refresh
// tokens. Refresh token plaintext is only ever returned to the caller; only
// its SHA-256 hash is stored.
package jwtx

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"fim/pkg/errno"
)

// refreshEntropyBytes is the security-strength constant for refresh tokens (256 bit).
const refreshEntropyBytes = 32

// AccessClaims is the payload carried by the access JWT.
type AccessClaims struct {
	UserID    int64  `json:"uid"`
	DeviceID  string `json:"deviceId"`
	SessionID int64  `json:"sid"`
	jwt.RegisteredClaims
}

// SignAccess signs an RS256 access token with the given private key and TTL.
func SignAccess(priv *rsa.PrivateKey, userID int64, deviceID string, sessionID int64, ttl time.Duration) (string, error) {
	if priv == nil {
		return "", errors.New("jwtx: nil private key")
	}
	now := time.Now()
	claims := AccessClaims{
		UserID:    userID,
		DeviceID:  deviceID,
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := token.SignedString(priv)
	if err != nil {
		return "", fmt.Errorf("jwtx: sign access token: %w", err)
	}
	return signed, nil
}

// ParseAccessWithKey verifies signature and expiry using the public key.
// Every failure maps to 20001 Unauthorized without distinguishing the reason.
func ParseAccessWithKey(tokenString string, pub *rsa.PublicKey) (*AccessClaims, error) {
	if tokenString == "" || pub == nil {
		return nil, errno.New(errno.Unauthorized, "")
	}
	claims := &AccessClaims{}
	parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}))
	if _, err := parser.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return pub, nil
	}); err != nil {
		return nil, errno.New(errno.Unauthorized, "")
	}
	if claims.UserID <= 0 || claims.SessionID <= 0 || claims.DeviceID == "" {
		return nil, errno.New(errno.Unauthorized, "")
	}
	return claims, nil
}

// LoadPrivateKeyPEM loads an RSA private key in PKCS#1 or PKCS#8 PEM form.
func LoadPrivateKeyPEM(path string) (*rsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("jwtx: read private key: %w", err)
	}
	return ParsePrivateKeyPEM(data)
}

// ParsePrivateKeyPEM parses an RSA private key from PEM bytes.
func ParsePrivateKeyPEM(data []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("jwtx: invalid private key PEM")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("jwtx: parse private key: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("jwtx: private key is not RSA")
	}
	return key, nil
}

// LoadPublicKeyPEM loads an RSA public key in PKIX or PKCS#1 PEM form.
func LoadPublicKeyPEM(path string) (*rsa.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("jwtx: read public key: %w", err)
	}
	return ParsePublicKeyPEM(data)
}

// ParsePublicKeyPEM parses an RSA public key from PEM bytes.
func ParsePublicKeyPEM(data []byte) (*rsa.PublicKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("jwtx: invalid public key PEM")
	}
	if key, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		pub, ok := key.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("jwtx: public key is not RSA")
		}
		return pub, nil
	}
	if key, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, errors.New("jwtx: parse public key failed")
}

// NewRefresh generates a random refresh token and its SHA-256 hex hash.
func NewRefresh() (plain, hash string, err error) {
	buf := make([]byte, refreshEntropyBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("jwtx: rand refresh token: %w", err)
	}
	plain = base64.RawURLEncoding.EncodeToString(buf)
	return plain, HashToken(plain), nil
}

// NewSessionRefresh generates a refresh token bound to a session id. The
// "<sessionId>.<random>" prefix lets the auth service locate the session row
// before constant-time hash comparison, enabling replay detection after
// rotation without storing old plaintext tokens.
func NewSessionRefresh(sessionID int64) (plain, hash string, err error) {
	random, _, err := NewRefresh()
	if err != nil {
		return "", "", err
	}
	plain = strconv.FormatInt(sessionID, 10) + "." + random
	return plain, HashToken(plain), nil
}

// ParseRefreshSessionID extracts the session id prefix of a refresh token.
func ParseRefreshSessionID(plain string) (int64, bool) {
	prefix, rest, found := strings.Cut(plain, ".")
	if !found || rest == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(prefix, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// HashToken returns the SHA-256 hex digest of a token plaintext.
func HashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// HashTokenWithPlain returns plain together with its hash (helper for callers).
func HashTokenWithPlain(plain string) (string, string) {
	return plain, HashToken(plain)
}
