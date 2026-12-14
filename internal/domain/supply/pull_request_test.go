package supply_test

import (
	"crypto/sha256"
	"errors"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports"
)

func pullRequestBody(action, head string) string {
	return `{"action":"` + action + `","number":7,"pull_request":{"head":{"repo":` + head + `},"base":{"repo":{"id":34}}},` +
		`"repository":{"id":34},"installation":{"id":12}}`
}

const sameRepository = `{"id":34}`

func signedPullRequest(t *testing.T) (secretvalue.Value, func(string) supply.WebhookReceipt) {
	t.Helper()
	secret, sign := signedPush(t)
	return secret, func(body string) supply.WebhookReceipt {
		receipt := sign(body)
		receipt.Event = "pull_request"
		return receipt
	}
}

func TestGitHubPullRequestActions(t *testing.T) {
	t.Parallel()
	secret, signPull := signedPullRequest(t)
	for _, action := range []string{"opened", "synchronize", "reopened", "closed", "edited"} {
		t.Run(action, func(t *testing.T) {
			receipt := signPull(pullRequestBody(action, sameRepository))
			signal, relevant, err := supply.VerifyGitHubPullRequest(hook, receipt, secret)
			want := supply.PullRequestSignal{Number: 7, Delivery: ports.VerifiedDelivery{
				Source: hook.Source, DeliveryID: firstID, BodyDigest: sha256.Sum256(receipt.Body)}}
			if err != nil || !relevant || signal != want {
				t.Fatalf("VerifyGitHubPullRequest() = %+v, %t, %v; want %+v", signal, relevant, err, want)
			}
		})
	}
	for _, action := range []string{"labeled", "assigned", "review_requested", ""} {
		t.Run("ignored "+action, func(t *testing.T) {
			signal, relevant, err := supply.VerifyGitHubPullRequest(hook, signPull(pullRequestBody(action, `{"id":99}`)), secret)
			if err != nil || relevant || signal.Number != 7 {
				t.Fatalf("VerifyGitHubPullRequest() = %+v, %t, %v; want verified without work", signal, relevant, err)
			}
		})
	}
}

func TestGitHubPullRequestRefusesForks(t *testing.T) {
	t.Parallel()
	secret, signPull := signedPullRequest(t)
	for name, head := range map[string]string{"fork": `{"id":99}`, "deleted head repository": `null`} {
		t.Run(name, func(t *testing.T) {
			signal, relevant, err := supply.VerifyGitHubPullRequest(hook, signPull(pullRequestBody("opened", head)), secret)
			if !errors.Is(err, supply.ErrFork) || relevant || signal != (supply.PullRequestSignal{}) {
				t.Fatalf("VerifyGitHubPullRequest() = %+v, %t, %v; want fork refusal", signal, relevant, err)
			}
		})
	}
}

func TestGitHubPullRequestRejectsDeliveries(t *testing.T) {
	t.Parallel()
	secret, signPull := signedPullRequest(t)
	opened := pullRequestBody("opened", sameRepository)
	cases := map[string]supply.WebhookReceipt{
		"wrong repository":    signPull(strings.Replace(opened, `"repository":{"id":34}`, `"repository":{"id":44}`, 1)),
		"wrong installation":  signPull(strings.Replace(opened, `"id":12`, `"id":22`, 1)),
		"wrong base":          signPull(strings.Replace(opened, `"base":{"repo":{"id":34}}`, `"base":{"repo":{"id":44}}`, 1)),
		"no number":           signPull(strings.Replace(opened, `"number":7`, `"number":0`, 1)),
		"number out of range": signPull(strings.Replace(opened, `"number":7`, `"number":2147483648`, 1)),
		"malformed":           signPull(`{"action":`),
	}
	for _, field := range []string{"forgery", "invalid ID", "empty body", "push event"} {
		receipt := signPull(opened)
		switch field {
		case "forgery":
			receipt.Body = append(receipt.Body, ' ')
		case "invalid ID":
			receipt.ID = "invalid"
		case "empty body":
			receipt = signPull("")
		case "push event":
			receipt.Event = "push"
		}
		cases[field] = receipt
	}
	for name, receipt := range cases {
		t.Run(name, func(t *testing.T) {
			if _, relevant, err := supply.VerifyGitHubPullRequest(hook, receipt, secret); !errors.Is(err, supply.ErrDelivery) || relevant {
				t.Fatalf("invalid delivery: %t, %v", relevant, err)
			}
		})
	}
	t.Run("unbound hook", func(t *testing.T) {
		unbound := hook
		unbound.Source = ports.SourceConnectionRef{}
		if _, _, err := supply.VerifyGitHubPullRequest(unbound, signPull(opened), secret); !errors.Is(err, supply.ErrDelivery) {
			t.Fatalf("unbound hook: %v", err)
		}
	})
	t.Run("not accepted by the push ingress", func(t *testing.T) {
		if supply.VerifyGitHubSignature(signPull(opened), secret) {
			t.Fatal("pull_request deliveries must stay closed at ingress until previews are wired")
		}
	})
}
