package rest

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/codename-dev/codename/internal/cp/rest/middleware"
	"github.com/codename-dev/codename/internal/cp/webui"
)

// webUIRoutes are the only routes outside the OpenAPI exposure list: the
// embedded bundle, on the management listener.
var webUIRoutes = []routeKey{{http.MethodGet, "/"}, {http.MethodGet, "/assets/*"}}

// mountWebUI serves the embedded web bundle (ruling web-ui-v02 R-2) on the
// management listener only. It adds no listener: the bundle shares the
// management router, behind the same origin check as the API, so a request for
// any other Host (app hosts, upload origins, preview hosts) is refused.
func mountWebUI(mux *chi.Mux, origin middleware.Origin) error {
	bundle, err := webui.New(http.HandlerFunc(notFound))
	if err != nil {
		return err
	}
	guarded := func(next http.HandlerFunc) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := origin.Check(r); err != nil {
				writeProblem(w, r, err)
				return
			}
			next(w, r)
		})
	}
	mux.Method(webUIRoutes[0].method, webUIRoutes[0].path, guarded(bundle.Index))
	mux.Method(webUIRoutes[1].method, webUIRoutes[1].path, guarded(bundle.Asset))
	return nil
}
