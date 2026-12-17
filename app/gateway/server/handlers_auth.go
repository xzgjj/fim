package server

import (
	"net/http"

	authpb "fim/app/auth/rpc/pb"
	"fim/app/gateway/response"
	"fim/pkg/errno"
	"fim/pkg/middleware"
)

type registerReq struct {
	Account  string `json:"account"`
	Password string `json:"password"`
	Nickname string `json:"nickname"`
}

type loginReq struct {
	Account    string `json:"account"`
	Password   string `json:"password"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
}

type refreshReq struct {
	RefreshToken string `json:"refreshToken"`
	DeviceID     string `json:"deviceId"`
}

type authUserView struct {
	UserID       int64  `json:"userId"`
	Account      string `json:"account"`
	Nickname     string `json:"nickname"`
	AvatarFileID int64  `json:"avatarFileId"`
	Signature    string `json:"signature"`
	Gender       int32  `json:"gender"`
}

type loginData struct {
	AccessToken  string        `json:"accessToken"`
	RefreshToken string        `json:"refreshToken"`
	ExpiresIn    int64         `json:"expiresIn"`
	User         *authUserView `json:"user,omitempty"`
}

type tokenData struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresIn    int64  `json:"expiresIn"`
}

type sessionsData struct {
	Items []authpb.SessionItem `json:"items"`
}

type ticketData struct {
	Ticket    string `json:"ticket"`
	ExpiresIn int64  `json:"expiresIn"`
}

func (a *App) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if err := response.Decode(r, &req); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, err := a.auth.Register(r.Context(), &authpb.RegisterReq{
		Account: req.Account, Password: req.Password, Nickname: req.Nickname,
	})
	if err != nil {
		a.writeRPCError(w, r, "auth.Register", err)
		return
	}
	response.Write(w, r, map[string]int64{"userId": resp.UserID}, nil)
}

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := response.Decode(r, &req); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if err := a.checkDeviceHeader(r, req.DeviceID); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if !a.allowLoginAccount(r.Context(), req.Account) {
		response.Write(w, r, nil, errno.New(errno.RateLimited, ""))
		return
	}
	resp, err := a.auth.Login(r.Context(), &authpb.LoginReq{
		Account: req.Account, Password: req.Password,
		DeviceID: req.DeviceID, DeviceName: req.DeviceName,
		IP: clientIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		a.writeRPCError(w, r, "auth.Login", err)
		return
	}
	response.Write(w, r, loginData{
		AccessToken: resp.AccessToken, RefreshToken: resp.RefreshToken,
		ExpiresIn: resp.ExpiresIn, User: authUserViewOf(resp.User),
	}, nil)
}

func (a *App) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshReq
	if err := response.Decode(r, &req); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if err := a.checkDeviceHeader(r, req.DeviceID); err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, err := a.auth.Refresh(r.Context(), &authpb.RefreshReq{
		RefreshToken: req.RefreshToken, DeviceID: req.DeviceID,
		IP: clientIP(r), UserAgent: r.UserAgent(),
	})
	if err != nil {
		a.writeRPCError(w, r, "auth.Refresh", err)
		return
	}
	response.Write(w, r, tokenData{
		AccessToken: resp.AccessToken, RefreshToken: resp.RefreshToken, ExpiresIn: resp.ExpiresIn,
	}, nil)
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	_, err = a.auth.Logout(r.Context(), &authpb.LogoutReq{
		UserID: caller.UserID, DeviceID: caller.DeviceID, SessionID: caller.SessionID,
	})
	if err != nil {
		a.writeRPCError(w, r, "auth.Logout", err)
		return
	}
	response.Write(w, r, nil, nil)
}

func (a *App) handleWsTicket(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	if r.Header.Get(headerDeviceID) != caller.DeviceID {
		response.Write(w, r, nil, errno.New(errno.Unauthorized, "缺少或错误的设备标识"))
		return
	}
	resp, err := a.auth.CreateWsTicket(r.Context(), &authpb.CreateWsTicketReq{
		UserID: caller.UserID, DeviceID: caller.DeviceID, SessionID: caller.SessionID,
	})
	if err != nil {
		a.writeRPCError(w, r, "auth.CreateWsTicket", err)
		return
	}
	response.Write(w, r, ticketData{Ticket: resp.Ticket, ExpiresIn: resp.ExpiresIn}, nil)
}

func (a *App) handleListSessions(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	resp, err := a.auth.ListSessions(r.Context(), &authpb.ListSessionsReq{
		UserID: caller.UserID, CurrentDeviceID: caller.DeviceID,
	})
	if err != nil {
		a.writeRPCError(w, r, "auth.ListSessions", err)
		return
	}
	items := resp.Items
	if items == nil {
		items = []authpb.SessionItem{}
	}
	response.Write(w, r, sessionsData{Items: items}, nil)
}

func (a *App) handleKickSession(w http.ResponseWriter, r *http.Request) {
	caller, err := a.caller(r)
	if err != nil {
		response.Write(w, r, nil, err)
		return
	}
	deviceID := pathParam(r, "deviceId")
	if deviceID == "" {
		response.Write(w, r, nil, errno.New(errno.InvalidParam, ""))
		return
	}
	_, err = a.auth.KickSession(r.Context(), &authpb.KickSessionReq{
		UserID: caller.UserID, TargetDeviceID: deviceID, Reason: "kick",
	})
	if err != nil {
		a.writeRPCError(w, r, "auth.KickSession", err)
		return
	}
	response.Write(w, r, nil, nil)
}

// checkDeviceHeader requires X-Device-Id and requires it to match the body.
func (a *App) checkDeviceHeader(r *http.Request, bodyDeviceID string) error {
	hdr := r.Header.Get(headerDeviceID)
	if hdr == "" || bodyDeviceID == "" || hdr != bodyDeviceID {
		return errno.New(errno.InvalidParam, "设备标识缺失或不一致")
	}
	return nil
}

func (a *App) caller(r *http.Request) (middleware.Caller, error) {
	caller, ok := middleware.CallerFrom(r.Context())
	if !ok {
		return middleware.Caller{}, errno.New(errno.Unauthorized, "")
	}
	return caller, nil
}

// writeRPCError logs unexpected downstream failures and writes the envelope,
// passing business errors through unchanged.
func (a *App) writeRPCError(w http.ResponseWriter, r *http.Request, op string, err error) {
	e := errno.FromError(err)
	if e.Code == errno.InternalError {
		response.Write(w, r, nil, a.internal(r, op, err))
		return
	}
	response.Write(w, r, nil, e)
}

func authUserViewOf(u *authpb.UserInfo) *authUserView {
	if u == nil {
		return nil
	}
	return &authUserView{
		UserID: u.UserID, Account: u.Account, Nickname: u.Nickname,
		AvatarFileID: u.AvatarFileID, Signature: u.Signature, Gender: u.Gender,
	}
}
