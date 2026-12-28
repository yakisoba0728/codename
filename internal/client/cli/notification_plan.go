package cli

import (
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/spf13/cobra"
)

var eventName = regexp.MustCompile(`^example\.codename\.[a-z_.]+$`)

func (s *session) notificationPlanOptions(cmd *cobra.Command, f *planForm) string {
	f.String("name", "", s.message("Channel name", "채널 이름"))
	f.String("endpoint-file", "", s.message("Private file containing only the HTTPS receiver URL", "HTTPS 수신 주소 한 줄을 담은 비공개 파일"))
	f.StringArray("event-type", nil, s.message("Event type to subscribe to (repeat for each event)", "구독할 사건 유형 (여러 번 지정 가능)"))
	f.String("credential-id", "", s.message("Notification secret version ID", "알림용 시크릿 버전 ID"))
	f.Bool("enabled", true, s.message("Enable delivery, omit to preserve the current state", "전송 활성화 여부, 생략하면 기존 설정 유지"))
	f.Int("base-generation", 0, s.message("Channel generation, zero for creation", "채널 세대 번호, 새 채널은 0"))
	f.read = func(input *request) error { return f.readChannel(cmd, input) }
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
	endpoint, err := privateInput(cmd, "endpoint-file", 2048+2)
	if err != nil {
		return err
	}
	if !validReceiverURL(endpoint) {
		return invalidOption("endpoint-file")
	}
	plan := client.NotificationPlan{Name: name, Endpoint: endpoint, EventTypes: events, CredentialRef: credential, BaseGeneration: generation}
	if f.Changed("enabled") {
		enabled, _ := f.GetBool("enabled")
		plan.Enabled = &enabled
	}
	return input.encodePlan(plan)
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
