package cli

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/previewaccess"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/spf13/cobra"
)

var previewHead = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
var previewToken = regexp.MustCompile(`^[A-Za-z0-9_-]+[.][A-Za-z0-9_-]{86}$`)

func previewMutation(action string) bool {
	return action == "openPreview" || action == "sharePreview" || action == "revokePreview"
}

func (s *session) addPreviewFlags(cmd *cobra.Command, action string) {
	flags := cmd.Flags()
	flags.Int("number", 0, s.message("Reviewed pull request number", "검토한 PR 번호"))
	flags.Int64("generation", 0, s.message("Active preview generation from preview status", "preview status에 표시된 활성 세대"))
	flags.String("head-sha", "", s.message("Full lowercase commit SHA for this generation", "이 세대의 전체 커밋 SHA(소문자)"))
	if action == "revokePreview" {
		flags.String("link-id", "", s.message("Shared link UUID to withdraw", "회수할 공유 링크 UUID"))
		return
	}
	flags.String("link-file", "", s.message("Save the access URL in a new private file. Anyone with this URL can open the preview.", "새 보호 파일에 접속 URL을 저장합니다. URL을 가진 사람은 누구나 프리뷰를 열 수 있습니다."))
	if action == "sharePreview" {
		flags.Int("ttl-seconds", 3600, s.message("Link lifetime in seconds, up to seven days or preview expiry", "공유 시간(초). 최대 7일이며 프리뷰 만료 시 종료됩니다."))
	}
}

func previewBody(cmd *cobra.Command, action string) ([]byte, error) {
	flags := cmd.Flags()
	number, _ := flags.GetInt("number")
	if number <= 0 || number > math.MaxInt32 {
		return nil, invalidOption("number")
	}
	generation, _ := flags.GetInt64("generation")
	if generation < 1 {
		return nil, invalidOption("generation")
	}
	head, _ := flags.GetString("head-sha")
	if !previewHead.MatchString(head) {
		return nil, invalidOption("head-sha")
	}
	switch action {
	case "openPreview":
		return json.Marshal(client.PreviewOpenInput{Number: number, Generation: generation, HeadSha: head})
	case "sharePreview":
		ttl, _ := flags.GetInt("ttl-seconds")
		if ttl < 1 || ttl > int(previewaccess.ShareTTL/time.Second) {
			return nil, invalidOption("ttl-seconds")
		}
		return json.Marshal(client.PreviewShareInput{Number: number, Generation: generation, HeadSha: head, TtlSeconds: ttl})
	default:
		ref, _ := flags.GetString("link-id")
		link, err := requiredID(ref, "--link-id")
		if err != nil {
			return nil, err
		}
		return json.Marshal(client.PreviewRevokeInput{Number: number, Generation: generation, HeadSha: head, LinkRef: link})
	}
}

func previewStatusMatches(status client.PreviewAccessStatus, ids []client.UID) bool {
	if len(ids) != 3 || status.ProjectRef != ids[1] || status.GroupRef != ids[2] || !validate.ApplicationHostname(status.Zone) ||
		status.Targets == nil || len(status.Targets) > previewaccess.MaxRoutes {
		return false
	}
	seen := make(map[int]bool, len(status.Targets))
	for _, item := range status.Targets {
		candidate := previewaccess.Candidate{Project: work.ID(status.ProjectRef), Application: work.ID(item.ApplicationRef), Environment: work.ID(item.EnvironmentRef),
			Host: item.Host, Number: item.Number, Generation: item.Generation, Head: item.HeadSha, Expires: item.ExpiresAt.UnixMicro()}
		if !candidate.Valid(status.Zone) || seen[item.Number] || item.Links == nil || len(item.Links) > 100 || !status.CanShare && len(item.Links) > 0 {
			return false
		}
		seen[item.Number] = true
		for _, link := range item.Links {
			if !nonzeroID(link.Id) || link.ExpiresAt.IsZero() || link.ExpiresAt.After(item.ExpiresAt) {
				return false
			}
		}
	}
	return true
}

func (s *session) previewTarget(ctx context.Context, api client.ClientInterface, link Connection, input request, guard protector, share bool) (client.PreviewAccessTarget, error) {
	var none client.PreviewAccessTarget
	op, ok := workloadOperation(operations, "getPreviewAccess")
	if !ok || len(input.ids) != 3 {
		return none, issue(errcode.PLATFORM001, "response", "")
	}
	params, err := json.Marshal(client.GetPreviewAccessParams{AcceptLanguage: &s.language})
	if err != nil {
		return none, err
	}
	response, err := op.call(ctx, api, request{ids: input.ids, params: params})
	if err != nil {
		return none, executionError(err)
	}
	status, err := credentialResponse[client.PreviewAccessStatus](response, guard)
	if err != nil {
		return none, err
	}
	management, err := url.Parse(link.Origin)
	if err != nil || management.Scheme != "https" || !previewStatusMatches(status, input.ids) || management.Hostname() == status.Zone || strings.HasSuffix(management.Hostname(), "."+status.Zone) {
		return none, issue(errcode.PLATFORM001, "response", "")
	}
	if share && !status.CanShare {
		return none, issue(errcode.AUTH002, "", "")
	}
	var want client.PreviewOpenInput
	if json.Unmarshal(input.body, &want) != nil {
		return none, issue(errcode.CLI001, "body", "")
	}
	for _, candidate := range status.Targets {
		if candidate.Number == want.Number && candidate.Generation == want.Generation && candidate.HeadSha == want.HeadSha && candidate.ExpiresAt.After(s.reviewTime()) {
			return candidate, nil
		}
	}
	return none, issue(errcode.RES002, "", "")
}

func matchesPreviewReply(issued client.IssuedPreviewAccess, input request, target client.PreviewAccessTarget, share bool, now time.Time) bool {
	ids := input.ids
	if !nonzeroID(issued.Id) || issued.GroupRef != ids[2] || issued.ProjectRef != ids[1] || issued.EnvironmentRef != target.EnvironmentRef ||
		issued.Host != target.Host || issued.Number != target.Number || issued.HeadSha != target.HeadSha || issued.Generation != target.Generation ||
		len(issued.Token) > previewaccess.MaxTicket || !previewToken.MatchString(issued.Token) ||
		!issued.ExchangeBefore.After(now) || issued.ExchangeBefore.After(issued.ExpiresAt) || issued.ExpiresAt.After(target.ExpiresAt) {
		return false
	}
	if share {
		var requested client.PreviewShareInput
		if json.Unmarshal(input.body, &requested) != nil || requested.TtlSeconds < 1 || requested.TtlSeconds > int(previewaccess.ShareTTL/time.Second) {
			return false
		}
		return issued.ExchangeBefore.Equal(issued.ExpiresAt) && !issued.ExpiresAt.After(now.Add(time.Duration(requested.TtlSeconds)*time.Second+5*time.Second))
	}
	return !issued.ExchangeBefore.After(now.Add(previewaccess.ExchangeTTL+5*time.Second)) && !issued.ExpiresAt.After(now.Add(previewaccess.MemberTTL+5*time.Second))
}

func (s *session) issuePreview(ctx context.Context, cmd *cobra.Command, op operation, api client.ClientInterface, link Connection, input request, guard protector) error {
	file, err := newSecretOutput(cmd, "link-file")
	if err != nil {
		return err
	}
	defer file.close()
	share := op.ID == "sharePreview"
	target, err := s.previewTarget(ctx, api, link, input, guard, share)
	if err != nil {
		return err
	}
	if err := s.fillMutationProof(ctx, cmd, api, op, &input, guard); err != nil {
		return err
	}
	defer clear(input.params)
	response, err := op.call(ctx, api, input)
	if err != nil {
		return executionError(err)
	}
	guard = append(guard, input.stepUp)
	issued, err := credentialResponse[client.IssuedPreviewAccess](response, guard)
	if err != nil {
		return err
	}
	if !matchesPreviewReply(issued, input, target, share, s.reviewTime()) {
		return issue(errcode.PLATFORM001, "response", "")
	}
	if err := file.write("https://" + target.Host + previewaccess.ExchangePath + "#" + issued.Token); err != nil {
		return err
	}
	return s.writeValue(map[string]any{"id": issued.Id, "host": target.Host, "exchangeBefore": issued.ExchangeBefore, "expiresAt": issued.ExpiresAt,
		"number": target.Number, "generation": target.Generation, "headSha": target.HeadSha}, append(guard, issued.Token))
}

func (s *session) showPreviewResult(action string, input request, data []byte, guard protector) error {
	if action == "revokePreview" {
		var out client.RevokedPreviewAccess
		var want client.PreviewRevokeInput
		if json.Unmarshal(input.body, &want) != nil || json.Unmarshal(data, &out) != nil || out.Id != want.LinkRef || out.RevokedAt.IsZero() {
			return issue(errcode.PLATFORM001, "response", "")
		}
		return s.writeValue(out, guard)
	}
	var status client.PreviewAccessStatus
	if json.Unmarshal(data, &status) != nil || !previewStatusMatches(status, input.ids) {
		return issue(errcode.PLATFORM001, "response", "")
	}
	return s.writeValue(status, guard)
}
