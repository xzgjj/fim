package gateway_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	authpb "fim/app/auth/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
	"fim/pkg/rpcboot"
	"fim/pkg/rpccodec"
	"fim/pkg/rpcx"
)

type contractRegistrar struct {
	desc *grpc.ServiceDesc
}

func (r *contractRegistrar) RegisterService(d *grpc.ServiceDesc, _ any)  { r.desc = d }
func (r *contractRegistrar) GetServiceInfo() map[string]grpc.ServiceInfo { return nil }

type contractAuthServer struct{ err error }

func (s *contractAuthServer) Register(context.Context, *authpb.RegisterReq) (*authpb.RegisterResp, error) {
	return &authpb.RegisterResp{UserID: 7}, s.err
}
func (s *contractAuthServer) Login(context.Context, *authpb.LoginReq) (*authpb.LoginResp, error) {
	return &authpb.LoginResp{AccessToken: "a"}, s.err
}
func (s *contractAuthServer) Refresh(context.Context, *authpb.RefreshReq) (*authpb.RefreshResp, error) {
	return &authpb.RefreshResp{AccessToken: "a"}, s.err
}
func (s *contractAuthServer) Logout(context.Context, *authpb.LogoutReq) (*authpb.LogoutResp, error) {
	return &authpb.LogoutResp{}, s.err
}
func (s *contractAuthServer) ListSessions(context.Context, *authpb.ListSessionsReq) (*authpb.ListSessionsResp, error) {
	return &authpb.ListSessionsResp{}, s.err
}
func (s *contractAuthServer) KickSession(context.Context, *authpb.KickSessionReq) (*authpb.KickSessionResp, error) {
	return &authpb.KickSessionResp{}, s.err
}
func (s *contractAuthServer) CreateWsTicket(context.Context, *authpb.CreateWsTicketReq) (*authpb.CreateWsTicketResp, error) {
	return &authpb.CreateWsTicketResp{Ticket: "t"}, s.err
}
func (s *contractAuthServer) CheckToken(context.Context, *authpb.CheckTokenReq) (*authpb.CheckTokenResp, error) {
	return &authpb.CheckTokenResp{Valid: true}, s.err
}
func (s *contractAuthServer) BanAccount(context.Context, *authpb.BanAccountReq) (*authpb.BanAccountResp, error) {
	return &authpb.BanAccountResp{RevokedCount: 1}, s.err
}

type contractUserServer struct{ err error }

func (s *contractUserServer) IsBlockedBatch(context.Context, *userpb.IsBlockedBatchReq) (*userpb.IsBlockedBatchResp, error) {
	return &userpb.IsBlockedBatchResp{}, s.err
}

func (s *contractUserServer) CreateUser(context.Context, *userpb.CreateUserReq) (*userpb.CreateUserResp, error) {
	return &userpb.CreateUserResp{}, s.err
}
func (s *contractUserServer) GetUser(context.Context, *userpb.GetUserReq) (*userpb.GetUserResp, error) {
	return &userpb.GetUserResp{User: &userpb.UserDTO{UserID: 7}}, s.err
}
func (s *contractUserServer) UpdateUser(context.Context, *userpb.UpdateUserReq) (*userpb.UpdateUserResp, error) {
	return &userpb.UpdateUserResp{}, s.err
}
func (s *contractUserServer) ListFriendIDs(context.Context, *userpb.ListFriendIDsReq) (*userpb.ListFriendIDsResp, error) {
	return &userpb.ListFriendIDsResp{UserIDs: []int64{}}, s.err
}
func (s *contractUserServer) GetUsers(context.Context, *userpb.GetUsersReq) (*userpb.GetUsersResp, error) {
	return &userpb.GetUsersResp{}, s.err
}
func (s *contractUserServer) SearchUsers(context.Context, *userpb.SearchUsersReq) (*userpb.SearchUsersResp, error) {
	return &userpb.SearchUsersResp{}, s.err
}
func (s *contractUserServer) ApplyFriend(context.Context, *userpb.ApplyFriendReq) (*userpb.ApplyFriendResp, error) {
	return &userpb.ApplyFriendResp{}, s.err
}
func (s *contractUserServer) HandleFriendRequest(context.Context, *userpb.HandleFriendRequestReq) (*userpb.HandleFriendRequestResp, error) {
	return &userpb.HandleFriendRequestResp{}, s.err
}
func (s *contractUserServer) ListFriendRequests(context.Context, *userpb.ListFriendRequestsReq) (*userpb.ListFriendRequestsResp, error) {
	return &userpb.ListFriendRequestsResp{}, s.err
}
func (s *contractUserServer) CancelFriendRequest(context.Context, *userpb.CancelFriendRequestReq) (*userpb.CancelFriendRequestResp, error) {
	return &userpb.CancelFriendRequestResp{}, s.err
}
func (s *contractUserServer) DeleteFriend(context.Context, *userpb.DeleteFriendReq) (*userpb.DeleteFriendResp, error) {
	return &userpb.DeleteFriendResp{}, s.err
}
func (s *contractUserServer) ListFriends(context.Context, *userpb.ListFriendsReq) (*userpb.ListFriendsResp, error) {
	return &userpb.ListFriendsResp{}, s.err
}
func (s *contractUserServer) BlockUser(context.Context, *userpb.BlockUserReq) (*userpb.BlockUserResp, error) {
	return &userpb.BlockUserResp{}, s.err
}
func (s *contractUserServer) UnblockUser(context.Context, *userpb.UnblockUserReq) (*userpb.UnblockUserResp, error) {
	return &userpb.UnblockUserResp{}, s.err
}
func (s *contractUserServer) IsBlocked(context.Context, *userpb.IsBlockedReq) (*userpb.IsBlockedResp, error) {
	return &userpb.IsBlockedResp{}, s.err
}
func (s *contractUserServer) IsFriend(context.Context, *userpb.IsFriendReq) (*userpb.IsFriendResp, error) {
	return &userpb.IsFriendResp{IsFriend: true}, s.err
}
func (s *contractUserServer) AdminSetUserStatus(context.Context, *userpb.AdminSetUserStatusReq) (*userpb.AdminSetUserStatusResp, error) {
	return &userpb.AdminSetUserStatusResp{}, s.err
}
func (s *contractUserServer) AdminListUsers(context.Context, *userpb.AdminListUsersReq) (*userpb.AdminListUsersResp, error) {
	return &userpb.AdminListUsersResp{}, s.err
}
func (s *contractUserServer) CountUsers(context.Context, *userpb.CountUsersReq) (*userpb.CountUsersResp, error) {
	return &userpb.CountUsersResp{Total: 1}, s.err
}

func TestRPCDescriptorRegistrationAndEnvelopes(t *testing.T) {
	areg := &contractRegistrar{}
	authpb.RegisterAuthServer(areg, &contractAuthServer{})
	if areg.desc == nil || areg.desc.ServiceName != "fim.auth.Auth" || len(areg.desc.Methods) != 9 {
		t.Fatalf("unexpected auth desc: %+v", areg.desc)
	}
	ureg := &contractRegistrar{}
	userpb.RegisterUserServer(ureg, &contractUserServer{})
	if ureg.desc == nil || ureg.desc.ServiceName != "fim.user.User" || len(ureg.desc.Methods) != 20 {
		t.Fatalf("unexpected user desc: %+v", ureg.desc)
	}
	envs := []rpcx.Envelope{
		&authpb.RegisterResp{}, &authpb.LoginResp{}, &authpb.RefreshResp{}, &authpb.LogoutResp{},
		&authpb.ListSessionsResp{}, &authpb.KickSessionResp{}, &authpb.CreateWsTicketResp{},
		&authpb.CheckTokenResp{}, &authpb.BanAccountResp{},
		&userpb.CreateUserResp{}, &userpb.GetUserResp{}, &userpb.UpdateUserResp{}, &userpb.IsFriendResp{},
	}
	for _, env := range envs {
		if env.RespBase() == nil {
			t.Fatalf("%T has nil base", env)
		}
		env.RespBase().SetError(errno.New(errno.InvalidParam, "bad"))
		if err := env.RespBase().Err(); errno.CodeOf(err) != errno.InvalidParam {
			t.Fatalf("%T err=%v", env, err)
		}
	}
	ok := &rpcx.Base{}
	if ok.Err() != nil {
		t.Fatal("zero base should be ok")
	}
}

func TestUnaryHandlerValidationAndTypeErrors(t *testing.T) {
	srv := &contractAuthServer{}
	desc := authpb.AuthServiceDesc
	for _, d := range []*grpc.ServiceDesc{&authpb.AuthServiceDesc, &userpb.UserServiceDesc} {
		for _, m := range d.Methods {
			if _, err := m.Handler(struct{}{}, context.Background(), func(any) error { return nil }, nil); err != nil {
				t.Fatalf("user desc %s: %v", m.MethodName, err)
			}
		}
	}
	for _, m := range desc.Methods {
		// Decode failure maps to 10001.
		out, err := m.Handler(srv, context.Background(), func(any) error { return errors.New("decode") }, nil)
		if err != nil || errno.CodeOf(out.(rpcx.Envelope).RespBase().Err()) != errno.InvalidParam {
			t.Fatalf("%s decode failure: out=%v err=%v", m.MethodName, out, err)
		}
		// Wrong service implementation maps to 80001.
		out, err = m.Handler(struct{}{}, context.Background(), func(any) error { return nil }, nil)
		if err != nil || errno.CodeOf(out.(rpcx.Envelope).RespBase().Err()) != errno.InternalError {
			t.Fatalf("%s wrong server: out=%v err=%v", m.MethodName, out, err)
		}
	}
	// Business error from service is written into the envelope.
	bad := &contractAuthServer{err: errno.New(errno.AccountExists, "dup")}
	out, err := desc.Methods[0].Handler(bad, context.Background(), func(any) error { return nil }, nil)
	if err != nil || errno.CodeOf(out.(rpcx.Envelope).RespBase().Err()) != errno.AccountExists {
		t.Fatalf("business error not preserved: %v %v", out, err)
	}
}

func TestRPCJSONCodecRoundTrip(t *testing.T) {
	if (rpccodec.Codec{}).Name() != "json" {
		t.Fatal("codec name")
	}
	data, err := (rpccodec.Codec{}).Marshal(&authpb.LoginReq{Account: "a"})
	if err != nil || !strings.Contains(string(data), `"account":"a"`) {
		t.Fatalf("marshal=%s err=%v", data, err)
	}
	var req authpb.LoginReq
	if err := (rpccodec.Codec{}).Unmarshal(data, &req); err != nil || req.Account != "a" {
		t.Fatalf("unmarshal=%+v err=%v", req, err)
	}
	if len(rpccodec.ServerOptions()) != 1 || len(rpccodec.DialOptions()) != 1 {
		t.Fatal("codec options missing")
	}
}

func startContractRPCServer(t *testing.T) (*grpc.ClientConn, string) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := grpc.NewServer(rpccodec.ServerOptions()...)
	authpb.RegisterAuthServer(s, &contractAuthServer{})
	userpb.RegisterUserServer(s, &contractUserServer{})
	go func() { _ = s.Serve(lis) }()
	t.Cleanup(s.Stop)
	conn, err := grpc.NewClient(lis.Addr().String(), append([]grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}, rpccodec.DialOptions()...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn, lis.Addr().String()
}

func TestRPCCallSuccessAndUnknownMethod(t *testing.T) {
	conn, addr := startContractRPCServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp := &authpb.RegisterResp{}
	if err := rpcx.Call(ctx, conn, authpb.MethodRegister, &authpb.RegisterReq{Account: "a"}, resp); err != nil || resp.UserID != 7 {
		t.Fatalf("call register resp=%+v err=%v", resp, err)
	}
	uresp := &userpb.GetUserResp{}
	if err := rpcx.Call(ctx, conn, userpb.MethodGetUser, &userpb.GetUserReq{UserID: 7}, uresp); err != nil || uresp.User == nil {
		t.Fatalf("call get user resp=%+v err=%v", uresp, err)
	}
	if err := rpcx.Call(ctx, conn, "/fim.auth.Auth/Missing", &authpb.RegisterReq{}, &authpb.RegisterResp{}); errno.CodeOf(err) != errno.InternalError {
		t.Fatalf("unknown method err=%v", err)
	}
	dconn, cleanup, derr := rpcx.Dial([]string{addr}, time.Second)
	if derr != nil || dconn == nil || cleanup == nil {
		t.Fatalf("dial conn=%v hasCleanup=%v err=%v", dconn, cleanup != nil, derr)
	}
	cleanup()
}

func TestRPCBootValidation(t *testing.T) {
	if _, err := rpcboot.NewServer(rpcboot.ServerConfig{ListenOn: "127.0.0.1:0"}, func(*grpc.Server) {}); err == nil {
		t.Fatal("missing name should fail")
	}
	if _, err := rpcboot.NewServer(rpcboot.ServerConfig{Name: "svc"}, func(*grpc.Server) {}); err == nil {
		t.Fatal("missing listenOn should fail")
	}
	if _, err := rpcboot.NewServer(rpcboot.ServerConfig{Name: "svc", ListenOn: "127.0.0.1:0"}, nil); err == nil {
		t.Fatal("missing register should fail")
	}
	srv, err := rpcboot.NewServer(rpcboot.ServerConfig{
		Name: "fim-test", ListenOn: "127.0.0.1:0", Timeout: 1000,
		EtcdHosts: []string{"127.0.0.1:2379"}, EtcdKey: "fim.test",
	}, func(*grpc.Server) {})
	if err != nil || srv == nil {
		t.Fatalf("NewServer=%v err=%v", srv, err)
	}
	if _, _, err := rpcboot.OpenMySQL(""); err == nil {
		t.Fatal("empty dsn should fail")
	}
	if _, _, err := rpcboot.OpenMySQL("not-a-valid-dsn"); err == nil {
		t.Fatal("malformed dsn should fail")
	}
}
