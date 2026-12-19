package server

import (
	"net/http"
	"strconv"

	filepb "fim/app/file/rpc/pb"
	"fim/app/gateway/response"
	userpb "fim/app/user/rpc/pb"
	"fim/pkg/errno"
)

type userView struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Signature    string `json:"signature"`
	Gender       int32  `json:"gender"`
	Status       int32  `json:"status"`
	CreatedAt    int64  `json:"createdAt"`
}

type updateMeReq struct {
	Nickname     *string `json:"nickname"`
	Signature    *string `json:"signature"`
	AvatarFileID *int64  `json:"avatarFileId"`
	FileID       *int64  `json:"fileId"` // alias accepted per API doc wording
	Gender       *int32  `json:"gender"`
}

func (a *App) handleGetMe(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	a.writeUser(w, r, caller.UserID, "user.GetUser")
}

func (a *App) handleGetUser(w http.ResponseWriter, r *http.Request) {
	if _, err := a.caller(r); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	id, err := strconv.ParseInt(pathParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "用户 ID 不合法"))
		return
	}
	resp, err := a.users.GetUser(r.Context(), &userpb.GetUserReq{UserID: id})
	if err != nil {
		a.writeRPCError(w, r, "user.GetUser", err)
		return
	}
	u := resp.User
	if u == nil {
		response.Write(w, r, nil, errno.New(errno.UserNotFound, ""))
		return
	}
	response.Write(w, r, publicUserView{
		UserID: u.UserID, Account: maskAccount(u.Account), Nickname: u.Nickname,
		AvatarFileID: u.AvatarFileID, Signature: u.Signature,
	}, nil)
}

func (a *App) writeUser(w http.ResponseWriter, r *http.Request, userID int64, op string) {
	resp, err := a.users.GetUser(r.Context(), &userpb.GetUserReq{UserID: userID})
	if err != nil {
		a.writeRPCError(w, r, op, err)
		return
	}
	response.Write(w, r, userViewOf(resp.User), nil)
}

func (a *App) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	var req updateMeReq
	if err := response.Decode(r, &req); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	avatar := req.AvatarFileID
	if avatar == nil {
		avatar = req.FileID
	}
	resp, err := a.users.UpdateUser(r.Context(), &userpb.UpdateUserReq{
		UserID: caller.UserID, Nickname: req.Nickname, Signature: req.Signature,
		AvatarFileID: avatar, Gender: req.Gender,
	})
	if err != nil {
		a.writeRPCError(w, r, "user.UpdateUser", err)
		return
	}
	response.Write(w, r, userViewOf(resp.User), nil)
}

type avatarView struct {
	FileID    int64  `json:"fileId"`
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
}

// handleGetUserAvatar serves GET /api/v1/users/{id}/avatar. Avatar files are
// readable by any authenticated caller, but only when the file is the target
// user's current avatar and was uploaded by that user; the gateway calls the
// file service with the target user's identity so the access check stays in
// one place while still preventing arbitrary image access.
func (a *App) handleGetUserAvatar(w http.ResponseWriter, r *http.Request) {
	if _, err := a.caller(r); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	id, err := strconv.ParseInt(pathParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, "用户 ID 不合法"))
		return
	}
	resp, err := a.users.GetUser(r.Context(), &userpb.GetUserReq{UserID: id})
	if err != nil {
		a.writeRPCError(w, r, "user.GetUser", err)
		return
	}
	u := resp.User
	if u == nil {
		response.Write(w, r, nil, errno.New(errno.UserNotFound, ""))
		return
	}
	if u.AvatarFileID <= 0 {
		response.Write(w, r, avatarView{}, nil)
		return
	}
	if a.file == nil {
		response.Write(w, r, nil, errno.New(errno.InternalError, "文件服务未接入"))
		return
	}
	f, rpcErr := a.file.GetFile(r.Context(), &filepb.GetFileReq{UserID: u.UserID, FileID: u.AvatarFileID})
	if a.rpcFailed(w, r, "file.GetFile", rpcErr) {
		return
	}
	if f.UploaderID != u.UserID || f.Category != 1 {
		response.Write(w, r, nil, errno.New(errno.FileNotFound, ""))
		return
	}
	response.Write(w, r, avatarView{FileID: f.FileID, URL: f.URL, ExpiresAt: f.ExpiresAt}, nil)
}

func userViewOf(u *userpb.UserDTO) *userView {
	if u == nil {
		return nil
	}
	return &userView{
		UserID: u.UserID, Account: u.Account, Nickname: u.Nickname,
		AvatarFileID: u.AvatarFileID, Signature: u.Signature,
		Gender: u.Gender, Status: u.Status, CreatedAt: u.CreatedAt,
	}
}
