package session

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/workcodec"
)

// floodStream delivers frames faster than the session consumes them.
type floodStream struct{}

func (floodStream) Receive() (workcodec.Message, error) { return &workcodec.ReceiptAck{}, nil }
func (floodStream) Send(workcodec.Message) error        { return nil }
func (floodStream) CloseRequest() error                 { return nil }
func (floodStream) CloseResponse() error                { return nil }

// A full receive buffer ends the session with a warning that names the frame,
// so an operator can tell this cut from a lost stream.
func TestReceiveBufferOverflowWarns(t *testing.T) {
	logs := &bytes.Buffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	frames, stopped := receive(ctx, cancel, floodStream{})
	<-stopped
	if ctx.Err() == nil {
		t.Fatal("an overflowing receive did not end the session")
	}
	buffered := 0
	for range frames {
		buffered++
	}
	out := logs.String()
	if buffered != 32 || !strings.Contains(out, "agent receive buffer full; ending session") ||
		!strings.Contains(out, "ReceiptAck") {
		t.Fatalf("an overflow after %d frames logged %q", buffered, out)
	}
}

// A canceled session reports its cancellation, not an EOF. The receive loop
// closes the frame channel as the session ends, so a wait that finds ctx
// canceled and frames closed together must not pick between them at random.
func TestCanceledSessionWithClosedFramesIsACancellation(t *testing.T) {
	frames := make(chan workcodec.Message)
	close(frames)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	l := &live{frames: frames}
	for range 200 {
		err := l.await(ctx, time.Minute, "ack-wait", func(workcodec.Message) (bool, error) { return true, nil })
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("await on a canceled session returned %v, want context.Canceled", err)
		}
	}
	if err := framesClosed(t.Context()); !errors.Is(err, io.EOF) {
		t.Fatalf("a frame channel closed on a live session returned %v, want io.EOF", err)
	}
}
