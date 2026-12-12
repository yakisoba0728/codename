package docker

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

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
