package gateway_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestGoZeroRoutePathParams(t *testing.T) {
	h := newGW(t, nil)
	tok := h.token(t, 1, testDevice, 10)
	h.markSession(10)
	var target *rest.Route
	for _, rt := range h.app.GoZeroRoutes() {
		if rt.Method == http.MethodGet && rt.Path == "/api/v1/users/:id" {
			route := rt
			target = &route
			break
		}
	}
	if target == nil {
		t.Fatal("GET /api/v1/users/:id route not found")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/77", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "77"})
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	target.Handler.ServeHTTP(rec, req)
	env := parseEnv(t, rec)
	if env.Code != 0 {
		t.Fatalf("go-zero path param request failed: env=%+v body=%s", env, rec.Body.String())
	}
	if h.users.LastGetID != 77 {
		t.Fatalf("path id not propagated: got %d want 77", h.users.LastGetID)
	}
}
