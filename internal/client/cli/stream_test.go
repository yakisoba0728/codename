package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
)

type streamWriteFunc func([]byte) (int, error)

func (write streamWriteFunc) Write(p []byte) (int, error) { return write(p) }

func TestStreamCommitsOnlyFullyWrittenData(t *testing.T) {
	const line = `{"kind":"gap","cursor":"next","at":"2026-12-03T00:00:00Z","reason":"retention"}` + "\n"
	for _, writeErr := range []error{nil, io.ErrClosedPipe} {
		s := session{Options: Options{Stdout: streamWriteFunc(func(p []byte) (int, error) {
			return len(p) - 1, writeErr
		})}}
		result, err := s.consumeStream(reply{200, ndjsonType, io.NopCloser(strings.NewReader(line))}, nil, "last", streamPage)
		if !errors.Is(err, errcode.PLATFORM001) || result.cursor != "last" {
			t.Fatalf("write error %v: cursor=%q err=%v", writeErr, result.cursor, err)
		}
	}
}

func TestStreamCancellationStopsBufferedRecords(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const line = `{"kind":"log","at":"2026-12-03T00:00:00Z","cursor":"last"}` + "\n"
	const end = `{"kind":"end","at":"2026-12-03T00:00:01Z","reason":"complete"}` + "\n"
	var out bytes.Buffer
	s := session{Options: Options{Stdout: streamWriteFunc(func(p []byte) (int, error) {
		cancel()
		return out.Write(p)
	})}}
	result, err := s.streamPages(ctx, nil, nil, streamMode{follow: true}, func(*string) (reply, error) {
		return reply{200, ndjsonType, io.NopCloser(strings.NewReader(line + end))}, nil
	})
	if !errors.Is(err, errcode.CLI002) || result.cursor != "last" || out.String() != line {
		t.Fatalf("cursor=%q err=%v output=%q", result.cursor, err, out.String())
	}
}

func TestStreamRecordSizeIncludesLF(t *testing.T) {
	const end = `{"kind":"end","at":"2026-12-03T00:00:00Z","reason":"complete"}` + "\n"
	for _, size := range []int{maxRecord, maxRecord + 1} {
		var out bytes.Buffer
		s := session{Options: Options{Stdout: &out}}
		body := strings.Repeat(" ", size-len(end)) + end
		_, err := s.consumeStream(reply{200, ndjsonType, io.NopCloser(strings.NewReader(body))}, nil, "", streamPage)
		if size == maxRecord && (err != nil || out.String() != end) {
			t.Fatalf("record at limit: %v %q", err, out.String())
		}
		if size > maxRecord && (!errors.Is(err, errcode.PLATFORM001) || out.Len() != 0) {
			t.Fatalf("oversized record: %v %q", err, out.String())
		}
	}
}

func TestFollowRejectsReplayedCursorsBeforeWriting(t *testing.T) {
	const at = `"at":"2026-12-03T00:00:00Z"`
	const end = `{"kind":"end","reason":"limit",` + at + `}` + "\n"
	for _, cursors := range [][]string{{"start"}, {"a", "a"}, {"a", "b", "a"}} {
		var out bytes.Buffer
		s := session{Options: Options{Stdout: &out}}
		calls, expected := 0, "start"
		result, err := s.streamPages(t.Context(), new("start"), nil, streamMode{follow: true}, func(cursor *string) (reply, error) {
			if calls >= len(cursors) || cursor == nil || *cursor != expected {
				t.Fatalf("unexpected request %d (expected cursor %q)", calls, expected)
			}
			expected = cursors[calls]
			calls++
			line := `{"kind":"gap","reason":"retention","cursor":"` + expected + `",` + at + `}` + "\n"
			return reply{200, ndjsonType, io.NopCloser(strings.NewReader(line + end))}, nil
		})
		last := "start"
		if len(cursors) > 1 {
			last = cursors[len(cursors)-2]
		}
		if !errors.Is(err, errcode.PLATFORM002) || result.cursor != last || calls != len(cursors) || strings.Count(out.String(), "\n") != len(cursors)-1 {
			t.Fatalf("replay %v: %d requests, cursor %q, err %v, output %q", cursors, calls, result.cursor, err, out.String())
		}
	}
}
