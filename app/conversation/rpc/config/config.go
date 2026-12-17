// Package config defines the conversation service configuration contract
// (configs/conversation.yaml).
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/conf"
)

// Config is the conversation service configuration.
type Config struct {
	Name     string
	NodeID   int64
	ListenOn string
	Timeout  int64 // zRPC timeout in milliseconds
	Etcd     EtcdConfig
	Log      LogConfig
	MySQL    MySQLConfig
	Redis    RedisConfig
	Kafka    KafkaConfig
	UserRPC  RPCConfig
	Conv     ConvOptions
	Outbox   OutboxOptions
}

// EtcdConfig registers the zRPC service key.
type EtcdConfig struct {
	Hosts []string
	Key   string
}

// LogConfig controls structured logging.
type LogConfig struct {
	Level  string
	Format string
}

// MySQLConfig carries the DSN injected from env.
type MySQLConfig struct {
	DataSource string
}

// RedisConfig holds Redis parameters.
type RedisConfig struct {
	Addr     string
	Password string
	DB       int
}

// KafkaConfig holds broker list and DLQ topic.
type KafkaConfig struct {
	Brokers  []string
	DLQTopic string
}

// RPCConfig points at a peer zRPC service.
type RPCConfig struct {
	Endpoints []string
	Timeout   time.Duration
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
	PageMaxSize     int
	Producer        string
	CacheTTL        time.Duration
}

// OutboxOptions controls the relay loop.
type OutboxOptions struct {
	RelayInterval time.Duration
	RelayBatch    int
	MaxRetry      int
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
	if lookup == nil {
		lookup = os.Getenv
	}
	if v := lookup("FIM_DB_DSN"); v != "" {
		c.MySQL.DataSource = v
	}
	if v := lookup("FIM_REDIS_ADDR"); v != "" {
		c.Redis.Addr = v
	}
	if v := lookup("FIM_REDIS_PASSWORD"); v != "" {
		c.Redis.Password = v
	}
	if v := lookup("FIM_USER_RPC_ENDPOINTS"); v != "" {
		c.UserRPC.Endpoints = strings.Split(v, ",")
	}
	if v := lookup("FIM_KAFKA_BROKERS"); v != "" {
		c.Kafka.Brokers = strings.Split(v, ",")
	}
	if v := lookup("FIM_LOG_LEVEL"); v != "" {
		c.Log.Level = v
	}
}

// Check reviews required fields and consistency constraints after env overrides.
func (c *Config) Check() error {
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
	if o.SyncMaxConvs <= 0 || o.SyncMaxPerConv <= 0 || o.RecallWindow <= 0 || o.CacheTTL <= 0 {
		problems = append(problems, "conv sync/recall/cache durations must be positive")
	}
	if o.Producer == "" {
		problems = append(problems, "conv.producer is required")
	}
	if c.Outbox.RelayInterval <= 0 || c.Outbox.RelayBatch <= 0 || c.Outbox.MaxRetry <= 0 {
		problems = append(problems, "outbox relay interval/batch/maxRetry must be positive")
	}
	if len(c.Kafka.Brokers) == 0 {
		problems = append(problems, "kafka brokers are required")
	}
	return problems
}
