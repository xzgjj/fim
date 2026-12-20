// Package client is the typed System RPC client used by gateway.
package client

import (
	"context"
	"encoding/json"
	"time"

	"google.golang.org/grpc"

	"fim/app/system/rpc/pb"
	"fim/pkg/adminauth"
	"fim/pkg/rpcx"
)

// Client calls fim.system.System over zRPC + JSON codec.
type Client struct{ conn *grpc.ClientConn }

// New dials the direct endpoints.
func New(endpoints []string, timeout time.Duration) (*Client, error) {
	conn, _, err := rpcx.Dial(endpoints, timeout)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn}, nil
}

// Close closes the underlying connection.
func (c *Client) Close() error { return c.conn.Close() }

func call[R rpcx.Envelope](ctx context.Context, conn *grpc.ClientConn, method string, req any, resp R) (R, error) {
	if err := rpcx.Call(ctx, conn, method, req, resp); err != nil {
		var zero R
		return zero, err
	}
	return resp, nil
}

func (c *Client) AdminLogin(ctx context.Context, req *pb.AdminLoginReq) (*pb.AdminLoginResp, error) {
	return call(ctx, c.conn, pb.MethodAdminLogin, req, &pb.AdminLoginResp{})
}
func (c *Client) AdminChangePassword(ctx context.Context, req *pb.AdminChangePasswordReq) (*pb.AdminChangePasswordResp, error) {
	return call(ctx, c.conn, pb.MethodAdminChangePassword, req, &pb.AdminChangePasswordResp{})
}
func (c *Client) AdminListUsers(ctx context.Context, req *pb.AdminListUsersReq) (*pb.AdminListUsersResp, error) {
	return call(ctx, c.conn, pb.MethodAdminListUsers, req, &pb.AdminListUsersResp{})
}
func (c *Client) AdminSetUserStatus(ctx context.Context, req *pb.AdminSetUserStatusReq) (*pb.AdminSetUserStatusResp, error) {
	return call(ctx, c.conn, pb.MethodAdminSetUserStatus, req, &pb.AdminSetUserStatusResp{})
}
func (c *Client) AdminListGroups(ctx context.Context, req *pb.AdminListGroupsReq) (*pb.AdminListGroupsResp, error) {
	return call(ctx, c.conn, pb.MethodAdminListGroups, req, &pb.AdminListGroupsResp{})
}
func (c *Client) AdminSetGroupStatus(ctx context.Context, req *pb.AdminSetGroupStatusReq) (*pb.AdminSetGroupStatusResp, error) {
	return call(ctx, c.conn, pb.MethodAdminSetGroupStatus, req, &pb.AdminSetGroupStatusResp{})
}
func (c *Client) StatsOverview(ctx context.Context, req *pb.StatsOverviewReq) (*pb.StatsOverviewResp, error) {
	return call(ctx, c.conn, pb.MethodStatsOverview, req, &pb.StatsOverviewResp{})
}
func (c *Client) StatsDaily(ctx context.Context, req *pb.StatsDailyReq) (*pb.StatsDailyResp, error) {
	return call(ctx, c.conn, pb.MethodStatsDaily, req, &pb.StatsDailyResp{})
}
func (c *Client) ListConfigs(ctx context.Context, req *pb.ListConfigsReq) (*pb.ListConfigsResp, error) {
	return call(ctx, c.conn, pb.MethodListConfigs, req, &pb.ListConfigsResp{})
}
func (c *Client) GetConfigs(ctx context.Context, req *pb.GetConfigsReq) (*pb.GetConfigsResp, error) {
	return call(ctx, c.conn, pb.MethodGetConfigs, req, &pb.GetConfigsResp{})
}
func (c *Client) SetConfig(ctx context.Context, req *pb.SetConfigReq) (*pb.SetConfigResp, error) {
	return call(ctx, c.conn, pb.MethodSetConfig, req, &pb.SetConfigResp{})
}
func (c *Client) DeleteConfig(ctx context.Context, req *pb.DeleteConfigReq) (*pb.DeleteConfigResp, error) {
	return call(ctx, c.conn, pb.MethodDeleteConfig, req, &pb.DeleteConfigResp{})
}
func (c *Client) ListAnnouncements(ctx context.Context, req *pb.ListAnnouncementsReq) (*pb.ListAnnouncementsResp, error) {
	return call(ctx, c.conn, pb.MethodListAnnouncements, req, &pb.ListAnnouncementsResp{})
}
func (c *Client) CreateAnnouncement(ctx context.Context, req *pb.CreateAnnouncementReq) (*pb.CreateAnnouncementResp, error) {
	return call(ctx, c.conn, pb.MethodCreateAnnouncement, req, &pb.CreateAnnouncementResp{})
}
func (c *Client) UpdateAnnouncement(ctx context.Context, req *pb.UpdateAnnouncementReq) (*pb.UpdateAnnouncementResp, error) {
	return call(ctx, c.conn, pb.MethodUpdateAnnouncement, req, &pb.UpdateAnnouncementResp{})
}
func (c *Client) PublishAnnouncement(ctx context.Context, req *pb.AnnouncementActionReq) (*pb.PublishAnnouncementResp, error) {
	return call(ctx, c.conn, pb.MethodPublishAnnouncement, req, &pb.PublishAnnouncementResp{})
}
func (c *Client) OfflineAnnouncement(ctx context.Context, req *pb.AnnouncementActionReq) (*pb.OfflineAnnouncementResp, error) {
	return call(ctx, c.conn, pb.MethodOfflineAnnouncement, req, &pb.OfflineAnnouncementResp{})
}
func (c *Client) DeleteAnnouncement(ctx context.Context, req *pb.AnnouncementActionReq) (*pb.DeleteAnnouncementResp, error) {
	return call(ctx, c.conn, pb.MethodDeleteAnnouncement, req, &pb.DeleteAnnouncementResp{})
}
func (c *Client) ActiveAnnouncements(ctx context.Context, req *pb.ActiveAnnouncementsReq) (*pb.ActiveAnnouncementsResp, error) {
	return call(ctx, c.conn, pb.MethodActiveAnnouncements, req, &pb.ActiveAnnouncementsResp{})
}

// configPollActorID identifies read-only service-side config polling calls.
const configPollActorID = 1

// ConfigFetcher adapts System.GetConfigs for pkg/hotconfig watchers.
type ConfigFetcher struct {
	Client *Client
	Token  string
}

// Fetch pulls the selected keys with internal admin metadata attached.
func (f ConfigFetcher) Fetch(ctx context.Context, keys []string) (map[string]json.RawMessage, error) {
	ctx = adminauth.WithOutgoing(ctx, f.Token, configPollActorID, adminauth.RoleAdmin)
	resp, err := f.Client.GetConfigs(ctx, &pb.GetConfigsReq{Keys: keys})
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(resp.Items))
	for _, item := range resp.Items {
		if item == nil {
			continue
		}
		out[item.Key] = append(json.RawMessage(nil), item.Value...)
	}
	return out, nil
}
