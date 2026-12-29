// Package previewaccess defines the signed, purpose-bound messages shared by
// the preview signer and one enrolled edge. It has no network or database API.
package previewaccess

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

const (
	StateFilename = "preview-access.v1"
	ExchangePath  = "/.well-known/codename/preview/exchange"
	Cookie        = "__Host-codename-preview"
	Member        = "member"
	Share         = "share"
	ExchangeTTL   = time.Minute
	MemberTTL     = 12 * time.Hour
	ShareTTL      = 7 * 24 * time.Hour
	StateTTL      = time.Minute
	MaxTicket     = 4096
	MaxState      = 4 << 20
	MaxRoutes     = 100
)

var (
	ErrDenied   = errors.New("preview access denied")
	ErrConflict = errors.New("conflicting signed preview revocation state")
	ErrStale    = errors.New("superseded preview revocation state")
)

// Scope is provisioned independently on the API, signer and edge. One edge
// journal is authoritative for a group's single-use member exchanges.
type Scope struct {
	Installation work.ID `json:"installationId"`
	Organization work.ID `json:"orgId"`
	Group        work.ID `json:"groupId"`
	Agent        work.ID `json:"agentId"`
	Enrollment   int64   `json:"enrollmentGeneration"`
	Zone         string  `json:"zone"`
}

func (s Scope) Valid() bool {
	return s.Installation != (work.ID{}) && s.Organization != (work.ID{}) && s.Group != (work.ID{}) &&
		s.Agent != (work.ID{}) && s.Enrollment > 0 && validate.ApplicationHostname(s.Zone)
}

// Integer timestamps on this wire are Unix microseconds. No expiry is
// extended by decoding or exchanging a credential.
type Candidate struct {
	Project     work.ID `json:"projectId"`
	Environment work.ID `json:"environmentId"`
	Application work.ID `json:"applicationId"`
	Number      int     `json:"number"`
	Generation  int64   `json:"generation"`
	Head        string  `json:"headSha"`
	Host        string  `json:"host"`
	Expires     int64   `json:"expiresAt"`
}

func (c Candidate) Valid(zone string) bool {
	if c.Project == (work.ID{}) || c.Environment == (work.ID{}) || c.Application == (work.ID{}) ||
		c.Number <= 0 || c.Number > 2147483647 || c.Generation <= 0 || c.Expires <= 0 ||
		len(c.Head) != 40 && len(c.Head) != 64 || strings.ToLower(c.Head) != c.Head {
		return false
	}
	if _, err := hex.DecodeString(c.Head); err != nil {
		return false
	}
	app, ok := strings.CutPrefix(c.Host, "pr-"+strconv.Itoa(c.Number)+"-")
	label, match := strings.CutSuffix(app, "-preview."+zone)
	canonical, err := validate.DNSName(label)
	return ok && match && err == nil && canonical == label && !strings.Contains(label, ".") && validate.ApplicationHostname(c.Host)
}

type Ticket struct {
	Scope          Scope     `json:"scope"`
	Candidate      Candidate `json:"candidate"`
	Trust          int64     `json:"trustGeneration"`
	ID             work.ID   `json:"id"`
	Subject        work.ID   `json:"subjectId,omitzero"`
	Kind           string    `json:"kind"`
	Issued         int64     `json:"issuedAt"`
	ExchangeBefore int64     `json:"exchangeBefore"`
	Expires        int64     `json:"expiresAt"`
}

func (t Ticket) Valid() bool {
	if !t.Scope.Valid() || !t.Candidate.Valid(t.Scope.Zone) || t.Trust <= 0 || t.ID == (work.ID{}) ||
		t.Issued <= 0 || t.ExchangeBefore <= t.Issued ||
		t.ExchangeBefore > t.Expires || t.Expires > t.Candidate.Expires {
		return false
	}
	switch t.Kind {
	case Member:
		return t.Subject != (work.ID{}) && t.ExchangeBefore-t.Issued <= ExchangeTTL.Microseconds() && t.Expires-t.Issued <= MemberTTL.Microseconds()
	case Share:
		return t.Subject == (work.ID{}) && t.ExchangeBefore == t.Expires && t.Expires-t.Issued <= ShareTTL.Microseconds()
	default:
		return false
	}
}

// Route is built from a current, independently verified signed Docker serving
// report. The edge also checks its own provisioned peer allowlist.
type Route struct {
	Candidate Candidate      `json:"candidate"`
	Revision  work.ID        `json:"revisionId"`
	Backend   netip.AddrPort `json:"backend"`
	Until     int64          `json:"validUntil"`
	Active    []work.ID      `json:"active"`
}

type State struct {
	Scope    Scope     `json:"scope"`
	Trust    int64     `json:"trustGeneration"`
	Sequence int64     `json:"sequence"`
	Issued   int64     `json:"issuedAt"`
	Revoked  []work.ID `json:"revoked"`
	Routes   []Route   `json:"routes"`
}

func compareIDs(a, b work.ID) int {
	return strings.Compare(a.String(), b.String())
}

func sortedIDs(ids []work.ID) bool {
	for i, id := range ids {
		if id == (work.ID{}) || i > 0 && compareIDs(ids[i-1], id) >= 0 {
			return false
		}
	}
	return true
}

func (s State) valid() bool {
	if !s.Scope.Valid() || s.Trust <= 0 || s.Sequence < 0 || s.Issued <= 0 || len(s.Routes) > MaxRoutes ||
		!sortedIDs(s.Revoked) || len(s.Revoked) > 0 && s.Sequence == 0 {
		return false
	}
	hosts := make(map[string]bool)
	active := make(map[work.ID]bool)
	for _, r := range s.Routes {
		if !r.Candidate.Valid(s.Scope.Zone) || hosts[r.Candidate.Host] || r.Revision == (work.ID{}) ||
			!validate.PrivateBackendIP(r.Backend.Addr()) || r.Backend.Port() == 0 ||
			r.Until <= s.Issued || r.Until > r.Candidate.Expires || !sortedIDs(r.Active) {
			return false
		}
		hosts[r.Candidate.Host] = true
		for _, id := range r.Active {
			if _, found := slices.BinarySearchFunc(s.Revoked, id, compareIDs); found || active[id] {
				return false
			}
			active[id] = true
		}
	}
	return true
}

// Floor persists the immutable revocation set separately from the short-lived
// serving evidence. Renewing a lease does not change the revocation digest.
type Floor struct {
	Trust, Sequence, Issued int64
	Digest                  [sha256.Size]byte
}

func (s State) Floor() Floor {
	hash := sha256.New()
	for _, id := range s.Revoked {
		_, _ = hash.Write(id[:])
	}
	floor := Floor{Trust: s.Trust, Sequence: s.Sequence, Issued: s.Issued}
	copy(floor.Digest[:], hash.Sum(nil))
	return floor
}

func (f Floor) Check(old Floor) error {
	switch {
	case f.Trust < old.Trust || f.Trust == old.Trust && f.Sequence < old.Sequence:
		return ErrStale
	case f.Trust == old.Trust && f.Sequence == old.Sequence && f.Digest != old.Digest:
		return ErrConflict
	case f.Trust == old.Trust && f.Sequence == old.Sequence && f.Issued < old.Issued:
		return ErrStale
	default:
		return nil
	}
}

func (s State) Deadline(received time.Time) time.Time {
	return received.Add(min(StateTTL, time.UnixMicro(s.Issued).Add(StateTTL).Sub(received)))
}

func (s State) Allows(t Ticket, now time.Time) (Route, bool) {
	if t.Scope != s.Scope || t.Trust != s.Trust || t.Expires <= now.UnixMicro() ||
		t.Issued > s.Issued || s.Issued <= now.Add(-StateTTL).UnixMicro() {
		return Route{}, false
	}
	for _, r := range s.Routes {
		if r.Candidate == t.Candidate && now.UnixMicro() < r.Until {
			_, ok := slices.BinarySearchFunc(r.Active, t.ID, compareIDs)
			return r, ok
		}
	}
	return Route{}, false
}
