package gateway_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	filepb "fim/app/file/rpc/pb"
	"fim/app/gateway/server"
	grouppb "fim/app/group/rpc/pb"
	"fim/pkg/errno"
	"fim/test/helpers/fakes"
)

// avatarGroupClient 在通用 fake 之上允许指定群头像，并记录调用者身份。
type avatarGroupClient struct {
	*fakeGroupClient
	avatarFileID int64
	groupErr     error
	lastViewer   int64
}

func (f *avatarGroupClient) GetGroup(_ context.Context, req *grouppb.GetGroupReq) (*grouppb.GetGroupResp, error) {
	f.lastViewer = req.ViewerID
	if f.groupErr != nil {
		return nil, f.groupErr
	}
	return &grouppb.GetGroupResp{Group: &grouppb.GroupDTO{
		GroupID:      req.GroupID,
		AvatarFileID: f.avatarFileID,
	}}, nil
}

func newGWAvatar(t *testing.T) (*gwHarness, *avatarGroupClient, *fakeFileClient) {
	t.Helper()
	mr := newMiniredis(t)
	rdb := newRedisClient(t, mr)
	key := testKey(t)
	auth := &fakes.GatewayAuth{}
	users := &fakes.GatewayUsers{}
	group := &avatarGroupClient{fakeGroupClient: &fakeGroupClient{}}
	file := &fakeFileClient{metas: map[int64]*filepb.FileMeta{}}
	app, err := server.New(server.Options{
		Config: testGatewayConfig(), Redis: rdb, Auth: auth, Users: users, Group: group, File: file,
		PublicKey: &key.PublicKey,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return &gwHarness{
		t: t, app: app, auth: auth, users: users, mr: mr, rdb: rdb, key: key,
	}, group, file
}

// TestGroupAvatarEndpoint 覆盖群头像的四条路径：无头像、正常签名、非图片文件、RPC 失败。
func TestGroupAvatarEndpoint(t *testing.T) {
	h, group, file := newGWAvatar(t)
	auth := h.authed(t, 1, 41)

	// 未设置头像：返回空对象，不触碰文件服务。
	env := parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/5/avatar", nil, auth))
	mustTrue(t, env.Code == 0, "no avatar: %+v", env)
	mustTrue(t, len(file.metaReqs) == 0 && file.getReq == nil, "file rpc should not be called")
	mustTrue(t, group.lastViewer == 1, "viewer=%d", group.lastViewer)

	// 正常路径：按上传者身份取签名地址，且文件必须是图片。
	group.avatarFileID = 88
	file.metas[88] = &filepb.FileMeta{ID: 88, UploaderID: 2, Category: 1}
	file.getResp = &filepb.GetFileResp{FileID: 88, URL: "https://oss/group-88.png", ExpiresAt: 1700000000000}
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/5/avatar", nil, auth))
	mustTrue(t, env.Code == 0, "avatar: %+v", env)
	mustTrue(t, len(file.metaReqs) == 1 && file.metaReqs[0] == 88, "meta reqs=%+v", file.metaReqs)
	mustTrue(t, file.getReq != nil && file.getReq.UserID == 2 && file.getReq.FileID == 88, "get req=%+v", file.getReq)

	var view struct {
		FileID    int64  `json:"fileId"`
		URL       string `json:"url"`
		ExpiresAt int64  `json:"expiresAt"`
	}
	decodeData(t, env, &view)
	mustTrue(t, view.FileID == 88 && view.URL == "https://oss/group-88.png", "view=%+v", view)
	mustTrue(t, view.ExpiresAt == 1700000000000, "expires=%d", view.ExpiresAt)

	// 非图片类文件不放行。
	file.metas[88] = &filepb.FileMeta{ID: 88, UploaderID: 2, Category: 2}
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/5/avatar", nil, auth))
	mustTrue(t, env.Code == int(errno.FileNotFound), "non-image: %+v", env)

	// 文件元信息缺失也不放行。
	delete(file.metas, 88)
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/5/avatar", nil, auth))
	mustTrue(t, env.Code == int(errno.FileNotFound), "missing meta: %+v", env)

	// 群 RPC 失败原样上抛（含非成员被拒）。
	group.groupErr = errno.New(errno.NotGroupMember, "not member")
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/5/avatar", nil, auth))
	mustTrue(t, env.Code == int(errno.NotGroupMember), "group error: %+v", env)

	// 非法群 id 在路由层被拦下。
	group.groupErr = nil
	env = parseEnv(t, h.do(http.MethodGet, "/api/v1/groups/abc/avatar", nil, auth))
	mustTrue(t, env.Code == int(errno.InvalidParam), "bad id: %+v", env)
}
