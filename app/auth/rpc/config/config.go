// Package config defines the auth service configuration contract (configs/auth.yaml).
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/conf"

	"fim/pkg/validate"
)

// Config is the auth service configuration.
type Config struct {
	Name     string
	NodeID   int64 // Snowflake node id 0..1023, unique per auth instance
	ListenOn string
	Timeout  int64 // zRPC timeout in milliseconds
	Etcd     EtcdConfig
	Log      LogConfig
	MySQL    MySQLConfig
	Redis    RedisConfig
	UserRPC  RPCConfig
	JWT      JWTConfig
	Auth     AuthOptions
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

// MySQLConfig carries the auth database DSN injected from env.
type MySQLConfig struct {
	DataSource string
}

// RedisConfig holds Redis parameters.
type RedisConfig struct {
	Addr     string
	Password string
	DB       int
}

// RPCConfig points at the user zRPC peer.
type RPCConfig struct {
	Endpoints []string
	Timeout   time.Duration
}

// JWTConfig holds token settings; PrivateKeyPath comes from env.
type JWTConfig struct {
	PrivateKeyPath  string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
}

// AuthOptions carries validation rules, bcrypt cost and session/ticket settings.
type AuthOptions struct {
	AccountPattern        string
	AccountMin            int
	AccountMax            int
	PasswordMin           int
	PasswordMax           int
	PasswordRequireLetter bool
	PasswordRequireDigit  bool
	NicknameMin           int
	NicknameMax           int
	BcryptCost            int
	WSTicketTTL           time.Duration
	PendingTTL            time.Duration
	CleanupInterval       time.Duration
	Producer              string
	SessionCacheTTL       time.Duration
}

// Load reads the YAML config from path.
func Load(path string) (Config, error) {
	var cfg Config
	if err := conf.Load(path, &cfg); err != nil {
		return Config{}, fmt.Errorf("auth config: load %s: %w", path, err)
	}
	return cfg, nil
}

// ApplyEnv overrides secret paths and connection strings from environment variables.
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
	if v := lookup("FIM_AUTH_JWT_PRIVATE_KEY"); v != "" {
		c.JWT.PrivateKeyPath = v
	}
	if v := lookup("FIM_USER_RPC_ENDPOINTS"); v != "" {
		c.UserRPC.Endpoints = strings.Split(v, ",")
	}
	if v := lookup("FIM_LOG_LEVEL"); v != "" {
		c.Log.Level = v
	}
}

// Rules converts AuthOptions into validator rules.
func (c *Config) Rules() validate.Rules {
	return validate.Rules{
		AccountPattern:        c.Auth.AccountPattern,
		AccountMin:            c.Auth.AccountMin,
		AccountMax:            c.Auth.AccountMax,
		PasswordMin:           c.Auth.PasswordMin,
		PasswordMax:           c.Auth.PasswordMax,
		PasswordRequireLetter: c.Auth.PasswordRequireLetter,
		PasswordRequireDigit:  c.Auth.PasswordRequireDigit,
		NicknameMin:           c.Auth.NicknameMin,
		NicknameMax:           c.Auth.NicknameMax,
	}
}

// Check reviews required fields and consistency constraints after env overrides.
func (c *Config) Check() error {
	problems := c.checkTransport()
	problems = append(problems, c.checkAuth()...)
	if len(problems) > 0 {
		return errors.New("auth config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}

func (c *Config) checkTransport() []string {
	problems := make([]string, 0, 6)
	if c.NodeID < 0 || c.NodeID > 1023 {
		problems = append(problems, "nodeId must be within 0..1023")
	}
	if c.ListenOn == "" {
		problems = append(problems, "listenOn is required")
	}
	if c.Timeout <= 0 {
		problems = append(problems, "timeout must be positive (ms)")
	}
	if c.MySQL.DataSource == "" {
		problems = append(problems, "mysql data source is required (FIM_DB_DSN)")
	}
	if c.Redis.Addr == "" {
		problems = append(problems, "redis addr is required")
	}
	if c.JWT.PrivateKeyPath == "" {
		problems = append(problems, "jwt private key path is required (FIM_AUTH_JWT_PRIVATE_KEY)")
	}
	if len(c.UserRPC.Endpoints) == 0 {
		problems = append(problems, "user rpc endpoints are required")
	}
	return problems
}

func (c *Config) checkAuth() []string {
	problems := make([]string, 0, 4)
	if c.JWT.AccessTokenTTL <= 0 || c.JWT.RefreshTokenTTL <= 0 {
		problems = append(problems, "access/refresh token TTL must be positive")
	}
	if c.Auth.BcryptCost < 10 || c.Auth.BcryptCost > 12 {
		problems = append(problems, "bcrypt cost must be within 10..12")
	}
	if c.Auth.WSTicketTTL <= 0 || c.Auth.PendingTTL <= 0 || c.Auth.CleanupInterval <= 0 || c.Auth.SessionCacheTTL <= 0 {
		problems = append(problems, "ws ticket / pending / cleanup / session cache durations must be positive")
	}
	if c.Auth.Producer == "" {
		problems = append(problems, "auth.producer is required")
	}
	return problems
}
