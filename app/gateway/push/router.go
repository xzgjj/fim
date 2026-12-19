package push

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"fim/app/gateway/rpcapi"
	"fim/pkg/redisx"
)

// LocalHub is the local connection hub surface needed by routing and RPC.
type LocalHub interface {
	LocalDeliverChecked(userID int64, deviceID, connID string, frame []byte) error
	Kick(userID int64, deviceID, reason string)
	ConnCount() int
	UserCount() int
}

// PeerClient forwards frames to a peer gateway.
type PeerClient interface {
	Push(ctx context.Context, gatewayID string, req *rpcapi.PushReq) error
	Kick(ctx context.Context, gatewayID string, req *rpcapi.KickReq) error
}

// Router resolves im:conn:* records and delivers local or remote frames.
type Router struct {
	SelfID    string
	Redis     redis.Cmdable
	Hub       LocalHub
	Peers     PeerClient
	ScanCount int64
	Timeout   time.Duration
	Logger    *slog.Logger
}

// Online reports whether the user has at least one registered connection.
func (r *Router) Online(ctx context.Context, userID int64) bool {
	return len(r.resolve(ctx, userID, "")) > 0
}

// Deliver routes frame to one device (deviceID non-empty) or every device.
// Remote delivery failures are returned so the consumer can retry; local
// failures mean the connection disappeared or was closed as a slow consumer,
// which a later reconnect/resync recovers, so they are only logged.
func (r *Router) Deliver(ctx context.Context, userID int64, deviceID string, frame []byte) error {
	recs := r.resolve(ctx, userID, deviceID)
	var errs []error
	for _, rec := range recs {
		if err := r.deliverOne(ctx, userID, rec, frame); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *Router) deliverOne(ctx context.Context, userID int64, rec redisx.DeviceConn, frame []byte) error {
	if rec.GatewayID == r.SelfID {
		if err := r.Hub.LocalDeliverChecked(userID, rec.DeviceID, rec.ConnID, frame); err != nil {
			r.warn("local deliver skipped", userID, slog.Any("error", err))
		}
		return nil
	}
	if r.Peers == nil {
		return nil
	}
	callCtx, cancel := r.withTimeout(ctx)
	defer cancel()
	err := r.Peers.Push(callCtx, rec.GatewayID, &rpcapi.PushReq{
		UserID: userID, DeviceID: rec.DeviceID, ConnID: rec.ConnID, Frame: frame,
	})
	if err != nil {
		r.warn("remote push failed", userID, slog.String("gatewayId", rec.GatewayID), slog.Any("error", err))
	}
	return err
}

// Kick sends kick{reason} to every matching device connection (then closes).
// Remote failures are returned so the consumer retries the kick event.
func (r *Router) Kick(ctx context.Context, userID int64, deviceID, reason string) error {
	var errs []error
	for _, rec := range r.resolve(ctx, userID, deviceID) {
		if err := r.kickOne(ctx, userID, rec, reason); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *Router) kickOne(ctx context.Context, userID int64, rec redisx.DeviceConn, reason string) error {
	if rec.GatewayID == r.SelfID {
		r.Hub.Kick(userID, rec.DeviceID, reason)
		return nil
	}
	if r.Peers == nil {
		return nil
	}
	callCtx, cancel := r.withTimeout(ctx)
	defer cancel()
	if err := r.Peers.Kick(callCtx, rec.GatewayID, &rpcapi.KickReq{UserID: userID, DeviceID: rec.DeviceID, Reason: reason}); err != nil {
		r.warn("remote kick failed", userID, slog.String("gatewayId", rec.GatewayID), slog.Any("error", err))
		return err
	}
	return nil
}

func (r *Router) resolve(ctx context.Context, userID int64, deviceID string) []redisx.DeviceConn {
	if r.Redis == nil {
		return nil
	}
	if deviceID != "" {
		rec, ok, err := redisx.GetConn(ctx, r.Redis, userID, deviceID)
		if err != nil {
			r.warn("conn lookup failed", userID, slog.Any("error", err))
			return nil
		}
		if !ok {
			return nil
		}
		return []redisx.DeviceConn{rec}
	}
	recs, err := redisx.ScanUserConns(ctx, r.Redis, userID, r.ScanCount)
	if err != nil {
		r.warn("conn scan failed", userID, slog.Any("error", err))
		return nil
	}
	return recs
}

func (r *Router) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.Timeout > 0 {
		return context.WithTimeout(ctx, r.Timeout)
	}
	return ctx, func() {}
}

func (r *Router) warn(msg string, userID int64, attrs ...any) {
	if r.Logger != nil {
		all := append([]any{slog.Int64("userId", userID)}, attrs...)
		r.Logger.Warn(msg, all...)
	}
}
