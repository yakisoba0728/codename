package rest

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/codename-dev/codename/internal/cp/rest/middleware"
	"github.com/codename-dev/codename/internal/cp/webui"
)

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
	mux.Method(http.MethodGet, "/", guarded(bundle.Index))
	mux.Method(http.MethodGet, "/assets/*", guarded(bundle.Asset))
	return nil
}
