//go:build unix

package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/codename-dev/codename/internal/client/cli"
	"github.com/codename-dev/codename/internal/client/rest"
)

const (
	loginPassword  = "synthetic-only-password"
	loginCode      = "092713"
	loginToken     = "cdn_session_fixture-first-admin"
	loginChallenge = "cdn_login_fixture-first-admin"
	loginJSON      = `{"account":"owner","password":"` + loginPassword + `","totp":"` + loginCode + `"}`
	loginStatus    = `{"subjectRef":"` + org + `","mfaVerified":true,"expiresAt":"2033-01-01T00:00:00Z"}`
	loginResponse  = `{"session":` + loginStatus + `,"sessionToken":"` + loginToken + `"}`
)

type firstLogin struct {
	t                  *testing.T
	env, keys          map[string]string
	options            Options
	credentials        credentialStore
	source, ca, origin string
	requests           atomic.Int32
}

func newFirstLogin(t *testing.T, finish string) *firstLogin {
	t.Helper()
	return newLoginFixture(t, finish, nil)
}

func newLoginFixture(t *testing.T, finish string, fleet http.Handler) *firstLogin {
	t.Helper()
	f := &firstLogin{t: t, env: map[string]string{}, keys: map[string]string{}}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/login":
			checkLoginInput(t, r, map[string]string{"account": "owner", "password": loginPassword})
			_, _ = fmt.Fprintf(w, `{"challengeToken":%q}`, loginChallenge)
		case "/api/v1/auth/login/verify":
			checkLoginInput(t, r, map[string]string{"challengeToken": loginChallenge, "totp": loginCode})
			if finish == "" {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = io.WriteString(w, `{"status":403,"detail":"`+loginPassword+`"}`)
				return
			}
			_, _ = io.WriteString(w, finish)
		case "/api/v1/auth/session", "/api/v1/access", "/api/v1/organizations":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+loginToken {
				t.Error("read did not use the saved human session")
			}
			reply := map[string]string{"/api/v1/auth/session": loginStatus,
				"/api/v1/access":        `{"accessProfile":"local","publicExposure":false,"adminMfaConfigured":true}`,
				"/api/v1/organizations": `{"items":[{"metadata":{"uid":"` + org + `","name":"default"}}]}`}
			_, _ = io.WriteString(w, reply[r.URL.Path])
		default:
			if fleet != nil {
				fleet.ServeHTTP(w, r)
				return
			}
			t.Error("unexpected endpoint")
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	f.origin = server.URL
	f.ca = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	f.source = putFile(t, configDirectory(t), "management-ca.pem", f.ca, 0o644)
	f.env["CODENAME_SERVER"], f.env["CODENAME_CA_FILE"] = f.origin, f.source
	f.options = Options{ConfigDir: filepath.Join(configDirectory(t), "new"), Getenv: func(key string) string { return f.env[key] }}
	f.credentials = credentialStore{
		set:    func(_, account, value string) error { f.keys[account] = value; return nil },
		get:    func(_, account string) (string, error) { return f.keys[account], nil },
		delete: func(_, account string) error { delete(f.keys, account); return nil },
	}
	return f
}

func checkLoginInput(t *testing.T, r *http.Request, want map[string]string) {
	t.Helper()
	var body map[string]string
	if r.Method != "POST" || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != len(want) {
		t.Error("unexpected authorization, method or login fields")
	}
	for name, value := range want {
		if body[name] != value {
			t.Errorf("invalid %s", name)
		}
	}
}

func TestFirstLoginFromTwoPrivateFiles(t *testing.T) {
	f := newFirstLogin(t, loginResponse)
	dir := configDirectory(t)
	password := putFile(t, dir, "password", loginPassword+"\r\n", 0o600)
	code := putFile(t, dir, "code", loginCode+"\n", 0o600)
	args := []string{"auth", "login", "--account", "owner", "--context", "team", "--non-interactive",
		"--password-file", password, "--totp-file", code}
	if result := f.run(0, "", args...); !strings.Contains(result, "mfaVerified") || len(f.config().Contexts) != 1 {
		t.Fatal("file login did not save the first session")
	}
	for _, path := range []string{password, code} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatal("login modified or consumed caller-owned input")
		}
	}
	clear(f.env)
	if !strings.Contains(f.run(0, "", "auth", "status"), "mfaVerified") {
		t.Fatal("the saved profile was not usable")
	}
}

func TestFirstLoginFileInputFailsBeforeChallenge(t *testing.T) {
	f := newFirstLogin(t, loginResponse)
	dir := configDirectory(t)
	password := putFile(t, dir, "password", loginPassword, 0o600)
	code := putFile(t, dir, "code", loginCode, 0o600)
	both := []string{"--password-file", password, "--totp-file", code}
	bad := putFile(t, dir, "multiline", loginPassword+"\n"+canary, 0o600)
	public := putFile(t, dir, "public", loginCode, 0o644)
	link := filepath.Join(dir, "link")
	if err := os.Symlink(code, link); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{
		{"--password-file", password}, {"--totp-file", code}, {"--password-file", password, "--totp-file", password},
		{"--password-file", bad, "--totp-file", code}, {"--password-file", password, "--totp-file", public},
		{"--password-file", password, "--totp-file", link}, {"--password-file", password, "--totp-file", bad},
		append(both, "--from-stdin"), append(both, "--recovery-code"),
	} {
		f.run(2, loginJSON, append([]string{"login", "--context", "team", "--account", "owner"}, flags...)...)
	}
	f.run(2, "", append([]string{"login", "--context", "team"}, both...)...)
	if f.requests.Load() != 0 || len(f.keys) != 0 || len(f.config().Contexts) != 0 {
		t.Fatal("invalid files started a login or published a profile")
	}
}

func TestFirstLoginFileRejectionAndTwoLineCompatibility(t *testing.T) {
	f := newFirstLogin(t, "")
	dir := configDirectory(t)
	args := []string{"login", "--context", "team", "--non-interactive", "--account", "owner",
		"--password-file", putFile(t, dir, "password", loginPassword, 0o600),
		"--totp-file", putFile(t, dir, "code", loginCode, 0o600)}
	f.run(3, "", args...)
	if len(f.keys) != 0 || len(f.config().Contexts) != 0 {
		t.Fatal("a denied MFA attempt published a credential")
	}
	retry := newFirstLogin(t, loginResponse)
	retry.run(0, loginPassword+"\n"+loginCode+"\n", "login", "--context", "team", "--account", "owner", "--from-stdin", "--non-interactive")
}

func (f *firstLogin) assertSafe(content string) {
	f.t.Helper()
	for _, secret := range []string{loginPassword, loginCode, loginToken, loginChallenge, "fixture-csrf", canary, nodeOTP, approveOTP, nodeToken, issueProof, approveProof} {
		if strings.Contains(content, secret) {
			f.t.Fatal("credential reached output, argv or profile")
		}
	}
}

func (f *firstLogin) run(exit int, input string, args ...string) string {
	f.t.Helper()
	var out, diag bytes.Buffer
	f.options.Stdout, f.options.Stderr, f.options.Stdin = &out, &diag, strings.NewReader(input)
	f.assertSafe(strings.Join(args, " "))
	got := run(f.t.Context(), append(args, "-o", "json"), f.options, f.credentials)
	f.assertSafe(out.String() + diag.String())
	if got != exit || !json.Valid(out.Bytes()) {
		f.t.Fatalf("exit %d want %d, output %s, diagnostic %s", got, exit, out.String(), diag.String())
	}
	return out.String()
}

func (f *firstLogin) config() contextFile {
	f.t.Helper()
	dir := f.options.ConfigDir
	file, err := (&contextStore{dir: dir}).read(f.t.Context())
	if err != nil {
		f.t.Fatal(err)
	}
	if len(file.Contexts) == 0 {
		return file
	}
	data, err := os.ReadFile(filepath.Join(dir, contextsName))
	if err != nil {
		f.t.Fatal(err)
	}
	f.assertSafe(string(data))
	for _, entry := range file.Contexts {
		if f.keys[entry.account()] != loginToken {
			f.t.Fatal("missing keyring credential")
		}
		path := filepath.Join(dir, entry.CAFile)
		info, err := os.Lstat(path)
		if err != nil || info.Mode() != 0o600 {
			f.t.Fatal("non-private saved CA")
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != f.ca {
			f.t.Fatal("transport CA was not persisted")
		}
	}
	return file
}

func TestNamedFirstLoginPersistsOnlyVerifiedConnection(t *testing.T) {
	f := newFirstLogin(t, loginResponse)
	f.run(2, "", "context", "show", "--context", "team")
	f.run(2, "", "status", "--context", "team")
	f.run(2, loginJSON, "auth", "reauth", "--context", "team", "--from-stdin")
	f.run(2, loginJSON, "auth", "login", "--context", "../bad", "--from-stdin")
	if f.requests.Load() != 0 {
		t.Fatal("unknown or invalid context reached transport")
	}
	f.run(0, loginJSON, "auth", "login", "--context", "team", "--non-interactive", "--from-stdin")
	file := f.config()
	if file.Active != "team" || file.Contexts["team"].Server != f.origin {
		t.Fatal("new context not activated")
	}
	f.run(0, loginPassword+"\n"+loginCode+"\n", "login", "--context", "second", "--account", "owner", "--from-stdin", "--non-interactive")
	second := f.config()
	if second.Active != "second" || file.Contexts["team"].account() == second.Contexts["second"].account() || len(f.keys) != 2 {
		t.Fatal("two profiles shared the same keyring entry")
	}
	if err := os.Remove(f.source); err != nil {
		t.Fatal(err)
	}
	clear(f.env)
	f.run(0, "", "context", "use", "team")
	if !strings.Contains(f.run(0, "", "auth", "status"), `"mfaVerified":true`) ||
		!strings.Contains(f.run(0, "", "status"), `"accessProfile":"local"`) ||
		!strings.Contains(f.run(0, "", "org", "list"), org) {
		t.Fatal("profile could not be reused without provisioning variables")
	}
	f.run(0, loginJSON, "login", "--context", "team", "--from-stdin")
	if len(f.keys) != 2 || f.config().Contexts["team"].account() != file.Contexts["team"].account() {
		t.Fatal("re-login lost the credential binding")
	}
}

func TestLocalInteractiveLoginUsesInstalledCAAndNoSSH(t *testing.T) {
	f := newFirstLogin(t, loginResponse)
	clear(f.env)
	store := &contextStore{dir: f.options.ConfigDir}
	var out, diag bytes.Buffer
	f.options.Stdout, f.options.Stderr = &out, &diag
	wiring := f.options.cliWiring(store, f.credentials, func(close func()) { t.Cleanup(close) })
	newClient := wiring.NewClient
	// Substitute only the test listener and the synthetic public certificate.
	wiring.NewClient = func(ctx context.Context, link cli.Connection) (rest.API, error) {
		if link.Origin != "https://127.0.0.1:7400" || link.CAFile != "/etc/codename/management-ca.pem" || link.SSH.Endpoint != "" {
			t.Fatal("local login did not select the installed management listener")
		}
		link.Origin, link.CAFile = f.origin, f.source
		return newClient(ctx, link)
	}
	input := []string{loginPassword, loginCode}
	wiring.CanPrompt = true
	wiring.ReadSecret = func(_ context.Context, prompt string) ([]byte, error) {
		f.assertSafe(prompt)
		value := input[0]
		input = input[1:]
		return []byte(value), nil
	}
	if exit := cli.Run(t.Context(), []string{"auth", "login", "--context", "team", "--account", "owner", "--local", "-o", "json"}, wiring); exit != 0 {
		t.Fatalf("local login exit %d", exit)
	}
	f.assertSafe(out.String() + diag.String())
	file := f.config()
	if len(input) != 0 || file.Contexts["team"].Server != "https://127.0.0.1:7400" {
		t.Fatal("did not persist installed origin")
	}
	if _, err := store.Load(t.Context(), "team"); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Dir(f.source), filepath.Base(f.source), "changed", 0o644)
	if _, err := store.connectionCA(cli.Connection{CAFile: f.source}, f.options.Getenv); err == nil {
		t.Fatal("accepted a changed CA for an existing context")
	}
}

func TestLocalLoginRefusesConflictingSettingsBeforeConnecting(t *testing.T) {
	f := newFirstLogin(t, loginResponse)
	for _, setting := range []string{"CODENAME_SERVER", "CODENAME_CA_FILE", tokenEnv} {
		clear(f.env)
		f.env[setting] = "unexpected"
		f.run(2, loginJSON, "login", "--local", "--context", "team", "--from-stdin")
	}
	clear(f.env)
	f.run(2, loginJSON, "login", "--local", "--ssh", "operator@host", "--context", "team", "--from-stdin")
	f.run(2, loginJSON, "login", "--local", "--server", f.origin, "--context", "team", "--from-stdin")
	if f.requests.Load() != 0 || len(f.keys) != 0 || len(f.config().Contexts) != 0 {
		t.Fatal("conflicting login changed local state")
	}
}

func (f *firstLogin) failLogin(name string) {
	f.t.Helper()
	switch name {
	case "unsafe CA":
		if err := os.Chmod(f.source, 0o666); err != nil {
			f.t.Fatal(err)
		}
	case "bad profile":
		f.options.ConfigDir = configDirectory(f.t)
		putFile(f.t, f.options.ConfigDir, contextsName, `{"contexts":{"other":{"server":"https://original.example"}}}`, 0o644)
	}
}

func TestFirstLoginFailureDoesNotActivateOrExposeACredential(t *testing.T) {
	for _, tc := range []struct {
		name, finish string
		exit         int
	}{
		{"denied", "", 3},
		{"missing MFA", strings.Replace(loginResponse, "true", "false", 1), 9},
		{"cookie", strings.Replace(loginResponse, `"session":{`, `"session":{"csrfToken":"fixture-csrf",`, 1), 9},
		{"unsafe CA", loginResponse, 2},
		{"bad profile", loginResponse, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFirstLogin(t, tc.finish)
			f.failLogin(tc.name)
			f.run(tc.exit, loginJSON, "login", "--context", "team", "--from-stdin")
			if len(f.keys) != 0 {
				t.Fatal("stored a credential on failure")
			}
			if tc.name == "bad profile" {
				if f.requests.Load() != 0 {
					t.Fatal("ignored insecure contexts file")
				}
				return
			}
			if f.config().Active != "" {
				t.Fatal("activated an incomplete login")
			}
		})
	}
}

func TestFirstLoginRetriesAfterKeyringFailure(t *testing.T) {
	f := newFirstLogin(t, loginResponse)
	save := f.credentials.set
	f.credentials.set = func(_, _, _ string) error { return errors.New(canary) }
	f.run(3, loginJSON, "login", "--context", "team", "--from-stdin")
	if len(f.keys) != 0 || f.config().Active != "" {
		t.Fatal("activated an incomplete login")
	}
	f.credentials.set = save
	f.run(0, loginJSON, "login", "--context", "team", "--from-stdin")
	if f.config().Active != "team" {
		t.Fatal("could not retry after keyring failure")
	}
}

func TestFirstLoginRefusesTerminalAsSecretPipe(t *testing.T) {
	f := newFirstLogin(t, loginResponse)
	var output strings.Builder
	f.options.Stdout, f.options.Stderr = &output, &output
	input := strings.NewReader(loginJSON)
	f.options.Stdin = input
	wiring := f.options.cliWiring(&contextStore{dir: f.options.ConfigDir}, f.credentials, func(close func()) { t.Cleanup(close) })
	wiring.StdinTTY = true
	for _, args := range [][]string{
		{"login", "--context", "team", "--from-stdin"},
		{"login", "--context", "team", "--account", "owner", "--from-stdin"},
	} {
		if exit := cli.Run(t.Context(), args, wiring); exit != 2 {
			t.Fatalf("terminal stdin was not refused, exit %d", exit)
		}
	}
	f.assertSafe(output.String())
	if input.Len() != len(loginJSON) || f.requests.Load() != 0 || len(f.keys) != 0 {
		t.Fatal("read or sent visible credentials")
	}
}

func TestFirstLoginCleansKeyringWhenContextCannotBePublished(t *testing.T) {
	f := newFirstLogin(t, loginResponse)
	save := f.credentials.set
	path := filepath.Join(f.options.ConfigDir, contextsName)
	f.credentials.set = func(service, account, value string) error {
		// Simulate failure between the two stores without touching a user's keyring.
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		return save(service, account, value)
	}
	f.run(3, loginJSON, "login", "--context", "team", "--from-stdin")
	if len(f.keys) != 0 {
		t.Fatal("failed context left a new keyring credential")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	f.credentials.set = save
	f.run(0, loginJSON, "login", "--context", "team", "--from-stdin")
	if f.config().Active != "team" {
		t.Fatal("retry failed")
	}
}
