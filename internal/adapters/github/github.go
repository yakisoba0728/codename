package github

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/transport/egress/githubread"
)

const PollInterval = time.Minute

var (
	ErrInput    = githubread.ErrInput
	ErrResponse = githubread.ErrResponse
	ErrCommit   = githubread.ErrCommit
)

type scopedCall = githubread.Call
type Repository = githubread.Repository
type PollResult = githubread.PollResult
type PullRequest = githubread.PullRequest

type Client struct {
	send       scopedCall
	reader     *githubread.Reader
	mu         sync.Mutex
	pollTokens map[pollIdentity]*pollToken
}

// New receives the scoped egress call from composition.
func New(send scopedCall) *Client {
	client := &Client{send: send, pollTokens: make(map[pollIdentity]*pollToken)}
	client.reader = githubread.New(client.sendRequest)
	return client
}

// A checkout or branch comparison can span many requests. Do not start
// another call or consume a late response once its parent has stopped.
func (c *Client) sendRequest(ctx context.Context, scope, method, address string, headers map[string][]string, body []byte) (int, map[string][]string, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, nil, err
	}
	if c == nil || c.send == nil {
		return 0, nil, nil, ErrInput
	}
	status, response, data, err := c.send(ctx, scope, method, address, headers, body)
	if err != nil || ctx.Err() != nil {
		clear(data)
		return 0, nil, nil, errors.Join(err, ctx.Err())
	}
	return status, response, data, nil
}

type Source struct {
	InstallationID int64
	RepositoryID   int64
	Branch         string
	PullRequest    int
}

func (source Source) valid() bool {
	return source.InstallationID > 0 && source.RepositoryID > 0 && validate.GitBranch(source.Branch) && source.PullRequest >= 0 && source.PullRequest <= math.MaxInt32
}

func (c *Client) Repository(ctx context.Context, source Source, appJWT secretvalue.Value) (Repository, error) {
	var repository Repository
	err := c.withReadToken(ctx, source, appJWT, func(repo Repository, _ secretvalue.Value, _ time.Time) error {
		repository = repo
		return nil
	})
	return repository, err
}

func (c *Client) Poll(ctx context.Context, source Source, appJWT secretvalue.Value, etag string) (PollResult, error) {
	if c == nil || c.send == nil || source.PullRequest != 0 || !source.valid() || !githubread.ValidETag(etag) {
		return PollResult{}, ErrInput
	}
	if err := ctx.Err(); err != nil {
		return PollResult{}, err
	}
	reader := githubread.New(c.sendPoll)
	key := pollIdentity{source.InstallationID, source.RepositoryID}
	if cached, token := c.pollToken(key); cached != nil {
		result, err := func() (PollResult, error) {
			defer token.Destroy()
			return reader.Poll(ctx, source.Branch, cached.endpoint, token, etag)
		}()
		if !invalidatesPollToken(err) {
			return result, err
		}
		c.evictPollToken(key, cached)
		// A cached token may have been revoked before its advertised
		// expiry. Refresh once, rechecking the same repository and scope.
		if !errors.Is(err, pollStatus(401)) || appJWT == (secretvalue.Value{}) {
			return result, err
		}
	}
	var result PollResult
	err := c.withReadToken(ctx, source, appJWT, func(repo Repository, token secretvalue.Value, expires time.Time) error {
		var err error
		result, err = reader.Poll(ctx, source.Branch, repo.Endpoint(), token, etag)
		if err == nil {
			c.cachePollToken(key, repo.Endpoint(), token, expires)
		}
		return err
	})
	return result, err
}

// Head makes an unconditional lookup of the approved branch for webhook admission.
func (c *Client) Head(ctx context.Context, source Source, appJWT secretvalue.Value) (string, error) {
	result, err := c.Poll(ctx, source, appJWT, "")
	return result.Commit, err
}

// VerifyCommit resolves the branch again before accepting a webhook or poll hint.
func (c *Client) VerifyCommit(ctx context.Context, source Source, appJWT secretvalue.Value, candidate string) error {
	if source.PullRequest != 0 || !githubread.ValidCommit(candidate) {
		return ErrInput
	}
	return c.withSource(ctx, source, appJWT, func(endpoint string, token secretvalue.Value) error {
		return c.reader.VerifyCommit(ctx, source.Branch, endpoint, token, candidate)
	})
}

// PullRequest re-reads a pull request of the approved repository for preview
// admission with a token that can read pull requests only.
func (c *Client) PullRequest(ctx context.Context, source Source, appJWT secretvalue.Value, number int) (PullRequest, error) {
	if number <= 0 || number > math.MaxInt32 {
		return PullRequest{}, ErrInput
	}
	var pull PullRequest
	err := c.withScopedToken(ctx, source, appJWT, "pull_requests", func(repo Repository, token secretvalue.Value, _ time.Time) error {
		var err error
		pull, err = c.reader.PullRequest(ctx, repo.Endpoint(), token, number)
		return err
	})
	return pull, err
}

func (c *Client) withSource(ctx context.Context, source Source, appJWT secretvalue.Value, use func(string, secretvalue.Value) error) error {
	return c.withReadToken(ctx, source, appJWT, func(repo Repository, token secretvalue.Value, _ time.Time) error {
		return use(repo.Endpoint(), token)
	})
}

// BuildSource keeps a PR head distinct from a branch that happens to use the
// same spelling. The base is always taken from the reviewed source connection.
func BuildSource(installation, repository int64, ref, previewBase string) (Source, bool) {
	s := Source{InstallationID: installation, RepositoryID: repository}
	if number, ok := validate.PullHeadNumber(ref); ok {
		s.PullRequest = number
		s.Branch = previewBase
	} else {
		branch, ok := strings.CutPrefix(ref, "refs/heads/")
		if !ok || previewBase != "" {
			return Source{}, false
		}
		s.Branch = branch
	}
	return s, s.valid()
}
