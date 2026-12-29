package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/transport/egress/githubread"
)

type tokenRequest struct {
	RepositoryIDs []int64           `json:"repository_ids"`
	Permissions   map[string]string `json:"permissions"`
}

type tokenResponse struct {
	Token        string            `json:"token"`
	ExpiresAt    time.Time         `json:"expires_at"`
	Permissions  map[string]string `json:"permissions"`
	Repositories []struct{ ID int64 }
}

// WithReadToken exposes installation material only after checking the approved
// repository identity with the scoped token. The token is destroyed on return.
func (c *Client) WithReadToken(ctx context.Context, source Source, appJWT secretvalue.Value, use func(secretvalue.Value, time.Time) error) error {
	if use == nil || source.PullRequest != 0 {
		return ErrInput
	}
	return c.withReadToken(ctx, source, appJWT, func(_ Repository, value secretvalue.Value, expires time.Time) error {
		return use(value, expires)
	})
}

func (c *Client) withReadToken(ctx context.Context, source Source, appJWT secretvalue.Value, use func(Repository, secretvalue.Value, time.Time) error) error {
	return c.withScopedToken(ctx, source, appJWT, "contents", use)
}

// Only PR builds require both the source tree and the current PR head.
// Webhook intake and ordinary branch builds retain their separate grants.
func (c *Client) withScopedToken(ctx context.Context, source Source, appJWT secretvalue.Value, scope string,
	use func(Repository, secretvalue.Value, time.Time) error) error {
	if c == nil || c.send == nil || !source.valid() || use == nil {
		return ErrInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	address := fmt.Sprintf("%s/app/installations/%d/access_tokens", githubread.APIOrigin, source.InstallationID)
	permissions := map[string]string{scope: "read"}
	if source.PullRequest > 0 && scope == "contents" {
		permissions["pull_requests"] = "read"
	}
	body, err := json.Marshal(tokenRequest{
		RepositoryIDs: []int64{source.RepositoryID},
		Permissions:   permissions,
	})
	if err != nil {
		return err
	}
	response, err := githubread.Request(ctx, c.sendRequest, address, address, "POST", appJWT, "", body)
	if err != nil {
		return err
	}
	var issued tokenResponse
	if err := githubread.Decode(response, 201, &issued); err != nil {
		return err
	}
	now := time.Now()
	if !githubread.ValidToken(issued.Token) || !issued.ExpiresAt.After(now) ||
		issued.ExpiresAt.After(now.Add(time.Hour+time.Minute)) || !readPermissions(issued.Permissions, permissions) ||
		(issued.Repositories != nil && (len(issued.Repositories) != 1 || issued.Repositories[0].ID != source.RepositoryID)) {
		return ErrResponse
	}
	plaintext := []byte(issued.Token)
	token := secretvalue.New(plaintext)
	clear(plaintext)
	defer token.Destroy()
	if err := ctx.Err(); err != nil {
		return err
	}
	repo, err := c.reader.Repository(ctx, source.RepositoryID, token)
	if err != nil || ctx.Err() != nil {
		return errors.Join(err, ctx.Err())
	}
	return use(repo, token, issued.ExpiresAt)
}

func readPermissions(issued, required map[string]string) bool {
	for name, permission := range issued {
		if permission != "read" || (name != "metadata" && required[name] != "read") {
			return false
		}
	}
	for name := range required {
		if issued[name] != "read" {
			return false
		}
	}
	return true
}

// WithBuildReadToken checks the application's repository claim before exposing material for delivery.
func (c *Client) WithBuildReadToken(ctx context.Context, source Source, claim, commit string, appJWT secretvalue.Value,
	use func(secretvalue.Value) error) error {
	if c == nil || c.send == nil || !githubread.ValidCommit(commit) || use == nil {
		return ErrInput
	}
	return c.withReadToken(ctx, source, appJWT, func(repo Repository, token secretvalue.Value, _ time.Time) error {
		if err := c.checkBuildRepository(ctx, source, claim, commit, repo, token); err != nil {
			return err
		}
		return use(token)
	})
}

var ErrRepositoryClaim = errors.New("GitHub repository differs from the approved source claim")

func (c *Client) CheckBuildReadToken(ctx context.Context, source Source, claim, commit string, token secretvalue.Value) error {
	if c == nil || c.send == nil || !source.valid() || !githubread.ValidCommit(commit) {
		return ErrInput
	}
	repo, err := c.reader.Repository(ctx, source.RepositoryID, token)
	if err != nil {
		return err
	}
	return c.checkBuildRepository(ctx, source, claim, commit, repo, token)
}

func (c *Client) checkBuildRepository(ctx context.Context, source Source, claim, commit string,
	repo Repository, token secretvalue.Value) error {
	if "https://github.com/"+repo.FullName != claim || !githubread.ValidBuildToken(token) {
		return errcode.New(errcode.RUN002, ErrRepositoryClaim)
	}
	if source.PullRequest != 0 {
		return c.reader.VerifyPullHead(ctx, repo.Endpoint(), token, source.RepositoryID, source.PullRequest, source.Branch, commit)
	}
	return c.reader.VerifyCommit(ctx, source.Branch, repo.Endpoint(), token, commit)
}
