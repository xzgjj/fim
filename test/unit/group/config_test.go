package group_test

import (
	"path/filepath"
	"testing"

	groupcfg "fim/app/group/rpc/config"
)

func TestGroupConfigAdminToken(t *testing.T) {
	path := filepath.Join("..", "..", "..", "configs", "group.yaml")
	cfg, err := groupcfg.Load(path)
	if err != nil {
		t.Fatalf("load group.yaml: %v", err)
	}
	cfg.ApplyEnv(func(k string) string {
		if k == "FIM_GROUP_DB_DSN" {
			return "u:p@tcp(127.0.0.1:3306)/fim_group"
		}
		if k == "FIM_ADMIN_TOKEN" {
			return "env-admin-token"
		}
		return ""
	})
	if err := cfg.Check(); err != nil {
		t.Fatalf("check with env: %v", err)
	}
	if cfg.Admin.Token != "env-admin-token" {
		t.Fatalf("admin token env override not applied: %q", cfg.Admin.Token)
	}
	bad := cfg
	bad.Admin.Token = " "
	if err := bad.Check(); err == nil {
		t.Fatal("blank admin token must fail Check")
	}
}
