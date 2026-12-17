package server

import (
	"crypto/rsa"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/rest"

	"fim/app/gateway/config"
	"fim/app/gateway/response"
	"fim/pkg/errno"
	"fim/pkg/middleware"
	"fim/pkg/ratelimit"
)

// App holds gateway handlers and builds the HTTP handler/route table.
type App struct {
	cfg       config.Config
	rdb       redis.Cmdable
	auth      AuthClient
	users     UserClient
	conv      ConversationClient
	presence  PresenceQuerier
	pubKey    *rsa.PublicKey
	logger    *slog.Logger
	limiter   *ratelimit.Limiter
	now       func() time.Time
	wsHandler http.Handler
}

type routeEntry struct {
	method    string
	pattern   string // stdlib ServeMux pattern, e.g. /api/v1/users/{id}
	protected bool
	handler   http.HandlerFunc
}

// New validates options and constructs the gateway App.
func New(opts Options) (*App, error) {
	if opts.Auth == nil || opts.Users == nil || opts.PublicKey == nil {
		return nil, errors.New("gateway: Auth, Users and PublicKey are required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Limiter == nil {
		opts.Limiter = ratelimit.New(opts.Redis, opts.Config.Rules(), opts.Logger, opts.Now)
	}
	return &App{
		cfg: opts.Config, rdb: opts.Redis, auth: opts.Auth, users: opts.Users,
		conv: opts.Conv, presence: opts.Presence, pubKey: opts.PublicKey,
		logger: opts.Logger, limiter: opts.Limiter, now: opts.Now,
		wsHandler: opts.WSHandler,
	}, nil
}

// Routes returns the M1 REST route table.
func (a *App) Routes() []routeEntry {
	routes := []routeEntry{
		{http.MethodGet, "/healthz", false, a.handleHealth},
		{http.MethodPost, "/api/v1/auth/register", false, a.handleRegister},
		{http.MethodPost, "/api/v1/auth/login", false, a.handleLogin},
		{http.MethodPost, "/api/v1/auth/refresh", false, a.handleRefresh},
		{http.MethodPost, "/api/v1/auth/logout", true, a.handleLogout},
		{http.MethodPost, "/api/v1/auth/ws-ticket", true, a.handleWsTicket},
		{http.MethodGet, "/api/v1/auth/sessions", true, a.handleListSessions},
		{http.MethodDelete, "/api/v1/auth/sessions/{deviceId}", true, a.handleKickSession},
		{http.MethodGet, "/api/v1/users/me", true, a.handleGetMe},
		{http.MethodPut, "/api/v1/users/me", true, a.handleUpdateMe},
		{http.MethodGet, "/api/v1/users/{id}", true, a.handleGetUser},
		{http.MethodGet, "/api/v1/users/{id}/presence", true, a.handleGetPresence},
		{http.MethodGet, "/api/v1/conversations", true, a.handleListConversations},
		{http.MethodPost, "/api/v1/conversations/single", true, a.handleCreateSingleConversation},
		{http.MethodPost, "/api/v1/conversations/sync", true, a.handleSyncMessages},
		{http.MethodGet, "/api/v1/conversations/{id}/messages", true, a.handleListMessages},
		{http.MethodPost, "/api/v1/conversations/{id}/messages", true, a.handleSendMessageREST},
		{http.MethodPost, "/api/v1/conversations/{id}/read", true, a.handleMarkRead},
		{http.MethodPut, "/api/v1/conversations/{id}/pin", true, a.handlePinConversation},
		{http.MethodDelete, "/api/v1/conversations/{id}", true, a.handleDeleteConversation},
		{http.MethodPost, "/api/v1/messages/{id}/recall", true, a.handleRecallMessageREST},
		{http.MethodGet, "/api/v1/messages/{id}", true, a.handleGetMessageREST},
	}
	if a.wsHandler != nil {
		routes = append(routes, routeEntry{http.MethodGet, "/ws", false, a.wsHandler.ServeHTTP})
	}
	return routes
}

// Handler builds a standard net/http handler (used by tests and embedders).
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, rt := range a.Routes() {
		h := rt.handler
		if rt.protected {
			h = a.protect(h)
		}
		mux.HandleFunc(rt.method+" "+rt.pattern, h)
	}
	return a.wrapGlobal(mux)
}

// GoZeroRoutes converts the route table into go-zero rest routes for main.
func (a *App) GoZeroRoutes() []rest.Route {
	entries := a.Routes()
	out := make([]rest.Route, 0, len(entries))
	for _, rt := range entries {
		h := rt.handler
		if rt.protected {
			h = a.protect(h)
		}
		wrapped := a.wrapGlobal(h)
		out = append(out, rest.Route{Method: rt.method, Path: toColonPath(rt.pattern), Handler: wrapped.ServeHTTP})
	}
	return out
}

func toColonPath(pattern string) string {
	segments := strings.Split(pattern, "/")
	for i, seg := range segments {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			segments[i] = ":" + strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")
		}
	}
	return strings.Join(segments, "/")
}

func (a *App) wrapGlobal(h http.Handler) http.Handler {
	return middleware.Chain(h,
		middleware.RequestID,
		func(next http.Handler) http.Handler { return middleware.AccessLog(a.logger, next) },
		func(next http.Handler) http.Handler { return middleware.Recovery(a.logger, next) },
		a.cors,
		a.bodyLimit,
		a.preAuthLimit,
	)
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	response.Write(w, r, map[string]string{"status": "ok", "service": a.cfg.Name}, nil)
}

// internal logs an unexpected downstream failure with trace id and returns a
// normalized 80001 error.
func (a *App) internal(r *http.Request, op string, err error) error {
	a.logger.Error("gateway downstream failure", slog.String("op", op),
		slog.String("requestId", middleware.TraceID(r.Context())), slog.Any("error", err))
	return errno.New(errno.InternalError, "")
}
