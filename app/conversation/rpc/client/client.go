// Package client is the typed Conversation RPC client used by gateway.
package client

import (
	"context"
	"time"

	"google.golang.org/grpc"

	"fim/app/conversation/rpc/pb"
	"fim/pkg/rpcx"
)

// Client calls fim.conversation.Conversation over go-zero zRPC + JSON codec.
type Client struct {
	conn *grpc.ClientConn
}

// New dials the direct endpoints.
func New(endpoints []string, timeout time.Duration) (*Client, error) {
	conn, _, err := rpcx.Dial(endpoints, timeout)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn}, nil
}

// Close closes the underlying connection.
func (c *Client) Close() error { return c.conn.Close() }

// SendMessage persists a message and returns its seq/ack data.
func (c *Client) SendMessage(ctx context.Context, req *pb.SendMessageReq) (*pb.SendMessageResp, error) {
	resp := &pb.SendMessageResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodSendMessage, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// RecallMessage recalls a message within the configured window.
func (c *Client) RecallMessage(ctx context.Context, req *pb.RecallMessageReq) (*pb.RecallMessageResp, error) {
	resp := &pb.RecallMessageResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodRecallMessage, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// EditMessage replaces text content within the edit window.
func (c *Client) EditMessage(ctx context.Context, req *pb.EditMessageReq) (*pb.EditMessageResp, error) {
	resp := &pb.EditMessageResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodEditMessage, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// MarkRead advances the read cursor.
func (c *Client) MarkRead(ctx context.Context, req *pb.MarkReadReq) (*pb.MarkReadResp, error) {
	resp := &pb.MarkReadResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodMarkRead, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// SyncMessages catches up afterSeq across conversations.
func (c *Client) SyncMessages(ctx context.Context, req *pb.SyncMessagesReq) (*pb.SyncMessagesResp, error) {
	resp := &pb.SyncMessagesResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodSyncMessages, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListMessages returns reverse-cursor history.
func (c *Client) ListMessages(ctx context.Context, req *pb.ListMessagesReq) (*pb.ListMessagesResp, error) {
	resp := &pb.ListMessagesResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListMessages, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListConversations lists the caller's conversation list.
func (c *Client) ListConversations(ctx context.Context, req *pb.ListConversationsReq) (*pb.ListConversationsResp, error) {
	resp := &pb.ListConversationsResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListConversations, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CreateSingleConversation gets or creates a single chat.
func (c *Client) CreateSingleConversation(ctx context.Context, req *pb.CreateSingleConversationReq) (*pb.CreateSingleConversationResp, error) {
	resp := &pb.CreateSingleConversationResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodCreateSingleConversation, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// PinConversation pins or unpins a conversation.
func (c *Client) PinConversation(ctx context.Context, req *pb.PinConversationReq) (*pb.PinConversationResp, error) {
	resp := &pb.PinConversationResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodPinConversation, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// DeleteConversation hides a conversation for the caller.
func (c *Client) DeleteConversation(ctx context.Context, req *pb.DeleteConversationReq) (*pb.DeleteConversationResp, error) {
	resp := &pb.DeleteConversationResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodDeleteConversation, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// GetMessage fetches one message.
func (c *Client) GetMessage(ctx context.Context, req *pb.GetMessageReq) (*pb.GetMessageResp, error) {
	resp := &pb.GetMessageResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodGetMessage, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CreateGroupConversation creates (or returns) the conversation for a group.
func (c *Client) CreateGroupConversation(ctx context.Context, req *pb.CreateGroupConversationReq) (*pb.CreateGroupConversationResp, error) {
	resp := &pb.CreateGroupConversationResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodCreateGroupConversation, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// DisbandGroupConversation marks a group conversation dissolved.
func (c *Client) DisbandGroupConversation(ctx context.Context, req *pb.DisbandGroupConversationReq) (*pb.DisbandGroupConversationResp, error) {
	resp := &pb.DisbandGroupConversationResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodDisbandGroupConversation, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListMemberIDs pages active member ids of a conversation.
func (c *Client) ListMemberIDs(ctx context.Context, req *pb.ListMemberIDsReq) (*pb.ListMemberIDsResp, error) {
	resp := &pb.ListMemberIDsResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListMemberIDs, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// AppendCallRecord appends the idempotent call record message.
func (c *Client) AppendCallRecord(ctx context.Context, req *pb.AppendCallRecordReq) (*pb.AppendCallRecordResp, error) {
	resp := &pb.AppendCallRecordResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodAppendCallRecord, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CanAccessFile checks whether the user may read the file via conversations.
func (c *Client) CanAccessFile(ctx context.Context, req *pb.CanAccessFileReq) (*pb.CanAccessFileResp, error) {
	resp := &pb.CanAccessFileResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodCanAccessFile, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// IsFileReferenced checks whether any message references the file.
func (c *Client) IsFileReferenced(ctx context.Context, req *pb.IsFileReferencedReq) (*pb.IsFileReferencedResp, error) {
	resp := &pb.IsFileReferencedResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodIsFileReferenced, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListChatFiles 查询用户可读的聊天文件（spec4-7）。
func (c *Client) ListChatFiles(ctx context.Context, req *pb.ListChatFilesReq) (*pb.ListChatFilesResp, error) {
	resp := &pb.ListChatFilesResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListChatFiles, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// AddFavorite 收藏一条消息。
func (c *Client) AddFavorite(ctx context.Context, req *pb.AddFavoriteReq) (*pb.AddFavoriteResp, error) {
	resp := &pb.AddFavoriteResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodAddFavorite, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListFavorites 分页读取收藏。
func (c *Client) ListFavorites(ctx context.Context, req *pb.ListFavoritesReq) (*pb.ListFavoritesResp, error) {
	resp := &pb.ListFavoritesResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodListFavorites, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// DeleteFavorite 删除收藏。
func (c *Client) DeleteFavorite(ctx context.Context, req *pb.DeleteFavoriteReq) (*pb.DeleteFavoriteResp, error) {
	resp := &pb.DeleteFavoriteResp{}
	if err := rpcx.Call(ctx, c.conn, pb.MethodDeleteFavorite, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
