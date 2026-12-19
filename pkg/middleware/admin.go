package middleware

import "context"

const ctxKeyAdmin ctxKey = 100

// AdminCaller is the authenticated administrator identity injected by the
// gateway admin JWT middleware (spec5-2).
type AdminCaller struct {
	AdminID  int64
	Username string
	Role     string
}

// WithAdminCaller stores the administrator identity in ctx.
func WithAdminCaller(ctx context.Context, caller AdminCaller) context.Context {
	return context.WithValue(ctx, ctxKeyAdmin, caller)
}

// AdminCallerFrom returns the administrator identity in ctx.
func AdminCallerFrom(ctx context.Context) (AdminCaller, bool) {
	caller, ok := ctx.Value(ctxKeyAdmin).(AdminCaller)
	return caller, ok
}
