package gateway_test

import (
	"path/filepath"
	"testing"

	gatewaycfg "fim/app/gateway/config"
)

func TestGatewayConfigLoadsFromYAML(t *testing.T) {
	path := filepath.Join("..", "..", "..", "configs", "gateway.yaml")
	cfg, err := gatewaycfg.Load(path)
	if err != nil {
		t.Fatalf("load gateway.yaml: %v", err)
	}
	if cfg.Port != 8888 || cfg.WS.MaxConnsPerUser <= 0 || cfg.RateLimit.LoginIP.Limit <= 0 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	cfg.JWT.PublicKeyPath = "/tmp/pub.pem"
	if err := cfg.Check(); err != nil {
		t.Fatalf("validate loaded config: %v", err)
	}
	rules := cfg.Rules()
	for _, scope := range []string{"login:ip", "login:account", "register:ip", "refresh:ip", "api:user", "ws-handshake"} {
		if rules[scope].Limit <= 0 {
			t.Fatalf("missing rule for %s", scope)
		}
	}
}

func TestGatewayConfigEnvOverridesAndValidation(t *testing.T) {
	path := filepath.Join("..", "..", "..", "configs", "gateway.yaml")
	cfg, err := gatewaycfg.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"FIM_REDIS_ADDR":             "10.0.0.1:6379",
		"FIM_REDIS_PASSWORD":         "secret",
		"FIM_GATEWAY_JWT_PUBLIC_KEY": "/etc/fim/keys/pub.pem",
		"FIM_GATEWAY_WS_INSTANCE_ID": "gw-2",
		"FIM_LOG_LEVEL":              "debug",
	}
	cfg.ApplyEnv(func(k string) string { return env[k] })
	if cfg.Redis.Addr != "10.0.0.1:6379" || cfg.Redis.Password != "secret" ||
		cfg.JWT.PublicKeyPath != "/etc/fim/keys/pub.pem" || cfg.WS.InstanceID != "gw-2" || cfg.Log.Level != "debug" {
		t.Fatalf("env overrides not applied: %+v", cfg)
	}
	bad := cfg
	bad.JWT.PublicKeyPath = ""
	if err := bad.Check(); err == nil {
		t.Fatal("missing public key should fail validation")
	}
	bad2 := cfg
	bad2.WS.ConnTTL = bad2.WS.HeartbeatInterval
	if err := bad2.Check(); err == nil {
		t.Fatal("connTTL <= heartbeat interval should fail validation")
	}
	bad3 := cfg
	bad3.WS.InboundBurst = 0
	if err := bad3.Check(); err == nil {
		t.Fatal("zero inbound burst should fail validation")
	}
}
