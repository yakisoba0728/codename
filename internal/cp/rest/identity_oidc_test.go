package rest

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/testkit/passkey"
)

func TestOIDCReturnServesPrivateConsoleDocument(t *testing.T) {
	const code = "private-synthetic-authorization-code"
	const state = "private-synthetic-login-state"
	target := "/?code=" + code + "&state=" + state
	header := http.Header{"Sec-Fetch-Site": {"cross-site"}, "Sec-Fetch-Mode": {"navigate"}}
	res := webUIRequest(webUIRouter(t), http.MethodGet, target, managementHost, header)
	if res.Code != http.StatusOK || res.Header().Get("Referrer-Policy") != "no-referrer" || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected callback document status or disclosure policy, status %d", res.Code)
	}
	if strings.Contains(res.Body.String(), code) || strings.Contains(res.Body.String(), state) {
		t.Fatal("OIDC response was reflected into the login page")
	}
}

func TestOIDCManagementOriginAndSettingsCookie(t *testing.T) {
	api := passkeyHandler(t, passkey.New(t))
	const path = "/api/v1/auth/oidc"
	status := serve(t, api, webOrigin, "GET", path, "", browser(""))
	if status.Code != 200 || status.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(status.Body.String(), `"available":false`) || strings.Contains(status.Body.String(), "issuer") {
		t.Fatalf("unexpected anonymous OIDC status %d", status.Code)
	}
	expectProblem(t, serve(t, api, webOrigin, "GET", path, "", http.Header{}), errcode.AUTH002)
	for _, entry := range []struct{ path, body string }{
		{"/start", "{}"},
		{"/callback", `{"code":"synthetic-code","state":"` + strings.Repeat("A", 43) + `"}`},
		{"/verify", `{"challengeToken":"cdn_login_` + strings.Repeat("A", 43) + `","totp":"000000"}`},
	} {
		for _, header := range []http.Header{browser(""), browserWrite("", "", movedOrigin), browserWrite("", "", webOrigin)} {
			if header.Get("Origin") == webOrigin {
				header.Set("Authorization", "Bearer synthetic")
			}
			w := serve(t, api, webOrigin, "POST", path+entry.path, entry.body, header)
			expectProblem(t, w, errcode.AUTH002)
			if w.Header().Get("Set-Cookie") != "" || strings.Contains(w.Body.String(), "synthetic-code") {
				t.Fatal("login response leaked a credential")
			}
		}
	}
	bearer := bearerLogin(t, api)
	expectProblem(t, serve(t, api, webOrigin, "GET", path+"/settings", "", http.Header{"Authorization": {"Bearer " + bearer}}), errcode.AUTH001)
	cookie, _ := webLogin(t, api, webOrigin)
	headers := browserWrite(cookie, "", webOrigin)
	headers.Set("Codename-Step-Up", strings.Repeat("A", 43))
	const input = `{"settings":{"generation":1,"issuer":"","clientId":"","confidential":false,"passwordDisabled":false,"mappings":[]},"password":"synthetic"}`
	expectProblem(t, serve(t, api, webOrigin, "POST", path+"/settings", input, headers), errcode.AUTH002)
}

func TestOIDCBrowserCookieUnambiguous(t *testing.T) {
	value := strings.Repeat("A", 43)
	cookie := oidcCookieName + "=" + value
	for _, tc := range []struct {
		line  string
		valid bool
	}{
		{"", false}, {cookie, true}, {"other=1; " + cookie, true}, {cookie + "; " + cookie, false},
		{cookie + "; " + oidcCookieName + " =bad", false}, {cookie + "; " + oidcCookieName, false},
	} {
		ctx := context.WithValue(t.Context(), loginRequestKey{}, loginRequest{listener: management, header: http.Header{"Cookie": {tc.line}}})
		result, err := oidcBrowser(ctx)
		if (err == nil) != tc.valid || tc.valid && result != value {
			t.Fatal("ambiguous OIDC binding")
		}
	}
}
