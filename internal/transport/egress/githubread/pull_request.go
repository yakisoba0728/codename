package githubread

import (
	"context"
	"math"
	"strconv"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/validate"
)

// PullRequest is the provider's current state of one pull request.
// HeadRepositoryID is zero when the head repository no longer exists.
type PullRequest struct {
	Number           int
	Open             bool
	BaseRepositoryID int64
	HeadRepositoryID int64
	BaseBranch       string
	Head             string
}

// PullRequest re-reads a pull request so preview admission never trusts the
// webhook payload's head (SEC-REQ-015).
func (c *Reader) PullRequest(ctx context.Context, endpoint string, token secretvalue.Value, number int) (PullRequest, error) {
	if number <= 0 || number > math.MaxInt32 {
		return PullRequest{}, ErrInput
	}
	address := endpoint + "/pulls/" + strconv.Itoa(number)
	response, err := c.request(ctx, address, address, "GET", token, "", nil)
	if err != nil {
		return PullRequest{}, err
	}
	var result struct {
		Number int
		State  string
		Head   struct {
			SHA  string
			Repo *struct{ ID int64 }
		}
		Base struct {
			Ref  string
			Repo struct{ ID int64 }
		}
	}
	if err := Decode(response, 200, &result); err != nil {
		return PullRequest{}, err
	}
	if result.Number != number || result.State != "open" && result.State != "closed" || !ValidCommit(result.Head.SHA) ||
		result.Base.Repo.ID <= 0 || !validate.GitBranch(result.Base.Ref) || result.Head.Repo != nil && result.Head.Repo.ID <= 0 {
		return PullRequest{}, ErrResponse
	}
	pull := PullRequest{Number: number, Open: result.State == "open", BaseRepositoryID: result.Base.Repo.ID,
		BaseBranch: result.Base.Ref, Head: result.Head.SHA}
	if result.Head.Repo != nil {
		pull.HeadRepositoryID = result.Head.Repo.ID
	}
	return pull, nil
}

// VerifyPullHead requires the exact open PR head in the approved repository.
// The issuer additionally checks the approved base branch. The node repeats
// the repository and commit checks just before downloading the tree.
func (c *Reader) VerifyPullHead(ctx context.Context, endpoint string, token secretvalue.Value, repository int64, number int, base, commit string) error {
	if c == nil || c.send == nil || repository <= 0 || !ValidCommit(commit) || !ValidBuildToken(token) || (base != "" && !validate.GitBranch(base)) {
		return ErrInput
	}
	current, err := c.PullRequest(ctx, endpoint, token, number)
	if err != nil {
		return err
	}
	if !current.Open || current.BaseRepositoryID != repository || current.HeadRepositoryID != repository ||
		current.Head != commit || (base != "" && current.BaseBranch != base) {
		return ErrCommit
	}
	return nil
}
