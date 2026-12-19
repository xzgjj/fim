// Package pb defines the hand-written Log RPC contract (spec5-1).
package pb

import "fim/pkg/rpcx"

// Log RPC method paths.
const (
	MethodQueryLogs      = "/fim.log.Log/QueryLogs"
	MethodWriteBatch     = "/fim.log.Log/WriteBatch"
	MethodStatsErrorRate = "/fim.log.Log/StatsErrorRate"
)

// LogItem is one structured log record.
type LogItem struct {
	EventID    string         `json:"eventId"`
	Category   string         `json:"category"`
	Service    string         `json:"service"`
	Level      string         `json:"level"`
	EventType  string         `json:"eventType"`
	TraceID    string         `json:"traceId"`
	UserID     int64          `json:"userId"`
	IP         string         `json:"ip"`
	Source     string         `json:"source"`
	Detail     map[string]any `json:"detail"`
	OccurredAt int64          `json:"occurredAt"`
}

// QueryLogsReq filters log_event rows.
type QueryLogsReq struct {
	Category  string `json:"category"`
	Level     string `json:"level"`
	Service   string `json:"service"`
	EventType string `json:"eventType"`
	UserID    int64  `json:"userId"`
	TraceID   string `json:"traceId"`
	Keyword   string `json:"keyword"`
	From      int64  `json:"from"`
	To        int64  `json:"to"`
	Page      int32  `json:"page"`
	PageSize  int32  `json:"pageSize"`
}

// QueryLogsResp carries one page of logs.
type QueryLogsResp struct {
	rpcx.Base
	Items   []*LogItem `json:"items"`
	Total   int64      `json:"total"`
	HasMore bool       `json:"hasMore"`
}

// RespBase implements rpcx.Envelope.
func (r *QueryLogsResp) RespBase() *rpcx.Base { return &r.Base }

// WriteBatchReq writes a batch of events directly (internal/test path).
type WriteBatchReq struct {
	Events []*LogItem `json:"events"`
}

// WriteBatchResp reports how many rows were accepted.
type WriteBatchResp struct {
	rpcx.Base
	Written int32 `json:"written"`
}

// RespBase implements rpcx.Envelope.
func (r *WriteBatchResp) RespBase() *rpcx.Base { return &r.Base }

// StatsErrorRateReq asks for per-event-type error rates in a time window.
type StatsErrorRateReq struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// ErrorRateItem is one event type's aggregated counts.
type ErrorRateItem struct {
	EventType string `json:"eventType"`
	Total     int64  `json:"total"`
	Errors    int64  `json:"errors"`
}

// StatsErrorRateResp carries the aggregation.
type StatsErrorRateResp struct {
	rpcx.Base
	Items []*ErrorRateItem `json:"items"`
}

// RespBase implements rpcx.Envelope.
func (r *StatsErrorRateResp) RespBase() *rpcx.Base { return &r.Base }
