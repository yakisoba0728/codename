package rest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/codename-dev/codename/internal/cp/rest/middleware"
	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/gen/openapi/server"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/clock"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

type StreamSource interface {
	observability.Source
	CheckLogSelection(context.Context, observability.Target) error
}

type streamRequestKey struct{}

// streamFailure leaves a fixed stage label and error code in the API log when
// a stream access check fails for a reason other than a denial. The error text
// stays out of the log and the response.
func streamFailure(ctx context.Context, stage string, err error) {
	slog.WarnContext(ctx, "observation stream unavailable", "stage", stage, "code", string(errcode.Of(err)),
		"canceled", errors.Is(err, context.Canceled), "deadline", errors.Is(err, context.DeadlineExceeded))
}

func isStreamOperation(id string) bool {
	return id == "getAppLogs" || id == "streamOperation"
}

type streamPolicy struct {
	server *strictServer
	header http.Header
	// webOrigin marks a stream opened by a web cookie session; each check
	// reads the same cookie again, so revocation and expiry end the stream
	// either way.
	webOrigin string
}

func (p streamPolicy) Authorize(ctx context.Context, scope model.TenantScope, access work.ID,
	permission observability.Permission, target observability.Target) error {
	ctx, token, err := p.server.repeatCredential(ctx, p.webOrigin, p.header)
	if err != nil {
		return err
	}
	defer token.Destroy()
	ctx, credential, err := p.server.deps.Identity.authenticateCredential(ctx, Authorization{Bearer: token})
	if err != nil {
		if !errors.Is(err, errcode.AUTH001) && !errors.Is(err, errcode.AUTH002) {
			streamFailure(ctx, "credential", err)
		}
		return err
	}
	if credential.Principal != scope.Subject() || access != work.ID(credential.Principal.ID()) {
		return errcode.AUTH002
	}
	ctx = context.WithValue(ctx, hierarchyCredentialKey{}, credential)
	action := model.Action("streamOperation")
	if permission == observability.ReadLogs {
		action = "getAppLogs"
	}
	app := target.Application
	if err := p.server.authorizeRead(ctx, action, target.Scope, app); err != nil {
		if errors.Is(err, errcode.RES001) {
			return errcode.AUTH002
		}
		if !errors.Is(err, errcode.AUTH001) && !errors.Is(err, errcode.AUTH002) {
			streamFailure(ctx, "authorize", err)
		}
		return err
	}
	if permission == observability.ReadLogs {
		if err := p.server.deps.StreamSource.CheckLogSelection(ctx, target); err != nil {
			if errors.Is(err, errcode.RES001) {
				return errcode.AUTH002
			}
			streamFailure(ctx, "selection", err)
			return err
		}
	}
	return nil
}

// A JSON page is released in one response. Check each distinct selection
// before buffering it and again before releasing any of the page. Repeating
// the same database checks for every line can exhaust the request deadline.
// NDJSON sends lines immediately and always uses streamPolicy directly.
type logPageAccess struct {
	policy  observability.Authorizer
	tenant  model.TenantScope
	access  work.ID
	checked map[observability.Target]bool
}

func (p *logPageAccess) Authorize(ctx context.Context, scope model.TenantScope, access work.ID,
	permission observability.Permission, target observability.Target) error {
	if permission != observability.ReadLogs {
		return errcode.AUTH002
	}
	if p.checked == nil {
		p.tenant, p.access, p.checked = scope, access, make(map[observability.Target]bool)
	}
	if scope != p.tenant || access != p.access {
		return errcode.AUTH002
	}
	if !p.checked[target] {
		if err := p.policy.Authorize(ctx, scope, access, permission, target); err != nil {
			return err
		}
		p.checked[target] = true
	}
	return nil
}

func (p *logPageAccess) recheck(ctx context.Context) error {
	for target := range p.checked {
		if err := p.policy.Authorize(ctx, p.tenant, p.access, observability.ReadLogs, target); err != nil {
			return err
		}
	}
	return nil
}

func (s *strictServer) openStream(ctx context.Context, target observability.Target, request observability.Request,
	page *logPageAccess) (stream *observability.Stream, release func(), err error) {
	release = func() {}
	if s.deps.StreamSource == nil {
		return nil, release, errcode.PLATFORM001
	}
	scope, err := tenantScope(Principal(ctx), target.Scope)
	if err != nil {
		return nil, release, err
	}
	r, _ := ctx.Value(streamRequestKey{}).(*http.Request)
	if r == nil {
		return nil, release, errcode.PLATFORM001
	}
	if page == nil {
		claimed, ok := s.streams.claim(scope.Subject().ID())
		if !ok {
			return nil, release, errcode.AUTH004
		}
		release = claimed
		// ctx ends when ServeHTTP returns, even if the response is never written.
		context.AfterFunc(ctx, release)
		defer func() {
			if err != nil {
				release()
			}
		}()
	}
	var access observability.Authorizer = streamPolicy{server: s, header: r.Header, webOrigin: webSessionOrigin(ctx)}
	if page != nil {
		page.policy = access
		access = page
	}
	key := sha256.Sum256(append([]byte("codename/observation-stream/v1/"), s.deps.HierarchyCursorKey[:]...))
	service, err := observability.NewService(observability.Source(s.deps.StreamSource), access, clock.Real{}, key, nil)
	if err != nil {
		return nil, release, err
	}
	request.Target, request.Tenant, request.AccessID = target, scope, work.ID(scope.Subject().ID())
	stream, err = service.Open(ctx, request)
	switch {
	case errors.Is(err, observability.ErrInvalidRequest):
		err = errcode.REQ001
	case errors.Is(err, observability.ErrInvalidCursor):
		err = errcode.REQ002
	case errors.Is(err, observability.ErrSource):
		err = errcode.New(errcode.PLATFORM002, err)
	}
	return stream, release, err
}

func (s *strictServer) getAppLogs(ctx context.Context, req server.GetAppLogsRequestObject) (server.GetAppLogsResponseObject, error) {
	r, _ := ctx.Value(streamRequestKey{}).(*http.Request)
	if r == nil {
		return nil, errcode.PLATFORM001
	}
	contentType := preferredStreamType(r.Header.Values("Accept"), true)
	if contentType == "" {
		return nil, errcode.REQ005
	}
	p := req.Params
	if hasZeroRef(p.ReleaseRef) || !validTimeFilters(p.From, p.Until) {
		return nil, errcode.REQ001
	}
	follow := deref(p.Follow)
	if follow && contentType != observability.NDJSONContentType {
		return nil, errcode.REQ001
	}
	target := observability.Target{Scope: s.hierarchyRef(req.OrgId, req.ProjectId, req.EnvironmentId),
		Application: work.ID(req.AppId), Release: uidValue(p.ReleaseRef), Service: deref(p.Service)}
	var page *logPageAccess
	if contentType != observability.NDJSONContentType {
		page = new(logPageAccess)
	}
	stream, release, err := s.openStream(ctx, target, observability.Request{
		From: deref(p.From), Until: deref(p.Until), Limit: deref(p.Limit), Cursor: deref(p.Cursor), Follow: follow,
	}, page)
	if err != nil {
		return nil, err
	}
	if contentType == observability.NDJSONContentType {
		return streamResponse{ctx: ctx, stream: stream, release: release}, nil
	}
	result, err := readLogPage(ctx, stream)
	if err != nil {
		return nil, err
	}
	if err := page.recheck(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *strictServer) streamOperation(ctx context.Context, req server.StreamOperationRequestObject) (server.StreamOperationResponseObject, error) {
	r, _ := ctx.Value(streamRequestKey{}).(*http.Request)
	if r == nil || s.deps.ReadOperation == nil {
		return nil, errcode.PLATFORM001
	}
	if preferredStreamType(r.Header.Values("Accept"), false) == "" {
		return nil, errcode.REQ005
	}
	p := req.Params
	if !validTimeFilters(p.From, p.Until) {
		return nil, errcode.REQ001
	}
	credential := hierarchyCredential(ctx)
	view, err := s.deps.ReadOperation(ctx, credential.Principal, credential.Scope, credential.Application, work.ID(req.OperationId))
	if err != nil {
		return nil, err
	}
	target := observability.Target{Scope: view.Operation.Scope, Operation: work.ID(req.OperationId), Application: view.Application}
	if deref(p.IncludeLogs) && target.Application == (work.ID{}) {
		return nil, errcode.RES001
	}
	stream, release, err := s.openStream(ctx, target, observability.Request{
		IncludeLogs: deref(p.IncludeLogs), Follow: true, From: deref(p.From), Until: deref(p.Until), Limit: deref(p.Limit), Cursor: deref(p.Cursor),
	}, nil)
	if err != nil {
		return nil, err
	}
	return streamResponse{ctx: ctx, stream: stream, release: release}, nil
}

func preferredStreamType(values []string, jsonAllowed bool) string {
	if jsonAllowed {
		return middleware.Negotiate(values, "application/json", observability.NDJSONContentType)
	}
	return middleware.Negotiate(values, observability.NDJSONContentType)
}

type streamResponse struct {
	ctx     context.Context
	stream  *observability.Stream
	release func()
}

func (s streamResponse) VisitGetAppLogsResponse(w http.ResponseWriter) error      { return s.write(w) }
func (s streamResponse) VisitStreamOperationResponse(w http.ResponseWriter) error { return s.write(w) }

func (s streamResponse) write(w http.ResponseWriter) error {
	defer s.release()
	w.Header().Set("Content-Type", observability.NDJSONContentType)
	w.WriteHeader(http.StatusOK)
	// Headers are committed. Stop on transport errors without a second response.
	headerCtx, cancel := context.WithTimeout(s.ctx, observability.Heartbeat)
	err := flushStream(headerCtx, w, nil)
	cancel()
	if err == nil {
		_ = s.stream.WriteNDJSON(s.ctx, func(ctx context.Context, line []byte) error {
			return flushStream(ctx, w, line)
		})
	}
	return nil
}

func flushStream(ctx context.Context, w http.ResponseWriter, line []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	controller := http.NewResponseController(w)
	deadline, _ := ctx.Deadline()
	deadlineErr := controller.SetWriteDeadline(deadline)
	if deadlineErr != nil && !errors.Is(deadlineErr, http.ErrNotSupported) {
		return deadlineErr
	}
	if len(line) > 0 {
		n, err := w.Write(line)
		if err != nil {
			return err
		}
		if n != len(line) {
			return io.ErrShortWrite
		}
	}
	if err := controller.Flush(); err != nil {
		return err
	}
	// An idle stream waits a full heartbeat after a successful flush.
	// A deadline left armed during that wait can expire before the next write.
	if deadlineErr == nil {
		return controller.SetWriteDeadline(time.Time{})
	}
	return nil
}

func readLogPage(ctx context.Context, stream *observability.Stream) (server.GetAppLogsResponseObject, error) {
	page := server.GetAppLogs200JSONResponse{Items: []server.LogRecord{}}
	var gaps []server.GapRecord
	var cursor string
	pageFull := errors.New("log page full")
	deadline, bounded := ctx.Deadline()
	err := stream.WriteNDJSON(ctx, func(_ context.Context, line []byte) error {
		// Gap and end records share the log record's kind, cursor and time.
		// Decode the potentially large entry text only once.
		var row struct {
			server.LogRecord
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return err
		}
		switch row.Kind {
		case "log":
			page.Items = append(page.Items, row.LogRecord)
		case "gap":
			gaps = append(gaps, server.GapRecord{Kind: "gap", At: row.At, Cursor: row.Cursor, Reason: server.GapRecordReason(row.Reason)})
		case "end":
			return finishLogPage(&page, row.Reason)
		default:
			return errcode.PLATFORM002
		}
		cursor = row.Cursor
		// Reserve time for the final authorization and JSON response. Return
		// a resumable prefix instead of dropping gaps or losing the whole page.
		if len(gaps) == 64 || bounded && time.Until(deadline) < 3*time.Second {
			return pageFull
		}
		return nil
	})
	if errors.Is(err, pageFull) {
		page.Truncated, err = true, nil
	}
	if err != nil {
		return nil, err
	}
	if cursor != "" {
		page.Cursor = &cursor
	}
	if len(gaps) != 0 {
		page.Gaps = &gaps
	}
	return page, nil
}

func finishLogPage(page *server.GetAppLogs200JSONResponse, reason string) error {
	switch reason {
	case "revoked":
		return errcode.AUTH002
	case "unavailable", "deadline":
		return errcode.PLATFORM002
	case "limit":
		page.Truncated = true
	}
	return nil
}
