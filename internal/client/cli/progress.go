package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
)

// progressView renders operation progress records as plain stderr lines. It
// prints only typed fields (phase, step) and no ANSI sequences, so logs and
// CI output stay readable.
type progressView struct {
	session *session
	out     io.Writer
	now     func() time.Time
	start   time.Time
	// last is the previously printed phase and step; empty after a gap.
	last string
}

// newProgress announces the wait and returns the writer that receives the
// stream records, or io.Discard when the output format is not table.
func (s *session) newProgress(id client.UID) io.Writer {
	if s.output != "table" {
		return io.Discard
	}
	now := s.Now
	if now == nil {
		now = time.Now
	}
	view := &progressView{session: s, out: s.Stderr, now: now, start: now()}
	_, _ = fmt.Fprintf(view.out, s.t("ui.waiting-for-operation")+"\n", id, id)
	return view
}

// Write receives one NDJSON record per call, as streamRecord emits them.
func (v *progressView) Write(line []byte) (int, error) {
	var record struct {
		Kind  string
		Phase client.OperationPhase
		Step  *int
	}
	if json.Unmarshal(line, &record) != nil {
		return len(line), nil
	}
	switch record.Kind {
	case "progress":
		v.progress(record.Phase, record.Step)
	case "gap":
		v.last = ""
		v.line(v.session.t("ui.progress-gap"))
	}
	return len(line), nil
}

func (v *progressView) progress(phase client.OperationPhase, step *int) {
	text := string(phase)
	if step != nil {
		text += " " + fmt.Sprintf(v.session.t("ui.progress-step"), *step)
	}
	if text == v.last {
		return
	}
	v.last = text
	v.line(text)
}

func (v *progressView) line(text string) {
	elapsed := max(v.now().Sub(v.start), 0) / time.Second
	_, _ = fmt.Fprintf(v.out, "%02d:%02d %s\n", elapsed/60, elapsed%60, text)
}
