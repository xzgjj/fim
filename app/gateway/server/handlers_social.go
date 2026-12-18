package server

import (
	"net/http"
	"strconv"

	"github.com/redis/go-redis/v9"

	"fim/app/gateway/response"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/redisx"
)

type publicUserView struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Signature    string `json:"signature"`
}

type friendViewItem struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Alias        string `json:"alias"`
	Online       bool   `json:"online"`
	BlockedByMe  bool   `json:"blockedByMe"`
}

type applyFriendReq struct {
	ToUserID int64  `json:"toUserId"`
	Message  string `json:"message"`
}

type handleFriendReq struct {
	Action string `json:"action"`
}

func maskAccount(account string) string {
	runes := []rune(account)
	if len(runes) == 0 {
		return ""
	}
	if len(runes) <= 2 {
		return string(runes[0]) + "*"
	}
	return string(runes[0]) + "***" + string(runes[len(runes)-1])
}

func parsePageParams(r *http.Request) (int32, int32, error) {
	page, err := parseOptionalInt64(r.URL.Query().Get("page"))
	if err != nil {
		return 0, 0, err
	}
	size, err := parseLimit(r.URL.Query().Get("pageSize"))
	if err != nil {
		return 0, 0, err
	}
	return int32(page), size, nil
}

func (a *App) socialCaller(w http.ResponseWriter, r *http.Request) (int64, bool) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return 0, false
	}
	return caller.UserID, true
}

func (a *App) socialPathCaller(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	uid, ok := a.socialCaller(w, r)
	if !ok {
		return 0, 0, false
	}
	pid, err := pathID(r, "id")
	if err != nil {
		response.Write(w, r, nil, err)
		return 0, 0, false
	}
	return uid, pid, true
}
func (a *App) handleSearchUsers(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.socialCaller(w, r)
	if !ok {
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.users.SearchUsers(r.Context(), &userpb.SearchUsersReq{
		ViewerID: uid, Keyword: r.URL.Query().Get("keyword"), Limit: limit,
	})
	if a.rpcFailed(w, r, "user.SearchUsers", rpcErr) {
		return
	}
	items := make([]publicUserView, 0, len(resp.Users))
	for _, u := range resp.Users {
		items = append(items, publicUserView{
			UserID: u.UserID, Account: u.Account, Nickname: u.Nickname,
			AvatarFileID: u.AvatarFileID, Signature: u.Signature,
		})
	}
	response.Write(w, r, map[string]any{"items": items}, nil)
}

func (a *App) handleListFriends(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.socialCaller(w, r)
	if !ok {
		return
	}
	page, size, err := parsePageParams(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.users.ListFriends(r.Context(), &userpb.ListFriendsReq{UserID: uid, Page: page, PageSize: size})
	if a.rpcFailed(w, r, "user.ListFriends", rpcErr) {
		return
	}
	ids := make([]int64, 0, len(resp.Items))
	for _, f := range resp.Items {
		ids = append(ids, f.UserID)
	}
	online := a.presenceBatch(r, ids)
	items := make([]friendViewItem, 0, len(resp.Items))
	for _, f := range resp.Items {
		items = append(items, friendViewItem{
			UserID: f.UserID, Account: f.Account, Nickname: f.Nickname,
			AvatarFileID: f.AvatarFileID, Alias: f.Alias, Online: online[f.UserID],
			BlockedByMe: f.BlockedByMe,
		})
	}
	response.Write(w, r, map[string]any{"items": items, "hasMore": resp.HasMore}, nil)
}

// presenceBatch checks im:presence:{id} for all friends in one Redis pipeline.
func (a *App) presenceBatch(r *http.Request, ids []int64) map[int64]bool {
	out := make(map[int64]bool, len(ids))
	if a.rdb == nil || len(ids) == 0 {
		return out
	}
	pipe := a.rdb.Pipeline()
	cmds := make([]*redis.IntCmd, 0, len(ids))
	for _, id := range ids {
		cmds = append(cmds, pipe.Exists(r.Context(), redisx.PresenceKey(id)))
	}
	if _, err := pipe.Exec(r.Context()); err != nil {
		a.logger.Warn("presence batch failed", "error", err)
		return out
	}
	for i, c := range cmds {
		if n, err := c.Result(); err == nil && n > 0 {
			out[ids[i]] = true
		}
	}
	return out
}

func (a *App) handleListFriendRequests(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.socialCaller(w, r)
	if !ok {
		return
	}
	page, size, err := parsePageParams(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	reqType := r.URL.Query().Get("type")
	if reqType == "" {
		reqType = "received"
	}
	var status *int32
	if raw := r.URL.Query().Get("status"); raw != "" {
		v, pErr := strconv.ParseInt(raw, 10, 32)
		if pErr != nil {
			response.Write(w, r, nil, errno.New(errno.InvalidParam, "status 不合法"))
			return
		}
		s := int32(v)
		status = &s
	}
	resp, rpcErr := a.users.ListFriendRequests(r.Context(), &userpb.ListFriendRequestsReq{
		UserID: uid, Type: reqType, Status: status, Page: page, PageSize: size,
	})
	if a.rpcFailed(w, r, "user.ListFriendRequests", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Items, "hasMore": resp.HasMore}, nil)
}

func (a *App) handleApplyFriend(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.socialCaller(w, r)
	if !ok {
		return
	}
	var req applyFriendReq
	if !decodeBody(w, r, &req) {
		return
	}
	resp, rpcErr := a.users.ApplyFriend(r.Context(), &userpb.ApplyFriendReq{
		FromUserID: uid, ToUserID: req.ToUserID, Message: req.Message,
	})
	if a.rpcFailed(w, r, "user.ApplyFriend", rpcErr) {
		return
	}
	response.Write(w, r, map[string]int64{"requestId": resp.RequestID}, nil)
}

func (a *App) handleHandleFriendRequest(w http.ResponseWriter, r *http.Request) {
	uid, reqID, ok := a.socialPathCaller(w, r)
	if !ok {
		return
	}
	var req handleFriendReq
	if !decodeBody(w, r, &req) {
		return
	}
	resp, rpcErr := a.users.HandleFriendRequest(r.Context(), &userpb.HandleFriendRequestReq{
		UserID: uid, RequestID: reqID, Action: req.Action,
	})
	if a.rpcFailed(w, r, "user.HandleFriendRequest", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"requestId": resp.RequestID, "status": resp.Status}, nil)
}

func (a *App) handleCancelFriendRequest(w http.ResponseWriter, r *http.Request) {
	uid, reqID, ok := a.socialPathCaller(w, r)
	if !ok {
		return
	}
	if _, rpcErr := a.users.CancelFriendRequest(r.Context(), &userpb.CancelFriendRequestReq{
		UserID: uid, RequestID: reqID,
	}); a.rpcFailed(w, r, "user.CancelFriendRequest", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handleDeleteFriend(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.socialCaller(w, r)
	if !ok {
		return
	}
	fid, err := pathID(r, "friendId")
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if _, rpcErr := a.users.DeleteFriend(r.Context(), &userpb.DeleteFriendReq{
		UserID: uid, FriendID: fid,
	}); a.rpcFailed(w, r, "user.DeleteFriend", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handleBlockUser(w http.ResponseWriter, r *http.Request) {
	uid, target, ok := a.socialPathCaller(w, r)
	if !ok {
		return
	}
	if _, rpcErr := a.users.BlockUser(r.Context(), &userpb.BlockUserReq{
		UserID: uid, TargetID: target,
	}); a.rpcFailed(w, r, "user.BlockUser", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handleUnblockUser(w http.ResponseWriter, r *http.Request) {
	uid, target, ok := a.socialPathCaller(w, r)
	if !ok {
		return
	}
	if _, rpcErr := a.users.UnblockUser(r.Context(), &userpb.UnblockUserReq{
		UserID: uid, TargetID: target,
	}); a.rpcFailed(w, r, "user.UnblockUser", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}
