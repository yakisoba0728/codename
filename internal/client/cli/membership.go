package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/spf13/cobra"
)

func membershipMutation(action string) bool {
	switch action {
	case "createMemberInvitation", "acceptMemberInvitation", "revokeMemberInvitation", "revokeMember":
		return true
	default:
		return false
	}
}

func (s *session) addMembershipFlags(cmd *cobra.Command, action string) {
	flags := cmd.Flags()
	if action == "createMemberInvitation" {
		flags.String("user-id", "", s.message("Existing account UUID", "초대받을 기존 사용자 계정 UUID"))
		flags.String("invite-file", "", s.message("Write the one-time invitation code to a new private file", "일회용 초대 코드를 새 보호 파일에 기록"))
		flags.Int64("base-generation", 0, s.message("Reviewed project generation", "검토한 프로젝트 세대"))
	} else {
		flags.Int64("base-generation", 1, s.message("Reviewed invitation or membership generation", "검토한 초대 또는 멤버십 세대"))
	}
	if action == "acceptMemberInvitation" {
		flags.String("invite-file", "", s.message("Read the one-time invitation code from a private file", "보호 파일에서 일회용 초대 코드 읽기"))
	}
	if action == "createMemberInvitation" || action == "acceptMemberInvitation" {
		flags.String("project-id", "", s.message("UUID of the single project to read", "조회할 단일 프로젝트 UUID"))
	}
}

func validInvitationCode(value string) bool {
	encoded, ok := strings.CutPrefix(value, "cdn_invite_")
	if !ok || len(encoded) != 43 {
		return false
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	defer clear(data)
	return err == nil && len(data) == 32
}

func membershipBody(cmd *cobra.Command, action string) ([]byte, error) {
	flags := cmd.Flags()
	base, _ := flags.GetInt64("base-generation")
	if base < 1 || action != "createMemberInvitation" && base != 1 {
		return nil, invalidOption("base-generation")
	}
	if action == "revokeMemberInvitation" || action == "revokeMember" {
		return json.Marshal(client.BaseGeneration{BaseGeneration: 1})
	}
	value, _ := flags.GetString("project-id")
	project, err := requiredID(value, "--project-id")
	if err != nil {
		return nil, err
	}
	if action == "createMemberInvitation" {
		raw, _ := flags.GetString("user-id")
		user, err := requiredID(raw, "--user-id")
		if err != nil {
			return nil, err
		}
		return json.Marshal(client.MemberInvitationInput{Access: "read", Role: "member", UserRef: user, ProjectRef: project, BaseGeneration: base})
	}
	code, err := privateInput(cmd, "invite-file", 56)
	if err != nil {
		return nil, err
	}
	if !validInvitationCode(code) {
		return nil, invalidOption("invite-file")
	}
	return json.Marshal(client.MemberInvitationAcceptance{ProjectRef: project, BaseGeneration: base, Token: &code})
}

func protectInvitation(guard protector, body []byte) protector {
	var invite client.MemberInvitationAcceptance
	if json.Unmarshal(body, &invite) == nil && invite.Token != nil {
		return append(guard, *invite.Token)
	}
	return guard
}

func (s *session) issueMemberInvitation(ctx context.Context, cmd *cobra.Command, op operation, api client.ClientInterface, input request, guard protector) error {
	file, err := newSecretOutput(cmd, "invite-file")
	if err != nil {
		return err
	}
	defer file.close()
	if err := s.fillMutationProof(ctx, cmd, api, op, &input, guard); err != nil {
		return err
	}
	defer clear(input.params)
	response, err := op.call(ctx, api, input)
	if err != nil {
		return executionError(err)
	}
	guard = append(guard, input.stepUp)
	issued, err := credentialResponse[client.IssuedMemberInvitation](response, guard)
	if err != nil {
		return err
	}
	var expected client.MemberInvitationInput
	v := issued.Invitation
	if json.Unmarshal(input.body, &expected) != nil || !validInvitationCode(issued.Token) || !nonzeroID(v.Id) ||
		v.ProjectRef != expected.ProjectRef || v.UserRef != expected.UserRef || v.Generation != 1 || v.Role != "member" ||
		v.Phase != "Pending" || v.Access != "read" || !v.ExpiresAt.After(v.CreatedAt) {
		return issue(errcode.PLATFORM001, "response", "")
	}
	if err := file.write(issued.Token); err != nil {
		return err
	}
	metadata, err := json.Marshal(v)
	if err != nil {
		return issue(errcode.PLATFORM001, "response", "")
	}
	return s.show(metadata, append(guard, issued.Token))
}
