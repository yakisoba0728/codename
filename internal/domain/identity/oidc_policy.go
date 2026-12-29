package identity

import (
	"context"
	"net/netip"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports"
)

// LoginPath describes the actual listener and socket peer. Forwarding headers
// cannot establish a private path. A missing attestation fails closed.
type LoginPath struct {
	Origin, Profile, Termination string
	Peer                         netip.Addr
}

type loginPathKey struct{}

func WithLoginPath(ctx context.Context, path LoginPath) context.Context {
	return context.WithValue(ctx, loginPathKey{}, path)
}

func loginPath(ctx context.Context) LoginPath {
	path, _ := ctx.Value(loginPathKey{}).(LoginPath)
	return path
}

func (path LoginPath) private(p OIDCPolicy) bool {
	if path.Origin != p.Origin || path.Profile != p.Profile || !strings.HasPrefix(path.Origin, "https://") || path.Termination != "local" {
		return false
	}
	peer := path.Peer.Unmap()
	switch path.Profile {
	case "local":
		return peer.IsLoopback()
	case "lan":
		return peer.IsPrivate() || peer.IsLoopback()
	}
	return false
}

func passwordPath(ctx context.Context, rows Rows, id model.SubjectID) (bool, error) {
	p, err := rows.OIDCPolicy(ctx, false)
	if err != nil {
		return false, err
	}
	if p.Issuer == "" {
		return false, nil
	}
	if p.EmergencyAdmin != id {
		if p.PasswordDisabled {
			return false, errcode.AUTH001
		}
		return false, nil
	}
	// Deliberately independent of discovery, signing keys and even a stale
	// provider generation: the emergency account must survive an IdP outage.
	if !loginPath(ctx).private(p) {
		return false, errcode.AUTH001
	}
	origin, err := rows.PasskeyOrigin(ctx, id)
	if err != nil {
		return false, err
	}
	if origin != p.Origin {
		return false, errcode.AUTH001
	}
	return true, nil
}

type OIDCStatus struct {
	Available, PasswordDisabled bool
}

func (s *Service) OIDCStatus(ctx context.Context) (OIDCStatus, error) {
	var status OIDCStatus
	err := s.store.InIdentityTx(ctx, s.installation, func(ctx context.Context, rows Rows) error {
		p, err := rows.OIDCPolicy(ctx, false)
		if err != nil {
			return err
		}
		status = OIDCStatus{Available: p.Current && p.Issuer != "" && loginPath(ctx).private(p), PasswordDisabled: p.PasswordDisabled}
		return nil
	})
	return status, err
}

type OIDCSettings struct {
	Generation                                              int64
	Issuer, ClientID, CurrentAccount, EmergencyAccount      string
	Available, Configurable, Confidential, PasswordDisabled bool
	Mappings                                                []OIDCMapping
	LatestEmergency                                         time.Time
}

type OIDCMapping struct {
	ID             work.ID
	Account        string
	Linked, Active bool
}

func (s *Service) oidcAdmin(ctx context.Context, rows Rows, session ports.HumanSession, change bool) (OIDCPolicy, User, error) {
	p, err := rows.OIDCPolicy(ctx, change)
	if err != nil {
		return p, User{}, err
	}
	user, err := liveSession(ctx, rows, session, s.clock.Now())
	if err != nil {
		return p, User{}, err
	}
	origin, err := rows.PasskeyOrigin(ctx, user.ID)
	if err != nil {
		return p, User{}, err
	}
	if origin == "" || origin != p.Origin || origin != loginPath(ctx).Origin || len(user.TOTPCiphertext) == 0 || user.PasswordPHC == "" {
		return p, User{}, errcode.AUTH002
	}
	return p, user, nil
}

func (s *Service) OIDCSettings(ctx context.Context, session ports.HumanSession) (OIDCSettings, error) {
	var settings OIDCSettings
	err := s.store.InIdentityTx(ctx, s.installation, func(ctx context.Context, rows Rows) error {
		p, admin, err := s.oidcAdmin(ctx, rows, session, false)
		if err != nil {
			return err
		}
		settings = OIDCSettings{Generation: p.Generation, CurrentAccount: admin.Account, Issuer: p.Issuer, ClientID: p.ClientID, Available: p.Current,
			Configurable: loginPath(ctx).private(p), Confidential: len(p.SealedSecret) > 0, PasswordDisabled: p.PasswordDisabled}
		settings.LatestEmergency, err = rows.LatestEmergencyNotice(ctx)
		if err != nil || p.Issuer == "" {
			return err
		}
		emergency, err := rows.User(ctx, p.EmergencyAdmin)
		if err != nil {
			return err
		}
		settings.EmergencyAccount = emergency.Account
		settings.Mappings, err = displayMappings(ctx, rows)
		return err
	})
	if err != nil {
		return OIDCSettings{}, err
	}
	return settings, nil
}

func displayMappings(ctx context.Context, rows Rows) ([]OIDCMapping, error) {
	links, err := rows.OIDCLinks(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]OIDCMapping, len(links))
	for i, link := range links {
		user, err := rows.User(ctx, link.UserID)
		if err != nil {
			return nil, err
		}
		member, err := rows.OIDCMember(ctx, link.UserID)
		if err != nil {
			return nil, err
		}
		result[i] = OIDCMapping{ID: link.ID, Account: user.Account, Linked: link.Linked,
			Active: member && active(user, user.CredentialGeneration) && len(user.TOTPCiphertext) > 0}
	}
	return result, nil
}
