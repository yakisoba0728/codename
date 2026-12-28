package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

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
	for _, delivery := range history {
		row, _ := delivery.(map[string]any)
		if _, err := fmt.Fprintln(w, cell(row["attemptedAt"])+"\t"+cell(row["eventType"])+"\t"+cell(row["attempt"])+"\t"+
			cell(row["status"])+"\t"+first(cell(row["failureCode"]), "-")+"\t"+first(cell(row["nextRetryAt"]), "-")+"\t"+cell(row["eventId"])); err != nil {
			return err
		}
	}
	return nil
}
