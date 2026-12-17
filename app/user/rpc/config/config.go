// Package config defines the user service configuration contract (configs/user.yaml).
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/zeromicro/go-zero/core/conf"
)

// Config is the user service configuration.
type Config struct {
	Name     string
	ListenOn string
	Timeout  int64
	Etcd     EtcdConfig
	Log      LogConfig
	MySQL    MySQLConfig
	User     UserOptions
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

// MySQLConfig carries the user database DSN injected from env.
type MySQLConfig struct {
	DataSource string
}

// UserOptions holds profile validation limits.
type UserOptions struct {
	NicknameMin     int
	NicknameMax     int
	SignatureMax    int
	AvatarFileIDMax int64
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
	if lookup == nil {
		lookup = os.Getenv
	}
	if v := lookup("FIM_DB_DSN"); v != "" {
		c.MySQL.DataSource = v
	}
	if v := lookup("FIM_LOG_LEVEL"); v != "" {
		c.Log.Level = v
	}
}

// Check reviews required fields and consistency constraints.
func (c *Config) Check() error {
	problems := make([]string, 0, 4)
	if c.ListenOn == "" {
		problems = append(problems, "listenOn is required")
	}
	if c.Timeout <= 0 {
		problems = append(problems, "timeout must be positive (ms)")
	}
	if c.MySQL.DataSource == "" {
		problems = append(problems, "mysql data source is required (FIM_DB_DSN)")
	}
	if c.User.NicknameMin <= 0 || c.User.NicknameMax < c.User.NicknameMin {
		problems = append(problems, "user nickname min/max invalid")
	}
	if c.User.SignatureMax <= 0 || c.User.AvatarFileIDMax < 0 {
		problems = append(problems, "user signature/avatar limits invalid")
	}
	if len(problems) > 0 {
		return errors.New("user config invalid: " + strings.Join(problems, "; "))
	}
	return nil
}
