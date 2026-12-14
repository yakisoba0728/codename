package identity_test

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/codename-dev/codename/internal/platform/errcode"
)

const (
	webOrigin      = "https://manage.example.test"
	movedWebOrigin = "https://manage.example.test:8443"
)

func TestWebSessionCookieBindsTokenToOrigin(t *testing.T) {
	// The fixture hashes a password, which stops the package-wide Argon2id
	// idle timer. An earlier synctest test may have created that timer, and
	// only a goroutine in a bubble may stop it.
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		f.finish(t, f.begin(t))
		issued := f.login(t)

		cookie := must(f.svc.WebSessionCookie(issued.Token, webOrigin))(t)
		opened := must(f.svc.OpenWebSession(cookie, webOrigin))(t)
		defer opened.Destroy()
		session := must(f.svc.AuthenticateSession(f.ctx, opened))(t)
		if session.ID != issued.Session.ID {
			t.Fatal("the cookie opened another session")
		}

		// SEC-REQ-028: the same cookie on another management origin, even one
		// that differs only in its port, no longer authenticates.
		_, err := f.svc.OpenWebSession(cookie, movedWebOrigin)
		check(t, err, errcode.AUTH001)

		token, tag, _ := strings.Cut(cookie, ".")
		for name, value := range map[string]string{
			"bare token":     token,
			"tampered tag":   token + "." + strings.Repeat("A", len(tag)),
			"short tag":      token + "." + tag[1:],
			"automation tag": "cdn_pat_" + strings.Repeat("A", 43) + "." + tag,
			"empty":          "",
		} {
			if _, err := f.svc.OpenWebSession(value, webOrigin); !errors.Is(err, errcode.AUTH001) {
				t.Errorf("%s: error = %v, want %v", name, err, errcode.AUTH001)
			}
		}
	})
}

func TestWebCSRFTokenIsSessionBound(t *testing.T) {
	// The fixture hashes a password, which stops the package-wide Argon2id
	// idle timer. An earlier synctest test may have created that timer, and
	// only a goroutine in a bubble may stop it.
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		f.finish(t, f.begin(t))
		first, second := f.login(t), f.login(t)

		csrf := must(f.svc.WebCSRFToken(first.Token, webOrigin))(t)
		if again := must(f.svc.WebCSRFToken(first.Token, webOrigin))(t); again != csrf || len(csrf) != 43 {
			t.Fatalf("CSRF token is not a stable 256-bit value: %q, %q", csrf, again)
		}
		check(t, f.svc.CheckWebCSRF(first.Token, webOrigin, csrf), nil)
		for name, presented := range map[string]string{
			"missing":        "",
			"other session":  must(f.svc.WebCSRFToken(second.Token, webOrigin))(t),
			"other origin":   must(f.svc.WebCSRFToken(first.Token, movedWebOrigin))(t),
			"cookie tag":     strings.SplitN(must(f.svc.WebSessionCookie(first.Token, webOrigin))(t), ".", 2)[1],
			"truncated":      csrf[1:],
			"case collision": strings.ToUpper(csrf),
		} {
			if presented == csrf {
				continue
			}
			if err := f.svc.CheckWebCSRF(first.Token, webOrigin, presented); !errors.Is(err, errcode.AUTH002) {
				t.Errorf("%s: error = %v, want %v", name, err, errcode.AUTH002)
			}
		}

		rotated := must(f.svc.RotateSession(f.ctx, first.Token))(t)
		defer rotated.Token.Destroy()
		if must(f.svc.WebCSRFToken(rotated.Token, webOrigin))(t) == csrf {
			t.Fatal("a rotated session kept the earlier CSRF token")
		}
	})
}
