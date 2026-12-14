// Package supply coordinates the worker's trusted source intake.
package supply

import (
	"context"
	"errors"
	"strings"

	domain "github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports"
)

type Webhooks struct {
	Secret func(context.Context, ports.ID, ports.ID) (secretvalue.Value, error)
	Lookup GitHubLookup
	// PullRequests receives each fresh, verified, same-repository pull request signal.
	// It is optional: without it a verified signal has no consumer.
	PullRequests func(context.Context, ports.ID, domain.GitHubHook, domain.PullRequestSignal) error
}

// VerifyIngress checks the signed bytes before the API persists them.
func (w Webhooks) VerifyIngress(ctx context.Context, request ports.GitHubVerification) (bool, error) {
	defer clear(request.Delivery.Body)
	if w.Secret == nil || request.Organization == (ports.ID{}) || request.Secret == (ports.ID{}) {
		return false, errcode.REQ006
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	key, err := w.Secret(ctx, request.Organization, request.Secret)
	if err != nil {
		return false, err
	}
	defer key.Destroy()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	valid := domain.VerifyGitHubSignature(domain.WebhookReceipt{
		ID: request.Delivery.DeliveryID.String(), Event: request.Delivery.Event,
		Signature: request.Delivery.Signature, Body: request.Delivery.Body,
	}, key)
	err = ctx.Err()
	return valid && err == nil, err
}

func (w Webhooks) Verify(ctx context.Context, item ports.QueuedGitHubDelivery, duplicate func(context.Context) (bool, error)) (bool, error) {
	if w.Secret == nil || duplicate == nil {
		return false, errcode.REQ006
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	key, err := w.Secret(ctx, item.Organization, item.Secret)
	if err != nil {
		return false, err
	}
	defer key.Destroy()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	receipt := domain.WebhookReceipt{ID: item.Delivery.DeliveryID.String(), Event: item.Delivery.Event,
		Signature: item.Delivery.Signature, Body: item.Delivery.Body, ReceivedAt: item.ReceivedAt}
	if receipt.Event == "ping" {
		if !domain.VerifyGitHubPing(receipt, key) {
			return false, nil
		}
		return newGitHubDelivery(ctx, duplicate)
	}
	hook := githubHook(item)
	if receipt.Event == "pull_request" {
		return w.verifyPullRequest(ctx, item, hook, receipt, key, duplicate)
	}
	reserve := func(ctx context.Context, _ ports.VerifiedDelivery, accept func(context.Context) error) (bool, error) {
		fresh, err := newGitHubDelivery(ctx, duplicate)
		if !fresh {
			return false, err
		}
		err = accept(ctx)
		return err == nil, err
	}
	err = domain.AcceptGitHubSignal(ctx, hook, receipt, key, reserve, func(ctx context.Context) error {
		return w.Lookup.Observe(ctx, GitHubBranch{Organization: item.Organization, Hook: hook}, item.Delivery.DeliveryID)
	})
	if errors.Is(err, domain.ErrDelivery) || errors.Is(err, domain.ErrReplay) {
		return false, nil
	}
	return err == nil, err
}

func githubHook(item ports.QueuedGitHubDelivery) domain.GitHubHook {
	branch := item.Branch
	if !strings.HasPrefix(branch, "refs/heads/") {
		branch = "refs/heads/" + branch
	}
	return domain.GitHubHook{
		Source: ports.SourceConnectionRef(item.Source), RepositoryID: item.Repository, InstallationID: item.Installation,
		Ref: ports.ApprovedGitRef(branch),
	}
}

func (w Webhooks) verifyPullRequest(ctx context.Context, item ports.QueuedGitHubDelivery, hook domain.GitHubHook,
	receipt domain.WebhookReceipt, key secretvalue.Value, duplicate func(context.Context) (bool, error)) (bool, error) {
	signal, relevant, err := domain.VerifyGitHubPullRequest(hook, receipt, key)
	if errors.Is(err, domain.ErrDelivery) || errors.Is(err, domain.ErrFork) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fresh, err := newGitHubDelivery(ctx, duplicate)
	if !fresh || !relevant || w.PullRequests == nil {
		return fresh, err
	}
	if err := w.PullRequests(ctx, item.Organization, hook, signal); err != nil {
		return false, err
	}
	return true, nil
}

func newGitHubDelivery(ctx context.Context, duplicate func(context.Context) (bool, error)) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	repeated, err := duplicate(ctx)
	if err != nil || ctx.Err() != nil {
		return false, errors.Join(err, ctx.Err())
	}
	return !repeated, nil
}
