package jwtx

import (
	"crypto/rsa"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"fim/pkg/errno"
)

// Admin roles carried by admin JWTs (spec5-2).
const (
	AdminRoleSuper    = "super"
	AdminRoleOperator = "operator"
)

// AdminAudience isolates admin tokens from ordinary user access tokens.
const AdminAudience = "admin"

// AdminClaims is the payload carried by an administrator JWT.
type AdminClaims struct {
	AdminID            int64  `json:"aid"`
	Username           string `json:"adm"`
	Role               string `json:"role"`
	MustChangePassword bool   `json:"pwdchg,omitempty"`
	jwt.RegisteredClaims
}

// SignAdmin signs an RS256 admin token with the shared private key.
// mustChange marks tokens issued before the initial password is replaced.
func SignAdmin(priv *rsa.PrivateKey, adminID int64, username, role string, mustChange bool, ttl time.Duration) (string, error) {
	if priv == nil {
		return "", errors.New("jwtx: nil private key")
	}
	if role != AdminRoleSuper && role != AdminRoleOperator {
		return "", errno.New(errno.InvalidParam, "无效的管理员角色")
	}
	now := time.Now()
	claims := AdminClaims{
		AdminID:            adminID,
		Username:           username,
		Role:               role,
		MustChangePassword: mustChange,
		RegisteredClaims: jwt.RegisteredClaims{
			Audience:  jwt.ClaimStrings{AdminAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := token.SignedString(priv)
	if err != nil {
		return "", errno.New(errno.Unauthorized, "")
	}
	return signed, nil
}

// ParseAdminWithKey verifies signature and expiry using the public key.
// A valid non-admin token (e.g. an ordinary user access token) maps to 20003.
func ParseAdminWithKey(tokenString string, pub *rsa.PublicKey) (*AdminClaims, error) {
	if tokenString == "" || pub == nil {
		return nil, errno.New(errno.Unauthorized, "")
	}
	claims := &AdminClaims{}
	parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}))
	if _, err := parser.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return pub, nil
	}); err != nil {
		return nil, errno.New(errno.Unauthorized, "")
	}
	if !hasAdminAudience(claims.Audience) || claims.AdminID <= 0 {
		return nil, errno.New(errno.Forbidden, "需要管理员令牌")
	}
	if claims.Role != AdminRoleSuper && claims.Role != AdminRoleOperator {
		return nil, errno.New(errno.Forbidden, "管理员角色无效")
	}
	return claims, nil
}

func hasAdminAudience(aud jwt.ClaimStrings) bool {
	for _, v := range aud {
		if strings.EqualFold(v, AdminAudience) {
			return true
		}
	}
	return false
}
