package server

import (
	"net/http"
	"strconv"

	"fim/app/gateway/response"
	grouppb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
)

type createGroupReq struct {
	Name         string  `json:"name"`
	AvatarFileID int64   `json:"avatarFileId"`
	MemberIDs    []int64 `json:"memberIds"`
}

type updateGroupReq struct {
	Name         *string `json:"name"`
	AvatarFileID *int64  `json:"avatarFileId"`
}

type inviteMembersReq struct {
	UserIDs []int64 `json:"userIds"`
}

type applyJoinReq struct {
	Message string `json:"message"`
}

type handleJoinReq struct {
	Action string `json:"action"`
}

type setRoleReq struct {
	Role int32 `json:"role"`
}

type muteMemberReq struct {
	Muted   bool  `json:"muted"`
	Minutes int32 `json:"minutes"`
}

type muteAllReq struct {
	Enabled bool `json:"enabled"`
}

type publishNoticeReq struct {
	Content string `json:"content"`
}

func (a *App) groupReady(w http.ResponseWriter, r *http.Request) bool {
	if a.group == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, ""))
		return false
	}
	return true
}

func (a *App) groupCaller(w http.ResponseWriter, r *http.Request) (int64, bool) {
	uid, ok := a.socialCaller(w, r)
	if !ok || !a.groupReady(w, r) {
		return 0, false
	}
	return uid, true
}
func (a *App) groupPathCaller(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	uid, ok := a.groupCaller(w, r)
	if !ok {
		return 0, 0, false
	}
	gid, err := pathID(r, "id")
	if err != nil {
		response.Write(w, r, nil, err)
		return 0, 0, false
	}
	return uid, gid, true
}
func parseOptionalStatus(raw string) (*int32, error) {
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return nil, errno.New(errno.InvalidParam, "status 不合法")
	}
	s := int32(v)
	return &s, nil
}

func (a *App) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.groupCaller(w, r)
	if !ok {
		return
	}
	var body createGroupReq
	if !decodeBody(w, r, &body) {
		return
	}
	resp, rpcErr := a.group.CreateGroup(r.Context(), &grouppb.CreateGroupReq{
		OwnerID: uid, Name: body.Name, Avatar: body.AvatarFileID, MemberIDs: body.MemberIDs,
	})
	if a.rpcFailed(w, r, "group.CreateGroup", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"group": resp.Group}, nil)
}

func (a *App) handleGetGroup(w http.ResponseWriter, r *http.Request) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	resp, rpcErr := a.group.GetGroup(r.Context(), &grouppb.GetGroupReq{ViewerID: uid, GroupID: gid})
	if a.rpcFailed(w, r, "group.GetGroup", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"group": resp.Group}, nil)
}

func (a *App) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	var body updateGroupReq
	if !decodeBody(w, r, &body) {
		return
	}
	resp, rpcErr := a.group.UpdateGroup(r.Context(), &grouppb.UpdateGroupReq{
		OperatorID: uid, GroupID: gid, Name: body.Name, Avatar: body.AvatarFileID,
	})
	if a.rpcFailed(w, r, "group.UpdateGroup", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"group": resp.Group}, nil)
}

func (a *App) handleSearchGroups(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.groupCaller(w, r)
	if !ok {
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.group.SearchGroups(r.Context(), &grouppb.SearchGroupsReq{
		ViewerID: uid, Keyword: r.URL.Query().Get("keyword"), Limit: limit,
	})
	if a.rpcFailed(w, r, "group.SearchGroups", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Items}, nil)
}

func (a *App) handleListMyGroups(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.groupCaller(w, r)
	if !ok {
		return
	}
	page, size, err := parsePageParams(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	groupType := r.URL.Query().Get("type")
	if groupType == "" {
		groupType = "joined"
	}
	resp, rpcErr := a.group.ListMyGroups(r.Context(), &grouppb.ListMyGroupsReq{
		UserID: uid, Type: groupType, Page: page, PageSize: size,
	})
	if a.rpcFailed(w, r, "group.ListMyGroups", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Items, "hasMore": resp.HasMore}, nil)
}

func (a *App) handleListGroupMembers(w http.ResponseWriter, r *http.Request) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	page, size, err := parsePageParams(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.group.ListMembers(r.Context(), &grouppb.ListMembersReq{
		ViewerID: uid, GroupID: gid, Keyword: r.URL.Query().Get("keyword"), Page: page, PageSize: size,
	})
	if a.rpcFailed(w, r, "group.ListMembers", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Items, "hasMore": resp.HasMore}, nil)
}

func (a *App) handleInviteMembers(w http.ResponseWriter, r *http.Request) {
	groupAction(a, w, r, "group.InviteMembers",
		func(uid, gid int64, body *inviteMembersReq) (*grouppb.InviteMembersResp, error) {
			return a.group.InviteMembers(r.Context(), &grouppb.InviteMembersReq{
				OperatorID: uid, GroupID: gid, UserIDs: body.UserIDs,
			})
		},
		func(resp *grouppb.InviteMembersResp) map[string]any {
			return map[string]any{"added": resp.Added}
		})
}

func (a *App) handleApplyJoinGroup(w http.ResponseWriter, r *http.Request) {
	groupAction(a, w, r, "group.ApplyJoin",
		func(uid, gid int64, body *applyJoinReq) (*grouppb.ApplyJoinResp, error) {
			return a.group.ApplyJoin(r.Context(), &grouppb.ApplyJoinReq{
				UserID: uid, GroupID: gid, Message: body.Message,
			})
		},
		func(resp *grouppb.ApplyJoinResp) map[string]any {
			return map[string]any{"requestId": resp.RequestID}
		})
}

// groupAction runs the shared path-param, body decode, RPC error and response
// envelope pipeline for group handlers that take a JSON body.
func groupAction[Req, Resp any](a *App, w http.ResponseWriter, r *http.Request, rpcName string,
	call func(uid, gid int64, body *Req) (*Resp, error),
	render func(*Resp) map[string]any) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	var body Req
	if !decodeBody(w, r, &body) {
		return
	}
	resp, rpcErr := call(uid, gid, &body)
	if a.rpcFailed(w, r, rpcName, rpcErr) {
		return
	}
	response.Write(w, r, render(resp), nil)
}

func (a *App) handleListJoinRequests(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.groupCaller(w, r)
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
	status, err := parseOptionalStatus(r.URL.Query().Get("status"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.group.ListJoinRequests(r.Context(), &grouppb.ListJoinRequestsReq{
		UserID: uid, Type: reqType, Status: status, Page: page, PageSize: size,
	})
	if a.rpcFailed(w, r, "group.ListJoinRequests", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Items, "hasMore": resp.HasMore}, nil)
}

func (a *App) handleHandleJoinRequest(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.groupCaller(w, r)
	if !ok {
		return
	}
	reqID, ok := pathIDOrWrite(w, r)
	if !ok {
		return
	}
	var body handleJoinReq
	if !decodeBody(w, r, &body) {
		return
	}
	resp, rpcErr := a.group.HandleJoinRequest(r.Context(), &grouppb.HandleJoinRequestReq{
		OperatorID: uid, RequestID: reqID, Action: body.Action,
	})
	if a.rpcFailed(w, r, "group.HandleJoinRequest", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"requestId": resp.RequestID, "status": resp.Status}, nil)
}

func pathGroupAndUser(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	gid, err := pathID(r, "id")
	if err != nil {
		response.Write(w, r, nil, err)
		return 0, 0, false
	}
	uid, err := pathID(r, "uid")
	if err != nil {
		response.Write(w, r, nil, err)
		return 0, 0, false
	}
	return gid, uid, true
}

func (a *App) handleKickMember(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.groupCaller(w, r)
	if !ok {
		return
	}
	gid, target, ok := pathGroupAndUser(w, r)
	if !ok {
		return
	}
	if _, rpcErr := a.group.KickMember(r.Context(), &grouppb.KickMemberReq{
		OperatorID: uid, GroupID: gid, TargetID: target,
	}); a.rpcFailed(w, r, "group.KickMember", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handleLeaveGroup(w http.ResponseWriter, r *http.Request) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	if _, rpcErr := a.group.LeaveGroup(r.Context(), &grouppb.LeaveGroupReq{
		UserID: uid, GroupID: gid,
	}); a.rpcFailed(w, r, "group.LeaveGroup", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handleSetMemberRole(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.groupCaller(w, r)
	if !ok {
		return
	}
	gid, target, ok := pathGroupAndUser(w, r)
	if !ok {
		return
	}
	var body setRoleReq
	if !decodeBody(w, r, &body) {
		return
	}
	if _, rpcErr := a.group.SetMemberRole(r.Context(), &grouppb.SetMemberRoleReq{
		OperatorID: uid, GroupID: gid, TargetID: target, Role: body.Role,
	}); a.rpcFailed(w, r, "group.SetMemberRole", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handleMuteMember(w http.ResponseWriter, r *http.Request) {
	uid, ok := a.groupCaller(w, r)
	if !ok {
		return
	}
	gid, target, ok := pathGroupAndUser(w, r)
	if !ok {
		return
	}
	var body muteMemberReq
	if !decodeBody(w, r, &body) {
		return
	}
	if _, rpcErr := a.group.MuteMember(r.Context(), &grouppb.MuteMemberReq{
		OperatorID: uid, GroupID: gid, TargetID: target, Muted: body.Muted, Minutes: body.Minutes,
	}); a.rpcFailed(w, r, "group.MuteMember", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handleMuteAll(w http.ResponseWriter, r *http.Request) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	var body muteAllReq
	if !decodeBody(w, r, &body) {
		return
	}
	if _, rpcErr := a.group.SetMuteAll(r.Context(), &grouppb.SetMuteAllReq{
		OperatorID: uid, GroupID: gid, Enabled: body.Enabled,
	}); a.rpcFailed(w, r, "group.SetMuteAll", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}

func (a *App) handlePublishNotice(w http.ResponseWriter, r *http.Request) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	var body publishNoticeReq
	if !decodeBody(w, r, &body) {
		return
	}
	resp, rpcErr := a.group.PublishNotice(r.Context(), &grouppb.PublishNoticeReq{
		OperatorID: uid, GroupID: gid, Content: body.Content,
	})
	if a.rpcFailed(w, r, "group.PublishNotice", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"notice": resp.Notice}, nil)
}

func (a *App) handleListGroupNotices(w http.ResponseWriter, r *http.Request) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	page, size, err := parsePageParams(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.group.ListNotices(r.Context(), &grouppb.ListNoticesReq{
		ViewerID: uid, GroupID: gid, Page: page, PageSize: size,
	})
	if a.rpcFailed(w, r, "group.ListNotices", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"items": resp.Items, "hasMore": resp.HasMore}, nil)
}

func (a *App) handleDisbandGroup(w http.ResponseWriter, r *http.Request) {
	uid, gid, ok := a.groupPathCaller(w, r)
	if !ok {
		return
	}
	if _, rpcErr := a.group.DisbandGroup(r.Context(), &grouppb.DisbandGroupReq{
		OperatorID: uid, GroupID: gid,
	}); a.rpcFailed(w, r, "group.DisbandGroup", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{}, nil)
}
