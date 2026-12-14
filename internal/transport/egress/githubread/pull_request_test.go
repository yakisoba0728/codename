package githubread

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
)

func TestPullRequestReadsTheProviderState(t *testing.T) {
	token := secretvalue.New([]byte("fixture-token"))
	t.Cleanup(token.Destroy)
	const (
		endpoint = APIOrigin + "/repos/owner/team"
		head     = "1234567812345678123456781234567812345678"
		body     = `{"number":7,"state":"open","head":{"sha":"` + head + `","repo":{"id":23}},"base":{"ref":"main","repo":{"id":23}}}`
	)
	open := PullRequest{Number: 7, Open: true, BaseRepositoryID: 23, HeadRepositoryID: 23, BaseBranch: "main", Head: head}
	for _, check := range []struct {
		name   string
		status int
		body   string
		want   PullRequest
		err    error
	}{
		{"open", http.StatusOK, body, open, nil},
		{"closed", http.StatusOK, strings.Replace(body, `"open"`, `"closed"`, 1), PullRequest{Number: 7, BaseRepositoryID: 23, HeadRepositoryID: 23, BaseBranch: "main", Head: head}, nil},
		{"fork", http.StatusOK, strings.Replace(body, `"repo":{"id":23}},"base"`, `"repo":{"id":99}},"base"`, 1), PullRequest{Number: 7, Open: true, BaseRepositoryID: 23, HeadRepositoryID: 99, BaseBranch: "main", Head: head}, nil},
		{"deleted head repository", http.StatusOK, strings.Replace(body, `"repo":{"id":23}},"base"`, `"repo":null},"base"`, 1), PullRequest{Number: 7, Open: true, BaseRepositoryID: 23, BaseBranch: "main", Head: head}, nil},
		{"other number", http.StatusOK, strings.Replace(body, `"number":7`, `"number":8`, 1), PullRequest{}, ErrResponse},
		{"unknown state", http.StatusOK, strings.Replace(body, `"open"`, `"merged"`, 1), PullRequest{}, ErrResponse},
		{"short head", http.StatusOK, strings.Replace(body, head, head[:39], 1), PullRequest{}, ErrResponse},
		{"no base repository", http.StatusOK, strings.Replace(body, `"base":{"ref":"main","repo":{"id":23}}`, `"base":{"ref":"main","repo":{"id":0}}`, 1), PullRequest{}, ErrResponse},
		{"invalid base branch", http.StatusOK, strings.Replace(body, `"ref":"main"`, `"ref":"../main"`, 1), PullRequest{}, ErrResponse},
		{"invalid head repository", http.StatusOK, strings.Replace(body, `"repo":{"id":23}},"base"`, `"repo":{"id":-1}},"base"`, 1), PullRequest{}, ErrResponse},
		{"not found", http.StatusNotFound, `{}`, PullRequest{}, ErrResponse},
		{"malformed", http.StatusOK, `{"number":`, PullRequest{}, ErrResponse},
	} {
		t.Run(check.name, func(t *testing.T) {
			reader := New(func(_ context.Context, scope, method, address string, header map[string][]string, _ []byte) (int, map[string][]string, []byte, error) {
				if method != http.MethodGet || scope != endpoint+"/pulls/7" || address != scope || len(header["Authorization"]) != 1 {
					t.Errorf("pull request request method=%q scope=%q address=%q", method, scope, address)
				}
				return check.status, nil, []byte(check.body), nil
			})
			pull, err := reader.PullRequest(t.Context(), endpoint, token, 7)
			if !errors.Is(err, check.err) || pull != check.want {
				t.Fatalf("PullRequest() = %+v, %v; want %+v, %v", pull, err, check.want, check.err)
			}
		})
	}
}

func TestPullRequestRejectsInvalidNumbers(t *testing.T) {
	token := secretvalue.New([]byte("fixture-token"))
	t.Cleanup(token.Destroy)
	reader := New(func(context.Context, string, string, string, map[string][]string, []byte) (int, map[string][]string, []byte, error) {
		t.Error("an invalid pull request number reached the provider")
		return 0, nil, nil, nil
	})
	for _, number := range []int{0, -1, 1 << 31} {
		if _, err := reader.PullRequest(t.Context(), APIOrigin+"/repos/owner/team", token, number); !errors.Is(err, ErrInput) {
			t.Fatalf("PullRequest(%d) error = %v", number, err)
		}
	}
}
