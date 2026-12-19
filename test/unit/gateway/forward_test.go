package gateway_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"fim/pkg/errno"
	"fim/pkg/imdto"
)

func forwardMessageDTO(id, convID int64, msgType int32, content string) *imdto.MessageDTO {
	return &imdto.MessageDTO{
		ID:             id,
		ConversationID: convID,
		Seq:            7,
		SenderID:       2,
		MsgType:        msgType,
		Content:        json.RawMessage(content),
		Status:         0,
		ClientMsgID:    "src-1",
	}
}

func TestGatewayForwardMessageCopiesTextAndClearsReply(t *testing.T) {
	conv := &fakeConvClient{messages: map[int64]*imdto.MessageDTO{
		11: forwardMessageDTO(11, 5, 1, `{"text":"hello"}`),
		100: {ID: 100, ConversationID: 9, SenderID: 1, MsgType: 1,
			Content: json.RawMessage(`{"text":"hello"}`), Status: 0, ClientMsgID: "fwd-1"},
	}}
	h, _ := newGWConv(t, conv, nil)
	auth := h.authed(t, 1, 77)

	env := parseEnv(t, h.do(http.MethodPost, "/api/v1/messages/11/forward", map[string]any{
		"conversationId": 9, "clientMsgId": "fwd-1",
	}, auth))
	mustTrue(t, env.Code == 0, "forward text: %+v", env)
	if conv.lastSend == nil {
		t.Fatal("expected conversation.SendMessage call")
	}
	mustTrue(t, conv.lastSend.ConversationID == 9 && conv.lastSend.SenderID == 1, "send req=%+v", conv.lastSend)
	mustTrue(t, conv.lastSend.MsgType == 1 && string(conv.lastSend.Content) == `{"text":"hello"}`, "content=%s", conv.lastSend.Content)
	mustTrue(t, conv.lastSend.ReplyToID == 0, "forward must not keep replyToId")
	var out imdto.MessageDTO
	decodeData(t, env, &out)
	mustTrue(t, out.ID == 100 && out.ConversationID == 9, "out=%+v", out)
}

func TestGatewayForwardMessagePreservesRichMediaContent(t *testing.T) {
	conv := &fakeConvClient{messages: map[int64]*imdto.MessageDTO{
		12: forwardMessageDTO(12, 5, 3, `{"fileId":9,"name":"a.pdf","size":10,"mime":"application/pdf"}`),
		100: {ID: 100, ConversationID: 9, SenderID: 1, MsgType: 3,
			Content: json.RawMessage(`{"fileId":9,"name":"a.pdf","size":10,"mime":"application/pdf"}`), Status: 0},
	}}
	h, _ := newGWConv(t, conv, nil)
	auth := h.authed(t, 1, 77)

	env := parseEnv(t, h.do(http.MethodPost, "/api/v1/messages/12/forward", map[string]any{
		"conversationId": 9, "clientMsgId": "fwd-rich",
	}, auth))
	mustTrue(t, env.Code == 0, "forward rich: %+v", env)
	mustTrue(t, conv.lastSend != nil && conv.lastSend.MsgType == 3, "send=%+v", conv.lastSend)
	mustTrue(t, string(conv.lastSend.Content) == `{"fileId":9,"name":"a.pdf","size":10,"mime":"application/pdf"}`, "content=%s", conv.lastSend.Content)
}

func TestGatewayForwardMessageRejectsInvalidRequestsAndSources(t *testing.T) {
	tests := []struct {
		name    string
		conv    *fakeConvClient
		message int64
		body    map[string]any
		want    errno.Code
	}{
		{
			name: "invalid target conversation", conv: &fakeConvClient{},
			message: 11, body: map[string]any{"conversationId": 0, "clientMsgId": "fwd-1"},
			want: errno.InvalidParam,
		},
		{
			name: "blank clientMsgId", conv: &fakeConvClient{},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": "  "},
			want: errno.InvalidParam,
		},
		{
			name: "overlong clientMsgId", conv: &fakeConvClient{},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": strings.Repeat("a", 65)},
			want: errno.InvalidParam,
		},
		{
			name: "source lookup forbidden", conv: &fakeConvClient{getErr: errno.New(errno.NotConversationMember, "")},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": "fwd-1"},
			want: errno.NotConversationMember,
		},
		{
			name: "missing source message", conv: &fakeConvClient{messages: map[int64]*imdto.MessageDTO{11: nil}},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": "fwd-1"},
			want: errno.MessageNotFound,
		},
		{
			name: "recalled source message", conv: &fakeConvClient{messages: map[int64]*imdto.MessageDTO{
				11: {ID: 11, ConversationID: 5, MsgType: 1, Status: 1, Content: json.RawMessage(`{"text":"hi"}`)},
			}},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": "fwd-1"},
			want: errno.InvalidParam,
		},
		{
			name: "recall tip cannot forward", conv: &fakeConvClient{messages: map[int64]*imdto.MessageDTO{
				11: {ID: 11, ConversationID: 5, MsgType: 6, Status: 0, Content: json.RawMessage(`{}`)},
			}},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": "fwd-1"},
			want: errno.InvalidParam,
		},
		{
			name: "system tip cannot forward", conv: &fakeConvClient{messages: map[int64]*imdto.MessageDTO{
				11: {ID: 11, ConversationID: 5, MsgType: 7, Status: 0, Content: json.RawMessage(`{"text":"sys"}`)},
			}},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": "fwd-1"},
			want: errno.InvalidParam,
		},
		{
			name: "call record cannot forward", conv: &fakeConvClient{messages: map[int64]*imdto.MessageDTO{
				11: {ID: 11, ConversationID: 5, MsgType: 8, Status: 0, Content: json.RawMessage(`{}`)},
			}},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": "fwd-1"},
			want: errno.InvalidParam,
		},
		{
			name: "target send rejected", conv: &fakeConvClient{
				messages: map[int64]*imdto.MessageDTO{11: forwardMessageDTO(11, 5, 1, `{"text":"hi"}`)},
				sendErr:  errno.New(errno.NotConversationMember, ""),
			},
			message: 11, body: map[string]any{"conversationId": 9, "clientMsgId": "fwd-1"},
			want: errno.NotConversationMember,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, _ := newGWConv(t, tt.conv, nil)
			auth := h.authed(t, 1, 77)
			env := parseEnv(t, h.do(http.MethodPost, "/api/v1/messages/"+strconv.FormatInt(tt.message, 10)+"/forward", tt.body, auth))
			if env.Code != int(tt.want) {
				t.Fatalf("code=%d want %d env=%+v", env.Code, tt.want, env)
			}
		})
	}
}
