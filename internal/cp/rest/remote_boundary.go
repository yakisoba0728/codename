package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/codename-dev/codename/internal/cp/rest/mcpauth"
	"github.com/codename-dev/codename/internal/domain/identity"
	"github.com/codename-dev/codename/internal/platform/errcode"
	transport "github.com/codename-dev/codename/internal/transport/mcp"
)

type remoteExchangeKey struct{}

type remoteExchange struct {
	audit      *requestAudit
	token      identity.AuthenticatedToken
	dispatched atomic.Bool
}

func (m *remoteMCP) boundary(action string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		audit := m.service.newRequestAudit(operation{exposure: exposure{surface: management, id: action}}, r)
		exchange := &remoteExchange{audit: audit}
		ctx := context.WithValue(r.Context(), requestAuditKey{}, audit)
		ctx = context.WithValue(ctx, remoteExchangeKey{}, exchange)
		out := newRemoteBuffer(4 * transport.MaxAPIResponse)
		_, peer := requestPeer(r)
		localTLS := m.service.config.TLSTermination == "local"
		switch {
		case m.origin.Check(r) != nil || !peer.IsValid() || localTLS && r.TLS == nil || !localTLS && !peer.IsLoopback():
			out.WriteHeader(http.StatusForbidden)
		case r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "":
			out.WriteHeader(http.StatusBadRequest)
		case r.URL.Path == mcpauth.MetadataPath && r.Method != http.MethodGet:
			out.Header().Set("Allow", http.MethodGet)
			out.WriteHeader(http.StatusMethodNotAllowed)
		default:
			next.ServeHTTP(out, r.WithContext(ctx))
		}
		// The generated REST route has already accounted for a dispatched
		// request under its actual action and request ID. Discovery, rejected
		// calls and authentication failures stay at this transport boundary.
		if !exchange.dispatched.Load() {
			if err := m.record(ctx, exchange, out); err != nil {
				writeProblem(w, r, err)
				return
			}
		}
		out.send(w)
	})
}

func (m *remoteMCP) record(ctx context.Context, exchange *remoteExchange, out *remoteBuffer) error {
	a := exchange.audit
	switch out.status {
	case http.StatusUnauthorized:
		a.entry.Code = string(errcode.AUTH001)
	case http.StatusForbidden:
		a.entry.Code = string(errcode.AUTH002)
	default:
		if out.status >= 400 || out.overflow {
			a.entry.Code = string(errcode.MCP001)
		}
	}
	var limited error
	if exchange.token.Kind == identity.TokenAI {
		limited = m.service.deps.Identity.countAIRequest(ctx, mcpToolGrantOperation, exchange.token)
		if limited != nil {
			a.entry.Code = string(errcode.Of(limited))
		}
	}
	if !a.principal.Valid() && out.status != http.StatusUnauthorized {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		return a.sink.AppendRequestAudit(ctx, a.entry)
	}
	if err := a.write(ctx, out.status); err != nil {
		return err
	}
	return limited
}

// Stateless Streamable HTTP uses a single JSON reply. Buffer only a bounded
// response, never an SSE stream, so a rejected request can be audited first.
type remoteBuffer struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	limit    int
	overflow bool
}

func newRemoteBuffer(limit int) *remoteBuffer {
	return &remoteBuffer{header: make(http.Header), limit: limit}
}

func (w *remoteBuffer) Header() http.Header { return w.header }
func (w *remoteBuffer) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *remoteBuffer) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.body.Len()+len(p) > w.limit {
		w.overflow = true
		return 0, io.ErrShortWrite
	}
	return w.body.Write(p)
}

func (w *remoteBuffer) send(out http.ResponseWriter) {
	if w.overflow || w.status == 0 {
		out.WriteHeader(http.StatusInternalServerError)
		return
	}
	for _, name := range []string{"Allow", "WWW-Authenticate", "Retry-After"} {
		if value := w.header.Get(name); value != "" {
			out.Header().Set(name, value)
		}
	}
	if w.status >= 400 {
		if w.rpcError(out) {
			return
		}
		// Do not reflect SDK parser diagnostics or request metadata.
		http.Error(out, http.StatusText(w.status), w.status)
		return
	}
	if media := w.header.Get("Content-Type"); media != "" {
		out.Header().Set("Content-Type", media)
	}
	out.WriteHeader(w.status)
	_, _ = w.body.WriteTo(out)
}

func (w *remoteBuffer) rpcError(out http.ResponseWriter) bool {
	var response struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if w.header.Get("Content-Type") != "application/json" || json.Unmarshal(w.body.Bytes(), &response) != nil ||
		response.Version != "2.0" || response.Error.Code == 0 {
		return false
	}
	response.Error.Message = string(errcode.MCP001)
	if w.status >= 500 {
		response.Error.Message = string(errcode.MCP002)
	}
	out.Header().Set("Content-Type", "application/json")
	out.WriteHeader(w.status)
	_ = json.NewEncoder(out).Encode(response)
	return true
}
