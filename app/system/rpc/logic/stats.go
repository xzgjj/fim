package logic

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"fim/app/system/rpc/model"
	syspb "fim/app/system/rpc/pb"
	"fim/pkg/errno"
)

type statIncoming struct {
	EventID    string          `json:"eventId"`
	EventType  string          `json:"eventType"`
	OccurredAt int64           `json:"occurredAt"`
	Payload    json.RawMessage `json:"payload"`
}

func asInt64(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	case int64:
		return n
	case int:
		return int64(n)
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	}
	return 0
}

// ConsumeRaw ingests one Kafka event and increments daily counters idempotently.
func statColumnFor(eventType string) string {
	switch eventType {
	case "user.register":
		return model.StatNewUser
	case "message.created":
		return model.StatMessage
	case "message.recalled":
		return model.StatRecall
	case "file.uploaded":
		return model.StatFile
	case "group.created":
		return model.StatGroup
	}
	return ""
}

func (s *Service) markActive(ctx context.Context, date string, userID int64) {
	if userID <= 0 || s.opts.Active == nil {
		return
	}
	added, err := s.opts.Active.Add(ctx, s.activeKey(date), strconv.FormatInt(userID, 10))
	if err != nil || !added {
		return
	}
	if err := s.opts.Store.IncrementStat(ctx, date, model.StatActive, 1); err != nil {
		s.logError("stat active", err)
	}
}

// ConsumeRaw ingests one Kafka event and increments daily counters idempotently.
func (s *Service) ConsumeRaw(ctx context.Context, raw []byte) error {
	var in statIncoming
	if err := json.Unmarshal(raw, &in); err != nil {
		return errno.New(errno.InvalidParam, "统计事件格式错误")
	}
	if in.EventType == "" {
		return errno.New(errno.InvalidParam, "缺少 eventType")
	}
	if in.EventID != "" && s.opts.Dedup != nil {
		added, err := s.opts.Dedup.Mark(ctx, "im:consumed:"+in.EventID, 72*time.Hour)
		if err != nil {
			s.opts.Logger.Warn("stat dedup failed", slog.Any("error", err))
		} else if !added {
			return nil
		}
	}
	payload := map[string]any{}
	if len(in.Payload) > 0 {
		_ = json.Unmarshal(in.Payload, &payload)
	}
	at := s.opts.Now()
	if in.OccurredAt > 0 {
		at = time.UnixMilli(in.OccurredAt)
	}
	date := s.dateString(at)
	userID := asInt64(payload["userId"])
	if userID == 0 {
		userID = asInt64(payload["senderId"])
	}
	s.markActive(ctx, date, userID)
	if column := statColumnFor(in.EventType); column != "" {
		if err := s.opts.Store.IncrementStat(ctx, date, column, 1); err != nil {
			return err
		}
	}
	return nil
}

func statItemFromRow(row *model.StatDaily) *syspb.StatDailyItem {
	return &syspb.StatDailyItem{
		Date: row.StatDate.Format("2006-01-02"), NewUsers: row.NewUserCnt, ActiveUsers: row.ActiveUserCnt,
		Messages: row.MessageCnt, Groups: row.GroupCnt, Files: row.FileCnt, Recalls: row.RecallCnt,
	}
}

// StatsOverview returns dashboard totals and today's counters.
func (s *Service) StatsOverview(ctx context.Context, req *syspb.StatsOverviewReq) (*syspb.StatsOverviewResp, error) {
	ident, err := s.admin.Authorize(ctx)
	if err != nil {
		return nil, err
	}
	dctx := s.adminCtx(ctx, ident.ActorID)
	users, err := s.opts.Users.CountUsers(dctx, nil)
	if err != nil {
		return nil, err
	}
	groups, err := s.opts.Groups.CountGroups(dctx, nil)
	if err != nil {
		return nil, err
	}
	today := s.dateString(s.opts.Now())
	out := &syspb.StatsOverviewResp{TotalUsers: users.Total, TotalGroups: groups.Total}
	row, err := s.opts.Store.GetStat(ctx, today)
	if err == nil {
		out.TodayNewUsers = row.NewUserCnt
		out.TodayActiveUsers = row.ActiveUserCnt
		out.TodayMessages = row.MessageCnt
		out.TodayFiles = row.FileCnt
		out.TodayRecalls = row.RecallCnt
	} else if err != model.ErrNotFound {
		return nil, err
	}
	if s.opts.Active != nil {
		if n, err := s.opts.Active.Count(ctx, s.activeKey(today)); err == nil && n > out.TodayActiveUsers {
			out.TodayActiveUsers = n
		}
	}
	if req != nil {
		out.OnlineConnections = req.OnlineConnections
	}
	return out, nil
}

// StatsDaily returns daily counters for [from, to] (default last 7 days).
func (s *Service) StatsDaily(ctx context.Context, req *syspb.StatsDailyReq) (*syspb.StatsDailyResp, error) {
	if _, err := s.admin.Authorize(ctx); err != nil {
		return nil, err
	}
	now := s.opts.Now()
	from, to := s.dateString(now.AddDate(0, 0, -6)), s.dateString(now)
	if req != nil && (strings.TrimSpace(req.From) != "" || strings.TrimSpace(req.To) != "") {
		from, to = strings.TrimSpace(req.From), strings.TrimSpace(req.To)
		fromTime, fErr := time.Parse("2006-01-02", from)
		toTime, tErr := time.Parse("2006-01-02", to)
		if fErr != nil || tErr != nil {
			return nil, errno.New(errno.InvalidParam, "日期格式错误")
		}
		if from > to {
			return nil, errno.New(errno.InvalidParam, "日期范围不合法")
		}
		maxDays := s.opts.MaxRangeDays
		if maxDays <= 0 {
			maxDays = 366
		}
		// Inclusive day count; guards unbounded range scans (AUX-004).
		if days := int(toTime.Sub(fromTime).Hours()/24) + 1; days > maxDays {
			return nil, errno.New(errno.InvalidParam, "日期范围超过上限")
		}
	}
	rows, err := s.opts.Store.StatRange(ctx, from, to)
	if err != nil {
		s.logError("StatsDaily", err)
		return nil, errno.New(errno.InternalError, "")
	}
	items := make([]*syspb.StatDailyItem, 0, len(rows))
	for i := range rows {
		items = append(items, statItemFromRow(&rows[i]))
	}
	return &syspb.StatsDailyResp{Items: items}, nil
}
