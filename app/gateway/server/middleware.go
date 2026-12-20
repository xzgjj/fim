package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"

	"google.golang.org/grpc/metadata"

	authpb "fim/app/auth/rpc/pb"
	"fim/app/gateway/response"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
	"fim/pkg/middleware"
	"fim/pkg/observability"
	"fim/pkg/redisx"
)

const headerDeviceID = "X-Device-Id"

// cors enforces the configured Origin allowlist (20003 on rejection) and
// answers preflight requests for allowed origins.
func (a *App) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		if !a.originAllowed(origin) {
			response.Write(w, r, nil, errno.New(errno.Forbidden, "来源不在白名单"))
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Add("Vary", "Origin")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization,Content-Type,X-Device-Id,X-Request-Id")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) originAllowed(origin string) bool {
	for _, allowed := range a.cfg.HTTP.AllowOrigins {
		if allowed == "*" || strings.EqualFold(strings.TrimRight(allowed, "/"), origin) {
			return true
		}
	}
	return false
}

// uploadBodyOverhead is the multipart envelope allowance on top of
// file.max_size for POST /api/v1/files/upload.
const uploadBodyOverhead = 64 * 1024

// bodyLimit rejects bodies over http.max_body_bytes (10002) and caps reads.
// The file upload route uses file.max_size plus multipart overhead instead.
func (a *App) bodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := a.cfg.HTTP.MaxBodyBytes
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/files/upload" && a.cfg.File.MaxSize > 0 {
			uploadMax := a.cfg.File.MaxSize
			if a.cfg.File.VideoMaxSize > uploadMax {
				uploadMax = a.cfg.File.VideoMaxSize
			}
			limit = uploadMax + uploadBodyOverhead
		}
		if limit > 0 {
			if r.ContentLength > limit {
				response.Write(w, r, nil, errno.New(errno.PayloadTooLarge, ""))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

// preAuthLimit applies rate limits before JWT verification per spec1-2:
// login:ip, register:ip, refresh:ip for whitelisted auth endpoints, and
// api:user keyed by the bearer token hash for protected endpoints. Hashing the
// token avoids trusting unverified claims while keeping the limit ahead of JWT.
func (a *App) preAuthLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope, subject := a.preAuthScope(r)
		if scope != "" && !a.limiter.Allow(r.Context(), scope, subject) {
			observability.Default().Inc("fim_ratelimit_triggered_total", map[string]string{"scope": scope})
			response.Write(w, r, nil, errno.New(errno.RateLimited, ""))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) preAuthScope(r *http.Request) (string, string) {
	path := r.URL.Path
	if r.Method == http.MethodPost {
		switch path {
		case "/api/v1/auth/register":
			return "register:ip", clientIP(r)
		case "/api/v1/auth/login":
			return "login:ip", clientIP(r)
		case "/api/v1/auth/refresh":
			return "refresh:ip", clientIP(r)
		case "/api/v1/admin/login":
			return "admin:login:ip", clientIP(r)
		}
	}
	if strings.HasPrefix(path, "/api/v1/") {
		token := bearerToken(r.Header.Get("Authorization"))
		if token == "" {
			// Anonymous callers must not share a single bucket (review P2-22).
			return "api:anon", clientIP(r)
		}
		sum := sha256.Sum256([]byte(token))
		return "api:user", hex.EncodeToString(sum[:16])
	}
	return "", ""
}

// protect wraps a route with JWT verification and session liveness checks,
// then injects caller identity into ctx and gRPC metadata.
func (a *App) protect(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := a.authenticate(r)
		if err != nil {
			response.Write(w, r, nil, err)
			return
		}
		ctx, err := a.withAliveSession(r, claims)
		if err != nil {
			response.Write(w, r, nil, err)
			return
		}
		next(w, r.WithContext(ctx))
	}
}

func (a *App) authenticate(r *http.Request) (*jwtx.AccessClaims, error) {
	token := bearerToken(r.Header.Get("Authorization"))
	claims, err := jwtx.ParseAccessWithKey(token, a.pubKey)
	if err != nil {
		return nil, errno.New(errno.Unauthorized, "")
	}
	if hdr := r.Header.Get(headerDeviceID); hdr != "" && hdr != claims.DeviceID {
		return nil, errno.New(errno.Unauthorized, "设备标识不匹配")
	}
	return claims, nil
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

func (a *App) withAliveSession(r *http.Request, claims *jwtx.AccessClaims) (context.Context, error) {
	if err := a.sessionAlive(r.Context(), claims); err != nil {
		return nil, err
	}
	ctx := middleware.WithCaller(r.Context(), middleware.Caller{
		UserID: claims.UserID, DeviceID: claims.DeviceID, SessionID: claims.SessionID,
	})
	ctx = metadata.AppendToOutgoingContext(ctx,
		"x-user-id", strconv.FormatInt(claims.UserID, 10),
		"x-device-id", claims.DeviceID,
		"x-trace-id", middleware.TraceID(r.Context()),
	)
	return ctx, nil
}

// sessionAlive checks Redis first and falls back to auth.CheckToken on Redis
// failure (FB-03); when both paths fail the request is rejected (20002).
func (a *App) sessionAlive(ctx context.Context, claims *jwtx.AccessClaims) error {
	if a.rdb != nil {
		exists, err := redisx.Exists(ctx, a.rdb, redisx.SessionKey(claims.SessionID))
		if err == nil {
			if exists {
				return nil
			}
			return errno.New(errno.SessionRevoked, "")
		}
		a.logger.Warn("session cache unavailable, falling back to auth.CheckToken",
			slog.Any("error", err), slog.Int64("sessionId", claims.SessionID))
	}
	resp, err := a.auth.CheckToken(ctx, &authpb.CheckTokenReq{SessionID: claims.SessionID})
	if err != nil {
		// Infrastructure failure must not look like a revoked session
		// (review M-05): clients would force logout on a transient outage.
		a.logger.Error("session fallback failed", slog.Any("error", err))
		return errno.New(errno.InternalError, "会话校验失败")
	}
	if !resp.Valid || resp.UserID != claims.UserID || resp.DeviceID != claims.DeviceID {
		return errno.New(errno.SessionRevoked, "")
	}
	return nil
}

// clientIP extracts the remote host from RemoteAddr.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// allowLoginAccount applies the login:account rate limit; login:ip runs in the
// pre-auth middleware before body decoding.
func (a *App) allowLoginAccount(ctx context.Context, account string) bool {
	return a.limiter.Allow(ctx, "login:account", strings.ToLower(account))
}
