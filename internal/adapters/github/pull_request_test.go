package github

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

func TestPullRequestUsesAPullRequestReadToken(t *testing.T) {
	const base = "https://api.github.com"
	head := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name    string
		granted string
		want    PullRequest
		err     error
	}{
		{"pull request read", `{"pull_requests":"read","metadata":"read"}`,
			PullRequest{Number: 7, Open: true, BaseRepositoryID: 3, HeadRepositoryID: 3, BaseBranch: "main", Head: head}, nil},
		{"broader grant", `{"pull_requests":"read","contents":"read"}`, PullRequest{}, ErrResponse},
		{"write grant", `{"pull_requests":"write"}`, PullRequest{}, ErrResponse},
		{"contents only", `{"contents":"read"}`, PullRequest{}, ErrResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pulls int
			client := New(func(_ context.Context, _, method, target string, _ map[string][]string, body []byte) (int, map[string][]string, []byte, error) {
				switch {
				case target == base+"/app/installations/2/access_tokens" && method == "POST":
					var request tokenRequest
					if err := json.Unmarshal(body, &request); err != nil || len(request.Permissions) != 1 || request.Permissions["pull_requests"] != "read" ||
						len(request.RepositoryIDs) != 1 || request.RepositoryIDs[0] != 3 {
						t.Errorf("token request %s", body)
					}
					return 201, nil, []byte(`{"token":"fixture","expires_at":"` + time.Now().Add(time.Minute).UTC().Format(time.RFC3339) +
						`","permissions":` + tc.granted + `}`), nil
				case strings.HasPrefix(target, base+"/installation/repositories?") && method == "GET":
					return 200, nil, []byte(`{"total_count":1,"repositories":[{"id":3,"full_name":"example/repo","default_branch":"main"}]}`), nil
				case target == base+"/repos/example/repo/pulls/7" && method == "GET":
					pulls++
					return 200, nil, []byte(`{"number":7,"state":"open","head":{"sha":"` + head + `","repo":{"id":3}},"base":{"ref":"main","repo":{"id":3}}}`), nil
				default:
					t.Errorf("unexpected provider call %s %s", method, target)
					return 404, nil, nil, nil
				}
			})
			jwt := secretvalue.New([]byte("fixture.jwt"))
			defer jwt.Destroy()
			pull, err := client.PullRequest(t.Context(), Source{InstallationID: 2, RepositoryID: 3, Branch: "main"}, jwt, 7)
			if !errors.Is(err, tc.err) || pull != tc.want || (tc.err == nil) != (pulls == 1) {
				t.Fatalf("PullRequest() = %+v, %v after %d reads; want %+v, %v", pull, err, pulls, tc.want, tc.err)
			}
		})
	}
}

func TestBuildSourceSeparatesPullRequests(t *testing.T) {
	source, ok := BuildSource(2, 3, "refs/pull/42/head", "main")
	if !ok || source.PullRequest != 42 || source.Branch != "main" {
		t.Fatal("missing PR binding")
	}
	if _, ok := BuildSource(2, 3, "refs/pull/42/head", ""); ok {
		t.Fatal("accepted missing base")
	}
	if _, ok := BuildSource(2, 3, "refs/heads/main", "main"); ok {
		t.Fatal("accepted preview on a branch")
	}
	if branch, ok := BuildSource(2, 3, "refs/heads/refs/pull/42/head", ""); !ok || branch.PullRequest != 0 || branch.Branch != "refs/pull/42/head" {
		t.Fatal("branch reinterpreted as a PR")
	}
	required := map[string]string{"contents": "read", "pull_requests": "read"}
	if !readPermissions(required, required) || readPermissions(map[string]string{"contents": "read"}, required) ||
		readPermissions(map[string]string{"pull_requests": "read", "contents": "write"}, required) || readPermissions(map[string]string{"pull_requests": "read", "contents": "read", "issues": "read"}, required) {
		t.Fatal("wrong PR build scope")
	}
}
