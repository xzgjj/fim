// Package client is the typed Group RPC client used by gateway/conversation.
package client

import (
	"context"
	"time"

	"google.golang.org/grpc"

	"fim/app/group/rpc/pb"
	"fim/pkg/rpcx"
)

// Client calls fim.group.Group over go-zero zRPC + JSON codec.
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

func call(c *Client, ctx context.Context, method string, req any, resp rpcx.Envelope) error {
	return rpcx.Call(ctx, c.conn, method, req, resp)
}

// CreateGroup creates a group.
func (c *Client) CreateGroup(ctx context.Context, req *pb.CreateGroupReq) (*pb.CreateGroupResp, error) {
	resp := &pb.CreateGroupResp{}
	if err := call(c, ctx, pb.MethodCreateGroup, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// GetGroup reads group detail.
func (c *Client) GetGroup(ctx context.Context, req *pb.GetGroupReq) (*pb.GetGroupResp, error) {
	resp := &pb.GetGroupResp{}
	if err := call(c, ctx, pb.MethodGetGroup, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// GetGroups batch-loads groups.
func (c *Client) GetGroups(ctx context.Context, req *pb.GetGroupsReq) (*pb.GetGroupsResp, error) {
	resp := &pb.GetGroupsResp{}
	if err := call(c, ctx, pb.MethodGetGroups, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// UpdateGroup updates name/avatar.
func (c *Client) UpdateGroup(ctx context.Context, req *pb.UpdateGroupReq) (*pb.UpdateGroupResp, error) {
	resp := &pb.UpdateGroupResp{}
	if err := call(c, ctx, pb.MethodUpdateGroup, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// SearchGroups searches groups by keyword.
func (c *Client) SearchGroups(ctx context.Context, req *pb.SearchGroupsReq) (*pb.SearchGroupsResp, error) {
	resp := &pb.SearchGroupsResp{}
	if err := call(c, ctx, pb.MethodSearchGroups, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListMyGroups lists groups I created or joined.
func (c *Client) ListMyGroups(ctx context.Context, req *pb.ListMyGroupsReq) (*pb.ListMyGroupsResp, error) {
	resp := &pb.ListMyGroupsResp{}
	if err := call(c, ctx, pb.MethodListMyGroups, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListMembers lists active group members.
func (c *Client) ListMembers(ctx context.Context, req *pb.ListMembersReq) (*pb.ListMembersResp, error) {
	resp := &pb.ListMembersResp{}
	if err := call(c, ctx, pb.MethodListMembers, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// InviteMembers invites users into a group.
func (c *Client) InviteMembers(ctx context.Context, req *pb.InviteMembersReq) (*pb.InviteMembersResp, error) {
	resp := &pb.InviteMembersResp{}
	if err := call(c, ctx, pb.MethodInviteMembers, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ApplyJoin applies to join a group.
func (c *Client) ApplyJoin(ctx context.Context, req *pb.ApplyJoinReq) (*pb.ApplyJoinResp, error) {
	resp := &pb.ApplyJoinResp{}
	if err := call(c, ctx, pb.MethodApplyJoin, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// HandleJoinRequest approves or rejects a join request.
func (c *Client) HandleJoinRequest(ctx context.Context, req *pb.HandleJoinRequestReq) (*pb.HandleJoinRequestResp, error) {
	resp := &pb.HandleJoinRequestResp{}
	if err := call(c, ctx, pb.MethodHandleJoinRequest, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListJoinRequests lists join requests received or sent.
func (c *Client) ListJoinRequests(ctx context.Context, req *pb.ListJoinRequestsReq) (*pb.ListJoinRequestsResp, error) {
	resp := &pb.ListJoinRequestsResp{}
	if err := call(c, ctx, pb.MethodListJoinRequests, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// KickMember removes a member.
func (c *Client) KickMember(ctx context.Context, req *pb.KickMemberReq) (*pb.KickMemberResp, error) {
	resp := &pb.KickMemberResp{}
	if err := call(c, ctx, pb.MethodKickMember, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// LeaveGroup leaves a group.
func (c *Client) LeaveGroup(ctx context.Context, req *pb.LeaveGroupReq) (*pb.LeaveGroupResp, error) {
	resp := &pb.LeaveGroupResp{}
	if err := call(c, ctx, pb.MethodLeaveGroup, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// SetMemberRole changes a member role.
func (c *Client) SetMemberRole(ctx context.Context, req *pb.SetMemberRoleReq) (*pb.SetMemberRoleResp, error) {
	resp := &pb.SetMemberRoleResp{}
	if err := call(c, ctx, pb.MethodSetMemberRole, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// MuteMember mutes a member.
func (c *Client) MuteMember(ctx context.Context, req *pb.MuteMemberReq) (*pb.MuteMemberResp, error) {
	resp := &pb.MuteMemberResp{}
	if err := call(c, ctx, pb.MethodMuteMember, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// SetMuteAll toggles all-member mute.
func (c *Client) SetMuteAll(ctx context.Context, req *pb.SetMuteAllReq) (*pb.SetMuteAllResp, error) {
	resp := &pb.SetMuteAllResp{}
	if err := call(c, ctx, pb.MethodSetMuteAll, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// PublishNotice publishes a group notice.
func (c *Client) PublishNotice(ctx context.Context, req *pb.PublishNoticeReq) (*pb.PublishNoticeResp, error) {
	resp := &pb.PublishNoticeResp{}
	if err := call(c, ctx, pb.MethodPublishNotice, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// UpdateNotice replaces an existing notice's content.
func (c *Client) UpdateNotice(ctx context.Context, req *pb.UpdateNoticeReq) (*pb.UpdateNoticeResp, error) {
	resp := &pb.UpdateNoticeResp{}
	if err := call(c, ctx, pb.MethodUpdateNotice, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// DeleteNotice removes one notice.
func (c *Client) DeleteNotice(ctx context.Context, req *pb.DeleteNoticeReq) (*pb.DeleteNoticeResp, error) {
	resp := &pb.DeleteNoticeResp{}
	if err := call(c, ctx, pb.MethodDeleteNotice, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListNotices lists group notices.
func (c *Client) ListNotices(ctx context.Context, req *pb.ListNoticesReq) (*pb.ListNoticesResp, error) {
	resp := &pb.ListNoticesResp{}
	if err := call(c, ctx, pb.MethodListNotices, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// DisbandGroup disbands a group.
func (c *Client) DisbandGroup(ctx context.Context, req *pb.DisbandGroupReq) (*pb.DisbandGroupResp, error) {
	resp := &pb.DisbandGroupResp{}
	if err := call(c, ctx, pb.MethodDisbandGroup, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CheckSendPermission checks whether a member may send messages.
func (c *Client) CheckSendPermission(ctx context.Context, req *pb.CheckSendPermissionReq) (*pb.CheckSendPermissionResp, error) {
	resp := &pb.CheckSendPermissionResp{}
	if err := call(c, ctx, pb.MethodCheckSendPermission, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ListMemberIDs pages active member ids.
func (c *Client) ListMemberIDs(ctx context.Context, req *pb.ListMemberIDsReq) (*pb.ListMemberIDsResp, error) {
	resp := &pb.ListMemberIDsResp{}
	if err := call(c, ctx, pb.MethodListMemberIDs, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// AdminSetGroupStatus sets group status (normal/banned).
func (c *Client) AdminSetGroupStatus(ctx context.Context, req *pb.AdminSetGroupStatusReq) (*pb.AdminSetGroupStatusResp, error) {
	resp := &pb.AdminSetGroupStatusResp{}
	if err := call(c, ctx, pb.MethodAdminSetGroupStatus, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// CountGroups returns the total number of active groups.
func (c *Client) CountGroups(ctx context.Context, req *pb.CountGroupsReq) (*pb.CountGroupsResp, error) {
	resp := &pb.CountGroupsResp{}
	if err := call(c, ctx, pb.MethodCountGroups, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// AdminListGroups lists groups for admin operations.
func (c *Client) AdminListGroups(ctx context.Context, req *pb.AdminListGroupsReq) (*pb.AdminListGroupsResp, error) {
	resp := &pb.AdminListGroupsResp{}
	if err := call(c, ctx, pb.MethodAdminListGroups, req, resp); err != nil {
		return nil, err
	}
	return resp, nil
}
