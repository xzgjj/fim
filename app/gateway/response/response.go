// Package response implements the gateway's unified REST response envelope.
package response

import (
	"encoding/json"
	"errors"
	"net/http"

	"fim/pkg/errno"
	"fim/pkg/middleware"
)

// Envelope is the fixed response body shape (R-04): code/message/data/traceId.
type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
	TraceID string `json:"traceId"`
}

// StatusFor maps a business error code to its HTTP status (spec1-2 1.1).
func StatusFor(code errno.Code) int {
	switch code {
	case errno.Unauthorized, errno.SessionRevoked, errno.WsTicketInvalid:
		return http.StatusUnauthorized
	case errno.Forbidden:
		return http.StatusForbidden
	case errno.RateLimited:
		return http.StatusTooManyRequests
	case errno.PayloadTooLarge:
		return http.StatusRequestEntityTooLarge
	default:
		return http.StatusOK
	}
}

// Write emits the envelope for data/err with the mapped HTTP status.
func Write(w http.ResponseWriter, r *http.Request, data any, err error) {
	e := errno.FromError(err)
	env := Envelope{Code: int(e.Code), Message: e.Msg, Data: nil, TraceID: middleware.TraceID(r.Context())}
	if err == nil {
		env.Code = 0
		env.Message = "ok"
		env.Data = data
	} else if env.Message == "" {
		env.Message = errno.DefaultMessage(e.Code)
	}
	writeJSON(w, StatusFor(errno.Code(env.Code)), env)
}

func writeJSON(w http.ResponseWriter, status int, env Envelope) {
	body, mErr := json.Marshal(env)
	if mErr != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"code":80001,"message":"内部错误","data":null,"traceId":""}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// Decode reads a JSON request body into dst. Malformed JSON or a body over the
// configured limit is reported as the matching errno code.
func Decode(r *http.Request, dst any) error {
	err := json.NewDecoder(r.Body).Decode(dst)
	if err == nil {
		return nil
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return errno.New(errno.PayloadTooLarge, "")
	}
	return errno.New(errno.InvalidParam, "请求参数格式错误")
}
