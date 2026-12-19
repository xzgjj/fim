package adminauth_test

import (
	"context"
	"testing"

	"fim/pkg/adminauth"
	"fim/pkg/errno"
)

func TestAuthorizeRequiresValidTokenRoleAndActor(t *testing.T) {
	const token = "secret-token"
	auth := adminauth.New(token)
	ctx := adminauth.WithIncoming(context.Background(), token, 42, adminauth.RoleAdmin)
	ident, err := auth.Authorize(ctx)
	if err != nil {
		t.Fatalf("valid identity rejected: %v", err)
	}
	if ident.ActorID != 42 || ident.Role != adminauth.RoleAdmin {
		t.Fatalf("identity=%+v", ident)
	}
	cases := []struct {
		name string
		ctx  context.Context
		code errno.Code
	}{
		{"empty token config", adminauth.WithIncoming(context.Background(), token, 42, adminauth.RoleAdmin), errno.Unauthorized},
		{"missing metadata", context.Background(), errno.Unauthorized},
		{"wrong token", adminauth.WithIncoming(context.Background(), "bad", 42, adminauth.RoleAdmin), errno.Unauthorized},
		{"wrong role", adminauth.WithIncoming(context.Background(), token, 42, "user"), errno.Forbidden},
		{"bad actor", adminauth.WithIncoming(context.Background(), token, 0, adminauth.RoleAdmin), errno.Unauthorized},
	}
	for _, tc := range cases {
		authorizer := auth
		if tc.name == "empty token config" {
			authorizer = adminauth.New("")
		}
		if _, err := authorizer.Authorize(tc.ctx); errno.CodeOf(err) != tc.code {
			t.Fatalf("%s: code=%d want %d err=%v", tc.name, errno.CodeOf(err), tc.code, err)
		}
	}
}
