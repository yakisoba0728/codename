package rest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

// The fleet cursor MAC length-prefixes runtime and role, but request validation is the first
// barrier: query values outside the OpenAPI enums must never reach cursor binding.
func TestFleetListRejectsNonEnumRuntimeAndRole(t *testing.T) {
	spec, err := server.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	operations, err := catalog(spec)
	if err != nil {
		t.Fatal(err)
	}
	var op operation
	for _, candidate := range operations {
		if candidate.id == "listServer" {
			op = candidate
		}
	}
	if op.id != "listServer" {
		t.Fatal("listServer is not exposed")
	}
	for name, query := range map[string]url.Values{
		"valid":           {"runtime": {"docker"}, "role": {"workload"}},
		"unknown runtime": {"runtime": {"podman"}},
		"unknown role":    {"role": {"root"}},
		"nul runtime":     {"runtime": {"a\x00"}, "role": {"b"}},
		"nul role":        {"runtime": {"a"}, "role": {"\x00b"}},
		"empty runtime":   {"runtime": {""}},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			r.URL = &url.URL{Path: op.route.Path, RawQuery: query.Encode()}
			routeContext := chi.NewRouteContext()
			routeContext.URLParams.Add("orgId", work.ID{1}.String())
			r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, routeContext))
			err := validateParameters(r, op)
			if name == "valid" {
				if err != nil {
					t.Fatalf("valid filters rejected: %v", err)
				}
				return
			}
			if !errors.Is(err, errcode.REQ001) {
				t.Fatalf("validateParameters = %v, want %v", err, errcode.REQ001)
			}
		})
	}
}
