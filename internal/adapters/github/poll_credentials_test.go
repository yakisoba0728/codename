package github

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

func TestPollReusesReadOnlyInstallationAndRepositoryFor304(t *testing.T) {
	const etag = `"fixture"`
	const base = "https://api.github.com"
	var issued, repositories, heads int
	client := New(func(_ context.Context, _, method, target string, headers map[string][]string, _ []byte) (int, map[string][]string, []byte, error) {
		switch {
		case target == base+"/app/installations/2/access_tokens" && method == "POST":
			issued++
			return 201, nil, []byte(`{"token":"fixture","expires_at":"` + time.Now().Add(time.Minute).UTC().Format(time.RFC3339) + `","permissions":{"contents":"read"}}`), nil
		case strings.HasPrefix(target, base+"/installation/repositories?") && method == "GET":
			repositories++
			return 200, nil, []byte(`{"total_count":1,"repositories":[{"id":3,"full_name":"example/repo","default_branch":"main"}]}`), nil
		case target == base+"/repos/example/repo/git/ref/heads/main" && method == "GET":
			heads++
			if condition := headers["If-None-Match"]; len(condition) == 1 && condition[0] == etag {
				return 304, nil, nil, nil
			}
			return 200, map[string][]string{"Etag": {etag}},
				[]byte(`{"ref":"refs/heads/main","object":{"type":"commit","sha":"` + strings.Repeat("a", 40) + `"}}`), nil
		default:
			t.Errorf("unexpected provider call %s %s", method, target)
			return 404, nil, nil, nil
		}
	})
	jwt := secretvalue.New([]byte("fixture.jwt"))
	defer jwt.Destroy()
	source := Source{InstallationID: 2, RepositoryID: 3, Branch: "main"}
	first, err := client.Poll(t.Context(), source, jwt, "")
	if err != nil || first.ETag != etag {
		t.Fatalf("initial poll: %+v, %v", first, err)
	}
	next, err := client.Poll(t.Context(), source, jwt, first.ETag)
	if err != nil || !next.NotModified || next.ETag != etag || issued != 1 || repositories != 1 || heads != 2 {
		t.Fatalf("conditional poll: %+v, %v, token=%d repositories=%d head=%d", next, err, issued, repositories, heads)
	}
}

func TestPollChecksProviderETagBeforeEchoingCondition(t *testing.T) {
	const tag = `W/"fixture"`
	const other = `"other"`
	sha := strings.Repeat("a", 40)
	for _, tc := range []struct {
		name    string
		status  int
		headers map[string][]string
		want    PollResult
		err     error
	}{
		{"omitted", 304, nil, PollResult{ETag: tag, NotModified: true}, nil},
		{"matching", 304, map[string][]string{"ETag": {tag}}, PollResult{ETag: tag, NotModified: true}, nil},
		{"conflicting", 304, map[string][]string{"Etag": {other}}, PollResult{}, ErrResponse},
		{"multiple", 304, map[string][]string{"etag": {tag, other}}, PollResult{}, ErrResponse},
		{"duplicate names", 304, map[string][]string{"ETag": {tag}, "Etag": {tag}}, PollResult{}, ErrResponse},
		{"empty", 304, map[string][]string{"Etag": {""}}, PollResult{}, ErrResponse},
		{"new", 200, map[string][]string{"etag": {other}}, PollResult{Commit: sha, ETag: other}, nil},
		{"invalid", 200, map[string][]string{"ETag": {"invalid"}}, PollResult{}, ErrResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := New(func(_ context.Context, _, method, _ string, headers map[string][]string, _ []byte) (int, map[string][]string, []byte, error) {
				if method != "GET" || len(headers["If-None-Match"]) != 1 || headers["If-None-Match"][0] != tag {
					t.Fatal("expected a conditional head lookup")
				}
				var data []byte
				if tc.status == 200 {
					data = []byte(`{"ref":"refs/heads/main","object":{"type":"commit","sha":"` + sha + `"}}`)
				}
				return tc.status, tc.headers, data, nil
			})
			source := cacheFixturePollToken(t, client)
			got, err := client.Poll(t.Context(), source, secretvalue.Value{}, tag)
			if !errors.Is(err, tc.err) || got != tc.want {
				t.Fatalf("poll=%+v error=%v", got, err)
			}
		})
	}
}

func cacheFixturePollToken(t *testing.T, client *Client) Source {
	t.Helper()
	token := secretvalue.New([]byte("fixture"))
	defer token.Destroy()
	key := pollIdentity{2, 3}
	client.cachePollToken(key, "https://api.github.com/repos/example/repo", token, time.Now().Add(time.Minute))
	t.Cleanup(client.pollTokens[key].token.Destroy)
	return Source{InstallationID: 2, RepositoryID: 3, Branch: "main"}
}

func TestCanceledPollDoesNotEvictCachedCredential(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	client := New(func(_ context.Context, _, method, _ string, _ map[string][]string, _ []byte) (int, map[string][]string, []byte, error) {
		if method != "GET" {
			t.Fatal("reissued a cached credential")
		}
		calls++
		cancel()
		return 304, nil, nil, nil
	})
	source := cacheFixturePollToken(t, client)
	for range 2 {
		result, err := client.Poll(ctx, source, secretvalue.Value{}, `"tag"`)
		if !errors.Is(err, context.Canceled) || result != (PollResult{}) {
			t.Fatalf("canceled poll=%+v error=%v", result, err)
		}
	}
	result, err := client.Poll(t.Context(), source, secretvalue.Value{}, `"tag"`)
	if err != nil || !result.NotModified || calls != 2 {
		t.Fatalf("next poll=%+v calls=%d error=%v", result, calls, err)
	}
}

func TestPollCanceledDuringIssuanceSkipsRepositoryAndHead(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	issued := []byte(`{"token":"fixture","expires_at":"` + time.Now().Add(time.Minute).UTC().Format(time.RFC3339) + `","permissions":{"contents":"read"}}`)
	var calls int
	client := New(func(_ context.Context, _, method, _ string, _ map[string][]string, _ []byte) (int, map[string][]string, []byte, error) {
		calls++
		if method != "POST" {
			t.Fatal("started a provider read after cancellation")
		}
		cancel()
		return 201, nil, issued, nil
	})
	jwt := secretvalue.New([]byte("fixture.jwt"))
	defer jwt.Destroy()
	source := Source{InstallationID: 2, RepositoryID: 3, Branch: "main"}
	result, err := client.Poll(ctx, source, jwt, "")
	if !errors.Is(err, context.Canceled) || result != (PollResult{}) || calls != 1 || len(client.pollTokens) != 0 {
		t.Fatalf("poll=%+v calls=%d error=%v", result, calls, err)
	}
}

func TestLateFailureCannotEvictReplacementWithSameExpiry(t *testing.T) {
	client := New(nil)
	key := pollIdentity{2, 3}
	expires := time.Now().Add(time.Minute)
	token := secretvalue.New([]byte("fixture"))
	defer token.Destroy()
	client.cachePollToken(key, "first", token, expires)
	used, copyToken := client.pollToken(key)
	defer copyToken.Destroy()
	client.cachePollToken(key, "second", token, expires)
	client.evictPollToken(key, used)
	current, nextToken := client.pollToken(key)
	defer nextToken.Destroy()
	if current == nil || current.endpoint != "second" {
		t.Fatal("late failure evicted a newer cache entry")
	}
	client.evictPollToken(key, current)
}

func TestPollRenewsRejectedCachedTokenOnceAndRechecksRepository(t *testing.T) {
	const base = "https://api.github.com"
	const ref = base + "/repos/example/repo/git/ref/heads/main"
	const etag = `"accepted"`
	for _, retryStatus := range []int{304, 401} {
		sequence := []struct {
			method, address, token string
			status                 int
			body                   string
		}{
			{"GET", ref, "fixture", 401, ""},
			{"POST", base + "/app/installations/2/access_tokens", "app.jwt", 201,
				`{"token":"replacement","expires_at":"` + time.Now().Add(time.Minute).UTC().Format(time.RFC3339) + `","permissions":{"contents":"read"}}`},
			{"GET", base + "/installation/repositories?per_page=2", "replacement", 200,
				`{"total_count":1,"repositories":[{"id":3,"full_name":"example/repo","default_branch":"main"}]}`},
			{"GET", ref, "replacement", retryStatus, ""},
		}
		calls := 0
		client := New(func(_ context.Context, _, method, target string, headers map[string][]string, _ []byte) (int, map[string][]string, []byte, error) {
			if calls >= len(sequence) {
				t.Fatal("refreshed a second time")
			}
			want := sequence[calls]
			calls++
			if method != want.method || target != want.address || !slices.Equal(headers["Authorization"], []string{"Bearer " + want.token}) ||
				(target == ref && !slices.Equal(headers["If-None-Match"], []string{etag})) {
				t.Fatalf("unexpected call %d: %s %s", calls, method, target)
			}
			return want.status, nil, []byte(want.body), nil
		})
		source := cacheFixturePollToken(t, client)
		jwt := secretvalue.New([]byte("app.jwt"))
		result, err := client.Poll(t.Context(), source, jwt, etag)
		jwt.Destroy()
		if calls != 4 || (retryStatus == 401 && !errors.Is(err, ErrResponse)) ||
			(retryStatus == 304 && (err != nil || !result.NotModified || result.ETag != etag)) {
			t.Fatalf("retry=%d calls=%d result=%+v error=%v", retryStatus, calls, result, err)
		}
		for _, entry := range client.pollTokens {
			entry.token.Destroy()
		}
	}
}

func TestPollTemporaryFailureKeepsVerifiedToken(t *testing.T) {
	statuses := []int{429, 503, 304}
	client := New(func(_ context.Context, _, method, _ string, _ map[string][]string, _ []byte) (int, map[string][]string, []byte, error) {
		if method != "GET" {
			t.Fatal("issued another token during a transient outage")
		}
		status := statuses[0]
		statuses = statuses[1:]
		return status, nil, nil, nil
	})
	source := cacheFixturePollToken(t, client)
	for range 2 {
		if _, err := client.Poll(t.Context(), source, secretvalue.Value{}, `"accepted"`); !errors.Is(err, ErrResponse) {
			t.Fatalf("temporary failure = %v", err)
		}
	}
	if result, err := client.Poll(t.Context(), source, secretvalue.Value{}, `"accepted"`); err != nil || !result.NotModified {
		t.Fatalf("recovery poll=%+v error=%v", result, err)
	}
}
