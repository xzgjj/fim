// Package config defines the group service configuration contract (configs/group.yaml).
package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/conf"

	"fim/pkg/configx"
)

// Config is the group service configuration.
type Config struct {
	Name      string
	NodeID    int64
	ListenOn  string
	Timeout   int64
	Etcd      EtcdConfig
	Log       LogConfig
	MySQL     MySQLConfig
	Kafka     KafkaConfig
	Group     GroupOptions
	UserRPC   RPCEndpoint
	ConvRPC   RPCEndpoint
	Outbox    OutboxOptions
	Admin     AdminConfig
	SystemRPC RPCEndpoint
	Config    ConfigOptions
}

// Shared config fragments.
type (
	EtcdConfig    = configx.EtcdConfig
	LogConfig     = configx.LogConfig
	MySQLConfig   = configx.MySQLConfig
	RPCEndpoint   = configx.RPCConfig
	OutboxOptions = configx.OutboxOptions
	AdminConfig   = configx.AdminConfig
	ConfigOptions = configx.ConfigOptions
)

// KafkaConfig holds broker and DLQ settings for the outbox relay.
type KafkaConfig struct {
	Brokers  []string
	DLQTopic string
}

// GroupOptions holds policy limits (spec3-2 §1.6).
type GroupOptions struct {
	MaxMember          int
	MuteMaxMinutes     int
	BroadcastThreshold int
	NoticeMaxLen       int
	NameMaxLen         int
	ApplyMessageMax    int
	SearchMax          int
	PageMax            int
}

// Load reads the YAML config from path.
func Load(path string) (Config, error) {
	var cfg Config
	if err := conf.Load(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("group config: load %s: %w", path, err)
	}
	return cfg, nil
}

// ApplyEnv overrides connection settings from environment variables.
func (c *Config) ApplyEnv(lookup func(string) string) {
	lookup = configx.Lookup(lookup)
	configx.Env(lookup, "FIM_GROUP_DB_DSN", &c.MySQL.DataSource)
	configx.Env(lookup, "FIM_DB_DSN", &c.MySQL.DataSource)
	configx.EnvList(lookup, "FIM_KAFKA_BROKERS", &c.Kafka.Brokers)
	configx.Env(lookup, "FIM_ADMIN_TOKEN", &c.Admin.Token)
	configx.EnvList(lookup, "FIM_SYSTEM_RPC_ENDPOINTS", &c.SystemRPC.Endpoints)
	configx.EnvDuration(lookup, "FIM_CONFIG_REFRESH_INTERVAL", &c.Config.RefreshInterval)
	configx.Env(lookup, "FIM_LOG_LEVEL", &c.Log.Level)
}

// Check reviews required fields and policy limits.
func (c *Config) Check() error {
	if c.Config.RefreshInterval < 0 {
		return errors.New("group config invalid: config.refresh_interval must not be negative")
	}
	if c.Config.RefreshInterval == 0 {
		c.Config.RefreshInterval = 30 * time.Second
	}
	var problems []string
	problems = append(problems, c.checkService()...)
	problems = append(problems, c.checkLimits()...)
	if len(problems) > 0 {
		return errors.New("group config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}

func (c *Config) checkService() []string {
	var problems []string
	if c.ListenOn == "" {
		problems = append(problems, "listenOn is required")
	}
	if c.Timeout <= 0 {
		problems = append(problems, "timeout must be positive (ms)")
	}
	if c.MySQL.DataSource == "" {
		problems = append(problems, "mysql data source is required (FIM_GROUP_DB_DSN)")
	}
	if c.NodeID < 0 || c.NodeID > 1023 {
		problems = append(problems, "nodeId must be within 0..1023")
	}
	if len(c.Kafka.Brokers) == 0 || strings.TrimSpace(c.Kafka.DLQTopic) == "" {
		problems = append(problems, "kafka brokers/dlqTopic are required")
	}
	if len(c.UserRPC.Endpoints) == 0 || len(c.ConvRPC.Endpoints) == 0 {
		problems = append(problems, "userRPC.convRPC endpoints are required")
	}
	return problems
}

func (c *Config) checkLimits() []string {
	var problems []string
	g := c.Group
	if g.MaxMember <= 0 || g.MuteMaxMinutes <= 0 || g.BroadcastThreshold <= 0 ||
		g.NoticeMaxLen <= 0 || g.NameMaxLen <= 0 || g.SearchMax <= 0 || g.PageMax <= 0 {
		problems = append(problems, "group limits must be positive")
	}
	if g.MuteMaxMinutes > 7*24*60 {
		problems = append(problems, "muteMaxMinutes must not exceed 7 days (10080)")
	}
	if c.Outbox.RelayInterval <= 0 || c.Outbox.RelayBatch <= 0 || c.Outbox.MaxRetry <= 0 {
		problems = append(problems, "outbox relay interval/batch/maxRetry must be positive")
	}
	if c.Outbox.Retention <= 0 {
		problems = append(problems, "outbox retention must be positive")
	}
	if strings.TrimSpace(c.Admin.Token) == "" {
		problems = append(problems, "admin token is required (FIM_ADMIN_TOKEN)")
	}
	return problems
}
