package cli

import (
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

var eventName = regexp.MustCompile(`^example\.codename\.[a-z_.]+$`)

func (s *session) notificationPlanOptions(cmd *cobra.Command, f *planForm) string {
	f.String("name", "", s.message("Channel name", "채널 이름"))
	f.Var(new(singleSelector), "endpoint-file", s.message("Private file containing only the HTTPS receiver URL", "HTTPS 수신 주소 한 줄을 담은 비공개 파일"))
	f.Var(new(singleSelector), "discord-channel-id", s.message("Discord text channel ID. Requires --credential-id and replaces --endpoint-file",
		"Discord 텍스트 채널 ID. --endpoint-file 대신 쓰며 --credential-id 필수"))
	f.StringArray("event-type", nil, s.message("Event type to subscribe to (repeat for each event)", "구독할 사건 유형 (여러 번 지정 가능)"))
	f.Var(new(singleSelector), "credential-id", s.message("Organization notification secret version ID", "조직 알림용 시크릿 버전 ID"))
	f.Bool("enabled", true, s.message("Enable delivery, omit to preserve the current state", "전송 활성화 여부, 생략하면 기존 설정 유지"))
	f.Int("base-generation", 0, s.message("Channel generation, zero for creation", "채널 세대 번호, 새 채널은 0"))
	f.read = func(input *request) error { return f.readChannel(cmd, input) }
	cmd.Long += "\n" + s.message(
		"For Discord, store the raw bot token as an organization secret with purpose notification. Pass only its version ID. Never enter a webhook URL or bot token here.",
		"Discord 봇 토큰은 notification 용도의 조직 시크릿으로 저장한 뒤 버전 ID만 지정하세요. 웹훅 URL이나 봇 토큰을 직접 입력하지 마세요.")
	cmd.Example = "  " + cmd.CommandPath() + " --name chat-alerts --discord-channel-id <channel-id> --credential-id <secret-version-id> --event-type example.codename.deployment.failed --dry-run\n" + cmd.Example
	return "--name operations --endpoint-file ./receiver.url --event-type example.codename.deployment.failed"
}

func (f *planForm) readChannel(cmd *cobra.Command, input *request) error {
	name, err := f.name("name")
	if err != nil {
		return err
	}
	generation, _ := f.GetInt("base-generation")
	if generation < 0 {
		return invalidOption("base-generation")
	}
	events, _ := f.GetStringArray("event-type")
	if !validSubscriptions(events) {
		return invalidOption("event-type")
	}
	credential, err := f.optionalUID("credential-id")
	if err != nil {
		return err
	}
	endpoint, err := f.notificationEndpoint(cmd, credential, events)
	if err != nil {
		return err
	}
	plan := client.NotificationPlan{Name: name, Endpoint: endpoint, EventTypes: events, CredentialRef: credential, BaseGeneration: generation}
	if f.Changed("enabled") {
		enabled, _ := f.GetBool("enabled")
		plan.Enabled = &enabled
	}
	return input.encodePlan(plan)
}

func (f *planForm) notificationEndpoint(cmd *cobra.Command, credential *client.UID, events []string) (string, error) {
	if f.Changed("discord-channel-id") {
		if f.Changed("endpoint-file") {
			return "", issue(errcode.CLI001, "arguments", "")
		}
		if credential == nil {
			return "", issue(errcode.CLI001, "required", "--credential-id")
		}
		for _, event := range events {
			if _, _, ok := validate.OperationSubscription(event); !ok {
				return "", invalidOption("event-type")
			}
		}
		channel, _ := f.GetString("discord-channel-id")
		endpoint, err := validate.DiscordChannelEndpoint(channel)
		if err != nil {
			return "", invalidOption("discord-channel-id")
		}
		return endpoint, nil
	}
	endpoint, err := privateInput(cmd, "endpoint-file", 2048+2)
	if err != nil {
		return "", err
	}
	discord, err := validate.NotificationDiscordChannel(endpoint)
	if !validReceiverURL(endpoint) || err != nil || discord != "" {
		return "", invalidOption("endpoint-file")
	}
	return endpoint, nil
}

func validSubscriptions(events []string) bool {
	if len(events) == 0 || len(events) > 32 {
		return false
	}
	seen := make(map[string]bool, len(events))
	for _, event := range events {
		if len(event) > 128 || !eventName.MatchString(event) || seen[event] {
			return false
		}
		seen[event] = true
	}
	return true
}

// The server owns destination approval. Reject malformed input locally
// without forwarding the URL in any diagnostic.
func validReceiverURL(value string) bool {
	if validate.Text(value, 2048) != nil || !strings.HasPrefix(value, "https://") || strings.ContainsAny(value, "#?\\") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawPath != "" || strings.ContainsAny(u.Path, "\\%") {
		return false
	}
	return u.Path == "" || u.Path == path.Clean(u.Path) || u.Path == path.Clean(u.Path)+"/"
}

// Receiver paths can contain private routing information. Protect both the
// file and the JSON input forms even if a server echoes the request.
func protectNotificationEndpoint(guard protector, body []byte) protector {
	var channel struct {
		Endpoint string `json:"endpoint"`
	}
	if json.Unmarshal(body, &channel) == nil && channel.Endpoint != "" {
		return append(guard, channel.Endpoint)
	}
	return guard
}
