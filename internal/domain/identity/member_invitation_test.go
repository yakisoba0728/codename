package identity_test

import (
	"testing"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

func TestMemberInvitationBoundToAccountProjectAndOrganization(t *testing.T) {
	f := newFixture(t)
	org, user, project := work.ID{2}, work.ID{3}, work.ID{4}
	id, token, expected, err := f.svc.IssueMemberInvitation(org, user, project)
	check(t, err, nil)
	defer token.Destroy()
	got, err := f.svc.MemberInvitationMAC(org, id, user, project, token)
	check(t, err, nil)
	if expected == (work.Digest{}) || got != expected {
		t.Fatal("issued invitation MAC cannot be verified")
	}
	for i := range 4 {
		binding := []work.ID{org, id, user, project}
		binding[i][15] ^= 1
		other, err := f.svc.MemberInvitationMAC(binding[0], binding[1], binding[2], binding[3], token)
		check(t, err, nil)
		if other == expected {
			t.Fatalf("binding %d ignored", i)
		}
	}
	_, err = f.svc.MemberInvitationMAC(org, id, user, project, secret(t, "cdn_invite_invalid"))
	check(t, err, errcode.AUTH002)
}
