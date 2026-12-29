package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/adapters/secrets"
	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

const (
	discordURL = "https://discord.com/api/v10/channels/1234567890123456789/messages"
	discordOK  = `{"id":"987654321098765432","channel_id":"1234567890123456789","content":"discard this"}`
)

func discordTarget() postgres.NotificationTarget {
	return postgres.NotificationTarget{Channel: ports.ID{10}, Endpoint: discordURL,
		Credential: ports.SecretVersionRef{SecretID: ports.ID{11}, VersionID: ports.ID{12}, Purpose: "notification"}}
}

func syntheticBot(raw string) openNotificationCredential {
	return func(use func(secretvalue.Value) error) error {
		value := secretvalue.New([]byte(raw))
		defer value.Destroy()
		return use(value)
	}
}

func discordEvent(t *testing.T) observability.CloudEvent {
	t.Helper()
	scope := model.ScopeRef{InstallationID: ports.ID{1}, OrganizationID: ports.ID{2}}
	when := time.Date(2026, 11, 20, 15, 35, 43, 0, time.FixedZone("KST", 9*60*60))
	event, err := observability.NewOperationEvent(ports.ID{3}, scope, ports.ID{4}, when, model.OperationFailed)
	if err != nil {
		t.Fatal(err)
	}
	event, ok := event.ForAction("planAppDeploy", "example.codename.deployment.failed")
	if !ok {
		t.Fatal("invalid operation")
	}
	notice, ok := observability.NotificationFor(event, observability.Subscription{
		Scope: scope, Destination: discordTarget().Channel, EventTypes: []observability.EventType{event.Type()},
	})
	if !ok {
		t.Fatal("subscription did not select the intended event")
	}
	return notice.Payload
}

// Exercise the production reader against an ephemeral organization version.
// Nothing in this fixture needs a database, an account or network access.
func sealedBot(t *testing.T) (postgres.NotificationTarget, func() *secrets.StorageKeyring) {
	t.Helper()
	target := discordTarget()
	purpose := target.Credential.Purpose
	public, master, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Destroy()
	recipient, wrapped, err := secrets.GenerateStorageKey(public, purpose)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := secrets.NewPublicKeyring(map[ports.SecretPurpose]string{purpose: recipient})
	if err != nil {
		t.Fatal(err)
	}
	unlocked, err := ring.Unlock(master, map[ports.SecretPurpose][]secrets.Ciphertext{purpose: {wrapped}})
	if err != nil {
		t.Fatal(err)
	}
	mac := secretvalue.New(bytes.Repeat([]byte{42}, 32))
	defer mac.Destroy()
	value := secretvalue.New([]byte("synthetic-test.bot_token"))
	defer value.Destroy()
	intent := ports.SecretStageIntent{
		Plan:  ports.ChangePlan{ID: ports.PlanID{12}, Scope: model.ScopeRef{InstallationID: ports.ID{1}, OrganizationID: ports.ID{2}}},
		Stage: ports.StagedValueRef{5}, Version: target.Credential,
	}
	sealed, err := secrets.SealApprovedVersionStage(ring, mac, intent, value)
	if err != nil {
		t.Fatal(err)
	}
	target.Payload = sealed.Payload
	return target, func() *secrets.StorageKeyring { return unlocked }
}

func TestDiscordSubscribedOperationUsesApprovedEgress(t *testing.T) {
	target, keys := sealedBot(t)
	event := discordEvent(t)
	// Only lifecycle facts belong in a chat message, even if more fields
	// become available on the source event.
	event.Source, event.Data.SubjectRef.Kind = "private-source", "@everyone"
	var headers map[string][]string
	var body []byte
	var calls int
	transport := backupProbeEgress(func(dest ports.ApprovedDestination, req ports.BoundedRequest) (ports.BoundedResponse, error) {
		if _, err := dest.ResolveURL(req.URL); err != nil || dest.Host() != "discord.com" || dest.Port() != "443" ||
			req.Method != "POST" || req.URL != discordURL || req.FollowRedirects || req.Limit != discordResponseLimit {
			t.Fatal("Discord request escaped approved channel")
		}
		if _, err := dest.ResolveURL("https://discord.com/api/v10/channels/9/messages"); err == nil {
			t.Fatal("outbound scope includes other channels")
		}
		headers = req.Header
		if headers["Content-Type"][0] != "application/json" || !strings.HasPrefix(headers["User-Agent"][0], "DiscordBot (") ||
			headers["Authorization"][0] != "Bot synthetic-test.bot_token" {
			t.Fatal("unexpected Discord headers")
		}
		calls++
		if body != nil && !bytes.Equal(req.Body, body) {
			t.Fatal("retry changed payload")
		}
		body = bytes.Clone(req.Body)
		return ports.BoundedResponse{Status: 200, Body: []byte(discordOK)}, nil
	})
	wrong := channelCredential(keys, ports.ID{1}, ports.ID{99}, target)
	if got := sendNotification(t.Context(), transport, target, event, wrong); got.FailureCode != "credential" || calls != 0 {
		t.Fatal("another organization's bot token reached egress")
	}
	for range 2 {
		credential := channelCredential(keys, ports.ID{1}, ports.ID{2}, target)
		result := sendNotification(t.Context(), transport, target, event, credential)
		if result.Outcome != runtime.OutcomeObserved || result.Retry || result.FailureCode != "" || headers["Authorization"] != nil {
			t.Fatal("failed delivery or retained bot authorization")
		}
	}
	if calls != 2 {
		t.Fatal("expected exactly one send per claimed attempt")
	}
	assertDiscordPayload(t, body, event, target.Credential.VersionID)
}

func assertDiscordPayload(t *testing.T, body []byte, event observability.CloudEvent, version ports.ID) {
	t.Helper()
	var message discordMessage
	if json.Unmarshal(body, &message) != nil || message.AllowedMentions["parse"] == nil ||
		len(message.AllowedMentions["parse"]) != 0 || !message.EnforceNonce || len(message.Nonce) != 24 {
		t.Fatal("invalid Discord delivery parameters")
	}
	for _, required := range []string{"Deployment failed", "배포 실패", string(event.Type), event.ID.String(),
		event.Data.OperationRef.String(), "2026-11-20T06:35:43Z"} {
		if !strings.Contains(message.Content, required) {
			t.Fatal("missing lifecycle fact")
		}
	}
	for _, private := range []string{"synthetic-test", "private-source", "@everyone", version.String()} {
		if bytes.Contains(body, []byte(private)) {
			t.Fatal("sensitive or untrusted data in Discord message")
		}
	}
}

func TestDiscordNoncesAndSupportedEvents(t *testing.T) {
	event := discordEvent(t)
	nonce := func(id string) string {
		request, err := discordRequest(id, event)
		var message discordMessage
		if err != nil || json.Unmarshal(request.Body, &message) != nil || message.Nonce == "" {
			t.Fatal("missing nonce")
		}
		return message.Nonce
	}
	first := nonce("123")
	if nonce("123") != first || nonce("124") == first {
		t.Fatal("nonce must be stable for one event and destination")
	}
	event.ID[0]++
	if nonce("123") == first {
		t.Fatal("nonce reused across events")
	}
	for _, family := range []string{"operation", "deployment", "backup", "route"} {
		for _, phase := range []string{"queued", "held", "failed", "cancelled", "succeeded", "recovered"} {
			kind := observability.EventType("example.codename." + family + "." + phase)
			title, supported := discordTitle(kind)
			if supported != (family != "operation" || phase != "recovered") || supported && !strings.Contains(title, phase) {
				t.Fatalf("unexpected Discord event support for %s", kind)
			}
		}
	}
}

func TestNotificationOrdinaryCloudEventsStillUseBearer(t *testing.T) {
	event, target := discordEvent(t), discordTarget()
	target.Endpoint = "https://hooks.example.test/api/v10/channels/123/messages"
	transport := backupProbeEgress(func(dest ports.ApprovedDestination, request ports.BoundedRequest) (ports.BoundedResponse, error) {
		expected, _ := json.Marshal(event)
		if request.Header["Authorization"][0] != "Bearer fixture" || request.Header["Content-Type"][0] != "application/cloudevents+json" ||
			dest.Host() != "hooks.example.test" || !bytes.Equal(expected, request.Body) || request.FollowRedirects {
			t.Fatal("generic webhook request changed")
		}
		return ports.BoundedResponse{Status: 204}, nil
	})
	result := sendNotification(t.Context(), transport, target, event, syntheticBot("fixture"))
	if result.Outcome != runtime.OutcomeObserved {
		t.Fatal("generic webhook no longer accepts a 204")
	}
}

func TestDiscordTestUsesTheReviewedCredentialAndNeverRetries(t *testing.T) {
	key := ports.StepKey{OrganizationID: ports.ID{7}, OperationID: ports.OperationID{8}}
	target := discordTarget()
	lease := ports.LeaseFence{Key: key, Attempt: 1}
	var calls int
	tests := NotificationTests{
		Credential: func(_ context.Context, step ports.ApprovedStepRef, ref ports.SecretVersionRef, use func(secretvalue.Value) error) error {
			if step.Key != key || step.Fence != lease || ref != target.Credential {
				t.Fatal("notification test lost its authorization binding")
			}
			// Even a repeated callback cannot send the test twice.
			for range 2 {
				if err := syntheticBot("fixture")(use); err != nil {
					return err
				}
			}
			return nil
		},
		Egress: backupProbeEgress(func(_ ports.ApprovedDestination, req ports.BoundedRequest) (ports.BoundedResponse, error) {
			calls++
			if req.URL != discordURL || req.Header["Authorization"][0] != "Bot fixture" ||
				!bytes.Contains(req.Body, []byte("Test notification / 시험 알림")) || !bytes.Contains(req.Body, []byte(ports.ID(key.OperationID).String())) {
				t.Fatal("test notification did not use the configured Discord channel")
			}
			return ports.BoundedResponse{Status: 429, Body: []byte(`{"retry_after":120}`)}, nil
		}),
	}
	got := tests.deliver(t.Context(), lease, postgres.NotificationTestDelivery{NotificationTarget: target, At: time.Unix(100, 0)})
	if calls != 1 || got.Retry || got.RetryAfterSeconds != 0 || got.Outcome != runtime.OutcomeRejected || got.FailureCode != "http-429" {
		t.Fatal("one-shot test was retried or acknowledged")
	}
}

func TestDiscordResultRequiresAReceiptAndUsesFixedFailureCodes(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		err    error
		code   string
		retry  bool
		delay  int32
	}{
		{200, "", nil, "result-unknown", false, 0},
		{200, `{"id":"123","channel_id":"9"}`, nil, "result-unknown", false, 0},
		{200, `{"id":"bad","channel_id":"1234567890123456789"}`, nil, "result-unknown", false, 0},
		{200, discordOK, errors.New("private body"), "result-unknown", false, 0},
		{302, discordOK, nil, "http-302", false, 0},
		{401, `{"message":"private"}`, nil, "http-401", false, 0},
		{403, "", nil, "http-403", false, 0}, {404, "", nil, "http-404", false, 0},
		{429, `{"retry_after":143.25}`, nil, "http-429", true, 144},
		{429, `{"retry_after":3}`, nil, "http-429", true, 65},
		{429, `{"retry_after":9e20}`, nil, "http-429", false, 0},
		{503, "", nil, "http-503", true, 0},
		{0, "", context.DeadlineExceeded, "timeout", true, 0},
		{0, "", errors.New("secret remote error"), "network", true, 0},
	} {
		response := ports.BoundedResponse{Status: tc.status, Body: []byte(tc.body), Header: map[string][]string{"Retry-After": {"65"}}}
		got := discordResult(response, tc.err, "1234567890123456789")
		if got.Outcome == runtime.OutcomeObserved || got.FailureCode != tc.code || got.Retry != tc.retry || got.RetryAfterSeconds != tc.delay {
			t.Errorf("unexpected Discord classification for status %d", tc.status)
		}
	}
}

func TestDiscordInvalidRequestsNeverReachEgress(t *testing.T) {
	transport := backupProbeEgress(func(ports.ApprovedDestination, ports.BoundedRequest) (ports.BoundedResponse, error) {
		t.Fatal("invalid input reached egress")
		return ports.BoundedResponse{}, nil
	})
	target, event := discordTarget(), discordEvent(t)
	for _, raw := range []string{"", "Bot private", "https://receiver.example.org/secret", "secret\r\n", "secret\x00", strings.Repeat("x", 4097)} {
		if got := sendNotification(t.Context(), transport, target, event, syntheticBot(raw)); got.FailureCode != "credential" {
			t.Fatal("invalid token was not rejected")
		}
	}
	for _, change := range []func(*postgres.NotificationTarget){
		func(t *postgres.NotificationTarget) { t.Credential = ports.SecretVersionRef{} },
		func(t *postgres.NotificationTarget) { t.Credential.Purpose = "backup" },
		func(t *postgres.NotificationTarget) { t.Credential.SecretID = ports.ID{} },
		func(t *postgres.NotificationTarget) { t.Endpoint = "https://discord.com/api/webhooks/1/private" },
		func(t *postgres.NotificationTarget) { t.Endpoint += "?key=private" },
	} {
		bad := target
		change(&bad)
		got := sendNotification(t.Context(), transport, bad, event, func(func(secretvalue.Value) error) error {
			t.Fatal("credential was opened before validation")
			return nil
		})
		if got.Outcome != runtime.OutcomeRejected || got.Retry {
			t.Fatal("invalid credential or destination was accepted")
		}
	}
	event.Type = "example.codename.unknown.@everyone"
	if got := sendNotification(t.Context(), transport, target, event, syntheticBot("fixture")); got.FailureCode != "invalid-request" {
		t.Fatal("unregistered event was accepted")
	}
}
