package supply

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports"
)

const MaxWebhookBytes = 1 << 20

var (
	ErrDelivery = errors.New("webhook delivery rejected")
	ErrReplay   = errors.New("webhook delivery already accepted")
	ErrFork     = errors.New("pull request from another repository refused")
	deliveryID  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	commitSHA   = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

type GitHubHook struct {
	Source         ports.SourceConnectionRef
	RepositoryID   int64
	InstallationID int64
	Ref            ports.ApprovedGitRef
}

type WebhookReceipt struct {
	ID, Event, Signature string
	Body                 []byte
	ReceivedAt           time.Time
}

// PushInbox reserves both unique keys for the hook before running admit.
// It commits the reservation only when admit succeeds. Duplicate deliveries
// return false without invoking admit.
type PushInbox interface {
	AcceptPush(context.Context, ports.VerifiedDelivery, func(context.Context) error) (bool, error)
}

type ResolveHead func(context.Context, GitHubHook) (string, error)

// AdmitRevision submits a provider-verified head to the shared observation intake.
type AdmitRevision func(context.Context, ports.SourceRevision) error

type pushPayload struct {
	Ref          string
	After        string
	Deleted      bool
	Repository   struct{ ID int64 }
	Installation struct{ ID int64 }
}

func AcceptGitHubPush(ctx context.Context, inbox PushInbox, hook GitHubHook, receipt WebhookReceipt, secret secretvalue.Value,
	resolve ResolveHead, admit AdmitRevision) error {
	if inbox == nil {
		return ErrDelivery
	}
	return AcceptGitHubSignal(ctx, hook, receipt, secret, inbox.AcceptPush, func(ctx context.Context) error {
		if resolve == nil || admit == nil {
			return ErrDelivery
		}
		head, err := resolve(ctx, hook)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !ValidCommit(head) {
			return ErrDelivery
		}
		return admit(ctx, ports.SourceRevision{Source: hook.Source, Ref: hook.Ref, Commit: head})
	})
}

func AcceptGitHubSignal(ctx context.Context, hook GitHubHook, receipt WebhookReceipt, secret secretvalue.Value,
	acceptPush func(context.Context, ports.VerifiedDelivery, func(context.Context) error) (bool, error), signal func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if acceptPush == nil || signal == nil {
		return ErrDelivery
	}
	delivery, err := verifyGitHubPush(hook, receipt, secret)
	if err != nil {
		return err
	}
	accepted, err := acceptPush(ctx, delivery, func(call context.Context) error {
		if err := call.Err(); err != nil {
			return err
		}
		return signal(call)
	})
	if err != nil {
		return err
	}
	if !accepted {
		return ErrReplay
	}
	return nil
}

func verifyGitHubPush(hook GitHubHook, receipt WebhookReceipt, secret secretvalue.Value) (ports.VerifiedDelivery, error) {
	if receipt.Event != "push" || !authentic(receipt, secret) {
		return ports.VerifiedDelivery{}, ErrDelivery
	}
	var payload pushPayload
	if err := json.Unmarshal(receipt.Body, &payload); err != nil || payload.Deleted || !hook.bound(payload.Repository.ID, payload.Installation.ID) ||
		!strings.HasPrefix(string(hook.Ref), "refs/heads/") || len(hook.Ref) <= len("refs/heads/") || payload.Ref != string(hook.Ref) ||
		!ValidCommit(payload.After) {
		return ports.VerifiedDelivery{}, ErrDelivery
	}
	return hook.delivery(receipt), nil
}

// PullRequestSignal names a verified pull_request delivery. The worker re-reads
// the pull request from the provider instead of trusting the payload.
type PullRequestSignal struct {
	Delivery ports.VerifiedDelivery
	Number   int
}

// previewActions are the pull_request actions that can change a preview.
// edited is included because it reports a base branch change.
var previewActions = map[string]bool{"opened": true, "synchronize": true, "reopened": true, "closed": true, "edited": true}

type pullRequestPayload struct {
	Action      string
	Number      int
	PullRequest struct {
		Head struct{ Repo *struct{ ID int64 } }
		Base struct{ Repo struct{ ID int64 } }
	} `json:"pull_request"`
	Repository   struct{ ID int64 }
	Installation struct{ ID int64 }
}

// VerifyGitHubPullRequest authenticates a pull_request delivery for the hook's
// repository. Actions that cannot change a preview report false. A pull
// request whose head is in another or a deleted repository is refused with
// ErrFork, so forks never reach preview work (SEC-REQ-017, SEC-REQ-019).
func VerifyGitHubPullRequest(hook GitHubHook, receipt WebhookReceipt, secret secretvalue.Value) (PullRequestSignal, bool, error) {
	if receipt.Event != "pull_request" || !authentic(receipt, secret) {
		return PullRequestSignal{}, false, ErrDelivery
	}
	var payload pullRequestPayload
	if err := json.Unmarshal(receipt.Body, &payload); err != nil || !hook.bound(payload.Repository.ID, payload.Installation.ID) ||
		payload.PullRequest.Base.Repo.ID != hook.RepositoryID || payload.Number <= 0 || payload.Number > math.MaxInt32 {
		return PullRequestSignal{}, false, ErrDelivery
	}
	signal := PullRequestSignal{Delivery: hook.delivery(receipt), Number: payload.Number}
	if !previewActions[payload.Action] {
		return signal, false, nil
	}
	if head := payload.PullRequest.Head.Repo; head == nil || head.ID != hook.RepositoryID {
		return PullRequestSignal{}, false, ErrFork
	}
	return signal, true, nil
}

func (hook GitHubHook) bound(repositoryID, installationID int64) bool {
	return hook.Source != (ports.SourceConnectionRef{}) && hook.RepositoryID > 0 && hook.InstallationID > 0 &&
		repositoryID == hook.RepositoryID && installationID == hook.InstallationID
}

func (hook GitHubHook) delivery(receipt WebhookReceipt) ports.VerifiedDelivery {
	return ports.VerifiedDelivery{Source: hook.Source, DeliveryID: strings.ToLower(receipt.ID), BodyDigest: sha256.Sum256(receipt.Body)}
}

// authentic checks the delivery shape and signature. GitHub signs the body
// only; ReceivedAt is ingress metadata for audit and ordering.
func authentic(receipt WebhookReceipt, secret secretvalue.Value) bool {
	return len(receipt.Body) > 0 && len(receipt.Body) <= MaxWebhookBytes && deliveryID.MatchString(receipt.ID) && validSignature(receipt, secret)
}

// ValidCommit accepts a full lowercase SHA-1 object name other than the null object.
func ValidCommit(value string) bool {
	return commitSHA.MatchString(value) && strings.Trim(value, "0") != ""
}

func validSignature(receipt WebhookReceipt, secret secretvalue.Value) bool {
	encoded, ok := strings.CutPrefix(receipt.Signature, "sha256=")
	if !ok || len(encoded) != sha256.Size*2 {
		return false
	}
	signature, err := hex.DecodeString(encoded)
	if err != nil {
		return false
	}
	var valid bool
	err = secret.Reveal(func(key []byte) error {
		mac := hmac.New(sha256.New, key)
		_, _ = mac.Write(receipt.Body)
		valid = hmac.Equal(signature, mac.Sum(nil))
		return nil
	})
	return err == nil && valid
}

func VerifyGitHubPing(receipt WebhookReceipt, secret secretvalue.Value) bool {
	return receipt.Event == "ping" && VerifyGitHubSignature(receipt, secret)
}

func VerifyGitHubSignature(receipt WebhookReceipt, secret secretvalue.Value) bool {
	return (receipt.Event == "push" || receipt.Event == "ping") && authentic(receipt, secret)
}
