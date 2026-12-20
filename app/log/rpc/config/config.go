// Package config defines the log service configuration contract (configs/log.yaml).
package config

import (
	"errors"
	"strings"
	"time"

	"fim/pkg/configx"
)

// Config is the fim-log service configuration.
type Config struct {
	Name     string
	ListenOn string
	Timeout  int64
	Etcd     EtcdConfig
	Log      LogConfig
	MySQL    MySQLConfig
	Redis    RedisConfig
	Kafka    KafkaConfig
	LogSvc   LogOptions
	Admin    AdminConfig
}

// Shared config fragments.
type (
	EtcdConfig  = configx.EtcdConfig
	LogConfig   = configx.LogConfig
	MySQLConfig = configx.MySQLConfig
	RedisConfig = configx.RedisConfig
	AdminConfig = configx.AdminConfig
	KafkaConfig = configx.KafkaConfig
)

// LogOptions holds collection/query/storage tunables (spec5-1).
type LogOptions struct {
	BatchSize         int
	FlushInterval     time.Duration
	RetentionDays     int
	DetailMaxBytes    int
	QueryMaxRangeDays int
	QueryMaxLimit     int
	CleanupInterval   time.Duration
	MaxBufferRows     int
	MaxBufferBytes    int
}

// Load reads the YAML config from path.
func Load(path string) (Config, error) { return configx.LoadYAML[Config](path) }

// ApplyEnv overrides connection/secrets from environment variables.
func (c *Config) ApplyEnv(lookup func(string) string) {
	lookup = configx.Lookup(lookup)
	configx.Env(lookup, "FIM_LOG_DB_DSN", &c.MySQL.DataSource)
	configx.Env(lookup, "FIM_DB_DSN", &c.MySQL.DataSource)
	configx.Env(lookup, "FIM_REDIS_ADDR", &c.Redis.Addr)
	configx.Env(lookup, "FIM_REDIS_PASSWORD", &c.Redis.Password)
	configx.EnvList(lookup, "FIM_KAFKA_BROKERS", &c.Kafka.Brokers)
	configx.Env(lookup, "FIM_ADMIN_TOKEN", &c.Admin.Token)
	configx.Env(lookup, "FIM_LOG_LEVEL", &c.Log.Level)
}

// Check reviews required fields and consistency constraints.
func (c *Config) Check() error {
	checks := []struct {
		bad bool
		msg string
	}{
		{c.ListenOn == "" || c.Timeout <= 0, "listenOn and positive timeout are required"},
		{c.MySQL.DataSource == "", "mysql data source is required (FIM_LOG_DB_DSN/FIM_DB_DSN)"},
		{len(c.Kafka.Brokers) == 0 || c.Kafka.Group == "" || len(c.Kafka.Topics) == 0 || strings.TrimSpace(c.Kafka.DLQTopic) == "", "kafka brokers/group/topics/dlqTopic are required"},
		{c.Kafka.DedupTTL <= 0 || c.Kafka.ConsumeWait <= 0, "kafka dedupTtl and consumeWait must be positive"},
		{c.LogSvc.BatchSize <= 0 || c.LogSvc.BatchSize > 1000, "log.batchSize must be in 1..1000"},
		{c.LogSvc.FlushInterval <= 0 || c.LogSvc.CleanupInterval <= 0, "log.flushInterval and cleanupInterval must be positive"},
		{c.LogSvc.RetentionDays <= 0 || c.LogSvc.DetailMaxBytes <= 0, "log.retentionDays and detailMaxBytes must be positive"},
		{c.LogSvc.QueryMaxRangeDays <= 0 || c.LogSvc.QueryMaxLimit <= 0, "log.queryMaxRangeDays and queryMaxLimit must be positive"},
		{c.LogSvc.MaxBufferRows < 0 || c.LogSvc.MaxBufferRows > 100000, "log.maxBufferRows must be in 0..100000 (0 uses 10*batchSize)"},
		{c.LogSvc.MaxBufferBytes < 0, "log.maxBufferBytes must not be negative (0 uses derived bound)"},
		{strings.TrimSpace(c.Admin.Token) == "", "admin token is required (FIM_ADMIN_TOKEN)"},
	}
	var problems []string
	for _, chk := range checks {
		if chk.bad {
			problems = append(problems, chk.msg)
		}
	}
	if len(problems) > 0 {
		return errors.New("log config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}
