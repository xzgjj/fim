// Package config defines the system service configuration contract (configs/system.yaml).
package config

import (
	"errors"
	"strings"
	"time"

	"fim/pkg/configx"
)

// Config is the fim-system service configuration.
type Config struct {
	Name     string
	ListenOn string
	Timeout  int64
	Etcd     EtcdConfig
	Log      LogConfig
	MySQL    MySQLConfig
	Redis    RedisConfig
	Kafka    KafkaConfig
	JWT      JWTConfig
	Admin    AdminConfig
	Outbox   OutboxOptions
	AuthRPC  RPCConfig
	UserRPC  RPCConfig
	GroupRPC RPCConfig
	Stat     StatOptions
}

// Shared config fragments.
type (
	EtcdConfig    = configx.EtcdConfig
	LogConfig     = configx.LogConfig
	MySQLConfig   = configx.MySQLConfig
	RedisConfig   = configx.RedisConfig
	AdminConfig   = configx.AdminConfig
	RPCConfig     = configx.RPCConfig
	OutboxOptions = configx.OutboxOptions
	KafkaConfig   = configx.KafkaConfig
)

// JWTConfig points at the shared RSA private key used to sign admin tokens.
type JWTConfig struct {
	PrivateKeyPath string
	AdminTokenTTL  time.Duration
}

// StatOptions bounds stats queries.
type StatOptions struct {
	MaxRangeDays int
	Timezone     string
}

// Load reads the YAML config from path.
func Load(path string) (Config, error) { return configx.LoadYAML[Config](path) }

// ApplyEnv overrides connection/secrets from environment variables.
func (c *Config) ApplyEnv(lookup func(string) string) {
	lookup = configx.Lookup(lookup)
	configx.Env(lookup, "FIM_SYSTEM_DB_DSN", &c.MySQL.DataSource)
	configx.Env(lookup, "FIM_DB_DSN", &c.MySQL.DataSource)
	configx.Env(lookup, "FIM_REDIS_ADDR", &c.Redis.Addr)
	configx.Env(lookup, "FIM_REDIS_PASSWORD", &c.Redis.Password)
	configx.EnvList(lookup, "FIM_KAFKA_BROKERS", &c.Kafka.Brokers)
	configx.Env(lookup, "FIM_ADMIN_TOKEN", &c.Admin.Token)
	configx.Env(lookup, "FIM_SYSTEM_JWT_PRIVATE_KEY", &c.JWT.PrivateKeyPath)
	configx.EnvList(lookup, "FIM_AUTH_RPC_ENDPOINTS", &c.AuthRPC.Endpoints)
	configx.EnvList(lookup, "FIM_USER_RPC_ENDPOINTS", &c.UserRPC.Endpoints)
	configx.EnvList(lookup, "FIM_GROUP_RPC_ENDPOINTS", &c.GroupRPC.Endpoints)
	configx.Env(lookup, "FIM_LOG_LEVEL", &c.Log.Level)
}

// Check reviews required fields and consistency constraints.
func (c *Config) Check() error {
	if c.Stat.MaxRangeDays <= 0 {
		c.Stat.MaxRangeDays = 366
	}
	var problems []string
	problems = append(problems, c.runtimeProblems()...)
	problems = append(problems, c.dependencyProblems()...)
	if len(problems) > 0 {
		return errors.New("system config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}

func (c *Config) runtimeProblems() []string {
	var out []string
	if c.ListenOn == "" || c.Timeout <= 0 {
		out = append(out, "listenOn and positive timeout are required")
	}
	if c.MySQL.DataSource == "" {
		out = append(out, "mysql data source is required (FIM_SYSTEM_DB_DSN/FIM_DB_DSN)")
	}
	if c.Outbox.RelayInterval <= 0 || c.Outbox.RelayBatch <= 0 || c.Outbox.MaxRetry <= 0 || c.Outbox.Retention <= 0 {
		out = append(out, "outbox relay/retention settings must be positive")
	}
	return out
}

func (c *Config) dependencyProblems() []string {
	var out []string
	if len(c.Kafka.Brokers) == 0 || c.Kafka.Group == "" || len(c.Kafka.Topics) == 0 || strings.TrimSpace(c.Kafka.DLQTopic) == "" {
		out = append(out, "kafka brokers/group/topics/dlqTopic are required")
	}
	if c.Kafka.DedupTTL <= 0 || c.Kafka.ConsumeWait <= 0 {
		out = append(out, "kafka dedupTtl and consumeWait must be positive")
	}
	if c.JWT.PrivateKeyPath == "" || c.JWT.AdminTokenTTL <= 0 {
		out = append(out, "jwt private key path and adminTokenTtl are required")
	}
	if strings.TrimSpace(c.Admin.Token) == "" {
		out = append(out, "admin token is required (FIM_ADMIN_TOKEN)")
	}
	if len(c.AuthRPC.Endpoints) == 0 || len(c.UserRPC.Endpoints) == 0 || len(c.GroupRPC.Endpoints) == 0 {
		out = append(out, "auth/user/group rpc endpoints are required")
	}
	return out
}
