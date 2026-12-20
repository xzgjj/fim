// Package config defines the gateway configuration contract (configs/gateway.yaml).
package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/conf"

	"fim/pkg/configx"
	"fim/pkg/ratelimit"
)

// Config is the gateway service configuration.
type Config struct {
	Name            string
	Host            string
	Port            int
	Timeout         int64 // go-zero rest timeout in milliseconds
	Log             LogConfig
	Redis           RedisConfig
	AuthRPC         RPCClientConfig
	UserRPC         RPCClientConfig
	ConversationRPC RPCClientConfig
	GroupRPC        RPCClientConfig
	FileRPC         RPCClientConfig
	SystemRPC       RPCClientConfig `json:",optional"` //nolint:staticcheck // go-zero conf optional tag
	LogRPC          RPCClientConfig `json:",optional"` //nolint:staticcheck // go-zero conf optional tag
	Admin           AdminConfig     `json:",optional"` //nolint:staticcheck // go-zero conf optional tag
	GatewayRPC      GatewayRPCConfig
	Kafka           KafkaConfig
	Push            PushConfig
	Presence        PresenceConfig
	JWT             JWTConfig
	HTTP            HTTPConfig
	RateLimit       RateLimitConfig
	WS              WSConfig
	File            FileConfig
	Voice           VoiceConfig
	Call            CallConfig
	// MetricsListenOn enables the dedicated loopback Prometheus /metrics
	// listener (empty disables it; the main public port never exposes it).
	MetricsListenOn string `json:",optional"` //nolint:staticcheck // go-zero conf optional tag
}

// AdminConfig holds the shared internal admin token (spec5-2).
type AdminConfig struct {
	Token string
}

// FileConfig holds gateway-side upload limits and download proxy policy.
type FileConfig struct {
	MaxSize              int64
	VideoMaxSize         int64
	ChunkSize            int
	UploadTimeout        time.Duration
	DownloadTimeout      time.Duration
	DownloadMaxRedirects int
	DownloadAllowedHosts []string
}

// VoiceConfig holds voice message limits (spec4-2 1.3).
type VoiceConfig struct {
	MaxDuration int
}

// CallConfig holds call signaling timers and TURN settings (spec4-2 1.6).
type CallConfig struct {
	RingTimeout       time.Duration
	StateTTL          time.Duration
	MaxDuration       time.Duration
	SweepInterval     time.Duration
	TurnURLs          []string
	TurnCredentialTTL time.Duration
	TurnSecret        string `json:",optional"` //nolint:staticcheck // go-zero conf optional tag
}

// GatewayRPCConfig configures the internal PushRPC server and peer endpoints.
type GatewayRPCConfig struct {
	ListenOn string
	Timeout  time.Duration
	Peers    map[string]string
}

// KafkaConfig holds gateway-push consumer settings and topic lists.
type KafkaConfig struct {
	Brokers  []string
	Topics   []string
	DLQTopic string
	Consumer KafkaConsumerConfig
}

// KafkaConsumerConfig mirrors spec2-2 kafka.consumer.* settings.
type KafkaConsumerConfig struct {
	Group        string
	Batch        int
	Retry        int
	Timeout      time.Duration
	RetryBackoff time.Duration
}

// PushConfig holds dedup TTL and Redis SCAN batch size.
type PushConfig struct {
	DedupTTL  time.Duration
	ScanCount int64
}

// PresenceConfig holds debounce and presence TTL settings.
type PresenceConfig struct {
	Debounce time.Duration
	TTL      time.Duration
}

// Shared config fragments.
type (
	LogConfig       = configx.LogConfig
	RedisConfig     = configx.RedisConfig
	RPCClientConfig = configx.RPCConfig
)

// JWTConfig holds access-token verification settings.
type JWTConfig struct {
	PublicKeyPath  string
	AccessTokenTTL time.Duration
}

// HTTPConfig holds HTTP server limits and CORS allowlist.
type HTTPConfig struct {
	MaxBodyBytes int64
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
	AllowOrigins []string
}

// RateLimitConfig holds the gateway rate-limit rules.
type RateLimitConfig struct {
	LoginIP      ratelimit.Rule
	LoginAccount ratelimit.Rule
	RegisterIP   ratelimit.Rule
	RefreshIP    ratelimit.Rule
	APIAnon      ratelimit.Rule
	APIUser      ratelimit.Rule
	WSHandshake  ratelimit.Rule
	UploadUser   ratelimit.Rule
	AdminLoginIP ratelimit.Rule
	LogClient    ratelimit.Rule
}

// WSConfig holds WebSocket hub settings; numeric values are dev placeholders
// pending E3 measurements unless stated otherwise.
type WSConfig struct {
	InstanceID           string
	HeartbeatInterval    time.Duration
	PongTimeout          time.Duration
	ConnTTL              time.Duration
	WriteTimeout         time.Duration
	SendBufferSize       int
	MaxFrameBytes        int
	MaxConnsPerUser      int
	InboundRateLimit     float64
	InboundBurst         int
	SessionCheckInterval time.Duration
	ShutdownGrace        time.Duration
}

// Load reads the YAML config from path.
func Load(path string) (Config, error) {
	var cfg Config
	if err := conf.Load(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("gateway config: load %s: %w", path, err)
	}
	return cfg, nil
}

// ApplyEnv overrides secret and instance settings from environment variables.
func (c *Config) ApplyEnv(lookup func(string) string) {
	lookup = configx.Lookup(lookup)
	configx.Env(lookup, "FIM_REDIS_ADDR", &c.Redis.Addr)
	configx.Env(lookup, "FIM_REDIS_PASSWORD", &c.Redis.Password)
	configx.Env(lookup, "FIM_GATEWAY_JWT_PUBLIC_KEY", &c.JWT.PublicKeyPath)
	configx.Env(lookup, "FIM_GATEWAY_WS_INSTANCE_ID", &c.WS.InstanceID)
	configx.EnvList(lookup, "FIM_CONVERSATION_RPC_ENDPOINTS", &c.ConversationRPC.Endpoints)
	configx.EnvList(lookup, "FIM_GROUP_RPC_ENDPOINTS", &c.GroupRPC.Endpoints)
	configx.EnvList(lookup, "FIM_KAFKA_BROKERS", &c.Kafka.Brokers)
	configx.Env(lookup, "FIM_LOG_LEVEL", &c.Log.Level)
	configx.EnvList(lookup, "FIM_FILE_RPC_ENDPOINTS", &c.FileRPC.Endpoints)
	configx.Env(lookup, "FIM_CALL_TURN_SECRET", &c.Call.TurnSecret)
	configx.EnvList(lookup, "FIM_SYSTEM_RPC_ENDPOINTS", &c.SystemRPC.Endpoints)
	configx.EnvList(lookup, "FIM_LOG_RPC_ENDPOINTS", &c.LogRPC.Endpoints)
	configx.Env(lookup, "FIM_ADMIN_TOKEN", &c.Admin.Token)
}

// Rules returns the rate-limit rule map keyed by scope.
func (c *Config) Rules() map[string]ratelimit.Rule {
	rules := map[string]ratelimit.Rule{
		"login:ip":      c.RateLimit.LoginIP,
		"login:account": c.RateLimit.LoginAccount,
		"register:ip":   c.RateLimit.RegisterIP,
		"refresh:ip":    c.RateLimit.RefreshIP,
		"api:anon":      c.RateLimit.APIAnon,
		"api:user":      c.RateLimit.APIUser,
		"ws-handshake":  c.RateLimit.WSHandshake,
		"upload:user":   c.RateLimit.UploadUser,
	}
	if c.RateLimit.AdminLoginIP.Valid() {
		rules["admin:login:ip"] = c.RateLimit.AdminLoginIP
	}
	if c.RateLimit.LogClient.Valid() {
		rules["log:client:user"] = c.RateLimit.LogClient
	}
	return rules
}

// Check reviews required fields and consistency constraints. It is named Check
// (not Validate) so go-zero conf.Load does not run it before env overrides apply.
func (c *Config) Check() error {
	problems := c.checkTransport()
	problems = append(problems, c.checkWS()...)
	problems = append(problems, c.checkPush()...)
	problems = append(problems, c.checkMediaCall()...)
	if len(problems) > 0 {
		return errors.New("gateway config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}

func (c *Config) checkTransport() []string {
	problems := make([]string, 0, 5)
	if c.Port <= 0 || c.Port > 65535 {
		problems = append(problems, "port must be in 1..65535")
	}
	if c.Timeout <= 0 {
		problems = append(problems, "timeout must be positive (ms)")
	}
	if c.JWT.PublicKeyPath == "" {
		problems = append(problems, "jwt public key path is required (FIM_GATEWAY_JWT_PUBLIC_KEY)")
	}
	if len(c.AuthRPC.Endpoints) == 0 || len(c.UserRPC.Endpoints) == 0 {
		problems = append(problems, "auth/user rpc endpoints are required")
	}
	if c.HTTP.MaxBodyBytes <= 0 {
		problems = append(problems, "http.max_body_bytes must be positive")
	}
	if c.HTTP.ReadTimeout <= 0 || c.HTTP.WriteTimeout <= 0 || c.HTTP.IdleTimeout <= 0 {
		problems = append(problems, "http.read_timeout/write_timeout/idle_timeout must be positive")
	}
	return problems
}

func (c *Config) checkWS() []string {
	problems := make([]string, 0, 4)
	if c.WS.HeartbeatInterval <= 0 || c.WS.PongTimeout <= 0 || c.WS.ConnTTL <= c.WS.HeartbeatInterval {
		problems = append(problems, "ws heartbeat/pong/connTTL constraints violated (connTTL > heartbeatInterval)")
	}
	if c.WS.PongTimeout <= c.WS.HeartbeatInterval {
		problems = append(problems, "ws pongTimeout must exceed heartbeatInterval")
	}
	if c.WS.PongTimeout > c.WS.ConnTTL {
		problems = append(problems, "ws pongTimeout must not exceed connTTL")
	}
	if c.WS.MaxFrameBytes <= 0 || c.WS.MaxConnsPerUser <= 0 || c.WS.SendBufferSize <= 0 {
		problems = append(problems, "ws frame/conn/buffer limits must be positive")
	}
	if c.WS.InboundRateLimit <= 0 || c.WS.InboundBurst <= 0 {
		problems = append(problems, "ws inbound rate limit and burst must be positive")
	}
	if c.WS.InstanceID == "" || strings.TrimSpace(c.WS.InstanceID) != c.WS.InstanceID {
		problems = append(problems, "ws instanceId is required without surrounding spaces")
	}
	return problems
}

func checkKafkaConsumer(kc KafkaConsumerConfig) []string {
	if kc.Group == "" || kc.Batch <= 0 || kc.Retry < 0 || kc.Timeout <= 0 {
		return []string{"kafka consumer group/batch/retry/timeout are required"}
	}
	return nil
}

func (c *Config) checkPush() []string {
	var problems []string
	if len(c.ConversationRPC.Endpoints) == 0 {
		problems = append(problems, "conversation rpc endpoints are required")
	}
	if len(c.GroupRPC.Endpoints) == 0 {
		problems = append(problems, "group rpc endpoints are required")
	}
	if c.GatewayRPC.ListenOn == "" || c.GatewayRPC.Timeout <= 0 {
		problems = append(problems, "gateway rpc listenOn and timeout are required")
	}
	if len(c.Kafka.Brokers) == 0 || len(c.Kafka.Topics) == 0 || c.Kafka.DLQTopic == "" {
		problems = append(problems, "kafka brokers/topics/dlqTopic are required")
	}
	problems = append(problems, checkKafkaConsumer(c.Kafka.Consumer)...)
	if c.Push.DedupTTL <= 0 || c.Push.ScanCount <= 0 {
		problems = append(problems, "push dedupTTL and scanCount must be positive")
	}
	if c.Presence.Debounce <= 0 || c.Presence.TTL <= 0 {
		problems = append(problems, "presence debounce and ttl must be positive")
	}
	if len(c.FileRPC.Endpoints) == 0 || c.FileRPC.Timeout <= 0 {
		problems = append(problems, "file rpc endpoints and timeout are required")
	}
	return problems
}

func (c *Config) checkMediaCall() []string {
	var problems []string
	problems = append(problems, c.checkFileConfig()...)
	if c.Voice.MaxDuration <= 0 {
		problems = append(problems, "voice maxDuration must be positive")
	}
	if c.Call.RingTimeout <= 0 || c.Call.StateTTL <= 0 || c.Call.MaxDuration <= 0 || c.Call.SweepInterval <= 0 {
		problems = append(problems, "call ringTimeout/stateTTL/maxDuration/sweepInterval must be positive")
	}
	if c.Call.StateTTL <= c.Call.RingTimeout {
		problems = append(problems, "call stateTTL must exceed ringTimeout")
	}
	if c.Call.SweepInterval > c.Call.RingTimeout {
		problems = append(problems, "call sweepInterval must not exceed ringTimeout")
	}
	if len(c.Call.TurnURLs) == 0 || c.Call.TurnCredentialTTL <= 0 {
		problems = append(problems, "call turnURLs and turnCredentialTTL are required")
	}
	if !c.RateLimit.UploadUser.Valid() {
		problems = append(problems, "rateLimit.uploadUser must be a valid rule")
	}
	if !c.RateLimit.APIAnon.Valid() {
		problems = append(problems, "rateLimit.apiAnon must be a valid rule")
	}
	return problems
}

func (c *Config) checkFileConfig() []string {
	var problems []string
	if c.File.MaxSize <= 0 || c.File.ChunkSize <= 0 || c.File.UploadTimeout <= 0 {
		problems = append(problems, "file maxSize/chunkSize/uploadTimeout must be positive")
	}
	if c.File.DownloadTimeout <= 0 {
		problems = append(problems, "file.downloadTimeout must be positive")
	}
	if c.File.DownloadMaxRedirects <= 0 || c.File.DownloadMaxRedirects > 10 {
		problems = append(problems, "file.downloadMaxRedirects must be in 1..10")
	}
	if len(c.File.DownloadAllowedHosts) == 0 {
		problems = append(problems, "file.downloadAllowedHosts must not be empty")
	}
	if int64(c.File.ChunkSize) > c.File.MaxSize {
		problems = append(problems, "file chunkSize must not exceed maxSize")
	}
	if c.File.VideoMaxSize > 0 && c.File.VideoMaxSize < c.File.MaxSize {
		problems = append(problems, "file videoMaxSize must not be less than maxSize")
	}
	return problems
}
