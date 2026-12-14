package bootstrap

import (
	"context"
	"strings"

	"github.com/codename-dev/codename/internal/adapters/github"
	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/queue"
	"github.com/codename-dev/codename/internal/cp/worker/supply"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/transport/cpipc"
)

type GitHubPolling struct {
	Client   *github.Client
	Branches supply.BranchList
	AppJWT   func(context.Context, supply.GitHubBranch) (secretvalue.Value, error)
}

func configureGitHubSupply(config *queue.RiverConfig, store *postgres.Store, endpoint cpipc.Endpoint,
	webhooks *supply.Webhooks, polling *GitHubPolling) error {
	if webhooks == nil && polling == nil {
		return nil
	}
	intake, err := cpipc.NewGitHubIntakeClient(endpoint)
	if err != nil {
		return err
	}
	if webhooks != nil {
		hooks := *webhooks
		hooks.Lookup.Intake = intake
		if hooks.Lookup.Poll == nil && polling != nil {
			hooks.Lookup.Poll = polling.poll
		}
		if hooks.Lookup.Poll == nil {
			return errcode.REQ006
		}
		if polling != nil && hooks.PullRequests == nil {
			hooks.PullRequests = supply.PullRequestLookup{Intake: intake, Read: polling.readPullRequest}.Observe
		}
		config.RetainWebhooks = store.RetainGitHubDeliveries
		config.ProcessWebhooks = func(ctx context.Context) error {
			return store.ProcessGitHubBatches(ctx, postgres.VerifyGitHubDelivery(hooks.Verify))
		}
	}
	if polling == nil {
		return nil
	}
	if polling.Client == nil || polling.AppJWT == nil {
		return errcode.REQ006
	}
	config.PollGitHub, err = supply.NewGitHubPolls(polling.Branches, supply.GitHubLookup{Poll: polling.poll, Intake: intake})
	return err
}

func (config GitHubPolling) poll(ctx context.Context, branch supply.GitHubBranch, etag string) (supply.PolledHead, error) {
	var polled supply.PolledHead
	err := config.withSource(ctx, branch, func(source github.Source, jwt secretvalue.Value) error {
		head, err := config.Client.Poll(ctx, source, jwt, etag)
		polled = supply.PolledHead{Commit: head.Commit, ETag: head.ETag, NotModified: head.NotModified}
		return err
	})
	return polled, err
}

func (config GitHubPolling) readPullRequest(ctx context.Context, branch supply.GitHubBranch, number int) (supply.PullRequest, error) {
	var read supply.PullRequest
	err := config.withSource(ctx, branch, func(source github.Source, jwt secretvalue.Value) error {
		pull, err := config.Client.PullRequest(ctx, source, jwt, number)
		read = supply.PullRequest{
			Open: pull.Open, BaseRepositoryID: pull.BaseRepositoryID, HeadRepositoryID: pull.HeadRepositoryID,
			BaseBranch: pull.BaseBranch, Head: pull.Head,
		}
		return err
	})
	return read, err
}

// withSource lends the approved branch's source and a short-lived app JWT,
// destroyed once the call returns.
func (config GitHubPolling) withSource(ctx context.Context, branch supply.GitHubBranch,
	use func(github.Source, secretvalue.Value) error) error {
	name, ok := strings.CutPrefix(string(branch.Hook.Ref), "refs/heads/")
	if !ok {
		return errcode.REQ006
	}
	jwt, err := config.AppJWT(ctx, branch)
	if err != nil {
		return err
	}
	defer jwt.Destroy()
	return use(github.Source{
		InstallationID: branch.Hook.InstallationID, RepositoryID: branch.Hook.RepositoryID, Branch: name,
	}, jwt)
}
