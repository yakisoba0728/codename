package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/moby/moby/client"
)

const (
	maxLogLine   = 16 << 10
	maxLogStamp  = 64
	maxLogFrame  = 1 << 20
	logBatchSize = 64
)

// LogSource names the instance committed by EnsureRevision.
type LogSource struct {
	Resource, Revision, Application work.ID
	RestartOrdinal                  uint64
}

type LogLine struct {
	At     time.Time
	Text   string
	Stderr bool
}

// FollowWorkloadLogs checks the journal's instance against this executor's
// labels, then reads by immutable container ID even if the name is reused.
func (e *Executor) FollowWorkloadLogs(ctx context.Context, src LogSource, resume func(string) (time.Time, error),
	emit func([]LogLine) error,
) error {
	name := workloadContainerName(src.Resource, src.Revision, src.RestartOrdinal)
	inspect, err := e.engine.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	item := inspect.Container
	expected := map[string]string{
		ownerLabel: e.installation.String(), targetLabel: e.target.TargetID.String(),
		resourceLabel: src.Resource.String(), revisionLabel: src.Revision.String(), appLabel: src.Application.String(),
	}
	if item.ID == "" || item.Config == nil || item.Config.Tty || !labelsMatch(item.Config.Labels, expected) {
		return policy()
	}
	if actual, ok := instanceOrdinal(item.Config.Labels); !ok || actual != src.RestartOrdinal {
		return policy()
	}
	since, err := resume(item.ID)
	if err != nil {
		return err
	}
	options := client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Timestamps: true, Follow: true}
	if !since.IsZero() {
		// Request overlap even from drivers with an exclusive lower bound.
		options.Since = since.Add(-time.Nanosecond).UTC().Format(time.RFC3339Nano)
	}
	stream, err := e.engine.ContainerLogs(ctx, item.ID, options)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	return demultiplexLogs(bufio.NewReaderSize(stream, 64<<10), emit)
}

// Keep partial lines separate across interleaved Engine frames. A clean EOF
// can end an unterminated final line. Never commit a cut frame on disconnect.
func demultiplexLogs(source *bufio.Reader, emit func([]LogLine) error) error {
	var partial [2]bytes.Buffer
	batch := logBatch{emit: emit}
	for {
		channel, err := readLogFrame(source, &partial)
		if errors.Is(err, io.EOF) {
			for i := range partial {
				if err := batch.add(partial[i].Bytes(), i == 1); err != nil {
					return err
				}
			}
			return batch.flush()
		}
		if err != nil {
			// Flush only complete lines from earlier frames. A cut payload
			// may have already written a newline into a partial buffer.
			return errors.Join(err, batch.flush())
		}
		if err := batch.lines(&partial[channel], channel == 1); err != nil {
			return err
		}
		if source.Buffered() == 0 {
			if err := batch.flush(); err != nil {
				return err
			}
		}
	}
}

func readLogFrame(source io.Reader, partial *[2]bytes.Buffer) (byte, error) {
	var header [8]byte
	if _, err := io.ReadFull(source, header[:]); err != nil {
		return 0, err
	}
	size := binary.BigEndian.Uint32(header[4:])
	if header[0] < 1 || header[0] > 2 || header[1] != 0 || header[2] != 0 || header[3] != 0 || size > maxLogFrame {
		return 0, errors.New("invalid workload log frame")
	}
	channel := header[0] - 1
	if _, err := io.CopyN(&partial[channel], source, int64(size)); err != nil {
		return 0, io.ErrUnexpectedEOF
	}
	return channel, nil
}

type logBatch struct {
	pending []LogLine
	emit    func([]LogLine) error
}

func (b *logBatch) lines(buffer *bytes.Buffer, stderr bool) error {
	for {
		end := bytes.IndexByte(buffer.Bytes(), '\n')
		if end < 0 {
			// Keep the timestamp, separator and text prefix until a newline
			// or clean EOF. A continuation must never start another record.
			const prefix = maxLogStamp + 1 + maxLogLine
			if buffer.Len() > prefix {
				buffer.Truncate(prefix)
			}
			return nil
		}
		if err := b.add(buffer.Next(end), stderr); err != nil {
			return err
		}
		buffer.Next(1)
	}
}

func (b *logBatch) add(data []byte, stderr bool) error {
	if line, ok := parseLogLine(data, stderr); ok {
		b.pending = append(b.pending, line)
	}
	if len(b.pending) == logBatchSize {
		return b.flush()
	}
	return nil
}

func (b *logBatch) flush() error {
	if len(b.pending) == 0 {
		return nil
	}
	err := b.emit(b.pending)
	b.pending = nil
	return err
}

func parseLogLine(line []byte, stderr bool) (LogLine, bool) {
	stamp, text, ok := bytes.Cut(line, []byte(" "))
	if !ok || len(stamp) > maxLogStamp {
		return LogLine{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, string(stamp))
	if err != nil || at.UnixNano() <= 0 || !time.Unix(0, at.UnixNano()).Equal(at) {
		return LogLine{}, false
	}
	text = bytes.TrimSuffix(text[:min(len(text), maxLogLine)], []byte{'\r'})
	return LogLine{At: at.UTC(), Text: strings.ToValidUTF8(string(text), ""), Stderr: stderr}, true
}
