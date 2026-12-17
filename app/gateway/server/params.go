package server

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

// pathParam returns a route parameter from either net/http ServeMux
// (PathValue) or go-zero rest router (pathvar.Vars). Production uses
// GoZeroRoutes, while unit tests use App.Handler; handlers must support both.
func pathParam(r *http.Request, name string) string {
	if value := r.PathValue(name); value != "" {
		return value
	}
	if vars := pathvar.Vars(r); vars != nil {
		return vars[name]
	}
	return ""
}
