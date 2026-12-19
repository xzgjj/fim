package call

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"fim/pkg/wsproto"
	"github.com/redis/go-redis/v9"
)

// SweepOnce processes due deadlines from the im:call:deadline ZSET. Any
// gateway may sweep, so a crashed owner gateway is compensated after the
// stored deadline; idempotent record keys prevent duplicate call records.
func (s *Service) SweepOnce(ctx context.Context) (int, error) {
	now := s.o.Now().UnixMilli()
	ids, err := s.o.Redis.ZRangeByScore(ctx, keyDeadlineZSet, &redis.ZRangeBy{
		Min: "-inf", Max: strconv.FormatInt(now, 10), Offset: 0, Count: 50,
	}).Result()
	if err != nil {
		return 0, err
	}
	handled := 0
	var errs []error
	for _, callID := range ids {
		vals, hErr := s.o.Redis.HGetAll(ctx, callKey(callID)).Result()
		if hErr != nil {
			errs = append(errs, hErr)
			continue
		}
		if len(vals) == 0 {
			_ = s.o.Redis.ZRem(ctx, keyDeadlineZSet, callID).Err()
			continue
		}
		switch vals["state"] {
		case stateRinging:
			st, tErr := s.transition(ctx, callID, 0, "timeout")
			if tErr != nil {
				errs = append(errs, tErr)
				continue
			}
			if st.res != "ok" {
				if st.res == "state" {
					_ = s.o.Redis.ZRem(ctx, keyDeadlineZSet, callID).Err()
				}
				continue
			}
			s.notifyTimeout(ctx, st)
			handled++
		case stateConnected:
			st, tErr := s.transition(ctx, callID, 0, "max_duration")
			if tErr != nil {
				errs = append(errs, tErr)
				continue
			}
			if st.res != "ok" {
				if st.res == "state" {
					_ = s.o.Redis.ZRem(ctx, keyDeadlineZSet, callID).Err()
				}
				continue
			}
			s.notifyMaxDuration(ctx, st)
			s.recordFinish(ctx, st, int64(s.o.Config.MaxDuration/time.Second), RecordStatusEnded)
			handled++
		default:
			_ = s.o.Redis.ZRem(ctx, keyDeadlineZSet, callID).Err()
		}
	}
	return handled, errors.Join(errs...)
}

func (s *Service) notifyTimeout(ctx context.Context, st *transitionState) {
	s.deliverTo(ctx, st.callerID, st.callerDevice, wsproto.CmdCallTimeout, map[string]any{
		"callId": st.callID, "reason": "timeout",
	})
	s.deliverTo(ctx, st.calleeID, "", wsproto.CmdCallTimeout, map[string]any{
		"callId": st.callID, "reason": "timeout",
	})
}

func (s *Service) notifyMaxDuration(ctx context.Context, st *transitionState) {
	s.deliverTo(ctx, st.callerID, st.callerDevice, wsproto.CmdCallHangup, map[string]any{
		"callId": st.callID, "reason": "max_duration",
	})
	s.deliverTo(ctx, st.calleeID, st.calleeDevice, wsproto.CmdCallHangup, map[string]any{
		"callId": st.callID, "reason": "max_duration",
	})
}

// Run sweeps deadlines until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(s.o.Config.SweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.SweepOnce(ctx); err != nil {
				s.o.Logger.Warn("call sweep failed", slog.Any("error", err))
			}
		}
	}
}
