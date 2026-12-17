package errno

import "errors"

// Error is the business error carried across services and HTTP/WS boundaries.
// The raw cause is intentionally not stored so database/driver details can
// never leak through logs or API responses.
type Error struct {
	Code Code
	Msg  string
}

// New creates a business error. An empty msg falls back to the registered
// default message for the code, or to InternalError's message for unknown codes.
func New(code Code, msg string) *Error {
	if msg == "" {
		msg = DefaultMessage(code)
	}
	return &Error{Code: code, Msg: msg}
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Msg
}

// Is lets errors.Is compare business errors by code.
func (e *Error) Is(target error) bool {
	other, ok := target.(*Error)
	return ok && e != nil && other != nil && e.Code == other.Code
}

// FromError normalizes any error into a business error.
//
//   - nil returns OK.
//   - a business *Error returned directly or wrapped with %w is passed through.
//   - any other error becomes 80001 InternalError without exposing its text.
func FromError(err error) *Error {
	if err == nil {
		return New(OK, "ok")
	}
	var biz *Error
	if errors.As(err, &biz) && biz != nil {
		return biz
	}
	return New(InternalError, "")
}

// Wrap is an alias of FromError kept for call-site readability.
func Wrap(err error) *Error {
	return FromError(err)
}

// CodeOf returns the business code of err; nil and unknown errors map to OK/80001.
func CodeOf(err error) Code {
	return FromError(err).Code
}

// Is reports whether err carries the given business code.
func Is(err error, code Code) bool {
	return CodeOf(err) == code
}
