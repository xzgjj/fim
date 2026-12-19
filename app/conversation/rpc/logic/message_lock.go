package logic

import (
	"context"

	"fim/app/conversation/rpc/model"
	"fim/pkg/errno"
)

// lockConversationAndMessage acquires write locks in the global order
// conversation -> message and rejects dissolved conversations / cross-conversation
// message ids before callers apply recall or edit specific rules.
func (s *Service) lockConversationAndMessage(ctx context.Context, tx model.Store, convID, msgID uint64) (*model.Conversation, *model.Message, error) {
	conv, err := tx.LockConversation(ctx, convID)
	if err != nil {
		return nil, nil, s.storeErr("lock conversation", err, errno.ConversationNotFound)
	}
	if conv.Status != model.ConversationNormal {
		return nil, nil, errno.New(errno.ConversationNotFound, "会话已解散")
	}
	msg, err := tx.LockMessage(ctx, msgID)
	if err != nil {
		return nil, nil, s.storeErr("lock message", err, errno.MessageNotFound)
	}
	if msg.ConversationID != convID {
		return nil, nil, errno.New(errno.MessageNotFound, "消息不存在")
	}
	return conv, msg, nil
}
