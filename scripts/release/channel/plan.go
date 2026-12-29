//go:build linux

package main

import (
	"errors"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/codename-dev/codename/internal/platform/update"
)

type plan struct {
	RootSHA256              string     `json:"rootSHA256"`
	PreviousTimestampSHA256 string     `json:"previousTimestampSHA256,omitempty"`
	Generation              int64      `json:"generation"`
	TargetsExpire           time.Time  `json:"targetsExpire"`
	SnapshotExpires         time.Time  `json:"snapshotExpires"`
	TimestampExpires        time.Time  `json:"timestampExpires"`
	Promotion               *promotion `json:"promotion,omitempty"`
	Recall                  *recall    `json:"recall,omitempty"`
}

type promotion struct {
	Source          string    `json:"source"`
	ManifestSHA256  string    `json:"manifestSHA256"`
	Version         string    `json:"version"`
	Channel         string    `json:"channel"`
	Backport        bool      `json:"backport,omitempty"`
	MinSafeVersion  string    `json:"minSafeVersion"`
	ObservedSince   time.Time `json:"observedSince"`
	PublishedAt     time.Time `json:"publishedAt"`
	CompatibleUntil time.Time `json:"compatibleUntil"`
}

type recall struct {
	Channel string `json:"channel"`
	Version string `json:"version"`
	Reason  string `json:"reason"`
}

var (
	rcVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+-rc\.[0-9]+$`)
	commitID  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	fullHash  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func (p plan) validate(now, rootExpiry time.Time, o options) error {
	if p.Generation < 1 || !fullHash.MatchString(p.RootSHA256) {
		return errors.New("invalid generation or root pin")
	}
	if p.Generation == 1 {
		if o.previous != "" || p.PreviousTimestampSHA256 != "" || p.Promotion == nil {
			return errors.New("generation 1 must start with a promotion and no previous repository")
		}
	} else if o.previous == "" || !fullHash.MatchString(p.PreviousTimestampSHA256) {
		return errors.New("previous repository and its timestamp pin required")
	}
	if !p.TimestampExpires.After(now) || p.TimestampExpires.After(p.SnapshotExpires) || p.SnapshotExpires.After(p.TargetsExpire) || p.TargetsExpire.After(rootExpiry) {
		return errors.New("require now < timestamp expiry <= snapshot expiry <= targets expiry <= root expiry")
	}
	if (p.Promotion == nil) != (o.bundle == "") {
		return errors.New("a promotion requires exactly one bundle")
	}
	if p.Promotion != nil {
		if p.Recall != nil {
			return errors.New("separate promotion and recall into distinct generations")
		}
		return p.Promotion.validate(now)
	}
	if p.Recall != nil {
		return p.Recall.validate()
	}
	return nil
}

func (c recall) validate() error {
	if !isChannel(c.Channel) || !update.ValidVersion(c.Version) || c.Reason == "" || utf8.RuneCountInString(c.Reason) > 200 {
		return errors.New("invalid recall")
	}
	for _, r := range c.Reason {
		if r < 32 || r == 127 {
			return errors.New("invalid recall reason")
		}
	}
	return nil
}

func isChannel(name string) bool { return name == "beta" || name == "stable" }

func (p promotion) validate(now time.Time) error {
	if !commitID.MatchString(p.Source) || !fullHash.MatchString(p.ManifestSHA256) {
		return errors.New("invalid candidate source or manifest pin")
	}
	if !isChannel(p.Channel) || !rcVersion.MatchString(p.Version) || !update.ValidVersion(p.Version) {
		return fmt.Errorf("unsupported candidate or destination %s/%s", p.Channel, p.Version)
	}
	if !update.ValidVersion(p.MinSafeVersion) || update.CompareVersion(p.MinSafeVersion, p.Version) > 0 {
		return errors.New("invalid safety floor")
	}
	if !p.CompatibleUntil.After(now) || !p.release(update.Server).ValidFor(p.Channel, update.Server, "linux", "amd64", now) {
		return errors.New("candidate requires 48 hours of observation before publication and a compatibility window")
	}
	return nil
}

func (p promotion) release(component string) update.Release {
	return update.Release{
		Version: p.Version, MinSafeVersion: p.MinSafeVersion, Channel: p.Channel,
		OS: "linux", Arch: "amd64", Component: component,
		ObservedSince: p.ObservedSince.UTC(), PublishedAt: p.PublishedAt.UTC(), CompatibleUntil: p.CompatibleUntil.UTC(),
	}
}
