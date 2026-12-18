package server

import (
	"net/http"
	"strings"

	convpb "fim/app/conversation/rpc/pb"
	"fim/app/gateway/response"
	"fim/pkg/errno"
)

// addFavoriteReq 只需要消息 id：收藏归属与快照都由服务端按消息生成。
type addFavoriteReq struct {
	MessageID int64 `json:"messageId"`
}

// handleListChatFiles 返回当前用户可见的聊天文件（图片/文件/语音/视频）。
// GET /api/v1/chat-files?conversationId=&keyword=&beforeId=&limit=
func (a *App) handleListChatFiles(w http.ResponseWriter, r *http.Request) {
	c, ok := a.conversationCaller(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	conversationID, err := parseOptionalInt64(query.Get("conversationId"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	beforeID, err := parseOptionalInt64(query.Get("beforeId"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	limit, err := parseLimit(query.Get("limit"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.conv.ListChatFiles(r.Context(), &convpb.ListChatFilesReq{
		UserID:         c.userID,
		ConversationID: conversationID,
		Keyword:        strings.TrimSpace(query.Get("keyword")),
		BeforeID:       beforeID,
		Limit:          limit,
	})
	if a.rpcFailed(w, r, "conversation.ListChatFiles", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{
		"items":      resp.Items,
		"hasMore":    resp.HasMore,
		"nextCursor": resp.NextCursor,
	}, nil)
}

// handleListFavorites 分页读取收藏。
func (a *App) handleListFavorites(w http.ResponseWriter, r *http.Request) {
	c, ok := a.conversationCaller(w, r)
	if !ok {
		return
	}
	cursor, err := parseOptionalInt64(r.URL.Query().Get("cursor"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	limit, err := parseLimit(r.URL.Query().Get("limit"))
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, rpcErr := a.conv.ListFavorites(r.Context(), &convpb.ListFavoritesReq{
		UserID: c.userID, Cursor: cursor, Limit: limit,
	})
	if a.rpcFailed(w, r, "conversation.ListFavorites", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{
		"items":      resp.Items,
		"hasMore":    resp.HasMore,
		"nextCursor": resp.NextCursor,
	}, nil)
}

// handleAddFavorite 收藏一条消息（幂等）。
func (a *App) handleAddFavorite(w http.ResponseWriter, r *http.Request) {
	c, ok := a.conversationCaller(w, r)
	if !ok {
		return
	}
	var body addFavoriteReq
	if !decodeBody(w, r, &body) {
		return
	}
	if body.MessageID <= 0 {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "messageId 不合法"))
		return
	}
	resp, rpcErr := a.conv.AddFavorite(r.Context(), &convpb.AddFavoriteReq{
		UserID: c.userID, MessageID: body.MessageID,
	})
	if a.rpcFailed(w, r, "conversation.AddFavorite", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"favorite": resp.Favorite}, nil)
}

// handleDeleteFavorite 删除自己的收藏。
func (a *App) handleDeleteFavorite(w http.ResponseWriter, r *http.Request) {
	c, ok := a.conversationCaller(w, r)
	if !ok {
		return
	}
	id, ok := pathIDOrWrite(w, r)
	if !ok {
		return
	}
	resp, rpcErr := a.conv.DeleteFavorite(r.Context(), &convpb.DeleteFavoriteReq{
		UserID: c.userID, FavoriteID: id,
	})
	if a.rpcFailed(w, r, "conversation.DeleteFavorite", rpcErr) {
		return
	}
	response.Write(w, r, map[string]any{"favoriteId": resp.FavoriteID}, nil)
}
