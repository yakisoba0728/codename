package identity

import (
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/secretvalue"
	"github.com/codename-dev/codename/internal/platform/work"
)

const invitationPrefix = "cdn_invite_"

// IssueMemberInvitation returns the one-time value only to the issuing
// request. Only its installation- and recipient-bound MAC is persisted.
func (s *Service) IssueMemberInvitation(org, user, project work.ID) (work.ID, secretvalue.Value, work.Digest, error) {
	if org == (work.ID{}) || user == (work.ID{}) || project == (work.ID{}) {
		return work.ID{}, secretvalue.Value{}, work.Digest{}, errcode.REQ006
	}
	invitation, err := s.newID()
	if err != nil {
		return work.ID{}, secretvalue.Value{}, work.Digest{}, err
	}
	token, mac := s.credential(invitationPrefix, s.installation[:], org[:], invitation[:], user[:], project[:])
	return invitation, token, mac, nil
}

func (s *Service) MemberInvitationMAC(org, invitation, user, project work.ID, token secretvalue.Value) (work.Digest, error) {
	mac, err := s.credentialMAC(invitationPrefix, token, s.installation[:], org[:], invitation[:], user[:], project[:])
	if err != nil {
		return work.Digest{}, errcode.AUTH002
	}
	return mac, nil
}
