package docker

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func logFrame(stream byte, payload string) []byte {
	frame := make([]byte, 8, 8+len(payload))
	frame[0] = stream
	binary.BigEndian.PutUint32(frame[4:], uint32(len(payload)))
	return append(frame, payload...)
}

func TestDemultiplexLogsKeepsStdoutAndStderrLines(t *testing.T) {
	var source bytes.Buffer
	source.Write(logFrame(1, "2026-12-08T03:00:00.000000001Z out one\n"))
	source.Write(logFrame(2, "2026-12-08T03:00:00.000000002Z err "))
	source.Write(logFrame(2, "split\n"))
	source.Write(logFrame(1, "2026-12-08T03:00:01Z "+strings.Repeat("x", maxLogLine+10)+"\n"))
	source.Write(logFrame(1, "not-a-timestamp dropped\n"))
	var lines []LogLine
	err := demultiplexLogs(bufio.NewReader(&source), func(batch []LogLine) error {
		lines = append(lines, batch...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 || lines[0].Stderr || !lines[1].Stderr || lines[2].Stderr || lines[0].Text != "out one" || lines[1].Text != "err split" || len(lines[2].Text) != maxLogLine ||
		!lines[1].At.Equal(time.Date(2026, 12, 8, 3, 0, 0, 2, time.UTC)) {
		t.Fatalf("역다중화 결과: %d줄 %+v", len(lines), lines[:min(len(lines), 2)])
	}
}

func TestDemultiplexLogsRefusesUnknownStream(t *testing.T) {
	err := demultiplexLogs(bufio.NewReader(bytes.NewReader(logFrame(3, "2026-12-08T03:00:00Z x\n"))), func([]LogLine) error { return nil })
	if err == nil {
		t.Fatal("알 수 없는 스트림 프레임을 받아들임")
	}
}

func TestFollowWorkloadLogsUsesInspectedIDAndNanoOverlap(t *testing.T) {
	input := testPlacement()
	input.RestartOrdinal = 3
	inspect := inspectFixture(input, "actual", "running", containerLabels(input))
	inspect.path = "/containers/" + containerName(input) + "/json"
	logs := get("/containers/actual/logs", string(logFrame(2, "2026-12-08T03:00:00.000000002Z last")))
	logs.check = func(r *http.Request) {
		query := r.URL.Query()
		for _, name := range []string{"stdout", "stderr", "follow", "timestamps"} {
			if query.Get(name) != "1" {
				t.Fatalf("missing %s in log options %s", name, query)
			}
		}
		if since := query.Get("since"); since != "1796698800.000000001" {
			t.Fatalf("since = %q", since)
		}
	}
	executor := fakeExecutor(t, inspect, logs)
	src := LogSource{Application: input.ApplicationID, Resource: input.Resource.ID, Revision: input.RevisionID, RestartOrdinal: 3}
	at := time.Date(2026, 12, 8, 3, 0, 0, 2, time.UTC)
	var got []LogLine
	err := executor.FollowWorkloadLogs(t.Context(), src, func(id string) (time.Time, error) {
		if id != "actual" {
			t.Fatal("resume did not use the immutable ID")
		}
		return at, nil
	}, func(lines []LogLine) error {
		got = append(got, lines...)
		return nil
	})
	if err != nil || len(got) != 1 || got[0] != (LogLine{At: at, Text: "last", Stderr: true}) {
		t.Fatalf("last unterminated log line = %+v, err = %v", got, err)
	}
}

func TestFollowWorkloadLogsIgnoresReplacedContainer(t *testing.T) {
	input := testPlacement()
	labels := containerLabels(input)
	labels[appLabel] = "another-app"
	inspect := inspectFixture(input, "replacement", "running", labels)
	inspect.path = "/containers/" + containerName(input) + "/json"
	src := LogSource{Application: input.ApplicationID, Resource: input.Resource.ID, Revision: input.RevisionID}
	if err := fakeExecutor(t, inspect).FollowWorkloadLogs(t.Context(), src, nil, nil); err == nil {
		t.Fatal("followed a replacement with the wrong application")
	}
}

func TestDemultiplexLogsNeverCommitsCutFrame(t *testing.T) {
	frame := logFrame(1, "2026-12-08T03:00:00Z line\n")
	err := demultiplexLogs(bufio.NewReader(bytes.NewReader(frame[:len(frame)-1])), func([]LogLine) error {
		t.Fatal("committed an incomplete frame")
		return nil
	})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("cut payload error = %v", err)
	}
}
