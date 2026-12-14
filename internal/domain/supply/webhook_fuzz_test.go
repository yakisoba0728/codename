package supply_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports"
)

func hexMAC(key, body []byte) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func asciiLower(value string) string {
	return strings.Map(func(char rune) rune {
		if char >= 'A' && char <= 'F' {
			return char + 'a' - 'A'
		}
		return char
	}, value)
}

func FuzzVerifyGitHubSignature(f *testing.F) {
	body := []byte(payload)
	key := []byte("webhook-fixture")
	good := "sha256=" + hexMAC(key, body)
	flipped := good[:len(good)-1] + "0"
	if flipped == good {
		flipped = good[:len(good)-1] + "1"
	}
	for _, header := range []string{
		good, flipped, strings.ToUpper(good), "sha256=" + strings.ToUpper(good[7:]), "sha1=" + good[7:], "", "sha256=",
		good[:len(good)-1], good + "0", "sha256=" + strings.Repeat("z", 64), " " + good, good + "\n",
	} {
		f.Add(body, header, key)
	}
	f.Add([]byte{}, "sha256="+hexMAC(key, nil), key)
	f.Add(body, "sha256="+hexMAC(nil, body), []byte{})
	f.Fuzz(func(t *testing.T, body []byte, header string, key []byte) {
		secret := secretvalue.New(key)
		defer secret.Destroy()
		receipt := supply.WebhookReceipt{ID: firstID, Event: "push", Body: body, Signature: header}
		encoded, prefixed := strings.CutPrefix(header, "sha256=")
		// The verifier decodes hex, so upper-case digits are accepted; nothing else is.
		want := len(key) > 0 && len(body) > 0 && prefixed && asciiLower(encoded) == hexMAC(key, body)
		if got := supply.VerifyGitHubSignature(receipt, secret); got != want {
			t.Fatalf("VerifyGitHubSignature(%q) = %t, want %t", header, got, want)
		}
		receipt.Event = "ping"
		if got := supply.VerifyGitHubPing(receipt, secret); got != want {
			t.Fatalf("VerifyGitHubPing(%q) = %t, want %t", header, got, want)
		}
	})
}

type recordingInbox struct {
	deliveries []ports.VerifiedDelivery
	admitted   []ports.SourceRevision
}

func (inbox *recordingInbox) AcceptPush(ctx context.Context, delivery ports.VerifiedDelivery, admit func(context.Context) error) (bool, error) {
	inbox.deliveries = append(inbox.deliveries, delivery)
	return true, admit(ctx)
}

func (inbox *recordingInbox) calls() int { return len(inbox.deliveries) + len(inbox.admitted) }

// acceptedPush restates the push rules without the verifier's code, so a drift in either shows up as a failure.
func acceptedPush(event string, body []byte) bool {
	var parsed struct {
		Ref          string
		After        string
		Deleted      bool
		Repository   struct{ ID int64 }
		Installation struct{ ID int64 }
	}
	if event != "push" || len(body) == 0 || len(body) > supply.MaxWebhookBytes || json.Unmarshal(body, &parsed) != nil {
		return false
	}
	return !parsed.Deleted && parsed.Ref == string(hook.Ref) && parsed.Repository.ID == hook.RepositoryID &&
		parsed.Installation.ID == hook.InstallationID && len(parsed.After) == 40 &&
		strings.Trim(parsed.After, "0123456789abcdef") == "" && strings.Trim(parsed.After, "0") != ""
}

func FuzzAcceptGitHubPush(f *testing.F) {
	push := func(ref, after string) string {
		return `{"ref":"` + ref + `","after":"` + after + `","repository":{"id":34},"installation":{"id":12}}`
	}
	for _, body := range []string{
		payload,
		push("refs/tags/v1", candidate),
		push("refs/heads/other", candidate),
		push("main", candidate),
		push("refs/heads/main", strings.Repeat("0", 40)),
		push("refs/heads/main", strings.ToUpper(candidate)),
		push("refs/heads/main", candidate[:39]),
		push("refs/heads/"+strings.Repeat("a", 1<<16), candidate),
		push("refs/heads/ünïcode-\u202e", candidate),
		`{"deleted":true,` + payload[1:],
		`{"deleted":false,"deleted":true,` + payload[1:],
		`{"ref":"refs/heads/other",` + payload[1:],
		`{"REF":"refs/heads/main","After":"` + candidate + `","Repository":{"ID":34},"INSTALLATION":{"id":12}}`,
		`{"forced":true,"before":"` + head + `",` + payload[1:],
		`{"after":"` + candidate + `"}`, "null", "[]", "{}", "", "\x00", payload + " garbage",
	} {
		f.Add([]byte(body), "push")
	}
	f.Add([]byte(payload), "ping")
	f.Add([]byte(payload), "pull_request")
	f.Add([]byte(payload), "")
	key := []byte("webhook-fixture")
	secret := secretvalue.New(key)
	f.Cleanup(secret.Destroy)
	f.Fuzz(func(t *testing.T, body []byte, event string) {
		inbox := new(recordingInbox)
		var lookups int
		resolve := func(context.Context, supply.GitHubHook) (string, error) {
			lookups++
			return head, nil
		}
		admit := func(_ context.Context, revision ports.SourceRevision) error {
			inbox.admitted = append(inbox.admitted, revision)
			return nil
		}
		receipt := supply.WebhookReceipt{
			ID: strings.ToUpper(firstID), Event: event, Body: body, Signature: "sha256=" + hexMAC(key, body), ReceivedAt: time.Now(),
		}
		err := supply.AcceptGitHubPush(t.Context(), inbox, hook, receipt, secret, resolve, admit)
		if want := acceptedPush(event, body); (err == nil) != want {
			t.Fatalf("event %q body %q: err = %v, want accepted = %t", event, body, err, want)
		}
		if err != nil {
			if !errors.Is(err, supply.ErrDelivery) || inbox.calls() != 0 || lookups != 0 {
				t.Fatalf("rejected delivery (%v) reached the inbox %d times and the resolver %d times", err, inbox.calls(), lookups)
			}
		} else {
			wantRevision := ports.SourceRevision{Source: hook.Source, Ref: hook.Ref, Commit: head}
			delivery := inbox.deliveries[0]
			if len(inbox.deliveries) != 1 || len(inbox.admitted) != 1 || lookups != 1 || inbox.admitted[0] != wantRevision ||
				delivery.Source != hook.Source || delivery.DeliveryID != firstID || delivery.BodyDigest != sha256.Sum256(body) {
				t.Fatalf("accepted delivery recorded %+v and admitted %+v after %d lookups", inbox.deliveries, inbox.admitted, lookups)
			}
		}

		forged, resolved, admitted := new(recordingInbox), lookups, len(inbox.admitted)
		receipt.Signature = "sha256=" + hexMAC([]byte("another-key"), body)
		if err := supply.AcceptGitHubPush(t.Context(), forged, hook, receipt, secret, resolve, admit); !errors.Is(err, supply.ErrDelivery) || forged.calls() != 0 ||
			lookups != resolved || len(inbox.admitted) != admitted {
			t.Fatalf("wrong signature: err = %v, inbox calls = %d", err, forged.calls())
		}
	})
}
