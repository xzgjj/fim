package auth_test

import (
	"path/filepath"
	"testing"

	authcfg "fim/app/auth/rpc/config"
)

func TestAuthConfigLoadsAndChecks(t *testing.T) {
	path := filepath.Join("..", "..", "..", "configs", "auth.yaml")
	cfg, err := authcfg.Load(path)
	if err != nil {
		t.Fatalf("load auth.yaml: %v", err)
	}
	if err := cfg.Check(); err == nil {
		t.Fatal("config without env secrets must fail Check")
	}
	env := map[string]string{
		"FIM_DB_DSN":               "fim:secret@tcp(127.0.0.1:3306)/fim_auth?charset=utf8mb4&parseTime=True",
		"FIM_AUTH_JWT_PRIVATE_KEY": "/etc/fim/keys/jwt_private.pem",
		"FIM_REDIS_ADDR":           "127.0.0.1:6379",
		"FIM_USER_RPC_ENDPOINTS":   "127.0.0.1:9091,127.0.0.1:9092",
	}
	cfg.ApplyEnv(func(k string) string { return env[k] })
	if err := cfg.Check(); err != nil {
		t.Fatalf("check with env: %v", err)
	}
	if len(cfg.UserRPC.Endpoints) != 2 || cfg.NodeID != 1 {
		t.Fatalf("unexpected overrides: %+v", cfg.UserRPC)
	}
	rules := cfg.Rules()
	if rules.AccountMin != 3 || !rules.PasswordRequireDigit {
		t.Fatalf("rules not mapped: %+v", rules)
	}
	bad := cfg
	bad.NodeID = 2048
	if err := bad.Check(); err == nil {
		t.Fatal("node id out of range must fail")
	}
	bad2 := cfg
	bad2.Auth.BcryptCost = 4
	if err := bad2.Check(); err == nil {
		t.Fatal("bcrypt cost outside 10..12 must fail")
	}
	bad3 := cfg
	bad3.JWT.RefreshTokenTTL = 0
	if err := bad3.Check(); err == nil {
		t.Fatal("zero refresh TTL must fail")
	}
	bad4 := cfg
	bad4.Auth.Producer = ""
	if err := bad4.Check(); err == nil {
		t.Fatal("empty producer must fail")
	}
	bad5 := cfg
	bad5.MySQL.DataSource = ""
	if err := bad5.Check(); err == nil {
		t.Fatal("empty dsn must fail")
	}
	bad6 := cfg
	bad6.UserRPC.Endpoints = nil
	if err := bad6.Check(); err == nil {
		t.Fatal("empty user rpc endpoints must fail")
	}
}

func TestAuthConfigOutboxValidation(t *testing.T) {
	path := filepath.Join("..", "..", "..", "configs", "auth.yaml")
	cfg, err := authcfg.Load(path)
	if err != nil {
		t.Fatalf("load auth.yaml: %v", err)
	}
	env := map[string]string{
		"FIM_DB_DSN":               "fim:secret@tcp(127.0.0.1:3306)/fim_auth?charset=utf8mb4&parseTime=True",
		"FIM_AUTH_JWT_PRIVATE_KEY": "/etc/fim/keys/jwt_private.pem",
		"FIM_USER_RPC_ENDPOINTS":   "127.0.0.1:9091",
	}
	cfg.ApplyEnv(func(k string) string { return env[k] })
	if err := cfg.Check(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*authcfg.Config)
	}{
		{"empty brokers", func(c *authcfg.Config) { c.Kafka.Brokers = nil }},
		{"empty dlq", func(c *authcfg.Config) { c.Kafka.DLQTopic = "" }},
		{"zero alert oldest", func(c *authcfg.Config) { c.Outbox.AlertOldest = 0 }},
		{"zero alert pending", func(c *authcfg.Config) { c.Outbox.AlertPending = 0 }},
		{"zero relay batch", func(c *authcfg.Config) { c.Outbox.RelayBatch = 0 }},
		{"zero retention", func(c *authcfg.Config) { c.Outbox.Retention = 0 }},
	}
	for _, tc := range cases {
		bad := cfg
		tc.mutate(&bad)
		if err := bad.Check(); err == nil {
			t.Fatalf("%s must fail", tc.name)
		}
	}
}
