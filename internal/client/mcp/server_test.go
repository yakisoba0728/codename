package mcp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/codename-dev/codename/api/openapi"
	openapiclient "github.com/codename-dev/codename/internal/gen/openapi/client"
)

func testSpec(t *testing.T) io.Reader {
	t.Helper()
	spec, err := openapi.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestServeStdioMissingAPI(t *testing.T) {
	if err := ServeStdio(t.Context(), nil, nil, nil); !errors.Is(err, errTransport) {
		t.Fatalf("누락된 클라이언트: %v", err)
	}
}

func TestServeStdioCancellationDuringStartup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		cancel()
		return nil, r.Context().Err()
	})}
	api, err := openapiclient.NewClientWithResponses("http://localhost", openapiclient.WithHTTPClient(client))
	if err != nil {
		t.Fatal(err)
	}
	if err := ServeStdio(ctx, testSpec(t), api, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("세션 시작 중 취소: %v", err)
	}
}

func TestServeStdioEOF(t *testing.T) {
	spec := testSpec(t)
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	previous := os.Stdin
	os.Stdin = in
	t.Cleanup(func() {
		os.Stdin = previous
		_ = in.Close()
	})
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Codename-MCP-Toolsets", "deploy")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()
	api, err := openapiclient.NewClientWithResponses(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := ServeStdio(t.Context(), spec, api, []string{"deploy"}); err != nil {
		t.Fatal(err)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestGeneratedLogBinding(t *testing.T) {
	raw := []byte(`{"orgId":"00000000-0000-4000-8000-000000000001","projectId":"00000000-0000-4000-8000-000000000002","environmentId":"00000000-0000-4000-8000-000000000003","appId":"00000000-0000-4000-8000-000000000004","limit":200,"cursor":"resume","until":"2026-12-03T00:00:00Z"}`)
	client := &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("limit") != "200" || r.URL.Query().Get("cursor") != "resume" || r.URL.Query().Has("from") {
			t.Errorf("커서 조회 쿼리: %s", r.URL.RawQuery)
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": {"application/json; charset=utf-8"}},
			Body:       io.NopCloser(strings.NewReader(`{"items":[],"truncated":false}`)),
		}, nil
	})}
	api, err := openapiclient.NewClientWithResponses("http://localhost", openapiclient.WithHTTPClient(client))
	if err != nil {
		t.Fatal(err)
	}
	call := bindings["getAppLogs"]
	if response, err := call(t.Context(), api, raw); err != nil || response.Media != "application/json" {
		t.Fatalf("생성 로그 호출: %v", err)
	}
	if _, err := call(t.Context(), api, []byte(`{"orgId":"not-a-uuid"}`)); !errors.Is(err, errInvalidInput) {
		t.Fatalf("잘못된 UUID: %v", err)
	}
}

// D-046: plan_apply carries no human evidence; the parity E2E sends this exact request to the real API.
func TestApplyBindingCarriesNoApprovalEvidence(t *testing.T) {
	ifMatch := `"sha256:` + strings.Repeat("a", 64) + `"`
	client := &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "{}" || r.Header.Get("If-Match") != ifMatch || r.Header.Get("Idempotency-Key") != "apply-key" ||
			r.Header.Get("Codename-Step-Up") != "" || r.Header.Get("Codename-Confirmation") != "" {
			t.Errorf("plan_apply 요청: 본문 %q, 헤더 %v", body, r.Header)
		}
		return &http.Response{StatusCode: 202, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}
	api, err := openapiclient.NewClientWithResponses("http://localhost", openapiclient.WithHTTPClient(client))
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"planId":"00000000-0000-4000-8000-000000000041","If-Match":` + strconv.Quote(ifMatch) + `,"Idempotency-Key":"apply-key"}`)
	if _, err := bindings["applyChangePlan"](t.Context(), api, raw); err != nil {
		t.Fatal(err)
	}
}
