package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/metadata"

	"fim/app/gateway/response"
	logpb "fim/app/log/rpc/pb"
	syspb "fim/app/system/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/jwtx"
	"fim/pkg/middleware"
)

// SystemClient is the system RPC surface consumed by admin handlers.
type SystemClient interface {
	AdminLogin(ctx context.Context, req *syspb.AdminLoginReq) (*syspb.AdminLoginResp, error)
	AdminChangePassword(ctx context.Context, req *syspb.AdminChangePasswordReq) (*syspb.AdminChangePasswordResp, error)
	AdminListUsers(ctx context.Context, req *syspb.AdminListUsersReq) (*syspb.AdminListUsersResp, error)
	AdminSetUserStatus(ctx context.Context, req *syspb.AdminSetUserStatusReq) (*syspb.AdminSetUserStatusResp, error)
	AdminListGroups(ctx context.Context, req *syspb.AdminListGroupsReq) (*syspb.AdminListGroupsResp, error)
	AdminSetGroupStatus(ctx context.Context, req *syspb.AdminSetGroupStatusReq) (*syspb.AdminSetGroupStatusResp, error)
	StatsOverview(ctx context.Context, req *syspb.StatsOverviewReq) (*syspb.StatsOverviewResp, error)
	StatsDaily(ctx context.Context, req *syspb.StatsDailyReq) (*syspb.StatsDailyResp, error)
	ListConfigs(ctx context.Context, req *syspb.ListConfigsReq) (*syspb.ListConfigsResp, error)
	SetConfig(ctx context.Context, req *syspb.SetConfigReq) (*syspb.SetConfigResp, error)
	DeleteConfig(ctx context.Context, req *syspb.DeleteConfigReq) (*syspb.DeleteConfigResp, error)
	ListAnnouncements(ctx context.Context, req *syspb.ListAnnouncementsReq) (*syspb.ListAnnouncementsResp, error)
	CreateAnnouncement(ctx context.Context, req *syspb.CreateAnnouncementReq) (*syspb.CreateAnnouncementResp, error)
	UpdateAnnouncement(ctx context.Context, req *syspb.UpdateAnnouncementReq) (*syspb.UpdateAnnouncementResp, error)
	PublishAnnouncement(ctx context.Context, req *syspb.AnnouncementActionReq) (*syspb.PublishAnnouncementResp, error)
	OfflineAnnouncement(ctx context.Context, req *syspb.AnnouncementActionReq) (*syspb.OfflineAnnouncementResp, error)
	DeleteAnnouncement(ctx context.Context, req *syspb.AnnouncementActionReq) (*syspb.DeleteAnnouncementResp, error)
	ActiveAnnouncements(ctx context.Context, req *syspb.ActiveAnnouncementsReq) (*syspb.ActiveAnnouncementsResp, error)
}

// LogQueryClient is the log RPC surface consumed by admin log queries.
type LogQueryClient interface {
	QueryLogs(ctx context.Context, req *logpb.QueryLogsReq) (*logpb.QueryLogsResp, error)
}

// LogPublisher publishes client-side logs to Kafka.
type LogPublisher interface {
	Send(ctx context.Context, topic, key string, value []byte) error
}

const (
	topicLogClient  = "im.log.client"
	defaultQueryMax = 100
)

type adminTokenCtxKey struct{}

// protectAdmin authenticates an admin JWT and forwards the shared adminauth
// metadata to downstream services. Operator role may only issue read requests.
func (a *App) protectAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r.Header.Get("Authorization"))
		if token == "" {
			response.Write(w, r, nil, errno.New(errno.Unauthorized, ""))
			return
		}
		claims, err := jwtx.ParseAdminWithKey(token, a.pubKey)
		if err != nil {
			response.Write(w, r, nil, err)
			return
		}
		changePassword := r.Method == http.MethodPost && r.URL.Path == "/api/v1/admin/password"
		if claims.MustChangePassword && !changePassword {
			response.Write(w, r, nil, errno.New(errno.Forbidden, "请先修改初始密码"))
			return
		}
		readOnly := r.Method == http.MethodGet || r.Method == http.MethodHead
		if !changePassword && claims.Role != jwtx.AdminRoleSuper &&
			(claims.Role != jwtx.AdminRoleOperator || !readOnly) {
			response.Write(w, r, nil, errno.New(errno.Forbidden, ""))
			return
		}
		ctx := context.WithValue(r.Context(), adminTokenCtxKey{}, claims)
		ctx = middleware.WithAdminCaller(ctx, middleware.AdminCaller{
			AdminID: claims.AdminID, Username: claims.Username, Role: claims.Role,
		})
		ctx = metadata.AppendToOutgoingContext(ctx,
			"x-fim-admin-token", a.cfg.Admin.Token,
			"x-fim-actor-id", strconv.FormatInt(claims.AdminID, 10),
			"x-fim-actor-role", "admin",
			"x-trace-id", middleware.TraceID(r.Context()),
		)
		next(w, r.WithContext(ctx))
	}
}

func (a *App) requireSystem(w http.ResponseWriter, r *http.Request) bool {
	if a.system == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, "系统服务未接入"))
		return false
	}
	return true
}

func (a *App) writeAdminRPC(w http.ResponseWriter, r *http.Request, op string, resp any, err error) {
	if a.rpcFailed(w, r, op, err) {
		return
	}
	response.Write(w, r, resp, nil)
}

// parseAdminPage validates admin list pagination uniformly: page >= 0 (0 uses
// the service default), pageSize 1..maxPageLimit; malformed values are rejected.
func parseAdminPage(r *http.Request) (string, int32, int32, *int32, error) {
	q := r.URL.Query()
	page, err := parsePageNumber(q.Get("page"))
	if err != nil {
		return "", 0, 0, nil, err
	}
	pageSize, err := parseLimit(q.Get("pageSize"))
	if err != nil {
		return "", 0, 0, nil, err
	}
	var status *int32
	if raw := q.Get("status"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return "", 0, 0, nil, errno.New(errno.InvalidParam, "status 不合法")
		}
		s := int32(v)
		status = &s
	}
	return strings.TrimSpace(q.Get("keyword")), page, pageSize, status, nil
}

func adminPathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(pathParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, name+" 不合法"))
		return 0, false
	}
	return id, true
}

//nolint:dupl
func (a *App) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	resp, err := a.system.AdminLogin(r.Context(), &syspb.AdminLoginReq{Username: req.Username, Password: req.Password})
	if a.rpcFailed(w, r, "system.AdminLogin", err) {
		return
	}
	response.Write(w, r, map[string]any{
		"token": resp.Token, "expiresIn": resp.ExpiresIn,
		"admin": resp.Admin,
	}, nil)
}

//nolint:dupl
func (a *App) handleAdminChangePassword(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	resp, err := a.system.AdminChangePassword(r.Context(), &syspb.AdminChangePasswordReq{
		OldPassword: req.OldPassword, NewPassword: req.NewPassword,
	})
	if a.rpcFailed(w, r, "system.AdminChangePassword", err) {
		return
	}
	response.Write(w, r, map[string]any{
		"token": resp.Token, "expiresIn": resp.ExpiresIn, "admin": resp.Admin,
	}, nil)
}

func (a *App) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	keyword, page, pageSize, status, perr := parseAdminPage(r)
	if perr != nil {
		response.Write(w, r, nil, perr)
		return
	}
	resp, err := a.system.AdminListUsers(r.Context(), &syspb.AdminListUsersReq{Keyword: keyword, Page: page, PageSize: pageSize, Status: status})
	a.writeAdminRPC(w, r, "system.AdminListUsers", resp, err)
}

func (a *App) handleAdminListGroups(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	keyword, page, pageSize, status, perr := parseAdminPage(r)
	if perr != nil {
		response.Write(w, r, nil, perr)
		return
	}
	resp, err := a.system.AdminListGroups(r.Context(), &syspb.AdminListGroupsReq{Keyword: keyword, Page: page, PageSize: pageSize, Status: status})
	a.writeAdminRPC(w, r, "system.AdminListGroups", resp, err)
}

func (a *App) handleAdminSetUserStatus(w http.ResponseWriter, r *http.Request) {
	a.handleAdminSetStatus(w, r, "user")
}

func (a *App) handleAdminSetGroupStatus(w http.ResponseWriter, r *http.Request) {
	a.handleAdminSetStatus(w, r, "group")
}

func (a *App) handleAdminSetStatus(w http.ResponseWriter, r *http.Request, kind string) {
	if !a.requireSystem(w, r) {
		return
	}
	idName := "userId"
	if kind == "group" {
		idName = "groupId"
	}
	id, ok := adminPathID(w, r, idName)
	if !ok {
		return
	}
	var req struct {
		Status int32  `json:"status"`
		Reason string `json:"reason"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	var resp any
	var err error
	if kind == "group" {
		resp, err = a.system.AdminSetGroupStatus(r.Context(), &syspb.AdminSetGroupStatusReq{GroupID: id, Status: req.Status, Reason: req.Reason})
	} else {
		resp, err = a.system.AdminSetUserStatus(r.Context(), &syspb.AdminSetUserStatusReq{UserID: id, Status: req.Status, Reason: req.Reason})
	}
	a.writeAdminRPC(w, r, "system.AdminSetStatus."+kind, resp, err)
}
func (a *App) handleAdminStatsOverview(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	online := a.onlineCount(r.Context())
	resp, err := a.system.StatsOverview(r.Context(), &syspb.StatsOverviewReq{OnlineConnections: online})
	if a.rpcFailed(w, r, "system.StatsOverview", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

func (a *App) handleAdminStatsDaily(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	q := r.URL.Query()
	resp, err := a.system.StatsDaily(r.Context(), &syspb.StatsDailyReq{From: q.Get("from"), To: q.Get("to")})
	if a.rpcFailed(w, r, "system.StatsDaily", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

func (a *App) handleAdminListConfigs(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	resp, err := a.system.ListConfigs(r.Context(), &syspb.ListConfigsReq{})
	if a.rpcFailed(w, r, "system.ListConfigs", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

func (a *App) handleAdminSetConfig(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	key := pathParam(r, "key")
	var req struct {
		Value       json.RawMessage `json:"value"`
		Description string          `json:"description"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	resp, err := a.system.SetConfig(r.Context(), &syspb.SetConfigReq{Key: key, Value: req.Value, Description: req.Description})
	if a.rpcFailed(w, r, "system.SetConfig", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

func (a *App) handleAdminDeleteConfig(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	resp, err := a.system.DeleteConfig(r.Context(), &syspb.DeleteConfigReq{Key: pathParam(r, "key")})
	if a.rpcFailed(w, r, "system.DeleteConfig", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

func (a *App) handleAdminListAnnouncements(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	_, page, pageSize, _, perr := parseAdminPage(r)
	if perr != nil {
		response.Write(w, r, nil, perr)
		return
	}
	resp, err := a.system.ListAnnouncements(r.Context(), &syspb.ListAnnouncementsReq{Page: page, PageSize: pageSize})
	if a.rpcFailed(w, r, "system.ListAnnouncements", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

type announcementBody struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

func decodeAnnouncement(w http.ResponseWriter, r *http.Request) (announcementBody, bool) {
	var req announcementBody
	if !decodeBody(w, r, &req) {
		return req, false
	}
	return req, true
}
func (a *App) handleAdminCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	req, ok := decodeAnnouncement(w, r)
	if !ok {
		return
	}
	resp, err := a.system.CreateAnnouncement(r.Context(), &syspb.CreateAnnouncementReq{Title: req.Title, Content: req.Content})
	if a.rpcFailed(w, r, "system.CreateAnnouncement", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

func (a *App) handleAdminUpdateAnnouncement(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	id, err := strconv.ParseInt(pathParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "id 不合法"))
		return
	}
	req, ok := decodeAnnouncement(w, r)
	if !ok {
		return
	}
	resp, err := a.system.UpdateAnnouncement(r.Context(), &syspb.UpdateAnnouncementReq{ID: id, Title: req.Title, Content: req.Content})
	if a.rpcFailed(w, r, "system.UpdateAnnouncement", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

func (a *App) handleAdminAnnouncementAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.requireSystem(w, r) {
			return
		}
		id, ok := adminPathID(w, r, "id")
		if !ok {
			return
		}
		req := &syspb.AnnouncementActionReq{ID: id}
		var resp any
		var err error
		switch action {
		case "publish":
			resp, err = a.system.PublishAnnouncement(r.Context(), req)
		case "offline":
			resp, err = a.system.OfflineAnnouncement(r.Context(), req)
		default:
			resp, err = a.system.DeleteAnnouncement(r.Context(), req)
		}
		if a.rpcFailed(w, r, "system.Announcement."+action, err) {
			return
		}
		response.Write(w, r, resp, nil)
	}
}

// handleActiveAnnouncements lists published announcements for signed-in users.
func (a *App) handleActiveAnnouncements(w http.ResponseWriter, r *http.Request) {
	if !a.requireSystem(w, r) {
		return
	}
	resp, err := a.system.ActiveAnnouncements(r.Context(), &syspb.ActiveAnnouncementsReq{})
	if a.rpcFailed(w, r, "system.ActiveAnnouncements", err) {
		return
	}
	response.Write(w, r, resp, nil)
}

func newEventID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return hex.EncodeToString(b[:])
}

// handleClientLog accepts one client log entry, trims oversized detail and
// publishes it to im.log.client for the log service to consume.
func (a *App) handleClientLog(w http.ResponseWriter, r *http.Request) {
	c, ok := middleware.CallerFrom(r.Context())
	if !ok || c.UserID <= 0 {
		response.Write(w, r, nil, errno.New(errno.Unauthorized, ""))
		return
	}
	if !a.limiter.Allow(r.Context(), "log:client:user", strconv.FormatInt(c.UserID, 10)) {
		response.Write(w, r, nil, errno.New(errno.RateLimited, ""))
		return
	}
	var req struct {
		Level   string          `json:"level"`
		Message string          `json:"message"`
		Detail  json.RawMessage `json:"detail"`
		Page    string          `json:"page"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" || len(msg) > 1024 {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "message 长度不合法"))
		return
	}
	level := strings.ToLower(strings.TrimSpace(req.Level))
	switch level {
	case "debug", "info", "warn", "error":
	default:
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "level 不合法"))
		return
	}
	if len(req.Detail) > 2048 {
		req.Detail = json.RawMessage(`{"truncated":true}`)
	}
	if a.logPub == nil {
		response.Write(w, r, map[string]any{"accepted": false}, nil)
		return
	}
	now := a.now()
	payload := map[string]any{
		"source": "client", "userId": c.UserID, "level": level, "message": msg,
		"page": req.Page, "detail": req.Detail, "occurredAt": now.UnixMilli(),
	}
	raw, _ := json.Marshal(payload)
	env, _ := json.Marshal(map[string]any{
		"eventId": newEventID(), "eventType": "log.client", "source": "client",
		"occurredAt": now.UnixMilli(), "payload": json.RawMessage(raw),
	})
	if err := a.logPub.Send(r.Context(), topicLogClient, strconv.FormatInt(c.UserID, 10), env); err != nil {
		response.Write(w, r, nil, a.internal(r, "log.client.publish", err))
		return
	}
	response.Write(w, r, map[string]any{"accepted": true}, nil)
}

// handleAdminQueryLogs forwards log queries to the log service.
func (a *App) handleAdminQueryLogs(w http.ResponseWriter, r *http.Request) {
	if a.logQuery == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, "日志服务未接入"))
		return
	}
	q := r.URL.Query()
	parseInt := func(raw string) int64 {
		v, _ := strconv.ParseInt(raw, 10, 64)
		return v
	}
	level := strings.ToLower(strings.TrimSpace(q.Get("level")))
	switch level {
	case "", "debug", "info", "warn", "error":
	default:
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "level 不合法"))
		return
	}
	limit := int32(parseInt(q.Get("limit")))
	if limit <= 0 || limit > defaultQueryMax {
		limit = 50
	}
	resp, err := a.logQuery.QueryLogs(r.Context(), &logpb.QueryLogsReq{
		Category: q.Get("category"), Service: q.Get("service"), Level: level,
		EventType: q.Get("eventType"), Keyword: strings.TrimSpace(q.Get("keyword")),
		UserID: parseInt(q.Get("userId")), TraceID: q.Get("traceId"),
		From: parseInt(q.Get("from")), To: parseInt(q.Get("to")),
		Page: int32(parseInt(q.Get("page"))), PageSize: limit,
	})
	if a.rpcFailed(w, r, "log.QueryLogs", err) {
		return
	}
	response.Write(w, r, resp, nil)
}
