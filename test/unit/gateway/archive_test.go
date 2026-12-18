package gateway_test

import (
	"net/http"
	"testing"

	"fim/pkg/errno"
)

// TestChatFilesEndpoint 覆盖聊天文件查询的参数校验与响应投影。
func TestChatFilesEndpoint(t *testing.T) {
	h, conv := newGWConv(t, &fakeConvClient{}, nil)
	auth := h.authed(t, 1, 77)

	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/chat-files?limit=5&keyword=spec&beforeId=9", nil, auth))
	mustTrue(t, env.Code == 0, "chat files: %+v", env)
	mustTrue(t, conv.lastChatFiles.UserID == 1 && conv.lastChatFiles.Limit == 5, "req=%+v", conv.lastChatFiles)
	mustTrue(t, conv.lastChatFiles.Keyword == "spec" && conv.lastChatFiles.BeforeID == 9, "req=%+v", conv.lastChatFiles)

	var page struct {
		Items []struct {
			MessageID      int64 `json:"messageId"`
			ConversationID int64 `json:"conversationId"`
			MsgType        int32 `json:"msgType"`
			Content        any   `json:"content"`
		} `json:"items"`
		HasMore    bool  `json:"hasMore"`
		NextCursor int64 `json:"nextCursor"`
	}
	decodeData(t, env, &page)
	mustTrue(t, len(page.Items) == 1 && page.Items[0].MessageID == 11, "items=%+v", page.Items)
	mustTrue(t, page.HasMore && page.NextCursor == 11, "page=%+v", page)
	mustTrue(t, page.Items[0].Content != nil, "content snapshot lost")

	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/chat-files?conversationId=-1", nil, auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "negative conversation: %+v", env)

	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/chat-files?limit=-2", nil, auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "negative limit: %+v", env)

	conv.listErr = errno.New(errno.InternalError, "")
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/chat-files", nil, auth))
	mustTrue(t, env.Code == int(errno.InternalError), "rpc failure: %+v", env)
	conv.listErr = nil
}

// TestFavoritesEndpoints 覆盖收藏的新增/列表/删除与错误分支。
func TestFavoritesEndpoints(t *testing.T) {
	h, conv := newGWConv(t, &fakeConvClient{}, nil)
	auth := h.authed(t, 1, 77)

	env := parseEnv(t, h.do(http.MethodPost, "/api/v1/favorites", map[string]any{"messageId": 11}, auth))
	mustTrue(t, env.Code == 0, "add favorite: %+v", env)
	mustTrue(t, conv.lastAddFav.MessageID == 11 && conv.lastAddFav.UserID == 1, "req=%+v", conv.lastAddFav)

	var added struct {
		Favorite struct {
			FavoriteID int64 `json:"favoriteId"`
			MessageID  int64 `json:"messageId"`
		} `json:"favorite"`
	}
	decodeData(t, env, &added)
	mustTrue(t, added.Favorite.FavoriteID == 31 && added.Favorite.MessageID == 11, "favorite=%+v", added)

	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/favorites", "{bad", auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "decode failure: %+v", env)

	// messageId 非正数必须在网关拦截，不向会话服务发起 RPC。
	env = parseEnv(t, h.do(http.MethodPost, "/api/v1/favorites", map[string]any{"messageId": 0}, auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "zero messageId: %+v", env)
	mustTrue(t, conv.lastAddFav.MessageID == 11, "rpc should not be called again: %+v", conv.lastAddFav)

	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/favorites?limit=10", nil, auth))
	mustTrue(t, env.Code == 0, "list favorites: %+v", env)
	mustTrue(t, conv.lastListFav.UserID == 1 && conv.lastListFav.Limit == 10, "req=%+v", conv.lastListFav)

	var list struct {
		Items []struct {
			FavoriteID int64 `json:"favoriteId"`
		} `json:"items"`
		HasMore bool `json:"hasMore"`
	}
	decodeData(t, env, &list)
	mustTrue(t, len(list.Items) == 1 && list.Items[0].FavoriteID == 31, "items=%+v", list.Items)

	env = parseEnv(t, h.do(http.MethodDelete, "/api/v1/favorites/31", nil, auth))
	mustTrue(t, env.Code == 0, "delete favorite: %+v", env)
	mustTrue(t, conv.lastDelFav.FavoriteID == 31, "req=%+v", conv.lastDelFav)

	env = parseEnv(t, h.do(http.MethodDelete, "/api/v1/favorites/0", nil, auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "invalid id: %+v", env)

	conv.listErr = errno.New(errno.FavoriteNotFound, "")
	env = parseEnv(t, h.do(http.MethodDelete, "/api/v1/favorites/32", nil, auth))
	mustTrue(t, env.Code == int(errno.FavoriteNotFound), "rpc failure: %+v", env)
	conv.listErr = nil

	// 未登录必须被网关拦截。
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/favorites", nil, nil))
	mustTrue(t, env.Code == int(errno.Unauthorized), "unauthenticated: %+v", env)
}
