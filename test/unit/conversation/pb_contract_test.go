package conversation_test

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/grpc"

	convpb "fim/app/conversation/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/rpcx"
)

type convRegistrar struct{ desc *grpc.ServiceDesc }

func (r *convRegistrar) RegisterService(d *grpc.ServiceDesc, _ any)  { r.desc = d }
func (r *convRegistrar) GetServiceInfo() map[string]grpc.ServiceInfo { return nil }

type dummyConvServer struct{}

func (dummyConvServer) SendMessage(context.Context, *convpb.SendMessageReq) (*convpb.SendMessageResp, error) {
	return &convpb.SendMessageResp{}, nil
}
func (dummyConvServer) RecallMessage(context.Context, *convpb.RecallMessageReq) (*convpb.RecallMessageResp, error) {
	return &convpb.RecallMessageResp{}, nil
}
func (dummyConvServer) EditMessage(context.Context, *convpb.EditMessageReq) (*convpb.EditMessageResp, error) {
	return &convpb.EditMessageResp{}, nil
}
func (dummyConvServer) MarkRead(context.Context, *convpb.MarkReadReq) (*convpb.MarkReadResp, error) {
	return &convpb.MarkReadResp{}, nil
}
func (dummyConvServer) SyncMessages(context.Context, *convpb.SyncMessagesReq) (*convpb.SyncMessagesResp, error) {
	return &convpb.SyncMessagesResp{}, nil
}
func (dummyConvServer) ListMessages(context.Context, *convpb.ListMessagesReq) (*convpb.ListMessagesResp, error) {
	return &convpb.ListMessagesResp{}, nil
}
func (dummyConvServer) ListConversations(context.Context, *convpb.ListConversationsReq) (*convpb.ListConversationsResp, error) {
	return &convpb.ListConversationsResp{}, nil
}
func (dummyConvServer) CreateSingleConversation(context.Context, *convpb.CreateSingleConversationReq) (*convpb.CreateSingleConversationResp, error) {
	return &convpb.CreateSingleConversationResp{}, nil
}
func (dummyConvServer) PinConversation(context.Context, *convpb.PinConversationReq) (*convpb.PinConversationResp, error) {
	return &convpb.PinConversationResp{}, nil
}
func (dummyConvServer) DeleteConversation(context.Context, *convpb.DeleteConversationReq) (*convpb.DeleteConversationResp, error) {
	return &convpb.DeleteConversationResp{}, nil
}
func (dummyConvServer) GetMessage(context.Context, *convpb.GetMessageReq) (*convpb.GetMessageResp, error) {
	return &convpb.GetMessageResp{}, nil
}
func (dummyConvServer) CreateGroupConversation(context.Context, *convpb.CreateGroupConversationReq) (*convpb.CreateGroupConversationResp, error) {
	return &convpb.CreateGroupConversationResp{}, nil
}
func (dummyConvServer) DisbandGroupConversation(context.Context, *convpb.DisbandGroupConversationReq) (*convpb.DisbandGroupConversationResp, error) {
	return &convpb.DisbandGroupConversationResp{}, nil
}
func (dummyConvServer) ListMemberIDs(context.Context, *convpb.ListMemberIDsReq) (*convpb.ListMemberIDsResp, error) {
	return &convpb.ListMemberIDsResp{}, nil
}
func (dummyConvServer) AppendCallRecord(context.Context, *convpb.AppendCallRecordReq) (*convpb.AppendCallRecordResp, error) {
	return &convpb.AppendCallRecordResp{}, nil
}
func (dummyConvServer) CanAccessFile(context.Context, *convpb.CanAccessFileReq) (*convpb.CanAccessFileResp, error) {
	return &convpb.CanAccessFileResp{}, nil
}
func (dummyConvServer) IsFileReferenced(context.Context, *convpb.IsFileReferencedReq) (*convpb.IsFileReferencedResp, error) {
	return &convpb.IsFileReferencedResp{}, nil
}
func (dummyConvServer) ListChatFiles(context.Context, *convpb.ListChatFilesReq) (*convpb.ListChatFilesResp, error) {
	return &convpb.ListChatFilesResp{}, nil
}
func (dummyConvServer) AddFavorite(context.Context, *convpb.AddFavoriteReq) (*convpb.AddFavoriteResp, error) {
	return &convpb.AddFavoriteResp{}, nil
}
func (dummyConvServer) ListFavorites(context.Context, *convpb.ListFavoritesReq) (*convpb.ListFavoritesResp, error) {
	return &convpb.ListFavoritesResp{}, nil
}
func (dummyConvServer) DeleteFavorite(context.Context, *convpb.DeleteFavoriteReq) (*convpb.DeleteFavoriteResp, error) {
	return &convpb.DeleteFavoriteResp{}, nil
}

func TestConversationServiceDescriptorAndRespBase(t *testing.T) {
	reg := &convRegistrar{}
	convpb.RegisterConversationServer(reg, dummyConvServer{})
	if reg.desc == nil || reg.desc.ServiceName != "fim.conversation.Conversation" || len(reg.desc.Methods) != 21 {
		t.Fatalf("unexpected conversation descriptor: %+v", reg.desc)
	}
	envs := []rpcx.Envelope{
		&convpb.SendMessageResp{}, &convpb.RecallMessageResp{}, &convpb.EditMessageResp{}, &convpb.MarkReadResp{},
		&convpb.SyncMessagesResp{}, &convpb.ListMessagesResp{}, &convpb.ListConversationsResp{},
		&convpb.CreateSingleConversationResp{}, &convpb.PinConversationResp{},
		&convpb.DeleteConversationResp{}, &convpb.GetMessageResp{},
	}
	for _, env := range envs {
		if env.RespBase() == nil {
			t.Fatalf("%T nil RespBase", env)
		}
		env.RespBase().SetError(errno.New(errno.InvalidParam, "bad"))
		if errno.CodeOf(env.RespBase().Err()) != errno.InvalidParam {
			t.Fatalf("%T error not preserved", env)
		}
	}
}

func TestConversationHandlersDecodeFailureAndTypeMismatch(t *testing.T) {
	desc := convpb.ConversationServiceDesc
	for _, m := range desc.Methods {
		out, err := m.Handler(dummyConvServer{}, context.Background(), func(any) error { return errors.New("decode") }, nil)
		if err != nil || errno.CodeOf(out.(rpcx.Envelope).RespBase().Err()) != errno.InvalidParam {
			t.Fatalf("%s decode failure: out=%v err=%v", m.MethodName, out, err)
		}
		out, err = m.Handler(struct{}{}, context.Background(), func(any) error { return nil }, nil)
		if err != nil || errno.CodeOf(out.(rpcx.Envelope).RespBase().Err()) != errno.InternalError {
			t.Fatalf("%s type mismatch: out=%v err=%v", m.MethodName, out, err)
		}
		out, err = m.Handler(dummyConvServer{}, context.Background(), func(any) error { return nil }, nil)
		if err != nil || out == nil {
			t.Fatalf("%s success decode: out=%v err=%v", m.MethodName, out, err)
		}
	}
}
