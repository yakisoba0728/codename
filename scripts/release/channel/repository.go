//go:build linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/codename-dev/codename/internal/platform/update"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

type targetsDoc = metadata.Metadata[metadata.TargetsType]

type repository struct {
	o               options
	p               plan
	root            *trustRoot
	dir             string
	targets         *targetsDoc
	previousTargets []byte
}

func (o options) stage(ctx context.Context, p plan, now time.Time, verify update.SignatureVerifier) error {
	root, raw, err := readRoot(o.root, p.RootSHA256, now)
	if err != nil {
		return err
	}
	if err = p.validate(now, root.Signed.Expires, o); err != nil {
		return err
	}
	out, err := filepath.Abs(o.out)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(out), ".channel-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	r := repository{o: o, p: p, root: root, dir: tmp, targets: metadata.Targets(p.TargetsExpire.UTC())}
	if err = r.prepare(ctx, verify, now); err != nil {
		return err
	}
	if err = r.sealMetadata(raw); err != nil {
		return err
	}
	if err = newPath(out); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}

func (r *repository) prepare(ctx context.Context, verify update.SignatureVerifier, now time.Time) error {
	if r.o.previous != "" {
		if err := r.inherit(); err != nil {
			return err
		}
	}
	if r.p.Promotion == nil && r.p.Recall == nil && r.p.TargetsExpire.Equal(r.targets.Signed.Expires) {
		// Online snapshot/timestamp renewal must not require the offline
		// targets key when every byte of targets.json remains unchanged.
		return nil
	}
	r.previousTargets = nil
	r.targets.Signed.Version = r.p.Generation
	r.targets.Signed.Expires = r.p.TargetsExpire.UTC()
	if c := r.p.Recall; c != nil {
		return r.recall(*c, now)
	}
	if p := r.p.Promotion; p != nil {
		return r.promote(ctx, *p, verify)
	}
	return nil
}

func link(version int64, raw []byte) *metadata.MetaFiles {
	return &metadata.MetaFiles{Version: version, Length: int64(len(raw)), Hashes: hashes(raw)}
}

func hashes(data []byte) metadata.Hashes {
	h := sha256.Sum256(data)
	return metadata.Hashes{"sha256": h[:]}
}

func (r *repository) sealMetadata(rootBytes []byte) error {
	t := r.previousTargets
	if t == nil {
		var err error
		t, err = seal(r.o, r.root, metadata.TARGETS, r.targets)
		if err != nil {
			return err
		}
	}
	snapshot := metadata.Snapshot(r.p.SnapshotExpires.UTC())
	snapshot.Signed.Version = r.p.Generation
	snapshot.Signed.Meta["targets.json"] = link(r.targets.Signed.Version, t)
	s, err := seal(r.o, r.root, metadata.SNAPSHOT, snapshot)
	if err != nil {
		return err
	}
	stamp := metadata.Timestamp(r.p.TimestampExpires.UTC())
	stamp.Signed.Version = r.p.Generation
	stamp.Signed.Meta["snapshot.json"] = link(r.p.Generation, s)
	ts, err := seal(r.o, r.root, metadata.TIMESTAMP, stamp)
	if err != nil {
		return err
	}
	for name, raw := range map[string][]byte{"root.json": rootBytes, "metadata/targets.json": t, "metadata/snapshot.json": s, "metadata/timestamp.json": ts} {
		if len(raw) > maxMetadata {
			return fmt.Errorf("metadata too large: %s", name)
		}
		if err = writeNew(filepath.Join(r.dir, name), raw); err != nil {
			return err
		}
	}
	return nil
}

func readRole[T metadata.Roles](dir *os.Root, root *trustRoot, doc *metadata.Metadata[T], role string) ([]byte, error) {
	data, err := readAt(dir, "metadata/"+role+".json", maxMetadata)
	if err != nil {
		return nil, err
	}
	if _, err = doc.FromBytes(data); err != nil {
		return nil, err
	}
	if err = root.VerifyDelegate(role, doc); err != nil {
		return nil, err
	}
	return data, nil
}

func (r *repository) inherit() error {
	old, err := os.OpenRoot(r.o.previous)
	if err != nil {
		return err
	}
	defer func() { _ = old.Close() }()
	ts := metadata.Timestamp()
	raw, err := readRole(old, r.root, ts, metadata.TIMESTAMP)
	if err != nil {
		return err
	}
	if digest(raw) != r.p.PreviousTimestampSHA256 || ts.Signed.Version != r.p.Generation-1 {
		return errors.New("previous timestamp pin or generation mismatch")
	}
	snapshot := metadata.Snapshot()
	data, err := readRole(old, r.root, snapshot, metadata.SNAPSHOT)
	if err != nil {
		return err
	}
	if err = checkLink(ts.Signed.Meta["snapshot.json"], snapshot.Signed.Version, data); err != nil {
		return err
	}
	t, err := readRole(old, r.root, r.targets, metadata.TARGETS)
	if err != nil {
		return err
	}
	if err = checkLink(snapshot.Signed.Meta["targets.json"], r.targets.Signed.Version, t); err != nil {
		return err
	}
	if snapshot.Signed.Version != ts.Signed.Version || r.targets.Signed.Version > snapshot.Signed.Version || r.targets.Signed.Delegations != nil {
		return errors.New("unsupported metadata lineage")
	}
	r.previousTargets = t
	for name, item := range r.targets.Signed.Targets {
		if err = r.inheritFile(old, name, item); err != nil {
			return err
		}
	}
	return nil
}

func checkLink(l *metadata.MetaFiles, version int64, raw []byte) error {
	if l == nil || l.Version != version || l.Length != int64(len(raw)) || len(l.Hashes["sha256"]) != sha256.Size {
		return errors.New("invalid metadata link")
	}
	return l.VerifyLengthHashes(raw)
}

func (r *repository) inheritFile(old *os.Root, name string, item *metadata.TargetFiles) error {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || item == nil || item.Length <= 0 || len(item.Hashes["sha256"]) != sha256.Size {
		return fmt.Errorf("invalid previous target %q", name)
	}
	data, err := readAt(old, "targets/"+name, artifactLimit(name))
	if err != nil {
		return err
	}
	if err = item.VerifyLengthHashes(data); err != nil {
		return err
	}
	return writeNew(filepath.Join(r.dir, "targets", name), data)
}

func targetPrefix(channel, component string) string {
	return path.Join(channel, "linux", "amd64", component)
}

func description(file *metadata.TargetFiles) (update.Release, error) {
	var release update.Release
	if file == nil || file.Custom == nil {
		return release, errors.New("missing release metadata")
	}
	err := decode(*file.Custom, &release)
	return release, err
}

func (r *repository) recall(c recall, now time.Time) error {
	for _, component := range []string{update.Server, update.Agent} {
		base := targetPrefix(c.Channel, component)
		line := update.MinorLine(c.Version)
		for _, suffix := range []string{c.Version, c.Version + ".sigstore.json", line, "latest"} {
			name := path.Join(base, suffix)
			if err := c.mark(r.targets.Signed.Targets[name], component, suffix == line || suffix == "latest", now); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	return nil
}

func (c recall) mark(item *metadata.TargetFiles, component string, alias bool, now time.Time) error {
	release, err := description(item)
	if err != nil {
		return err
	}
	if alias && release.Version != c.Version {
		return nil
	}
	if release.Version != c.Version || release.Recalled {
		return errors.New("unexpected or already recalled version")
	}
	release.Recalled, release.RecallReason = true, c.Reason
	if !release.ValidFor(c.Channel, component, "linux", "amd64", now) {
		return errors.New("recall violates client policy")
	}
	raw, err := json.Marshal(release)
	if err != nil {
		return err
	}
	item.Custom = new(json.RawMessage(raw))
	return nil
}

func artifactLimit(name string) int64 {
	if strings.HasSuffix(name, ".sigstore.json") {
		return 1 << 20
	}
	return 256 << 20
}
