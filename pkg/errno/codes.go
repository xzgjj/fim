// Package errno defines the single source of truth for FIM business error codes.
//
// Codes are segmented by domain: 1xxxx common, 2xxxx auth/gateway, 3xxxx user,
// 4xxxx conversation, 5xxxx group, 6xxxx file, 7xxxx system, 8xxxx internal,
// 9xxxx rate limit. See docs/fim数据模型与接口设计.md section 5.
package errno

// Code type keeps business codes strongly typed at call sites.
type Code int

const (
	OK              Code = 0
	InvalidParam    Code = 10001
	PayloadTooLarge Code = 10002

	Unauthorized    Code = 20001
	SessionRevoked  Code = 20002
	Forbidden       Code = 20003
	WsTicketInvalid Code = 20004

	UserNotFound          Code = 30001
	PasswordIncorrect     Code = 30002
	AccountExists         Code = 30003
	UserBanned            Code = 30004
	CannotAddSelf         Code = 30005
	AlreadyFriends        Code = 30006
	FriendRequestNotFound Code = 30007
	BlockedRelation       Code = 30008
	// SessionAlreadyActive rejects a second login of the same account on the
	// same device while its session is still active.
	SessionAlreadyActive Code = 30009

	ConversationNotFound  Code = 40001
	NotConversationMember Code = 40002
	MessageNotFound       Code = 40003
	RecallExpired         Code = 40004
	NotGroupConversation  Code = 40005
	FavoriteNotFound      Code = 40006
	EditExpired           Code = 40007
	EditNotAllowed        Code = 40008

	GroupNotFound         Code = 50001
	NotGroupMember        Code = 50002
	GroupDisbanded        Code = 50003
	GroupPermissionDenied Code = 50004
	GroupMuteAll          Code = 50005
	MemberMuted           Code = 50006
	GroupMemberFull       Code = 50007
	OwnerCannotLeave      Code = 50008
	CannotOperateOwner    Code = 50009
	JoinRequestNotFound   Code = 50010
	NoticeLimitExceeded   Code = 50011
	NoticeNotFound        Code = 50012

	FileTooLarge       Code = 60001
	FileTypeNotAllowed Code = 60002
	FileNotFound       Code = 60003
	UploadFailed       Code = 60004

	ConfigNotFound Code = 70001

	InternalError Code = 80001
	RateLimited   Code = 90001
)

// Meta describes one registered error code.
type Meta struct {
	Code    Code
	Name    string
	Message string
}

// definitions is the complete, ordered registry of FIM error codes.
var definitions = []Meta{
	{OK, "OK", "ok"},
	{InvalidParam, "InvalidParam", "参数错误"},
	{PayloadTooLarge, "PayloadTooLarge", "请求体或帧超限"},
	{Unauthorized, "Unauthorized", "未登录或令牌无效"},
	{SessionRevoked, "SessionRevoked", "会话已失效，请重新登录"},
	{Forbidden, "Forbidden", "越权操作"},
	{WsTicketInvalid, "WsTicketInvalid", "票据无效或已过期"},
	{UserNotFound, "UserNotFound", "用户不存在"},
	{PasswordIncorrect, "PasswordIncorrect", "账号或密码错误"},
	{AccountExists, "AccountExists", "账号已注册"},
	{UserBanned, "UserBanned", "账号已封禁"},
	{CannotAddSelf, "CannotAddSelf", "不能添加自己为好友"},
	{AlreadyFriends, "AlreadyFriends", "已是好友"},
	{FriendRequestNotFound, "FriendRequestNotFound", "申请不存在或已处理"},
	{BlockedRelation, "BlockedRelation", "已拉黑或被拉黑，无法操作"},
	{SessionAlreadyActive, "SessionAlreadyActive", "该账号已在本设备登录，请先退出登录"},
	{ConversationNotFound, "ConversationNotFound", "会话不存在"},
	{NotConversationMember, "NotConversationMember", "非会话成员"},
	{MessageNotFound, "MessageNotFound", "消息不存在"},
	{RecallExpired, "RecallExpired", "超过24小时不可撤回"},
	{NotGroupConversation, "NotGroupConversation", "非群会话，不支持该操作"},
	{FavoriteNotFound, "FavoriteNotFound", "收藏不存在或已删除"},
	{EditExpired, "EditExpired", "超过24小时不可编辑"},
	{EditNotAllowed, "EditNotAllowed", "该消息不支持编辑"},
	{GroupNotFound, "GroupNotFound", "群不存在"},
	{NotGroupMember, "NotGroupMember", "非群成员"},
	{GroupDisbanded, "GroupDisbanded", "群已解散或已封禁"},
	{GroupPermissionDenied, "GroupPermissionDenied", "群权限不足"},
	{GroupMuteAll, "GroupMuteAll", "群已全员禁言"},
	{MemberMuted, "MemberMuted", "个人被禁言"},
	{GroupMemberFull, "GroupMemberFull", "群成员数达上限"},
	{OwnerCannotLeave, "OwnerCannotLeave", "群主不能直接退群"},
	{CannotOperateOwner, "CannotOperateOwner", "不能操作群主"},
	{JoinRequestNotFound, "JoinRequestNotFound", "入群申请不存在或已处理"},
	{NoticeLimitExceeded, "NoticeLimitExceeded", "群公告最多保留 2 条，请编辑或删除旧公告"},
	{NoticeNotFound, "NoticeNotFound", "群公告不存在或已删除"},
	{FileTooLarge, "FileTooLarge", "文件超过大小限制"},
	{FileTypeNotAllowed, "FileTypeNotAllowed", "文件类型不允许"},
	{FileNotFound, "FileNotFound", "文件不存在或无访问权限"},
	{UploadFailed, "UploadFailed", "对象存储写入失败"},
	{ConfigNotFound, "ConfigNotFound", "配置项不存在"},
	{InternalError, "InternalError", "内部错误"},
	{RateLimited, "RateLimited", "操作过于频繁"},
}

var byCode = buildIndex()

func buildIndex() map[Code]Meta {
	index := make(map[Code]Meta, len(definitions))
	for _, meta := range definitions {
		if _, exists := index[meta.Code]; exists {
			panic("duplicate errno code definition")
		}
		index[meta.Code] = meta
	}
	return index
}

// All returns a copy of every registered error code definition.
func All() []Meta {
	out := make([]Meta, len(definitions))
	copy(out, definitions)
	return out
}

// Lookup returns the metadata for a code and whether it is registered.
func Lookup(code Code) (Meta, bool) {
	meta, ok := byCode[code]
	return meta, ok
}

// DefaultMessage returns the registered message for code, or InternalError's message.
func DefaultMessage(code Code) string {
	if meta, ok := byCode[code]; ok {
		return meta.Message
	}
	return byCode[InternalError].Message
}
