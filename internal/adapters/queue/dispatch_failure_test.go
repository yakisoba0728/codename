package queue

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

func TestUnclassifiedDispatchFailureLogsOnlyItsLabel(t *testing.T) {
	args := stepDelivery{OrgID: ports.ID{1}, OutboxID: ports.ID{2}, OperationID: ports.ID{3}, Step: 4, Generation: 5}
	job := &river.Job[stepDelivery]{Args: args, JobRow: &rivertype.JobRow{Queue: buildQueue, Attempt: 2}}
	private := errors.New("private connection details")
	for _, tc := range []struct {
		input    error
		classify func(error) string
		want     string
	}{
		{private, func(error) string { return "store" }, "store"},
		{private, func(err error) string { return err.Error() }, "other"},
		{private, nil, "other"},
		{context.DeadlineExceeded, nil, "deadline"},
		{context.Canceled, nil, "canceled"},
		{fixtureExecutorUnavailable{}, func(error) string { return "store" }, "store"},
	} {
		var out bytes.Buffer
		w := stepWorker{
			handle: func(context.Context, ports.DispatchNotice) error { return tc.input },
			recordExecutorWait: func(context.Context, ports.DispatchNotice) (time.Duration, error) {
				return 0, private
			},
			classify: tc.classify, logger: slog.New(slog.NewTextHandler(&out, nil)),
		}
		err := w.Work(t.Context(), job)
		if !errors.Is(err, errcode.PLATFORM001) || errors.Is(err, private) || err.Error() != errcode.PLATFORM001.Error() {
			t.Fatalf("unexpected River error: %v", err)
		}
		line := out.String()
		if strings.Count(line, "\n") != 1 || strings.Contains(line, private.Error()) {
			t.Fatalf("expected one sanitized warning, got %q", line)
		}
		for _, field := range []string{"level=WARN", "operation=" + args.OperationID.String(), "step=4", "attempt=2", "dispatch_failure=" + tc.want} {
			if !strings.Contains(line, field) {
				t.Errorf("missing %q in %q", field, line)
			}
		}
	}
}

func TestSettledDispatchDoesNotLogAnUnclassifiedFailure(t *testing.T) {
	var out bytes.Buffer
	job := &river.Job[stepDelivery]{JobRow: &rivertype.JobRow{Queue: river.QueueDefault}}
	for _, input := range []error{nil, deliveryDone{}, errcode.WORK002, errcode.WORK003, delayDelivery{}, errcode.RUN002} {
		w := stepWorker{
			handle: func(context.Context, ports.DispatchNotice) error { return input },
			logger: slog.New(slog.NewTextHandler(&out, nil)),
		}
		err := w.Work(t.Context(), job)
		if errors.Is(input, errcode.WORK003) && (!errors.Is(err, &river.JobCancelError{}) || !errors.Is(err, errcode.WORK003)) {
			t.Fatalf("stopped operation did not cancel delivery: %v", err)
		}
		if out.Len() != 0 {
			t.Fatalf("unexpected dispatch warning for %v: %s", input, out.String())
		}
	}
}
