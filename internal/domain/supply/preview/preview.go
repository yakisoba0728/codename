// Package preview models same-repository GitHub pull request previews
// (F-PRV-001, docs/design/rulings/pr-previews-v04.md): which pull requests get
// a candidate, the candidate generation that fences deploys and cleanups, TTL
// expiry and the reserved names.
package preview

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/domain/supply"
	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/platform/work"
)

// EnvironmentPrefix starts the name of every generated per-pull-request environment.
const EnvironmentPrefix = "preview-pr-"

const (
	DefaultTTL = 72 * time.Hour
	MinTTL     = time.Hour
	MaxTTL     = 30 * 24 * time.Hour
)

var (
	ErrPolicy      = errors.New("preview policy rejected")
	ErrObservation = errors.New("pull request observation rejected")
	// ErrStale marks an observation whose fence is not above the recorded one.
	// Callers treat it as a no-op.
	ErrStale = errors.New("pull request observation is stale")
	ErrName  = errors.New("preview name rejected")
)

type Phase uint8

const (
	Absent Phase = iota
	Active
	Retired
)

type Reason string

const (
	Closed     Reason = "closed"
	Fork       Reason = "fork"
	BaseBranch Reason = "base-branch"
	Expired    Reason = "expired"
	Disabled   Reason = "disabled"
)

type Effect uint8

const (
	NoEffect Effect = iota
	Deploy
	Retire
)

// Policy is the preview configuration of one GitHub source connection.
type Policy struct {
	RepositoryID   int64
	ApprovedBranch string
	TTL            time.Duration
}

func NewPolicy(repositoryID int64, approvedBranch string, ttl time.Duration) (Policy, error) {
	policy := Policy{RepositoryID: repositoryID, ApprovedBranch: approvedBranch, TTL: ttl}
	if !policy.valid() {
		return Policy{}, ErrPolicy
	}
	return policy, nil
}

func (p Policy) valid() bool {
	return p.RepositoryID > 0 && p.ApprovedBranch != "" && p.TTL >= MinTTL && p.TTL <= MaxTTL
}

// Observation is a pull request as re-read from the provider after a verified
// delivery or poll. Fence is the lookup fence taken before the read, so a read
// begun later has a higher fence. At is when the read completed.
type Observation struct {
	Fence            work.Generation
	Number           int
	Open             bool
	BaseRepositoryID int64
	// HeadRepositoryID is zero when the head repository no longer exists.
	HeadRepositoryID int64
	BaseBranch       string
	Head             string
	At               time.Time
}

// State is the recorded preview of one pull request. Generation counts the
// candidates created so far and never decreases.
type State struct {
	Number     int
	Phase      Phase
	Generation uint64
	Head       string
	Reason     Reason
	Fence      work.Generation
	ExpiresAt  time.Time
}

// Intent is the work a transition asks for. Deploy and Retire carry the
// generation that fences them. NoEffect carries the refusal reason, if any.
type Intent struct {
	Effect     Effect
	Number     int
	Generation uint64
	Head       string
	Reason     Reason
}

// Observe applies a provider observation. A new candidate gets the next
// generation; an ineligible pull request retires the active candidate.
func (p Policy) Observe(state State, observed Observation) (State, Intent, error) {
	if !p.valid() || !p.acceptable(state, observed) {
		return state, Intent{}, ErrObservation
	}
	if observed.Fence <= state.Fence {
		return state, Intent{}, ErrStale
	}
	next := state
	next.Number, next.Fence = observed.Number, observed.Fence
	none := Intent{Number: observed.Number}
	if reason := p.ineligible(observed); reason != "" {
		none.Reason = reason
		if state.Phase == Absent {
			return next, none, nil
		}
		next.Phase, next.Reason = Retired, reason
		if state.Phase == Retired {
			return next, none, nil
		}
		return next, Intent{Effect: Retire, Number: observed.Number, Generation: state.Generation, Reason: reason}, nil
	}
	if state.Head == observed.Head && (state.Phase == Active || state.Phase == Retired && state.Reason == Expired) {
		return next, none, nil
	}
	next.Phase, next.Reason, next.Head = Active, "", observed.Head
	next.Generation++
	next.ExpiresAt = observed.At.Add(p.TTL)
	return next, Intent{Effect: Deploy, Number: observed.Number, Generation: next.Generation, Head: observed.Head}, nil
}

func (p Policy) acceptable(state State, observed Observation) bool {
	return observed.Fence != 0 && validNumber(observed.Number) && (state.Number == 0 || state.Number == observed.Number) &&
		!observed.At.IsZero() && observed.BaseRepositoryID == p.RepositoryID && observed.HeadRepositoryID >= 0 &&
		observed.BaseBranch != "" && supply.ValidCommit(observed.Head)
}

func (p Policy) ineligible(observed Observation) Reason {
	switch {
	case !observed.Open:
		return Closed
	case observed.HeadRepositoryID != observed.BaseRepositoryID:
		return Fork
	case observed.BaseBranch != p.ApprovedBranch:
		return BaseBranch
	}
	return ""
}

// Expire retires the candidate of the given generation once its TTL has
// passed. A timer armed for an earlier generation has no effect.
func Expire(state State, generation uint64, now time.Time) (State, Intent) {
	if state.Phase != Active || state.Generation != generation || now.Before(state.ExpiresAt) {
		return state, Intent{Number: state.Number}
	}
	state.Phase, state.Reason = Retired, Expired
	return state, Intent{Effect: Retire, Number: state.Number, Generation: generation, Reason: Expired}
}

// Current reports whether a deploy intent still describes the live candidate.
// A late deploy of a superseded or retired candidate must not be applied.
func Current(state State, deploy Intent) bool {
	return deploy.Effect == Deploy && state.Phase == Active && state.Number == deploy.Number &&
		state.Generation == deploy.Generation && state.Head == deploy.Head
}

// Removes reports whether a retire intent may remove a resource labelled with
// the given pull request and candidate generation. Candidates created after
// the retirement have higher generations and stay out of its reach.
func Removes(retire Intent, number int, generation uint64) bool {
	return retire.Effect == Retire && number == retire.Number && generation != 0 && generation <= retire.Generation
}

// Admits reports whether a transition fits the group's concurrent preview
// limit. Only a deploy that activates a preview counts against it.
func Admits(before State, intent Intent, active, limit int) bool {
	return intent.Effect != Deploy || before.Phase == Active || active < limit
}

func EnvironmentName(number int) (string, error) {
	if !validNumber(number) {
		return "", ErrName
	}
	return EnvironmentPrefix + strconv.Itoa(number), nil
}

// Hostname returns the single-label preview host under zone. A label over 63
// characters is refused rather than truncated, so two applications never
// share a host.
func Hostname(number int, application, zone string) (string, error) {
	app, err := validate.DNSName(application)
	if !validNumber(number) || err != nil || app != application || strings.Contains(app, ".") {
		return "", ErrName
	}
	host := "pr-" + strconv.Itoa(number) + "-" + app + "-preview." + zone
	if !validate.ApplicationHostname(host) {
		return "", ErrName
	}
	return host, nil
}

func validNumber(number int) bool {
	return number > 0 && number <= math.MaxInt32
}
