package server

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"net/http"

	"fim/app/gateway/response"
	"fim/pkg/errno"
)

// handleCallICE issues short-lived TURN REST credentials bound to the caller
// (username="<expireUnix>:<userId>", credential=base64(HMAC-SHA1(secret, username))).
// The secret and the credential are never logged (spec4-2 1.5 R-06).
func (a *App) handleCallICE(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	secret := a.cfg.Call.TurnSecret
	if secret == "" || len(a.cfg.Call.TurnURLs) == 0 || a.cfg.Call.TurnCredentialTTL <= 0 {
		response.Write(w, r, nil, errno.New(errno.InternalError, "通话服务未配置"))
		return
	}
	now := a.now()
	ttl := int64(a.cfg.Call.TurnCredentialTTL.Seconds())
	expire := now.Unix() + ttl
	username := fmt.Sprintf("%d:%d", expire, caller.UserID)
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(username))
	credential := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	response.Write(w, r, map[string]any{
		"urls": a.cfg.Call.TurnURLs, "username": username,
		"credential": credential, "ttl": ttl,
	}, nil)
}
