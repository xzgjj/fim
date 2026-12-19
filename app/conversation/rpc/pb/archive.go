package pb

import (
	"encoding/json"

	"fim/pkg/rpcx"
)

// ChatFileDTO 描述一条可展示的聊天文件（消息快照）。
// Content 保留富媒体消息原始 JSON（fileId/name/size/mime/duration...），
// 前端直接复用消息气泡的字段解析，避免两套字段定义。
type ChatFileDTO struct {
	MessageID      int64           `json:"messageId"`
	ConversationID int64           `json:"conversationId"`
	SenderID       int64           `json:"senderId"`
	MsgType        int32           `json:"msgType"`
	Content        json.RawMessage `json:"content"`
	CreatedAt      int64           `json:"createdAt"`
}

// ListChatFilesReq 查询用户可读的聊天文件。
type ListChatFilesReq struct {
	UserID         int64  `json:"userId"`
	ConversationID int64  `json:"conversationId,omitempty"`
	Keyword        string `json:"keyword,omitempty"`
	BeforeID       int64  `json:"beforeId,omitempty"`
	Limit          int32  `json:"limit,omitempty"`
}

// ListChatFilesResp 返回倒序文件列表。
type ListChatFilesResp struct {
	rpcx.Base
	Items      []ChatFileDTO `json:"items"`
	HasMore    bool          `json:"hasMore"`
	NextCursor int64         `json:"nextCursor"`
}

// RespBase implements rpcx.Envelope.
func (r *ListChatFilesResp) RespBase() *rpcx.Base { return &r.Base }

// FavoriteDTO 是一条收藏快照。
type FavoriteDTO struct {
	FavoriteID     int64           `json:"favoriteId"`
	MessageID      int64           `json:"messageId"`
	ConversationID int64           `json:"conversationId"`
	SenderID       int64           `json:"senderId"`
	MsgType        int32           `json:"msgType"`
	Content        json.RawMessage `json:"content"`
	CreatedAt      int64           `json:"createdAt"`
}

// AddFavoriteReq 收藏一条消息（内容由服务端按消息快照写入）。
type AddFavoriteReq struct {
	UserID    int64 `json:"userId"`
	MessageID int64 `json:"messageId"`
}

// AddFavoriteResp 返回收藏后的快照。
type AddFavoriteResp struct {
	rpcx.Base
	Favorite *FavoriteDTO `json:"favorite"`
}

// RespBase implements rpcx.Envelope.
func (r *AddFavoriteResp) RespBase() *rpcx.Base { return &r.Base }

// ListFavoritesReq 分页读取收藏。
type ListFavoritesReq struct {
	UserID int64 `json:"userId"`
	Cursor int64 `json:"cursor,omitempty"`
	Limit  int32 `json:"limit,omitempty"`
}

// ListFavoritesResp 返回倒序收藏列表。
type ListFavoritesResp struct {
	rpcx.Base
	Items      []FavoriteDTO `json:"items"`
	HasMore    bool          `json:"hasMore"`
	NextCursor int64         `json:"nextCursor"`
}

// RespBase implements rpcx.Envelope.
func (r *ListFavoritesResp) RespBase() *rpcx.Base { return &r.Base }

// DeleteFavoriteReq 删除自己的收藏。
type DeleteFavoriteReq struct {
	UserID     int64 `json:"userId"`
	FavoriteID int64 `json:"favoriteId"`
}

// DeleteFavoriteResp 删除成功返回被删除的 id。
type DeleteFavoriteResp struct {
	rpcx.Base
	FavoriteID int64 `json:"favoriteId"`
}

// RespBase implements rpcx.Envelope.
func (r *DeleteFavoriteResp) RespBase() *rpcx.Base { return &r.Base }

func newListChatFilesResp() *ListChatFilesResp   { return &ListChatFilesResp{} }
func newAddFavoriteResp() *AddFavoriteResp       { return &AddFavoriteResp{} }
func newListFavoritesResp() *ListFavoritesResp   { return &ListFavoritesResp{} }
func newDeleteFavoriteResp() *DeleteFavoriteResp { return &DeleteFavoriteResp{} }
