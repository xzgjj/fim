// Package config defines the conversation service configuration contract
// (configs/conversation.yaml).
package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/conf"

	"fim/pkg/configx"
)

// Config is the conversation service configuration.
type Config struct {
	Name      string
	NodeID    int64
	ListenOn  string
	Timeout   int64 // zRPC timeout in milliseconds
	Etcd      EtcdConfig
	Log       LogConfig
	MySQL     MySQLConfig
	Redis     RedisConfig
	Kafka     KafkaConfig
	UserRPC   RPCConfig
	GroupRPC  RPCConfig
	SystemRPC RPCConfig
	Admin     AdminConfig
	Config    ConfigOptions
	Conv      ConvOptions
	Outbox    OutboxOptions
}

// Shared config fragments.
type (
	EtcdConfig    = configx.EtcdConfig
	LogConfig     = configx.LogConfig
	MySQLConfig   = configx.MySQLConfig
	RedisConfig   = configx.RedisConfig
	RPCConfig     = configx.RPCConfig
	AdminConfig   = configx.AdminConfig
	ConfigOptions = configx.ConfigOptions
	OutboxOptions = configx.OutboxOptions
)

// KafkaConfig holds broker list and DLQ topic.
type KafkaConfig struct {
	Brokers     []string
	DLQTopic    string
	Group       string
	GroupTopic  string
	DedupTTL    time.Duration
	ConsumeWait time.Duration
}

// ConvOptions holds conversation limits and policy values (dev placeholders
// pending E3 measurement; see spec2-1 section 1.6).
type ConvOptions struct {
	TextMaxLen      int
	HistoryPageSize int
	HistoryPageMax  int
	SyncMaxConvs    int
	SyncMaxPerConv  int
	RecallWindow    time.Duration
	EditWindow      time.Duration
	PageMaxSize     int
	Producer        string
	CacheTTL        time.Duration
}

// Load reads the YAML config from path.
func Load(path string) (Config, error) {
	var cfg Config
	if err := conf.Load(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("conversation config: load %s: %w", path, err)
	}
	return cfg, nil
}

// ApplyEnv overrides secret and connection settings from environment variables.
func (c *Config) ApplyEnv(lookup func(string) string) {
	lookup = configx.Lookup(lookup)
	configx.Env(lookup, "FIM_DB_DSN", &c.MySQL.DataSource)
	configx.Env(lookup, "FIM_REDIS_ADDR", &c.Redis.Addr)
	configx.Env(lookup, "FIM_REDIS_PASSWORD", &c.Redis.Password)
	configx.EnvList(lookup, "FIM_USER_RPC_ENDPOINTS", &c.UserRPC.Endpoints)
	configx.EnvList(lookup, "FIM_GROUP_RPC_ENDPOINTS", &c.GroupRPC.Endpoints)
	configx.EnvList(lookup, "FIM_KAFKA_BROKERS", &c.Kafka.Brokers)
	configx.EnvList(lookup, "FIM_SYSTEM_RPC_ENDPOINTS", &c.SystemRPC.Endpoints)
	configx.Env(lookup, "FIM_ADMIN_TOKEN", &c.Admin.Token)
	configx.EnvDuration(lookup, "FIM_CONFIG_REFRESH_INTERVAL", &c.Config.RefreshInterval)
	configx.Env(lookup, "FIM_LOG_LEVEL", &c.Log.Level)
}

// Check reviews required fields and consistency constraints after env overrides.
func (c *Config) Check() error {
	if c.Config.RefreshInterval < 0 {
		return errors.New("conversation config invalid: config.refresh_interval must not be negative")
	}
	if c.Config.RefreshInterval == 0 {
		c.Config.RefreshInterval = 30 * time.Second
	}
	var problems []string
	if c.ListenOn == "" || c.Timeout <= 0 {
		problems = append(problems, "listenOn and positive timeout are required")
	}
	if c.MySQL.DataSource == "" {
		problems = append(problems, "mysql data source is required (FIM_DB_DSN)")
	}
	if c.Redis.Addr == "" {
		problems = append(problems, "redis addr is required")
	}
	if c.NodeID < 0 || c.NodeID > 1023 {
		problems = append(problems, "nodeId must be within 0..1023")
	}
	problems = append(problems, c.checkConv()...)
	if len(problems) > 0 {
		return errors.New("conversation config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}

func (c *Config) checkConv() []string {
	var problems []string
	o := c.Conv
	if o.TextMaxLen <= 0 || o.HistoryPageSize <= 0 || o.HistoryPageMax <= 0 || o.PageMaxSize <= 0 {
		problems = append(problems, "conv text/history/page limits must be positive")
	}
	if o.HistoryPageSize > o.HistoryPageMax {
		problems = append(problems, "conv.history_page_size must not exceed history_page_max")
	}
	if o.SyncMaxConvs <= 0 || o.SyncMaxPerConv <= 0 || o.RecallWindow <= 0 || o.EditWindow <= 0 || o.CacheTTL <= 0 {
		problems = append(problems, "conv sync/recall/edit/cache durations must be positive")
	}
	if o.Producer == "" {
		problems = append(problems, "conv.producer is required")
	}
	problems = append(problems, c.checkPipelines()...)
	return problems
}

func (c *Config) checkPipelines() []string {
	var problems []string
	if c.Outbox.RelayInterval <= 0 || c.Outbox.RelayBatch <= 0 || c.Outbox.MaxRetry <= 0 || c.Outbox.Retention <= 0 {
		problems = append(problems, "outbox relay interval/batch/maxRetry/retention must be positive")
	}
	if len(c.Kafka.Brokers) == 0 || strings.TrimSpace(c.Kafka.DLQTopic) == "" {
		problems = append(problems, "kafka brokers/dlqTopic are required")
	}
	return problems
}
