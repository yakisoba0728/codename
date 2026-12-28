package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

const maxRecord = 32 << 10

type streamResult struct {
	cursor string
	reason client.StreamEndReason
}

type streamMode struct {
	follow    bool
	operation client.UID
	done      <-chan struct{}
	recent    *streamCursors
}

// Keep one connection's worth of recent positions. Follow sessions may run
// indefinitely, so remembering every cursor for the entire session is unsafe.
type streamCursors struct {
	seen  map[string]bool
	order [1000]string
	next  int
}

func (c *streamCursors) remember(cursor string) {
	if c == nil || cursor == "" {
		return
	}
	delete(c.seen, c.order[c.next])
	c.order[c.next] = cursor
	c.seen[cursor] = true
	c.next = (c.next + 1) % len(c.order)
}

func (m streamMode) repeated(cursor *string, last string) bool {
	return cursor != nil && (*cursor == last || m.recent != nil && m.recent.seen[*cursor])
}

var streamPage = streamMode{}

func (s *session) streamLogs(ctx context.Context, api client.ClientInterface, input request, guard protector) error {
	params, err := decode[client.GetAppLogsParams](input.params)
	if err != nil {
		return err
	}
	// --follow selects NDJSON even when the saved output is JSON or YAML.
	s.output = "ndjson"
	mode := streamPage
	mode.follow = params.Follow != nil && *params.Follow
	_, err = s.streamPages(ctx, params.Cursor, guard, mode, func(cursor *string) (reply, error) {
		params.Cursor = cursor
		response, err := api.GetAppLogs(ctx, input.ids[0], input.ids[1], input.ids[2], input.ids[3], &params)
		if err != nil {
			return reply{}, executionError(err)
		}
		return streamReply(reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, response.Header.Get("Retry-After"), guard)
	})
	return err
}

// statusTooManyRequests is HTTP 429; this package may not import net/http.
const statusTooManyRequests = 429

// streamReply turns an over-cap open (429 before any stream header) into a
// stream-cap failure that names Retry-After. It never retries.
func streamReply(out reply, retryAfter string, guard protector) (reply, error) {
	if out.status != statusTooManyRequests {
		return out, nil
	}
	defer func() { _ = out.body.Close() }()
	err := readProblem(out, guard)
	var problem *failure
	if errors.As(err, &problem) && problem.code == errcode.AUTH004 {
		problem.text = "problem.stream-cap"
		if seconds, convErr := strconv.ParseUint(retryAfter, 10, 31); convErr == nil {
			problem.retryAfter = int(seconds)
		}
	}
	return reply{}, err
}

func (s *session) streamPages(ctx context.Context, cursor *string, guard protector, mode streamMode, open func(*string) (reply, error)) (streamResult, error) {
	mode.done = ctx.Done()
	var result streamResult
	if cursor != nil {
		result.cursor = *cursor
	}
	if mode.follow {
		mode.recent = &streamCursors{seen: make(map[string]bool)}
		mode.recent.remember(result.cursor)
	}
	for ctx.Err() == nil {
		previous := result.cursor
		response, err := open(cursor)
		if err == nil {
			result, err = s.consumeStream(response, guard, previous, mode)
		}
		if ctx.Err() != nil {
			break
		}
		if err != nil || !mode.follow || !result.resume() {
			return result, err
		}
		if previous == result.cursor {
			if result.reason == client.StreamEndReasonLimit {
				return result, issue(errcode.PLATFORM002, "stream", "")
			}
			// An idle operation may already be held. Check its state before
			// opening another long-lived request.
			if nonzeroID(mode.operation) {
				return result, nil
			}
			if !delay(ctx, time.Second) {
				break
			}
			continue
		}
		cursor = new(result.cursor)
	}
	return result, issue(errcode.CLI002, "stream", "")
}

func (r streamResult) resume() bool {
	return r.reason == client.StreamEndReasonLimit || r.reason == client.StreamEndReasonDeadline
}

func (s *session) consumeStream(response reply, guard protector, cursor string, mode streamMode) (streamResult, error) {
	defer func() { _ = response.body.Close() }()
	result := streamResult{cursor: cursor}
	if response.status != 200 {
		return result, readProblemWithGone(response, guard, errcode.STREAM001)
	}
	if media(response.mime) != ndjsonType {
		return result, issue(errcode.PLATFORM001, "response", "")
	}
	reader := bufio.NewReaderSize(response.body, maxRecord)
	for range 1000 {
		line, err := reader.ReadSlice('\n')
		select {
		case <-mode.done:
			return result, issue(errcode.CLI002, "stream", "")
		default:
		}
		if err != nil {
			if errors.Is(err, bufio.ErrBufferFull) {
				return result, issue(errcode.PLATFORM001, "response", "")
			}
			return result, issue(errcode.PLATFORM002, "stream", "")
		}
		end, err := s.streamRecord(bytes.TrimSpace(line), &result, guard, mode)
		if err != nil || end {
			return result, err
		}
	}
	return result, issue(errcode.PLATFORM002, "stream", "")
}

type streamHeader struct {
	Kind         string
	Cursor       *string
	At           time.Time
	Phase        client.OperationPhase
	OperationRef *client.UID
	Reason       client.StreamEndReason
	Problem      *wireProblem
}

func (h streamHeader) valid(operation client.UID) bool {
	if h.At.IsZero() || h.Cursor != nil && !validCursor(*h.Cursor) {
		return false
	}
	if nonzeroID(operation) && h.OperationRef != nil && *h.OperationRef != operation {
		return false
	}
	if h.Kind != "end" && h.Problem != nil {
		return false
	}
	switch h.Kind {
	case "log", "gap":
		return h.Cursor != nil
	case "progress":
		return h.Cursor != nil && h.Phase.Valid() && h.OperationRef != nil
	case "heartbeat":
		return h.Cursor == nil
	case "end":
		return h.Reason.Valid()
	}
	return false
}

func (s *session) streamRecord(line []byte, result *streamResult, guard protector, mode streamMode) (bool, error) {
	var record streamHeader
	if !guard.safe(line) || json.Unmarshal(line, &record) != nil || !record.valid(mode.operation) {
		return false, issue(errcode.PLATFORM001, "response", "")
	}
	if record.Kind == "end" {
		result.reason = record.Reason
		if record.Problem != nil {
			return true, record.endProblem(guard)
		}
		if mode.follow && result.resume() {
			return true, nil
		}
	} else if mode.repeated(record.Cursor, result.cursor) {
		// Never print a replayed record or open another page from it.
		return false, issue(errcode.PLATFORM002, "stream", "")
	}
	data := append(bytes.Clone(line), '\n')
	if n, err := s.Stdout.Write(data); err != nil || n != len(data) {
		return false, issue(errcode.PLATFORM001, "response", "")
	}
	s.streamStarted = true
	// Only a complete data record commits a cursor. An end may advertise a
	// different position and a heartbeat never advances the stream.
	if record.Kind != "end" && record.Cursor != nil {
		result.cursor = *record.Cursor
		mode.recent.remember(result.cursor)
	}
	if err := streamFailure(result.reason); err != nil {
		return true, err
	}
	// Held can leave the server stream open. Re-read the operation before
	// deciding whether to stop or to follow a resolution that already ran.
	held := nonzeroID(mode.operation) && record.Kind == "progress" && record.Phase == client.OperationPhaseHeld
	return record.Kind == "end" || held, nil
}

func (h streamHeader) endProblem(guard protector) error {
	// Never forward remote diagnostic text, or treat an embedded problem as
	// a successful end or a request to resume.
	problem := problemFailure(*h.Problem, guard)
	if err := streamFailure(h.Reason); err != nil {
		err.requestID = problem.requestID
		return err
	}
	if entry, ok := errcode.Lookup(problem.code); !ok || entry.HTTPStatus != problem.status {
		return issue(errcode.PLATFORM001, "response", "")
	}
	return problem
}

func streamFailure(reason client.StreamEndReason) *failure {
	switch reason {
	case client.StreamEndReasonRevoked:
		return issue(errcode.STREAM002, "", "")
	case client.StreamEndReasonUnavailable:
		return issue(errcode.PLATFORM002, "stream", "")
	case client.StreamEndReasonComplete, client.StreamEndReasonDeadline, client.StreamEndReasonLimit:
		return nil
	}
	return nil
}

func (s *session) wait(parent context.Context, cmd *cobra.Command, streamAPI client.ClientInterface, link Connection, input request, guard protector) error {
	streamParams, err := decode[client.StreamOperationParams](input.params)
	if err != nil {
		return err
	}
	ctx, cancel := waitContext(parent, cmd)
	defer cancel()
	link.Accept = jsonType
	api, err := s.NewClient(ctx, link)
	if err != nil || api == nil {
		return issue(errcode.PLATFORM001, "connection", "")
	}
	return s.waitForOperation(ctx, api, streamAPI, input.ids[0], streamParams, guard)
}

type operationFollowUp func(context.Context, client.UID, []byte) error

func (s *session) followAccepted(parent context.Context, cmd *cobra.Command, api client.ClientInterface, link Connection, id client.UID, guard protector, follow operationFollowUp) error {
	ctx, cancel := waitContext(parent, cmd)
	defer cancel()
	link.Accept = ndjsonType
	streamAPI, err := s.NewClient(ctx, link)
	if err != nil || streamAPI == nil {
		return &failure{code: errcode.PLATFORM001, text: "connection", operation: id.String()}
	}
	data, err := s.track(ctx, api, streamAPI, id, client.StreamOperationParams{AcceptLanguage: &s.language}, guard, false)
	if err != nil {
		return err
	}
	if follow != nil {
		if err := follow(parent, id, data); err != nil {
			return operationError(err, id)
		}
	}
	return s.show(data, guard)
}

func waitContext(parent context.Context, cmd *cobra.Command) (context.Context, context.CancelFunc) {
	timeout, _ := cmd.Flags().GetDuration("timeout")
	return context.WithTimeout(parent, timeout)
}

func (s *session) waitForOperation(ctx context.Context, api, streamAPI client.ClientInterface, id client.UID, params client.StreamOperationParams, guard protector) error {
	emit := s.output == "ndjson"
	data, err := s.track(ctx, api, streamAPI, id, params, guard, emit)
	if err != nil || emit {
		return err
	}
	return s.show(data, guard)
}

func (s *session) track(ctx context.Context, api, streamAPI client.ClientInterface, id client.UID, params client.StreamOperationParams, guard protector, emit bool) ([]byte, error) {
	progress := io.Discard
	if !emit {
		progress = s.newProgress(id)
	}
	streamComplete := false
	for {
		if !streamComplete {
			result, err := s.readProgress(ctx, streamAPI, id, params, guard, emit, progress)
			if err != nil {
				return nil, operationError(err, id)
			}
			// The stream can finish before the final state is readable. Poll
			// the operation without reopening a completed stream.
			streamComplete = result.reason == client.StreamEndReasonComplete
			if result.cursor != "" {
				params.Cursor = &result.cursor
			}
		}
		data, done, err := s.operationState(ctx, api, id, guard)
		if stop := canceled(ctx, id.String()); stop != nil {
			return nil, stop
		}
		if done || err != nil && !errors.Is(err, errcode.PLATFORM002) {
			return data, err
		}
		if !delay(ctx, time.Second) {
			return nil, canceled(ctx, id.String())
		}
	}
}

func (s *session) readProgress(ctx context.Context, api client.ClientInterface, id client.UID, params client.StreamOperationParams, guard protector, emit bool, progress io.Writer) (streamResult, error) {
	sink := *s
	if !emit {
		sink.Stdout = progress
	}
	mode := streamMode{operation: id, follow: emit}
	result, err := sink.streamPages(ctx, params.Cursor, guard, mode, func(cursor *string) (reply, error) {
		params.Cursor = cursor
		response, err := api.StreamOperation(ctx, id, &params)
		if err != nil {
			return reply{}, executionError(err)
		}
		return streamReply(reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, response.Header.Get("Retry-After"), guard)
	})
	if emit {
		s.streamStarted = sink.streamStarted
	}
	if stop := canceled(ctx, id.String()); stop != nil {
		return result, stop
	}
	// A state lookup can recover a wait, but cannot replace lost NDJSON.
	if !emit && errors.Is(err, errcode.PLATFORM002) {
		return result, nil
	}
	return result, err
}

func (s *session) operationState(ctx context.Context, api client.ClientInterface, id client.UID, guard protector) ([]byte, bool, error) {
	response, err := api.GetOperation(ctx, id, &client.GetOperationParams{AcceptLanguage: &s.language})
	if err != nil {
		return nil, false, operationError(executionError(err), id)
	}
	data, err := readJSON(reply{response.StatusCode, response.Header.Get("Content-Type"), response.Body}, guard)
	if err != nil {
		return nil, false, operationError(err, id)
	}
	var operation client.Operation
	if json.Unmarshal(data, &operation) != nil || operation.Status == nil ||
		operation.Metadata.Uid != id || !operation.Status.Phase.Valid() {
		return nil, false, operationError(issue(errcode.PLATFORM001, "response", ""), id)
	}
	switch operation.Status.Phase {
	case client.OperationPhaseSucceeded:
		return data, true, nil
	case client.OperationPhaseFailed:
		remote := &remoteFailure{operation: id.String(), document: data,
			step: operation.Status.Step, failureClass: operation.Status.FailureClass}
		if operation.Status.Problem != nil {
			code := errcode.Code(operation.Status.Problem.Code)
			if _, known := errcode.Lookup(code); known {
				return nil, true, operationError(code, id)
			}
			remote.code = operation.Status.Problem.Code
		}
		return nil, true, remote
	case client.OperationPhasePartiallyApplied, client.OperationPhaseHeld:
		return nil, true, operationError(errcode.WORK002, id)
	case client.OperationPhaseCancelled:
		return nil, true, operationError(errcode.WORK003, id)
	case client.OperationPhaseBuild, client.OperationPhaseCancelling, client.OperationPhaseDrain,
		client.OperationPhasePrepare, client.OperationPhasePublish, client.OperationPhaseQueued,
		client.OperationPhaseResolve, client.OperationPhaseRetryWait, client.OperationPhaseShift, client.OperationPhaseVerify:
		return data, false, nil
	}
	return nil, false, operationError(issue(errcode.PLATFORM001, "response", ""), id)
}

func operationError(err error, id client.UID) *failure {
	var problem *failure
	if errors.As(err, &problem) {
		copy := *problem
		copy.operation = id.String()
		return &copy
	}
	return &failure{code: errcode.Of(err), operation: id.String()}
}

func (f *failure) Is(err error) bool {
	code, ok := err.(errcode.Code)
	return ok && f.code == code
}

func nonzeroID(id client.UID) bool { return id != (client.UID{}) }

func delay(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
