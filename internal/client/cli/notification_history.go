package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

var notificationFailure = regexp.MustCompile(`^(http-[1345][0-9]{2}|credential|destination|invalid-request|network|timeout|lease-expired|result-unknown)$`)

func notificationTestBody(cmd *cobra.Command) ([]byte, error) {
	flags := cmd.Flags()
	if flags.Changed("request-file") || flags.Changed("from-stdin") {
		return nil, issue(errcode.CLI001, "arguments", "")
	}
	generation, _ := flags.GetInt("base-generation")
	if generation < 1 {
		return nil, issue(errcode.CLI001, "invalid", "--base-generation")
	}
	return json.Marshal(client.PlanNotificationTestJSONRequestBody{BaseGeneration: generation})
}

func (s *session) notificationHistory(w io.Writer, history []any) error {
	if _, err := fmt.Fprintln(w, s.message("\nATTEMPTED AT\tEVENT\tATTEMPT\tSTATUS\tFAILURE CODE\tNEXT RETRY AT\tEVENT ID",
		"\n전송 시각\t사건 유형\t시도\t상태\t실패 코드\t다음 재시도 시각\t사건 ID")); err != nil {
		return err
	}
	var advice string
	for index, delivery := range history {
		row, _ := delivery.(map[string]any)
		code := textField(row, "failureCode")
		if !notificationFailure.MatchString(code) || textField(row, "status") == "delivered" {
			code = ""
		}
		if index == 0 && code != "" {
			advice = s.notificationAdvice(code)
		}
		if _, err := fmt.Fprintln(w, cell(row["attemptedAt"])+"\t"+cell(row["eventType"])+"\t"+cell(row["attempt"])+"\t"+
			cell(row["status"])+"\t"+first(code, "-")+"\t"+first(cell(row["nextRetryAt"]), "-")+"\t"+cell(row["eventId"])); err != nil {
			return err
		}
	}
	if advice != "" {
		_, err := fmt.Fprintln(w, "\n"+advice)
		return err
	}
	return nil
}

// The read API deliberately omits destination and credential details. Offer
// provider-specific checks conditionally without guessing which one was used.
func (s *session) notificationAdvice(code string) string {
	switch code {
	case "credential", "http-401":
		return s.message("Verify the organization notification secret version. For Discord, store the bot token without the Bot prefix or a newline.",
			"조직 알림용 시크릿 버전을 확인하세요. Discord 봇 토큰은 Bot 접두어와 줄바꿈 없이 저장합니다.")
	case "http-403":
		return s.message("Check receiver permissions. For Discord, grant the bot View Channel and Send Messages in the target channel.",
			"수신 권한을 확인하세요. Discord에서는 대상 채널에서 봇에 채널 보기와 메시지 보내기 권한이 필요합니다.")
	case "http-404":
		return s.message("Check the destination. For Discord, verify the channel ID and the bot’s access to that server.",
			"수신 대상을 확인하세요. Discord에서는 채널 ID와 봇의 서버 접근 권한을 확인합니다.")
	case "http-429":
		return s.message("The receiver is rate-limiting delivery. Check the next retry time before creating another test.",
			"수신 측 요청 한도에 도달했습니다. 다음 재시도 시각을 확인한 뒤 시험을 추가하세요.")
	case "timeout", "network", "result-unknown", "lease-expired", "http-408":
		return s.message("Look for the event ID at the receiver before sending a new test. The previous request may have arrived.",
			"이전 요청이 도착했을 수 있습니다. 새 시험 전송 전에 수신 측에서 사건 ID를 찾으세요.")
	default:
		if strings.HasPrefix(code, "http-5") {
			return s.message("Check receiver availability and the next retry time.", "수신 서비스 상태와 다음 재시도 시각을 확인하세요.")
		}
		return s.message("Check the approved HTTPS destination and request format.", "허용된 HTTPS 수신 주소와 요청 형식을 확인하세요.")
	}
}
