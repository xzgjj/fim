package gateway_test

import (
	"context"
	"testing"

	"fim/app/gateway/config"
	"fim/app/gateway/push"
	"fim/app/gateway/rpcapi"
	"fim/pkg/errno"
	"fim/pkg/rpcx"
)

func TestPushRPCDescriptorRespBaseAndNewResp(t *testing.T) {
	reg := &contractRegistrar{}
	rpcapi.RegisterPushRPCServer(reg, nil)
	if reg.desc == nil || reg.desc.ServiceName != "fim.gateway.PushRPC" || len(reg.desc.Methods) != 3 {
		t.Fatalf("unexpected PushRPC descriptor: %+v", reg.desc)
	}
	for _, env := range []rpcx.Envelope{&rpcapi.PushResp{}, &rpcapi.KickResp{}, &rpcapi.OnlineCountResp{}} {
		if env.RespBase() == nil {
			t.Fatalf("%T nil RespBase", env)
		}
		env.RespBase().SetError(errno.New(errno.InternalError, "down"))
		if errno.CodeOf(env.RespBase().Err()) != errno.InternalError {
			t.Fatalf("%T error not preserved", env)
		}
	}
	for _, m := range rpcapi.PushRPCServiceDesc.Methods {
		out, err := m.Handler(struct{}{}, context.Background(), func(any) error { return nil }, nil)
		if err != nil || out == nil {
			t.Fatalf("%s type mismatch out=%v err=%v", m.MethodName, out, err)
		}
	}
}

func TestGatewayConfigApplyEnvConversationAndKafka(t *testing.T) {
	var c config.Config
	env := map[string]string{
		"FIM_REDIS_ADDR":                 "127.0.0.1:6379",
		"FIM_REDIS_PASSWORD":             "pw",
		"FIM_GATEWAY_JWT_PUBLIC_KEY":     "/tmp/pub.pem",
		"FIM_GATEWAY_WS_INSTANCE_ID":     "gw-test",
		"FIM_CONVERSATION_RPC_ENDPOINTS": "127.0.0.1:9095,127.0.0.1:9195",
		"FIM_KAFKA_BROKERS":              "127.0.0.1:9092,127.0.0.1:9093",
		"FIM_LOG_LEVEL":                  "debug",
	}
	c.ApplyEnv(func(k string) string { return env[k] })
	if c.Redis.Addr != "127.0.0.1:6379" || c.Redis.Password != "pw" || c.JWT.PublicKeyPath != "/tmp/pub.pem" ||
		c.WS.InstanceID != "gw-test" || len(c.ConversationRPC.Endpoints) != 2 || len(c.Kafka.Brokers) != 2 || c.Log.Level != "debug" {
		t.Fatalf("apply env result=%+v", c)
	}
	// nil lookup falls back to os.Getenv; non-empty env overrides.
	t.Setenv("FIM_KAFKA_BROKERS", "127.0.0.1:19092")
	c2 := config.Config{}
	c2.ApplyEnv(nil)
	if len(c2.Kafka.Brokers) != 1 || c2.Kafka.Brokers[0] != "127.0.0.1:19092" {
		t.Fatalf("nil lookup kafka brokers=%v", c2.Kafka.Brokers)
	}
	// Check reports empty/space-padded instance IDs along with other ws problems.
	if err := (&config.Config{}).Check(); err == nil {
		t.Fatal("empty config Check should fail")
	}
}

func TestTranslatorIgnoredEventTypes(t *testing.T) {
	ctx := context.Background()
	tr := &push.Translator{}
	cases := []struct{ topic, eventType string }{
		{push.TopicConversation, "conv.unknown"},
		{push.TopicAuth, "auth.unknown"},
		{push.TopicPresence, "presence.unknown"},
	}
	for _, c := range cases {
		env := mustEnvelope(t, "ignore-"+c.eventType, c.eventType, map[string]any{"userId": 1})
		acts, err := tr.Translate(ctx, c.topic, &env)
		if err != nil || len(acts) != 0 {
			t.Fatalf("ignored %s/%s acts=%v err=%v", c.topic, c.eventType, acts, err)
		}
	}
}
