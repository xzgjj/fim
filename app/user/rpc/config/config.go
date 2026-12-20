// Package config defines the user service configuration contract (configs/user.yaml).
package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/conf"

	"fim/pkg/configx"
)

// Config is the user service configuration.
type Config struct {
	Name      string
	NodeID    int64
	ListenOn  string
	Timeout   int64
	Etcd      EtcdConfig
	Log       LogConfig
	MySQL     MySQLConfig
	Redis     RedisConfig
	Kafka     KafkaConfig
	User      UserOptions
	Search    SearchOptions
	Page      PageOptions
	Friend    FriendOptions
	Outbox    OutboxOptions
	Admin     AdminConfig
	SystemRPC RPCConfig
	Config    ConfigOptions
}

// Shared config fragments.
type (
	EtcdConfig    = configx.EtcdConfig
	LogConfig     = configx.LogConfig
	MySQLConfig   = configx.MySQLConfig
	RedisConfig   = configx.RedisConfig
	OutboxOptions = configx.OutboxOptions
	AdminConfig   = configx.AdminConfig
	RPCConfig     = configx.RPCConfig
	ConfigOptions = configx.ConfigOptions
)

// KafkaConfig holds broker list, DLQ and auth-event consumer settings.
type KafkaConfig struct {
	Brokers     []string
	DLQTopic    string
	Group       string
	AuthTopic   string
	DedupTTL    time.Duration
	ConsumeWait time.Duration
}

// UserOptions holds profile validation limits.
type UserOptions struct {
	NicknameMin     int
	NicknameMax     int
	SignatureMax    int
	AvatarFileIDMax int64
}

// SearchOptions bounds user search results.
type SearchOptions struct {
	MaxResults int
}

// PageOptions bounds friend/request page sizes.
type PageOptions struct {
	MaxSize int
}

// FriendOptions controls request validity and message length.
type FriendOptions struct {
	RequestTTL    time.Duration
	MessageMax    int
	SweepInterval time.Duration
}

// Load reads the YAML config from path.
func Load(path string) (Config, error) {
	var cfg Config
	if err := conf.Load(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("user config: load %s: %w", path, err)
	}
	return cfg, nil
}

// ApplyEnv overrides connection settings from environment variables.
func (c *Config) ApplyEnv(lookup func(string) string) {
	lookup = configx.Lookup(lookup)
	configx.Env(lookup, "FIM_DB_DSN", &c.MySQL.DataSource)
	configx.Env(lookup, "FIM_REDIS_ADDR", &c.Redis.Addr)
	configx.Env(lookup, "FIM_REDIS_PASSWORD", &c.Redis.Password)
	configx.EnvList(lookup, "FIM_KAFKA_BROKERS", &c.Kafka.Brokers)
	configx.Env(lookup, "FIM_ADMIN_TOKEN", &c.Admin.Token)
	configx.EnvList(lookup, "FIM_SYSTEM_RPC_ENDPOINTS", &c.SystemRPC.Endpoints)
	configx.EnvDuration(lookup, "FIM_CONFIG_REFRESH_INTERVAL", &c.Config.RefreshInterval)
	configx.Env(lookup, "FIM_LOG_LEVEL", &c.Log.Level)
}

// Check reviews required fields and consistency constraints.
func (c *Config) Check() error {
	if c.Config.RefreshInterval < 0 {
		return errors.New("user config invalid: config.refresh_interval must not be negative")
	}
	if c.Config.RefreshInterval == 0 {
		c.Config.RefreshInterval = 30 * time.Second
	}
	problems := make([]string, 0, 8)
	if c.ListenOn == "" || c.Timeout <= 0 {
		problems = append(problems, "listenOn and positive timeout are required")
	}
	if c.MySQL.DataSource == "" {
		problems = append(problems, "mysql data source is required (FIM_DB_DSN)")
	}
	if c.NodeID < 0 || c.NodeID > 1023 {
		problems = append(problems, "nodeId must be within 0..1023")
	}
	problems = append(problems, c.checkProfile()...)
	problems = append(problems, c.checkSocial()...)
	if len(problems) > 0 {
		return errors.New("user config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}

func (c *Config) checkProfile() []string {
	var problems []string
	if c.User.NicknameMin <= 0 || c.User.NicknameMax < c.User.NicknameMin {
		problems = append(problems, "user nickname min/max invalid")
	}
	if c.User.SignatureMax <= 0 || c.User.AvatarFileIDMax < 0 {
		problems = append(problems, "user signature/avatar limits invalid")
	}
	return problems
}

func (c *Config) checkSocial() []string {
	var problems []string
	if c.Search.MaxResults <= 0 || c.Page.MaxSize <= 0 || c.Friend.MessageMax <= 0 {
		problems = append(problems, "search/page/friend limits must be positive")
	}
	if c.Friend.RequestTTL <= 0 || c.Friend.SweepInterval <= 0 {
		problems = append(problems, "friend request ttl and sweep interval must be positive")
	}
	if c.Outbox.RelayInterval <= 0 || c.Outbox.RelayBatch <= 0 || c.Outbox.MaxRetry <= 0 {
		problems = append(problems, "outbox relay interval/batch/maxRetry must be positive")
	}
	if c.Outbox.Retention <= 0 {
		problems = append(problems, "outbox retention must be positive")
	}
	if c.Kafka.Group == "" || c.Kafka.AuthTopic == "" || strings.TrimSpace(c.Kafka.DLQTopic) == "" || c.Kafka.DedupTTL <= 0 {
		problems = append(problems, "kafka group/authTopic/dedupTtl are required")
	}
	if strings.TrimSpace(c.Admin.Token) == "" {
		problems = append(problems, "admin token is required (FIM_ADMIN_TOKEN)")
	}
	return problems
}
