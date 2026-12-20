// Package configx holds config fragments shared by FIM services.
package configx

import (
	"os"
	"strings"
	"time"
)

// EtcdConfig registers a zRPC service key.
type EtcdConfig struct {
	Hosts []string
	Key   string
}

// LogConfig controls structured logging.
type LogConfig struct {
	Level  string
	Format string
}

// MySQLConfig carries a database DSN injected from env.
type MySQLConfig struct {
	DataSource string
}

// RedisConfig holds Redis connection parameters.
type RedisConfig struct {
	Addr     string
	Password string
	DB       int
}

// RPCConfig points at a zRPC peer.
type RPCConfig struct {
	Endpoints []string
	Timeout   time.Duration
}

// AdminConfig carries the shared internal admin RPC token.
type AdminConfig struct {
	Token string
}

// ConfigOptions controls remote hot-config refresh behavior.
type ConfigOptions struct {
	RefreshInterval time.Duration
}

// OutboxOptions controls an outbox relay loop.
type OutboxOptions struct {
	RelayInterval time.Duration
	RelayBatch    int
	MaxRetry      int
	Retention     time.Duration
}

// KafkaConfig holds brokers, topics, DLQ and consumer tuning shared by log/system services.
type KafkaConfig struct {
	Brokers     []string
	Group       string
	Topics      []string
	DLQTopic    string
	DedupTTL    time.Duration
	ConsumeWait time.Duration
}

// Lookup returns a non-nil environment lookup function.
func Lookup(lookup func(string) string) func(string) string {
	if lookup == nil {
		return os.Getenv
	}
	return lookup
}

// Env sets *dst when the named environment variable is non-empty.
func Env(lookup func(string) string, key string, dst *string) {
	if v := lookup(key); v != "" {
		*dst = v
	}
}

// EnvList sets *dst to a comma-separated environment value when present.
func EnvList(lookup func(string) string, key string, dst *[]string) {
	if v := lookup(key); v != "" {
		*dst = strings.Split(v, ",")
	}
}

// EnvDuration sets *dst from a Go duration string when present and valid.
func EnvDuration(lookup func(string) string, key string, dst *time.Duration) {
	if v := lookup(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			*dst = d
		}
	}
}
