package gateway_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc/metadata"

	grouppb "fim/app/group/rpc/pb"
	syspb "fim/app/system/rpc/pb"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/jwtx"
)

// fakeSystem records admin RPC requests for gateway handler tests.
type fakeSystem struct {
	changeReq          *syspb.AdminChangePasswordReq
	adminToken         string
	actorID            string
	actorRole          string
	userStatusReq      *syspb.AdminSetUserStatusReq
	groupStatusReq     *syspb.AdminSetGroupStatusReq
	configSetReq       *syspb.SetConfigReq
	configDeleteKey    string
	announcementUpdate *syspb.UpdateAnnouncementReq
	announcementAction *syspb.AnnouncementActionReq
	logListReq         *syspb.ListAnnouncementsReq
}

func (f *fakeSystem) AdminLogin(context.Context, *syspb.AdminLoginReq) (*syspb.AdminLoginResp, error) {
	return &syspb.AdminLoginResp{Token: "tok", ExpiresIn: 3600}, nil
}
func (f *fakeSystem) AdminChangePassword(ctx context.Context, req *syspb.AdminChangePasswordReq) (*syspb.AdminChangePasswordResp, error) {
	f.changeReq = req
	if md, ok := metadata.FromOutgoingContext(ctx); ok {
		f.adminToken = firstMD(md, adminauth.HeaderToken)
		f.actorID = firstMD(md, adminauth.HeaderActorID)
		f.actorRole = firstMD(md, adminauth.HeaderActorRole)
	}
	return &syspb.AdminChangePasswordResp{Token: "fresh", ExpiresIn: 3600, Admin: &syspb.AdminInfo{AdminID: 1, Username: "admin", Role: "super"}}, nil
}
func (f *fakeSystem) AdminListUsers(context.Context, *syspb.AdminListUsersReq) (*syspb.AdminListUsersResp, error) {
	return &syspb.AdminListUsersResp{Items: []*userpb.UserDTO{}}, nil
}
func (f *fakeSystem) AdminSetUserStatus(_ context.Context, req *syspb.AdminSetUserStatusReq) (*syspb.AdminSetUserStatusResp, error) {
	f.userStatusReq = req
	return &syspb.AdminSetUserStatusResp{User: &userpb.UserDTO{}}, nil
}
func (f *fakeSystem) AdminListGroups(context.Context, *syspb.AdminListGroupsReq) (*syspb.AdminListGroupsResp, error) {
	return &syspb.AdminListGroupsResp{Items: []*grouppb.GroupDTO{}}, nil
}
func (f *fakeSystem) AdminSetGroupStatus(_ context.Context, req *syspb.AdminSetGroupStatusReq) (*syspb.AdminSetGroupStatusResp, error) {
	f.groupStatusReq = req
	return &syspb.AdminSetGroupStatusResp{Group: &grouppb.GroupDTO{}}, nil
}
func (f *fakeSystem) StatsOverview(context.Context, *syspb.StatsOverviewReq) (*syspb.StatsOverviewResp, error) {
	return &syspb.StatsOverviewResp{}, nil
}
func (f *fakeSystem) StatsDaily(context.Context, *syspb.StatsDailyReq) (*syspb.StatsDailyResp, error) {
	return &syspb.StatsDailyResp{}, nil
}
func (f *fakeSystem) ListConfigs(context.Context, *syspb.ListConfigsReq) (*syspb.ListConfigsResp, error) {
	return &syspb.ListConfigsResp{}, nil
}
func (f *fakeSystem) GetConfigs(context.Context, *syspb.GetConfigsReq) (*syspb.GetConfigsResp, error) {
	return &syspb.GetConfigsResp{}, nil
}
func (f *fakeSystem) SetConfig(_ context.Context, req *syspb.SetConfigReq) (*syspb.SetConfigResp, error) {
	f.configSetReq = req
	return &syspb.SetConfigResp{}, nil
}
func (f *fakeSystem) DeleteConfig(_ context.Context, req *syspb.DeleteConfigReq) (*syspb.DeleteConfigResp, error) {
	f.configDeleteKey = req.Key
	return &syspb.DeleteConfigResp{}, nil
}
func (f *fakeSystem) ListAnnouncements(_ context.Context, req *syspb.ListAnnouncementsReq) (*syspb.ListAnnouncementsResp, error) {
	f.logListReq = req
	return &syspb.ListAnnouncementsResp{}, nil
}
func (f *fakeSystem) CreateAnnouncement(context.Context, *syspb.CreateAnnouncementReq) (*syspb.CreateAnnouncementResp, error) {
	return &syspb.CreateAnnouncementResp{}, nil
}
func (f *fakeSystem) UpdateAnnouncement(_ context.Context, req *syspb.UpdateAnnouncementReq) (*syspb.UpdateAnnouncementResp, error) {
	f.announcementUpdate = req
	return &syspb.UpdateAnnouncementResp{}, nil
}
func (f *fakeSystem) PublishAnnouncement(_ context.Context, req *syspb.AnnouncementActionReq) (*syspb.PublishAnnouncementResp, error) {
	f.announcementAction = req
	return &syspb.PublishAnnouncementResp{}, nil
}
func (f *fakeSystem) OfflineAnnouncement(_ context.Context, req *syspb.AnnouncementActionReq) (*syspb.OfflineAnnouncementResp, error) {
	f.announcementAction = req
	return &syspb.OfflineAnnouncementResp{}, nil
}
func (f *fakeSystem) DeleteAnnouncement(_ context.Context, req *syspb.AnnouncementActionReq) (*syspb.DeleteAnnouncementResp, error) {
	f.announcementAction = req
	return &syspb.DeleteAnnouncementResp{}, nil
}
func (f *fakeSystem) ActiveAnnouncements(context.Context, *syspb.ActiveAnnouncementsReq) (*syspb.ActiveAnnouncementsResp, error) {
	return &syspb.ActiveAnnouncementsResp{}, nil
}

func firstMD(md metadata.MD, key string) string {
	if vals := md.Get(key); len(vals) > 0 {
		return vals[0]
	}
	return ""
}

func TestAdminMustChangePasswordGate(t *testing.T) {
	h := newGW(t, nil)
	mustToken, err := jwtx.SignAdmin(h.key, 1, "admin", jwtx.AdminRoleSuper, true, time.Hour)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+mustToken) }

	rec := h.do(http.MethodGet, "/api/v1/admin/users", nil, auth)
	var env envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if env.Code != 20003 {
		t.Fatalf("code=%d want 20003", env.Code)
	}
	if env.Message != "请先修改初始密码" {
		t.Fatalf("message=%q", env.Message)
	}

	rec = h.do(http.MethodPost, "/api/v1/admin/password", map[string]string{
		"oldPassword": "Passw0rd!", "newPassword": "NewPassw0rd!",
	}, auth)
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if env.Code != 0 {
		t.Fatalf("code=%d message=%s", env.Code, env.Message)
	}
	if h.system.changeReq == nil {
		t.Fatal("nil value")
	}
	if h.system.changeReq.OldPassword != "Passw0rd!" {
		t.Fatalf("oldPassword=%q", h.system.changeReq.OldPassword)
	}
	if h.system.adminToken != "admin-internal" {
		t.Fatalf("adminToken=%q", h.system.adminToken)
	}
	if h.system.actorID != "1" {
		t.Fatalf("actorID=%q", h.system.actorID)
	}
	if h.system.actorRole != adminauth.RoleAdmin {
		t.Fatalf("actorRole=%q", h.system.actorRole)
	}

	freshToken, err := jwtx.SignAdmin(h.key, 1, "admin", jwtx.AdminRoleSuper, false, time.Hour)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	rec = h.do(http.MethodGet, "/api/v1/admin/users", nil, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+freshToken)
	})
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if env.Code != 0 {
		t.Fatalf("code=%d message=%s", env.Code, env.Message)
	}
}
