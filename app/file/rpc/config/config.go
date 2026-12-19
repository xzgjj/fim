// Package config defines the file service configuration contract
// (configs/file.yaml).
package config

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/conf"

	"fim/pkg/configx"
)

// Config is the file service configuration.
type Config struct {
	Name            string
	NodeID          int64
	ListenOn        string
	Timeout         int64 // zRPC timeout in milliseconds
	Etcd            EtcdConfig
	Log             LogConfig
	MySQL           MySQLConfig
	ConversationRPC RPCConfig
	Kafka           KafkaConfig
	OSS             OSSConfig
	File            FileOptions
	Outbox          OutboxOptions
}

// Shared config fragments.
type (
	EtcdConfig    = configx.EtcdConfig
	LogConfig     = configx.LogConfig
	MySQLConfig   = configx.MySQLConfig
	RPCConfig     = configx.RPCConfig
	OutboxOptions = configx.OutboxOptions
)

// KafkaConfig holds broker list and DLQ topic.
type KafkaConfig struct {
	Brokers  []string
	DLQTopic string
}

// OSSConfig holds S3-compatible object storage connection settings. Credentials
// are injected through environment variables only.
type OSSConfig struct {
	Endpoint  string
	Region    string
	UseSSL    bool
	AccessKey string `json:",optional"` //nolint:staticcheck // go-zero conf optional tag
	SecretKey string `json:",optional"` //nolint:staticcheck // go-zero conf optional tag
}

// FileOptions holds the file policy symbols from spec4-1 section 1.6.
type FileOptions struct {
	Bucket          string
	MaxSize         int64 // documents, images and voice
	VideoMaxSize    int64 // videos (0 falls back to MaxSize)
	URLTTL          time.Duration
	ChunkSize       int
	UploadTimeout   time.Duration
	MimeWhitelist   []string
	ExtWhitelist    []string
	Producer        string
	CleanupInterval time.Duration
	CleanupBatch    int
}

// Load reads the YAML config from path.
func Load(path string) (Config, error) {
	var cfg Config
	if err := conf.Load(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("file config: load %s: %w", path, err)
	}
	return cfg, nil
}

// ApplyEnv overrides secret and connection settings from environment variables.
func (c *Config) ApplyEnv(lookup func(string) string) {
	lookup = configx.Lookup(lookup)
	configx.Env(lookup, "FIM_FILE_DB_DSN", &c.MySQL.DataSource)
	configx.EnvList(lookup, "FIM_CONVERSATION_RPC_ENDPOINTS", &c.ConversationRPC.Endpoints)
	configx.EnvList(lookup, "FIM_KAFKA_BROKERS", &c.Kafka.Brokers)
	configx.Env(lookup, "FIM_OSS_ENDPOINT", &c.OSS.Endpoint)
	configx.Env(lookup, "FIM_OSS_ACCESS_KEY", &c.OSS.AccessKey)
	configx.Env(lookup, "FIM_OSS_SECRET_KEY", &c.OSS.SecretKey)
	configx.Env(lookup, "FIM_LOG_LEVEL", &c.Log.Level)
}

// Check reviews required fields and consistency constraints after env overrides.
func (c *Config) Check() error {
	var problems []string
	if c.ListenOn == "" || c.Timeout <= 0 {
		problems = append(problems, "listenOn and positive timeout are required")
	}
	if c.MySQL.DataSource == "" {
		problems = append(problems, "mysql data source is required (FIM_FILE_DB_DSN)")
	}
	if c.NodeID < 0 || c.NodeID > 1023 {
		problems = append(problems, "nodeId must be within 0..1023")
	}
	problems = append(problems, c.checkFile()...)
	problems = append(problems, c.checkOSS()...)
	if len(problems) > 0 {
		return errors.New("file config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}

func (c *Config) checkFile() []string {
	var problems []string
	if c.File.Bucket == "" {
		problems = append(problems, "file.bucket is required")
	}
	problems = append(problems, checkFileLimits(c.File)...)
	problems = append(problems, checkFilePolicy(c.File)...)
	problems = append(problems, checkFileBackend(c)...)
	return problems
}

func checkFileLimits(o FileOptions) []string {
	var problems []string
	if o.MaxSize <= 0 {
		problems = append(problems, "file maxSize/chunkSize/urlTTL/uploadTimeout must be positive")
	}
	if o.ChunkSize <= 0 {
		problems = append(problems, "file maxSize/chunkSize/urlTTL/uploadTimeout must be positive")
	}
	if o.URLTTL <= 0 {
		problems = append(problems, "file maxSize/chunkSize/urlTTL/uploadTimeout must be positive")
	}
	if o.UploadTimeout <= 0 {
		problems = append(problems, "file maxSize/chunkSize/urlTTL/uploadTimeout must be positive")
	}
	if int64(o.ChunkSize) > o.MaxSize {
		problems = append(problems, "file.chunk_size must not exceed file.max_size")
	}
	if o.VideoMaxSize > 0 && o.VideoMaxSize < o.MaxSize {
		problems = append(problems, "file.videoMaxSize must not be less than file.maxSize")
	}
	return problems
}

func checkFilePolicy(o FileOptions) []string {
	var problems []string
	if len(o.MimeWhitelist) == 0 {
		problems = append(problems, "file mime/ext whitelist must not be empty")
	}
	if len(o.ExtWhitelist) == 0 {
		problems = append(problems, "file mime/ext whitelist must not be empty")
	}
	if o.Producer == "" {
		problems = append(problems, "file.producer is required")
	}
	if o.CleanupInterval <= 0 {
		problems = append(problems, "file cleanupInterval and cleanupBatch must be positive")
	}
	if o.CleanupBatch <= 0 {
		problems = append(problems, "file cleanupInterval and cleanupBatch must be positive")
	}
	return problems
}

func checkFileBackend(c *Config) []string {
	var problems []string
	if c.Outbox.RelayInterval <= 0 {
		problems = append(problems, "outbox relay interval/batch/maxRetry must be positive")
	}
	if c.Outbox.RelayBatch <= 0 {
		problems = append(problems, "outbox relay interval/batch/maxRetry must be positive")
	}
	if c.Outbox.MaxRetry <= 0 {
		problems = append(problems, "outbox relay interval/batch/maxRetry must be positive")
	}
	if c.Outbox.Retention <= 0 {
		problems = append(problems, "outbox retention must be positive")
	}
	if len(c.Kafka.Brokers) == 0 {
		problems = append(problems, "kafka brokers are required")
	}
	if strings.TrimSpace(c.Kafka.DLQTopic) == "" {
		problems = append(problems, "kafka.dlqTopic is required")
	}
	return problems
}

func (c *Config) checkOSS() []string {
	var problems []string
	if c.OSS.Endpoint == "" {
		problems = append(problems, "oss.endpoint is required (FIM_OSS_ENDPOINT)")
	}
	if c.OSS.AccessKey == "" || c.OSS.SecretKey == "" {
		problems = append(problems, "oss credentials are required (FIM_OSS_ACCESS_KEY/FIM_OSS_SECRET_KEY)")
	}
	return problems
}
