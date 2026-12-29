package preview

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/netip"
	"path"
	"strings"

	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/validate"
)

type clientKey struct{}

// The fragment is removed before exchange. It never enters a URL sent to
// ingress, a referrer, the app, or a web storage API.
const script = `(async()=>{
  const token=location.hash.slice(1);
  history.replaceState(null,"",location.pathname);
  try {
    if(!token)throw new Error();
    const result=await fetch(location.pathname,{method:"POST",headers:{"Content-Type":"application/octet-stream"},body:token,credentials:"same-origin",redirect:"error",referrerPolicy:"same-origin",cache:"no-store"});
    if(result.status!==204)throw new Error();
    location.replace("/");
  } catch {
    document.querySelector("p").textContent="프리뷰를 열 수 없습니다. 관리 화면에서 다시 열거나 새 링크를 요청하세요. / Open the preview again from Codename or request a new link.";
  }
})();`

func exchangePage(w http.ResponseWriter) {
	hash := sha256.Sum256([]byte(script))
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+base64.StdEncoding.EncodeToString(hash[:])+"'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Codename Preview</title><p role="status">프리뷰를 여는 중입니다. / Opening preview…</p><script>`+script+`</script>`)
}

func locked(w http.ResponseWriter) {
	http.Error(w, "관리 화면에서 프리뷰를 다시 열거나 새 공유 링크를 요청하세요. / Open this preview from Codename or request a new link.", http.StatusForbidden)
}

func only(h http.Header, name, value string) bool {
	values := h.Values(name)
	return len(values) == 1 && values[0] == value
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !peer.Addr().IsLoopback() || !only(r.Header, "X-Forwarded-Proto", "https") ||
		!validRequest(r, s.gate.config.Scope.Zone) {
		locked(w)
		return
	}
	if strings.HasPrefix(path.Clean(r.URL.Path), "/.well-known/codename/preview") {
		s.exchange(w, r)
		return
	}
	cookies := r.CookiesNamed(previewaccess.Cookie)
	if len(cookies) != 1 {
		locked(w)
		return
	}
	client, _ := r.Context().Value(clientKey{}).(net.Conn)
	f, release, ok := s.gate.acquire(r.Context(), r.Host, cookies[0].Value, client)
	if !ok {
		locked(w)
		return
	}
	defer release()
	f.serve(w, r, s.dial)
}

func validRequest(r *http.Request, zone string) bool {
	if r.URL == nil || r.URL.IsAbs() || r.URL.Host != "" || r.URL.User != nil ||
		!strings.HasPrefix(r.URL.Path, "/") || strings.HasPrefix(r.URL.Path, "//") ||
		!validate.ApplicationHostname(r.Host) || !strings.HasSuffix(r.Host, "-preview."+zone) ||
		r.Method == http.MethodConnect || r.Method == http.MethodTrace || len(r.Trailer) > 0 ||
		len(r.Header.Values("Service-Worker")) > 0 {
		return false
	}
	if len(r.Header.Values("Origin")) > 0 && !only(r.Header, "Origin", "https://"+r.Host) {
		return false
	}
	return len(r.Header.Values("Upgrade")) == 0 || len(r.Header.Values("Upgrade")) == 1 &&
		strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

func (s *Server) exchange(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != previewaccess.ExchangePath || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery {
		locked(w)
		return
	}
	if r.Method == http.MethodGet {
		exchangePage(w)
		return
	}
	if r.Method != http.MethodPost || !only(r.Header, "Content-Type", "application/octet-stream") ||
		!only(r.Header, "Origin", "https://"+r.Host) {
		locked(w)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, previewaccess.MaxTicket))
	if err != nil {
		locked(w)
		return
	}
	defer clear(raw)
	// A just-issued ticket may arrive before the file poll. Refresh locally.
	if err := s.refresh(r.Context()); err != nil {
		locked(w)
		return
	}
	cookie, until, err := s.gate.exchange(r.Context(), r.Host, string(raw))
	if err != nil {
		locked(w)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: previewaccess.Cookie, Value: cookie, Path: "/", Expires: until.UTC(),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

func bindClient(ctx context.Context, conn net.Conn) context.Context {
	return context.WithValue(ctx, clientKey{}, conn)
}
