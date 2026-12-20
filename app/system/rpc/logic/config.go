package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"fim/app/system/rpc/model"
	syspb "fim/app/system/rpc/pb"
	"fim/pkg/errno"
)

// configWhitelist lists keys administrators may write (spec5-2).
var configWhitelist = map[string]bool{
	"conv.recall_window":          true,
	"file.auto_download_max_size": true,
	"presence.hidden":             true,
	"search.max_results":          true,
	"group.max_member":            true,
}

var sensitiveKeyParts = []string{"password", "secret", "token", "private", "credential"}

const configValueMaxBytes = 4096

func validateConfigKey(key string) error {
	if !configWhitelist[key] {
		return errno.New(errno.InvalidParam, "配置键不在白名单")
	}
	lower := strings.ToLower(key)
	for _, part := range sensitiveKeyParts {
		if strings.Contains(lower, part) {
			return errno.New(errno.InvalidParam, "禁止操作敏感配置")
		}
	}
	return nil
}

func validateConfig(key string, value json.RawMessage) error {
	if err := validateConfigKey(key); err != nil {
		return err
	}
	if len(value) == 0 || len(value) > configValueMaxBytes || !json.Valid(value) || string(value) == "null" {
		return errno.New(errno.InvalidParam, "配置值不合法")
	}
	if !validConfigValue(key, value) {
		return errno.New(errno.InvalidParam, "配置值超出允许类型或范围")
	}
	return nil
}

// validConfigValue enforces per-key JSON type and range constraints.
func validConfigValue(key string, value json.RawMessage) bool {
	switch key {
	case "conv.recall_window":
		return intInRange(value, 1, 7*24*3600)
	case "file.auto_download_max_size":
		return intInRange(value, 1, 1<<30)
	case "search.max_results":
		return intInRange(value, 1, 100)
	case "group.max_member":
		return intInRange(value, 1, 10000)
	case "presence.hidden":
		var b bool
		return json.Unmarshal(value, &b) == nil
	default:
		return false
	}
}

func intInRange(raw json.RawMessage, minV, maxV int64) bool {
	n, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return false
	}
	return n >= minV && n <= maxV
}

func configItem(c *model.Config) *syspb.ConfigItem {
	return &syspb.ConfigItem{
		Key: c.Key, Value: c.Value, Description: c.Description,
		UpdatedBy: c.UpdatedBy, UpdatedAt: c.UpdatedAt.UnixMilli(),
	}
}

// ListConfigs returns all system configs (admin).
func (s *Service) ListConfigs(ctx context.Context, _ *syspb.ListConfigsReq) (*syspb.ListConfigsResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	rows, err := s.opts.Store.ListConfigs(ctx)
	if err != nil {
		s.logError("ListConfigs", err)
		return nil, errno.New(errno.InternalError, "")
	}
	items := make([]*syspb.ConfigItem, 0, len(rows))
	for i := range rows {
		items = append(items, configItem(&rows[i]))
	}
	return &syspb.ListConfigsResp{Items: items}, nil
}

// GetConfigs returns selected config rows for service-side hot refresh.
// Missing keys are simply omitted from the response.
func (s *Service) GetConfigs(ctx context.Context, req *syspb.GetConfigsReq) (*syspb.GetConfigsResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	if req == nil || len(req.Keys) == 0 {
		return &syspb.GetConfigsResp{Items: []*syspb.ConfigItem{}}, nil
	}
	if len(req.Keys) > 64 {
		return nil, errno.New(errno.InvalidParam, "配置键数量过多")
	}
	keys := make([]string, 0, len(req.Keys))
	seen := make(map[string]bool, len(req.Keys))
	for _, raw := range req.Keys {
		key := strings.TrimSpace(raw)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return &syspb.GetConfigsResp{Items: []*syspb.ConfigItem{}}, nil
	}
	rows, err := s.opts.Store.GetConfigs(ctx, keys)
	if err != nil {
		s.logError("GetConfigs", err)
		return nil, errno.New(errno.InternalError, "")
	}
	items := make([]*syspb.ConfigItem, 0, len(rows))
	for i := range rows {
		items = append(items, configItem(&rows[i]))
	}
	return &syspb.GetConfigsResp{Items: items}, nil
}

// SetConfig upserts one whitelisted config key (admin).
func (s *Service) SetConfig(ctx context.Context, req *syspb.SetConfigReq) (*syspb.SetConfigResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, errno.New(errno.InvalidParam, "")
	}
	key := strings.TrimSpace(req.Key)
	if err := validateConfig(key, req.Value); err != nil {
		return nil, err
	}
	if len(req.Description) > 255 {
		return nil, errno.New(errno.InvalidParam, "描述过长")
	}
	cfg := model.Config{Key: key, Value: req.Value, Description: req.Description, UpdatedBy: ident.ActorID, UpdatedAt: s.opts.Now()}
	if err := s.opts.Store.SetConfig(ctx, cfg); err != nil {
		s.logError("SetConfig", err)
		return nil, errno.New(errno.InternalError, "")
	}
	s.audit(ctx, ident.ActorID, "config.set", "config", 0, map[string]any{"key": key})
	return &syspb.SetConfigResp{Item: configItem(&cfg)}, nil
}

// DeleteConfig removes one config key (admin).
func (s *Service) DeleteConfig(ctx context.Context, req *syspb.DeleteConfigReq) (*syspb.DeleteConfigResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil || strings.TrimSpace(req.Key) == "" {
		return nil, errno.New(errno.InvalidParam, "")
	}
	key := strings.TrimSpace(req.Key)
	if err := validateConfigKey(key); err != nil {
		return nil, err
	}
	ok, err := s.opts.Store.DeleteConfig(ctx, key)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, errno.New(errno.ConfigNotFound, "")
		}
		s.logError("DeleteConfig", err)
		return nil, errno.New(errno.InternalError, "")
	}
	if !ok {
		return nil, errno.New(errno.ConfigNotFound, "")
	}
	s.audit(ctx, ident.ActorID, "config.delete", "config", 0, map[string]any{"key": key})
	return &syspb.DeleteConfigResp{}, nil
}
