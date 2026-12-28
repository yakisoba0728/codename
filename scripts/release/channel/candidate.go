//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

type candidate struct {
	files  *os.Root
	sums   map[string]string
	verify update.SignatureVerifier
}

func (r *repository) promote(ctx context.Context, p promotion, verify update.SignatureVerifier) error {
	if verify == nil {
		return errors.New("candidate verifier required")
	}
	files, err := os.OpenRoot(r.o.bundle)
	if err != nil {
		return err
	}
	defer func() { _ = files.Close() }()
	c := candidate{files: files, verify: verify}
	if err = c.open(ctx, r.dir, p); err != nil {
		return err
	}
	for _, component := range []string{update.Server, update.Agent} {
		if err = r.addComponent(ctx, c, p.release(component)); err != nil {
			return fmt.Errorf("%s: %w", component, err)
		}
	}
	return nil
}

// Verify a private copy before using the signed file inventory. This binds
// the release version and source to the two executables and their bundles.
func (c *candidate) open(ctx context.Context, dir string, p promotion) error {
	raw, err := readAt(c.files, "SHA256SUMS", maxMetadata)
	if err != nil {
		return err
	}
	if digest(raw) != p.ManifestSHA256 {
		return errors.New("manifest pin mismatch")
	}
	sig, err := readAt(c.files, "SHA256SUMS.sigstore.json", 1<<20)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, "manifest-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err = writePair(ctx, filepath.Join(tmp, "SHA256SUMS"), raw, sig, c.verify); err != nil {
		return err
	}
	if err = c.inventory(raw); err != nil {
		return err
	}
	for name, want := range map[string]string{"CHANNEL": "rc", "SOURCE_COMMIT": p.Source, "VERSION": p.Version} {
		got, err := c.read(name, 256)
		if err != nil {
			return err
		}
		if string(got) != want+"\n" {
			return fmt.Errorf("unexpected candidate %s", name)
		}
	}
	return nil
}

func (c *candidate) inventory(raw []byte) error {
	c.sums = map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSuffix(string(raw), "\n"), "\n") {
		hash, name, ok := strings.Cut(line, "  ")
		if !ok || !fullHash.MatchString(hash) || !filepath.IsLocal(name) || filepath.Clean(name) != name || c.sums[name] != "" {
			return errors.New("invalid or duplicate checksum entry")
		}
		c.sums[name] = hash
	}
	return nil
}

func (c candidate) read(name string, limit int64) ([]byte, error) {
	want, ok := c.sums[name]
	if !ok {
		return nil, fmt.Errorf("manifest does not cover %s", name)
	}
	data, err := readAt(c.files, name, limit)
	if err != nil {
		return nil, err
	}
	if digest(data) != want {
		return nil, fmt.Errorf("checksum mismatch for %s", name)
	}
	return data, nil
}

func writePair(ctx context.Context, file string, data, signature []byte, verify update.SignatureVerifier) error {
	if err := writeNew(file, data); err != nil {
		return err
	}
	if err := writeNew(file+".sigstore.json", signature); err != nil {
		return err
	}
	return verify(ctx, file, file+".sigstore.json")
}

func (r *repository) addComponent(ctx context.Context, c candidate, release update.Release) error {
	items := r.targets.Signed.Targets
	prefix := targetPrefix(release.Channel, release.Component)
	name := path.Join(prefix, release.Version)
	if items[name] != nil {
		return fmt.Errorf("version already staged: %s", name)
	}
	aliases, err := r.aliases(prefix, release)
	if err != nil {
		return err
	}
	src := "linux-amd64/" + release.Component
	data, err := c.read(src, artifactLimit(src))
	if err != nil {
		return err
	}
	bundle, err := c.read(src+".sigstore.json", 1<<20)
	if err != nil {
		return err
	}
	if err = r.checkPromotion(release, data, bundle); err != nil {
		return err
	}
	file := filepath.Join(r.dir, "targets", name)
	if err = writePair(ctx, file, data, bundle, c.verify); err != nil {
		return err
	}
	custom, err := json.Marshal(release)
	if err != nil {
		return err
	}
	items[name] = target(name, data, custom)
	items[name+".sigstore.json"] = target(name+".sigstore.json", bundle, custom)
	// The version is immutable. Replace aliases only in the new staging
	// directory. A backport must leave the current line untouched.
	for _, alias := range aliases {
		items[alias] = target(alias, data, custom)
		if err := os.WriteFile(filepath.Join(r.dir, "targets", alias), data, 0600); err != nil {
			return err
		}
	}
	return nil
}

func (r *repository) aliases(prefix string, next update.Release) ([]string, error) {
	items := r.targets.Signed.Targets
	line := update.MinorLine(next.Version)
	alias := path.Join(prefix, line)
	latest := path.Join(prefix, "latest")
	if prev := items[alias]; prev != nil {
		if err := checkAdvance(prev, next); err != nil {
			return nil, err
		}
	}
	if r.p.Promotion.Backport {
		current, err := description(items[latest])
		if err != nil {
			return nil, err
		}
		if items[alias] == nil || line != r.previousLine(prefix, current.Version) {
			return nil, errors.New("backports require an existing N-1 minor line")
		}
		return []string{alias}, nil
	}
	if prev := items[latest]; prev != nil {
		if err := checkAdvance(prev, next); err != nil {
			return nil, err
		}
	}
	return []string{alias, latest}, nil
}

// N-1 means the preceding published line, including at a major boundary.
func (r *repository) previousLine(prefix, current string) string {
	var prior string
	for name := range r.targets.Signed.Targets {
		line := path.Base(name)
		if path.Dir(name) != prefix || line != update.MinorLine(line) {
			continue
		}
		if update.CompareVersion(line, update.MinorLine(current)) < 0 && update.CompareVersion(line, prior) > 0 {
			prior = line
		}
	}
	return prior
}

func checkAdvance(item *metadata.TargetFiles, next update.Release) error {
	last, err := description(item)
	if err != nil {
		return err
	}
	if update.CompareVersion(next.Version, last.Version) <= 0 ||
		update.CompareVersion(next.MinSafeVersion, last.MinSafeVersion) < 0 || next.PublishedAt.Before(last.PublishedAt) {
		return errors.New("release version, safety floor or publication time regressed")
	}
	return nil
}

func (r *repository) checkPromotion(release update.Release, data, bundle []byte) error {
	other := "beta"
	if release.Channel == "beta" {
		other = "stable"
	}
	name := path.Join(targetPrefix(other, release.Component), release.Version)
	items := r.targets.Signed.Targets
	if items[name] == nil {
		return nil
	}
	prior, err := description(items[name])
	if err != nil {
		return err
	}
	if prior.Recalled || !matches(items[name], data) || !matches(items[name+".sigstore.json"], bundle) {
		return errors.New("cross-channel promotion requires the same unrecalled binary and signature")
	}
	return nil
}

func matches(item *metadata.TargetFiles, data []byte) bool {
	return item != nil && item.Length == int64(len(data)) && bytes.Equal(item.Hashes["sha256"], hashes(data)["sha256"])
}

func target(name string, data, custom []byte) *metadata.TargetFiles {
	return &metadata.TargetFiles{Path: name, Length: int64(len(data)), Hashes: hashes(data), Custom: new(json.RawMessage(custom))}
}
