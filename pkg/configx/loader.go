package configx

import (
	"fmt"

	"github.com/zeromicro/go-zero/core/conf"
)

// LoadYAML decodes a go-zero YAML config file into T.
func LoadYAML[T any](path string) (T, error) {
	var out T
	if err := conf.Load(path, &out); err != nil {
		return out, fmt.Errorf("load %s: %w", path, err)
	}
	return out, nil
}
