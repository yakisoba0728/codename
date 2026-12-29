package cli_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

type countedReadBody struct {
	io.Reader
	closes int
}

func (r *countedReadBody) Close() error { r.closes++; return nil }

type catalogTransport struct {
	t      *testing.T
	status int
	body   *countedReadBody
}

func (c catalogTransport) Do(r *http.Request) (*http.Response, error) {
	if r.Method != "GET" || r.Header.Get("Accept-Language") != "ko" {
		c.t.Fatal("read lost the method or language")
	}
	if !strings.Contains(r.URL.Path, "/approvals/") && (r.URL.Query().Get("pageToken") != "next" || r.URL.Query().Get("pageSize") != "100") {
		c.t.Fatal("read lost the pagination parameters")
	}
	return &http.Response{StatusCode: c.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: c.body}, nil
}

func TestCatalogReadClosesEachReplyOnce(t *testing.T) {
	for _, kind := range []string{"app", "group", "approval"} {
		for _, test := range []struct {
			name   string
			status int
			raw    string
			ok     bool
		}{
			{"success", 200, `{"items":[]}`, true},
			{"malformed", 200, `{`, false},
			{"error", 503, `{}`, false},
		} {
			t.Run(kind+"/"+test.name, func(t *testing.T) {
				checkCatalogRead(t, kind, test.status, test.raw, test.ok)
			})
		}
	}
}

func checkCatalogRead(t *testing.T, kind string, status int, raw string, ok bool) {
	t.Helper()
	body := &countedReadBody{Reader: strings.NewReader(raw)}
	api, err := client.NewClient("https://control.example.test", client.WithHTTPClient(catalogTransport{t, status, body}))
	if err != nil {
		t.Fatal(err)
	}
	err = cli.ReadCatalogFixture(t.Context(), api, kind)
	if (err == nil) != ok || body.closes != 1 {
		t.Fatalf("error=%v, body closed %d times", err, body.closes)
	}
}

type emergencyLoginClient struct {
	client.ClientInterface
}

func (emergencyLoginClient) StartLogin(context.Context, *client.StartLoginParams, client.StartLoginJSONRequestBody, ...client.RequestEditorFn) (*http.Response, error) {
	const body = `{"challengeToken":"never-print-this","emergencyLogin":true}`
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestOIDCEmergencyLoginDoesNotReadOrSendRecoveryCodes(t *testing.T) {
	cli.ExerciseEmergencyLogin(t, emergencyLoginClient{})
}
