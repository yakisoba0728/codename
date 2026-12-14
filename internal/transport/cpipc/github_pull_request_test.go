//go:build linux

package cpipc

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/lifecycle"
	"github.com/codename-dev/codename/internal/ports"
)

func gitHubHandlersFixture() GitHubLookupHandlers {
	return GitHubLookupHandlers{
		Begin: func(context.Context, ports.GitHubLookupKey) (ports.GitHubLookupFence, error) {
			return ports.GitHubLookupFence{Number: 1}, nil
		},
		Complete: func(context.Context, ports.GitHubHeadObservation) (ports.GitHubLookupResult, error) {
			return ports.GitHubLookupResult{Accepted: true}, nil
		},
	}
}

func TestGitHubPullRequestProceduresAreOptional(t *testing.T) {
	full := gitHubHandlersFixture()
	full.BeginPullRequest = func(context.Context, ports.PullRequestLookupKey) (ports.GitHubLookupFence, error) {
		return ports.GitHubLookupFence{}, nil
	}
	full.RecordPullRequest = func(context.Context, ports.PullRequestObservation) (ports.GitHubLookupResult, error) {
		return ports.GitHubLookupResult{}, nil
	}
	half := gitHubHandlersFixture()
	half.BeginPullRequest = full.BeginPullRequest
	for name, tc := range map[string]struct {
		intake GitHubLookupHandlers
		want   []string
	}{
		"push only":    {gitHubHandlersFixture(), []string{gitHubBegin, gitHubHead}},
		"begin only":   {half, []string{gitHubBegin, gitHubHead}},
		"both present": {full, []string{gitHubBegin, gitHubHead, gitHubPullRequestBegin, gitHubPullRequestRecord}},
	} {
		t.Run(name, func(t *testing.T) {
			handlers, err := tc.intake.handlers()
			if err != nil || len(handlers) != len(tc.want) {
				t.Fatalf("procedure table = %d entries, %v; want %v", len(handlers), err, tc.want)
			}
			for _, path := range tc.want {
				if handlers[path] == nil {
					t.Fatalf("procedure %s is not registered", path)
				}
			}
		})
	}
}

func TestGitHubPullRequestProceduresRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	path := filepath.Join(t.TempDir(), "github.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	endpoint := Endpoint{Path: path, PeerUID: uint32(os.Geteuid())}
	key := ports.PullRequestLookupKey{Organization: ports.ID{1}, Source: ports.SourceConnectionRef{2}, Number: 7}
	observation := ports.PullRequestObservation{
		Organization: ports.ID{1}, Source: ports.SourceConnectionRef{2}, Fence: 3, Number: 7, Open: true,
		BaseRepositoryID: 9, HeadRepositoryID: 9, BaseBranch: "main", Head: "a1b2", At: time.Unix(100, 0).UTC(),
	}
	intake := gitHubHandlersFixture()
	intake.BeginPullRequest = func(_ context.Context, got ports.PullRequestLookupKey) (ports.GitHubLookupFence, error) {
		if got != key {
			t.Errorf("begin key = %+v", got)
		}
		return ports.GitHubLookupFence{Number: 3}, nil
	}
	intake.RecordPullRequest = func(_ context.Context, got ports.PullRequestObservation) (ports.GitHubLookupResult, error) {
		if !got.At.Equal(observation.At) || got.Fence != 3 || got.Head != observation.Head || got.BaseBranch != "main" || !got.Open {
			t.Errorf("record observation = %+v", got)
		}
		return ports.GitHubLookupResult{Accepted: true, Admitted: true}, nil
	}
	handlers, err := intake.handlers()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	server := lifecycle.Start(func() error {
		return serveConnections(ctx, listener, endpoint.PeerUID, handlers, maxBody, false)
	})
	defer func() {
		cancel()
		if err := server.Wait(); err != nil {
			t.Error(err)
		}
	}()
	client := &GitHubIntakeClient{endpoint}
	if fence, err := client.BeginPullRequest(ctx, key); err != nil || fence.Number != 3 {
		t.Fatalf("begin = %+v, %v", fence, err)
	}
	if result, err := client.RecordPullRequest(ctx, observation); err != nil || !result.Accepted || !result.Admitted {
		t.Fatalf("record = %+v, %v", result, err)
	}
	if fence, err := client.Begin(ctx, ports.GitHubLookupKey{}); err != nil || fence.Number != 1 {
		t.Fatalf("push begin changed: %+v, %v", fence, err)
	}
}
