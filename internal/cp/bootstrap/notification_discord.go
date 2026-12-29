package bootstrap

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math"
	"regexp"
	"time"

	"github.com/codename-dev/codename/internal/adapters/postgres"
	"github.com/codename-dev/codename/internal/domain/observability"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/ports"
	"github.com/codename-dev/codename/internal/ports/runtime"
	"github.com/codename-dev/codename/internal/transport/egress"
)

const discordResponseLimit = 64 << 10

// Accept only a raw Bot token, never a URL, user-supplied scheme or whitespace.
var discordToken = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func validDiscordToken(value []byte) bool {
	return len(value) <= 4096 && discordToken.Match(value)
}

type discordMessage struct {
	Content         string              `json:"content"`
	AllowedMentions map[string][]string `json:"allowed_mentions"`
	Nonce           string              `json:"nonce"`
	EnforceNonce    bool                `json:"enforce_nonce"`
}

var discordSubjects = map[string][2]string{
	"operation": {"Operation", "작업"}, "deployment": {"Deployment", "배포"},
	"backup": {"Backup", "백업"}, "route": {"Route", "경로"},
}

var discordStates = map[string][2]string{
	"queued": {"queued", "대기"}, "held": {"held", "보류"}, "succeeded": {"succeeded", "성공"},
	"cancelled": {"cancelled", "취소"}, "failed": {"failed", "실패"}, "recovered": {"recovered", "복구"},
}

func discordTitle(kind observability.EventType) (string, bool) {
	if kind == "example.codename.notification.test" {
		return "Test notification / 시험 알림", true
	}
	family, phase, ok := validate.OperationSubscription(string(kind))
	if !ok {
		return "", false
	}
	subject, state := discordSubjects[family], discordStates[phase]
	return subject[0] + " " + state[0] + " / " + subject[1] + " " + state[1], true
}

// Discord's Create Message API deduplicates a recent nonce by author. Bind it
// to the destination as an event can be subscribed to in multiple channels.
// The worker's durable channel/event claim remains the primary fence.
func discordRequest(channel string, event observability.CloudEvent) (ports.BoundedRequest, error) {
	endpoint, err := validate.DiscordChannelEndpoint(channel)
	title, ok := discordTitle(event.Type)
	if err != nil || !ok || event.ID == (ports.ID{}) || event.Data.OperationRef == (ports.ID{}) || event.Time.IsZero() {
		return ports.BoundedRequest{}, validate.ErrInvalid
	}
	id := event.ID.String()
	digest := sha256.Sum256([]byte("codename/discord/v1/" + channel + "/" + id))
	message := discordMessage{
		Content: "**Codename · " + title + "**\n" + string(event.Type) +
			"\nOperation · " + event.Data.OperationRef.String() + "\nEvent · " + id +
			"\n" + event.Time.UTC().Format(time.RFC3339Nano),
		AllowedMentions: map[string][]string{"parse": {}},
		Nonce:           base64.RawURLEncoding.EncodeToString(digest[:18]), EnforceNonce: true,
	}
	payload, err := json.Marshal(message)
	return ports.BoundedRequest{
		Method: "POST", URL: endpoint, Body: payload, Limit: discordResponseLimit,
		Header: map[string][]string{
			"Content-Type": {"application/json"},
			"User-Agent":   {"DiscordBot (https://github.com/codename-dev/codename, 0.1)"},
		},
	}, err
}

// Only an acknowledgement for this channel counts as success. Discard every
// free-form provider field, including message text and errors, on all paths.
func discordResult(response ports.BoundedResponse, err error, channel string) postgres.NotificationResult {
	result := notificationResponseResult(response.Status, err)
	if result.Outcome == runtime.OutcomeObserved {
		var receipt struct {
			ID        string `json:"id"`
			ChannelID string `json:"channel_id"`
		}
		if err != nil || len(response.Body) > discordResponseLimit || json.Unmarshal(response.Body, &receipt) != nil ||
			!validate.DiscordSnowflake(receipt.ID) || receipt.ChannelID != channel {
			// An ambiguous 2xx might already have posted. Don't send it again.
			return postgres.NotificationResult{Outcome: runtime.OutcomeUnknown, FailureCode: "result-unknown"}
		}
	}
	if response.Status == 429 {
		wait := egress.RetryAfter(response).Seconds()
		var limit struct {
			RetryAfter float64 `json:"retry_after"`
		}
		if len(response.Body) <= discordResponseLimit && json.Unmarshal(response.Body, &limit) == nil {
			wait = max(wait, limit.RetryAfter)
		}
		// Never shorten a rate limit or let an unbounded remote delay
		// overflow the persisted number of seconds.
		if wait > math.MaxInt32 {
			result.Retry = false
		} else {
			result.RetryAfterSeconds = int32(math.Ceil(wait))
		}
	}
	return result
}
