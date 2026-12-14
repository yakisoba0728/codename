package docker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/moby/moby/client"
)

func TestImageInspectFailureDoesNotStartTransfer(t *testing.T) {
	ref := imageReference(testPlacement())
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"unavailable", 503},
		{"incomplete response", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inspect := missingImage(ref)
			inspect.status, inspect.body = tc.status, `{"Id":`
			e := fakeExecutor(t, inspect)
			if id, err := e.resolveImage(t.Context(), ref); id != "" || !errors.Is(err, errcode.WORK002) {
				t.Fatalf("image=%q err=%v", id, err)
			}
		})
	}
}

func TestCanceledPullCannotSucceedOnCleanStreamEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pull := mutate("POST", "/images/create", `{"status":"done"}`)
	pull.check = func(*http.Request) { cancel() }
	e := fakeExecutor(t, pull)
	err := e.pullImage(ctx, imageReference(testPlacement()), client.ImagePullOptions{})
	if !errors.Is(err, errcode.WORK002) || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pull err=%v", err)
	}
}

func TestCanceledArchiveSkipsImageLoadAndReleasesFile(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e := fakeExecutor(t)
	e.stateDir = t.TempDir()
	var file *os.File
	e.registryArchive = func(_ context.Context, dst io.Writer, _ string, _ secretvalue.Value) error {
		file = dst.(*os.File)
		cancel()
		return nil
	}
	credential := secretvalue.New([]byte("fixture-token"))
	defer credential.Destroy()
	err := e.loadRegistryImage(ctx, imageReference(testPlacement()), credential)
	if !errors.Is(err, errcode.WORK002) || !errors.Is(err, context.Canceled) || file == nil {
		t.Fatalf("archive cancellation err=%v", err)
	}
	if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("archive descriptor still open: %v", err)
	}
	if _, err := os.Stat(file.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archive file still present: %v", err)
	}
}

func TestImageLoadProgressSeparatesInterruptionsFromInvalidFrames(t *testing.T) {
	for _, tc := range []struct {
		name string
		body io.Reader
	}{
		{"transport", io.MultiReader(strings.NewReader(`{"status":"loading"}`), iotest.ErrReader(errors.New("connection lost")))},
		{"last frame with error", iotest.DataErrReader(iotest.TimeoutReader(strings.NewReader(`{"status":"loading"}`)))},
		{"interrupted frame", io.MultiReader(strings.NewReader(`{"stream":`), iotest.ErrReader(io.ErrUnexpectedEOF))},
		{"temporary daemon error", strings.NewReader(`{"errorDetail":{"code":503,"message":"unavailable"},"error":"unavailable"}`)},
		{"throttled", strings.NewReader(`{"errorDetail":{"code":429}}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := readImageLoadProgress(tc.body); !errors.Is(err, errcode.WORK002) {
				t.Fatalf("interrupted image load err=%v", err)
			}
		})
	}
}

func TestImageLoadProgressReportsFailure(t *testing.T) {
	for _, test := range []struct {
		name, frames string
		fails        bool
	}{
		{"loaded", "{\"status\":\"Loading\"}\n{\"stream\":\"Loaded image\"}\n", false},
		{"daemon failure", "{\"status\":\"Loading\"}\n{\"errorDetail\":{\"message\":\"loading cancelled\"}}\n", true},
		{"legacy daemon failure", "{\"error\":\"loading cancelled\"}\n", true},
		{"truncated frame", "{\"stream\":", true},
		{"oversized stream", strings.Repeat(" ", 1<<20), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := readImageLoadProgress(strings.NewReader(test.frames))
			if test.fails && !errors.Is(err, errcode.RUN002) || !test.fails && err != nil {
				t.Fatalf("unexpected image load result: %v", err)
			}
		})
	}
}

func TestPrivateRevisionStopsWhenDockerReportsLoadFailure(t *testing.T) {
	in := testPlacement()
	in.Docker.Pull = runtime.DockerImagePull{Version: work.ID{11}, ImageReference: work.Digest{12}, Project: work.ID{13}, Trust: 1, Enrollment: 1}
	ref := imageReference(in)
	load := mutate("POST", "/images/load", "{\"errorDetail\":{\"message\":\"load cancelled\"}}\n")
	executor := fakeExecutor(t, engineVersion(), get("/containers/json", "[]"), get("/containers/json", "[]"),
		get("/networks", "[]"), missingImage(ref), load)
	executor.registryArchive = func(_ context.Context, dst io.Writer, _ string, _ secretvalue.Value) error {
		_, err := io.WriteString(dst, "fixture archive")
		return err
	}
	credential := secretvalue.New([]byte("fixture-token"))
	defer credential.Destroy()
	observed, err := executor.ApplyWithRegistryCredential(t.Context(), envelope(t, in), credential)
	if observed.Outcome != runtime.OutcomeRejected || !errors.Is(err, errcode.RUN002) {
		t.Fatalf("Docker load failure did not reject the revision: %v", err)
	}
}

func TestPrivatePullSeparatesInterruptedAndRejectedArchives(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cause, want error
	}{
		{"deadline", context.DeadlineExceeded, errcode.WORK002},
		{"unavailable", errcode.PROVIDER002, errcode.WORK002},
		{"transport", errors.New("temporary archive failure"), errcode.WORK002},
		{"invalid archive", errcode.New(errcode.REQ006, errors.New("failed digest verification")), errcode.RUN002},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := testPlacement()
			in.Docker.Pull = runtime.DockerImagePull{Version: work.ID{11}, ImageReference: work.Digest{12}, Project: work.ID{13}, Trust: 1, Enrollment: 1}
			e := fakeExecutor(t, engineVersion(), get("/containers/json", "[]"), get("/containers/json", "[]"), get("/networks", "[]"), missingImage(imageReference(in)))
			e.registryArchive = func(_ context.Context, _ io.Writer, _ string, _ secretvalue.Value) error { return tc.cause }
			value := secretvalue.New([]byte("fixture-token"))
			defer value.Destroy()
			got, err := e.ApplyWithRegistryCredential(t.Context(), envelope(t, in), value)
			if !errors.Is(err, tc.want) || (got.Outcome == runtime.OutcomeUnknown) != (errors.Is(tc.want, errcode.WORK002)) ||
				(got.Outcome == runtime.OutcomeRejected) != (errors.Is(tc.want, errcode.RUN002)) {
				t.Fatalf("receipt=%+v err=%v", got, err)
			}
		})
	}
}
