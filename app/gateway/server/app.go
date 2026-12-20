package server

import (
	"context"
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
	"fim/pkg/observability"
	"fim/pkg/ratelimit"
)

// App holds gateway handlers and builds the HTTP handler/route table.
type App struct {
	cfg       config.Config
	rdb       redis.Cmdable
	auth      AuthClient
	users     UserClient
	conv      ConversationClient
	group     GroupClient
	file      FileClient
	call      CallSignaler
	presence  PresenceQuerier
	system    SystemClient
	logQuery  LogQueryClient
	logPub    LogPublisher
	online    func(context.Context) int64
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
		conv: opts.Conv, group: opts.Group, file: opts.File, call: opts.Call, presence: opts.Presence,
		system: opts.System, logQuery: opts.LogQuery, logPub: opts.LogPub, online: opts.Online,
		pubKey: opts.PublicKey,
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
		{http.MethodGet, "/api/v1/users/search", true, a.handleSearchUsers},
		{http.MethodGet, "/api/v1/users/{id}/presence", true, a.handleGetPresence},
		{http.MethodPost, "/api/v1/users/{id}/block", true, a.handleBlockUser},
		{http.MethodDelete, "/api/v1/users/{id}/block", true, a.handleUnblockUser},
		{http.MethodGet, "/api/v1/users/{id}", true, a.handleGetUser},
		{http.MethodGet, "/api/v1/users/{id}/avatar", true, a.handleGetUserAvatar},
		{http.MethodGet, "/api/v1/friends", true, a.handleListFriends},
		{http.MethodGet, "/api/v1/friends/requests", true, a.handleListFriendRequests},
		{http.MethodPost, "/api/v1/friends/apply", true, a.handleApplyFriend},
		{http.MethodPost, "/api/v1/friends/requests/{id}/handle", true, a.handleHandleFriendRequest},
		{http.MethodPost, "/api/v1/friends/requests/{id}/cancel", true, a.handleCancelFriendRequest},
		{http.MethodDelete, "/api/v1/friends/{friendId}", true, a.handleDeleteFriend},
		{http.MethodGet, "/api/v1/groups/mine", true, a.handleListMyGroups},
		{http.MethodGet, "/api/v1/groups/search", true, a.handleSearchGroups},
		{http.MethodGet, "/api/v1/groups/join-requests", true, a.handleListJoinRequests},
		{http.MethodPost, "/api/v1/groups/join-requests/{id}/handle", true, a.handleHandleJoinRequest},
		{http.MethodPost, "/api/v1/groups", true, a.handleCreateGroup},
		{http.MethodGet, "/api/v1/groups/{id}/members", true, a.handleListGroupMembers},
		{http.MethodPost, "/api/v1/groups/{id}/members", true, a.handleInviteMembers},
		{http.MethodDelete, "/api/v1/groups/{id}/members/{uid}", true, a.handleKickMember},
		{http.MethodPut, "/api/v1/groups/{id}/members/{uid}/role", true, a.handleSetMemberRole},
		{http.MethodPut, "/api/v1/groups/{id}/members/{uid}/mute", true, a.handleMuteMember},
		{http.MethodPost, "/api/v1/groups/{id}/leave", true, a.handleLeaveGroup},
		{http.MethodPut, "/api/v1/groups/{id}/mute-all", true, a.handleMuteAll},
		{http.MethodPost, "/api/v1/groups/{id}/join-requests", true, a.handleApplyJoinGroup},
		{http.MethodGet, "/api/v1/groups/{id}/notices", true, a.handleListGroupNotices},
		{http.MethodPost, "/api/v1/groups/{id}/notices", true, a.handlePublishNotice},
		{http.MethodPut, "/api/v1/groups/{id}/notices/{noticeId}", true, a.handleUpdateNotice},
		{http.MethodDelete, "/api/v1/groups/{id}/notices/{noticeId}", true, a.handleDeleteNotice},
		{http.MethodGet, "/api/v1/groups/{id}/avatar", true, a.handleGetGroupAvatar},
		{http.MethodGet, "/api/v1/groups/{id}", true, a.handleGetGroup},
		{http.MethodPut, "/api/v1/groups/{id}", true, a.handleUpdateGroup},
		{http.MethodDelete, "/api/v1/groups/{id}", true, a.handleDisbandGroup},
		{http.MethodGet, "/api/v1/conversations", true, a.handleListConversations},
		{http.MethodPost, "/api/v1/conversations/single", true, a.handleCreateSingleConversation},
		{http.MethodPost, "/api/v1/conversations/sync", true, a.handleSyncMessages},
		{http.MethodGet, "/api/v1/conversations/{id}/messages", true, a.handleListMessages},
		{http.MethodPost, "/api/v1/conversations/{id}/messages", true, a.handleSendMessageREST},
		{http.MethodPost, "/api/v1/conversations/{id}/read", true, a.handleMarkRead},
		{http.MethodPut, "/api/v1/conversations/{id}/pin", true, a.handlePinConversation},
		{http.MethodDelete, "/api/v1/conversations/{id}", true, a.handleDeleteConversation},
		{http.MethodPost, "/api/v1/messages/{id}/recall", true, a.handleRecallMessageREST},
		{http.MethodPost, "/api/v1/messages/{id}/edit", true, a.handleEditMessageREST},
		{http.MethodPost, "/api/v1/messages/{id}/forward", true, a.handleForwardMessage},
		{http.MethodGet, "/api/v1/messages/{id}", true, a.handleGetMessageREST},
		{http.MethodPost, "/api/v1/files/upload", true, a.handleUploadFile},
		{http.MethodGet, "/api/v1/files/{id}", true, a.handleGetFile},
		{http.MethodGet, "/api/v1/files/{id}/download", true, a.handleDownloadFile},
		{http.MethodDelete, "/api/v1/files/{id}", true, a.handleDeleteFile},
		{http.MethodGet, "/api/v1/call/ice", true, a.handleCallICE},
		{http.MethodGet, "/api/v1/chat-files", true, a.handleListChatFiles},
		{http.MethodGet, "/api/v1/favorites", true, a.handleListFavorites},
		{http.MethodPost, "/api/v1/favorites", true, a.handleAddFavorite},
		{http.MethodDelete, "/api/v1/favorites/{id}", true, a.handleDeleteFavorite},
		{http.MethodGet, "/api/v1/announcements/active", true, a.handleActiveAnnouncements},
		{http.MethodPost, "/api/v1/logs/client", true, a.handleClientLog},
		{http.MethodPost, "/api/v1/admin/login", false, a.handleAdminLogin},
		{http.MethodPost, "/api/v1/admin/password", false, a.handleAdminChangePassword},
		{http.MethodGet, "/api/v1/admin/users", false, a.handleAdminListUsers},
		{http.MethodPut, "/api/v1/admin/users/{id}/status", false, a.handleAdminSetUserStatus},
		{http.MethodGet, "/api/v1/admin/groups", false, a.handleAdminListGroups},
		{http.MethodPut, "/api/v1/admin/groups/{id}/status", false, a.handleAdminSetGroupStatus},
		{http.MethodGet, "/api/v1/admin/stats/overview", false, a.handleAdminStatsOverview},
		{http.MethodGet, "/api/v1/admin/stats/daily", false, a.handleAdminStatsDaily},
		{http.MethodGet, "/api/v1/admin/configs", false, a.handleAdminListConfigs},
		{http.MethodPut, "/api/v1/admin/configs/{key}", false, a.handleAdminSetConfig},
		{http.MethodDelete, "/api/v1/admin/configs/{key}", false, a.handleAdminDeleteConfig},
		{http.MethodGet, "/api/v1/admin/announcements", false, a.handleAdminListAnnouncements},
		{http.MethodPost, "/api/v1/admin/announcements", false, a.handleAdminCreateAnnouncement},
		{http.MethodPut, "/api/v1/admin/announcements/{id}", false, a.handleAdminUpdateAnnouncement},
		{http.MethodPost, "/api/v1/admin/announcements/{id}/publish", false, a.handleAdminAnnouncementAction("publish")},
		{http.MethodPost, "/api/v1/admin/announcements/{id}/offline", false, a.handleAdminAnnouncementAction("offline")},
		{http.MethodDelete, "/api/v1/admin/announcements/{id}", false, a.handleAdminAnnouncementAction("delete")},
		{http.MethodGet, "/api/v1/admin/logs", false, a.handleAdminQueryLogs},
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
		} else if isAdminRoute(rt) {
			h = a.protectAdmin(h)
		}
		mux.Handle(rt.method+" "+rt.pattern, observability.HTTPHandler(rt.pattern, h))
	}
	return a.wrapGlobal(mux)
}

// GoZeroRoutes converts the route table into go-zero rest routes (kept for
// embedders and tests; main serves Routes through App.Handler with explicit
// http.Server timeouts).
func (a *App) GoZeroRoutes() []rest.Route {
	entries := a.Routes()
	out := make([]rest.Route, 0, len(entries))
	for _, rt := range entries {
		h := rt.handler
		if rt.protected {
			h = a.protect(h)
		} else if isAdminRoute(rt) {
			h = a.protectAdmin(h)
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
		a.requestTimeout,
		a.cors,
		a.bodyLimit,
		a.preAuthLimit,
	)
}

// requestTimeout bounds RPC-backed requests with a context deadline while
// leaving long-lived WebSocket and streaming upload/download routes alone
// (they have their own lifecycle/timeouts).
func (a *App) requestTimeout(next http.Handler) http.Handler {
	timeout := time.Duration(a.cfg.Timeout) * time.Millisecond
	if timeout <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" || r.URL.Path == "/api/v1/files/upload" ||
			(r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/download")) {
			next.ServeHTTP(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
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

func isAdminRoute(rt routeEntry) bool {
	return strings.HasPrefix(rt.pattern, "/api/v1/admin/") && rt.pattern != "/api/v1/admin/login"
}

func (a *App) onlineCount(ctx context.Context) int64 {
	if a.online == nil {
		return 0
	}
	return a.online(ctx)
}
