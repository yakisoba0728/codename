package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/codename-dev/codename/internal/gen/openapi/client"
	"github.com/codename-dev/codename/internal/platform/errcode"
)

func validInvitation(row client.MemberInvitation) bool {
	if !nonzeroID(row.Id) || !nonzeroID(row.UserRef) || !nonzeroID(row.ProjectRef) || row.Role != "member" ||
		row.Access != "read" || row.CreatedAt.IsZero() || !row.ExpiresAt.After(row.CreatedAt) ||
		row.ExpiresAt.Sub(row.CreatedAt) > 10*time.Minute || !row.Phase.Valid() {
		return false
	}
	if row.Phase == "Pending" {
		return row.Generation == 1
	}
	return row.Generation == 2
}

func validMember(row client.Membership) bool {
	if !nonzeroID(row.UserRef) {
		return false
	}
	if row.Role == "admin" {
		return row.Access == nil && row.ProjectRef == nil && row.Generation == 1 && row.RevokedAt == nil
	}
	if row.Role != "member" || row.ProjectRef == nil || !nonzeroID(*row.ProjectRef) || row.Access == nil || *row.Access != "read" {
		return false
	}
	return row.Generation == 1 && row.RevokedAt == nil || row.Generation == 2 && row.RevokedAt != nil && !row.RevokedAt.IsZero()
}

func membershipReceipt(action string, input request, data []byte) bool {
	if len(input.ids) != 2 {
		return false
	}
	target := input.ids[1]
	if action == "revokeMemberInvitation" {
		var row client.MemberInvitation
		return json.Unmarshal(data, &row) == nil && validInvitation(row) && row.Id == target && row.Phase == "Revoked"
	}
	var row client.Membership
	if json.Unmarshal(data, &row) != nil || !validMember(row) || row.Role != "member" {
		return false
	}
	if action == "revokeMember" {
		return row.UserRef == target && row.RevokedAt != nil
	}
	var accept client.MemberInvitationAcceptance
	return action == "acceptMemberInvitation" && json.Unmarshal(input.body, &accept) == nil &&
		row.RevokedAt == nil && *row.ProjectRef == accept.ProjectRef
}

func (s *session) showMembershipResult(action string, input request, data []byte, guard protector) error {
	switch action {
	case "listMember":
		var page client.MembershipPage
		if json.Unmarshal(data, &page) != nil {
			return issue(errcode.PLATFORM001, "response", "")
		}
		header := s.message("ACCOUNT\tROLE\tPROJECT\tACCESS\tGENERATION\tREVOKED AT", "계정\t역할\t프로젝트\t권한\t세대\t회수 시각")
		return memberTable(s, data, guard, header, page.Items, page.NextPageToken, memberLine)
	case "listMemberInvitation":
		var page client.MemberInvitationPage
		if json.Unmarshal(data, &page) != nil {
			return issue(errcode.PLATFORM001, "response", "")
		}
		header := s.message("INVITATION\tACCOUNT\tPROJECT\tACCESS\tGENERATION\tPHASE\tEXPIRES",
			"초대\t계정\t프로젝트\t권한\t세대\t상태\t만료 시각")
		return memberTable(s, data, guard, header, page.Items, page.NextPageToken, invitationLine)
	default:
		if !membershipReceipt(action, input, data) {
			return issue(errcode.PLATFORM001, "response", "")
		}
		return s.show(data, guard)
	}
}

func memberLine(row client.Membership) (string, bool) {
	if !validMember(row) {
		return "", false
	}
	project, access, revoked := "-", "-", "-"
	if row.ProjectRef != nil {
		project, access = row.ProjectRef.String(), string(*row.Access)
	}
	if row.RevokedAt != nil {
		revoked = row.RevokedAt.UTC().Format(time.RFC3339)
	}
	return fmt.Sprintf("%s\t%s\t%s\t%s\t%d\t%s", row.UserRef, row.Role, project, access, row.Generation, revoked), true
}

func invitationLine(row client.MemberInvitation) (string, bool) {
	if !validInvitation(row) {
		return "", false
	}
	return fmt.Sprintf("%s\t%s\t%s\t%s\t%d\t%s\t%s", row.Id, row.UserRef, row.ProjectRef, row.Access,
		row.Generation, row.Phase, row.ExpiresAt.UTC().Format(time.RFC3339)), true
}

// Validate every row before writing any part of the page, including in the
// machine-readable modes. Keep the opaque continuation available to operators.
func memberTable[T any](s *session, data []byte, guard protector, header string, rows []T, next *string, line func(T) (string, bool)) error {
	if rows == nil {
		return issue(errcode.PLATFORM001, "response", "")
	}
	var buf strings.Builder
	buf.WriteString(header + "\n")
	for _, row := range rows {
		value, ok := line(row)
		if !ok {
			return issue(errcode.PLATFORM001, "response", "")
		}
		buf.WriteString(value + "\n")
	}
	if s.output != "table" {
		return s.show(data, guard)
	}
	if next != nil && *next != "" {
		buf.WriteString("--page-token\t" + cell(*next) + "\n")
	}
	tw := tabwriter.NewWriter(s.Stdout, 0, 0, 2, ' ', 0)
	if _, err := tw.Write([]byte(buf.String())); err != nil || tw.Flush() != nil {
		return issue(errcode.PLATFORM001, "response", "")
	}
	return nil
}
