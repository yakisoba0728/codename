package docker

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/codename-dev/codename/internal/platform/work"
	"github.com/codename-dev/codename/internal/ports/runtime"
)

const (
	// volumeRoot is where a helper container mounts the volume, so Docker's
	// archive API names every entry under this directory.
	volumeRoot       = "cn-volume"
	volumeMount      = "/" + volumeRoot
	maxVolumeEntries = 1 << 20
	// maxVolumeNameBytes bounds the path names kept in memory, which the entry
	// count and the archive size alone do not.
	maxVolumeNameBytes = 16 << 20
	xattrRecord        = "SCHILY.xattr."
)

// inspectVolumeArchive reads a whole volume archive and returns its evidence.
// Only regular files, directories, symlinks and hard links inside the volume
// root are accepted, and no entry may pass through a symlink. Entry order and
// modification times do not change the digest.
func inspectVolumeArchive(ctx context.Context, archive io.Reader, claim work.ID) (runtime.VolumeEvidence, error) {
	reader := tar.NewReader(archive)
	entries := map[string]work.Digest{}
	symlinks := map[string]bool{}
	nameBytes := 0
	for {
		if err := ctx.Err(); err != nil {
			return runtime.VolumeEvidence{}, err
		}
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || len(entries) >= maxVolumeEntries {
			return runtime.VolumeEvidence{}, policy()
		}
		name, ok := volumeEntryName(header.Name)
		if _, seen := entries[name]; !ok || seen || throughSymlink(name, symlinks) {
			return runtime.VolumeEvidence{}, policy()
		}
		if nameBytes += len(name); nameBytes > maxVolumeNameBytes {
			return runtime.VolumeEvidence{}, policy()
		}
		digest, err := volumeEntryDigest(header, name, reader, entries)
		if err != nil {
			return runtime.VolumeEvidence{}, err
		}
		entries[name] = digest
		if header.Typeflag == tar.TypeSymlink {
			symlinks[name] = true
		}
	}
	// Docker ends an archive with zero blocks the tar reader may leave unread.
	if _, err := io.Copy(io.Discard, archive); err != nil {
		return runtime.VolumeEvidence{}, policy()
	}
	if _, ok := entries["."]; !ok {
		return runtime.VolumeEvidence{}, policy()
	}
	content := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		digest := entries[name]
		writeField(content, name)
		content.Write(digest[:])
	}
	evidence := runtime.VolumeEvidence{Claim: claim, Entries: int64(len(entries))}
	content.Sum(evidence.Content[:0])
	return evidence, nil
}

func volumeEntryName(raw string) (string, bool) {
	name := strings.TrimSuffix(raw, "/")
	if name == volumeRoot {
		return ".", true
	}
	rest, ok := strings.CutPrefix(name, volumeRoot+"/")
	return rest, ok && rest != "." && fs.ValidPath(rest)
}

func throughSymlink(name string, symlinks map[string]bool) bool {
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		if symlinks[parent] {
			return true
		}
	}
	return false
}

func volumeEntryDigest(header *tar.Header, name string, content io.Reader, seen map[string]work.Digest) (work.Digest, error) {
	link := header.Linkname
	switch header.Typeflag {
	case tar.TypeReg, tar.TypeDir:
		if link != "" {
			return work.Digest{}, policy()
		}
	case tar.TypeSymlink:
		if link == "" || name == "." {
			return work.Digest{}, policy()
		}
	case tar.TypeLink:
		target, ok := volumeEntryName(link)
		if _, exists := seen[target]; !ok || !exists || target == "." {
			return work.Digest{}, policy()
		}
		link = target
	default:
		return work.Digest{}, policy()
	}
	if header.Uid < 0 || header.Gid < 0 || header.Size < 0 || (header.Typeflag != tar.TypeReg && header.Size != 0) {
		return work.Digest{}, policy()
	}
	entry := sha256.New()
	writeField(entry, name, string(header.Typeflag), strconv.FormatInt(header.Mode&0o7777, 8),
		strconv.Itoa(header.Uid), strconv.Itoa(header.Gid), link, strconv.FormatInt(header.Size, 10))
	for _, key := range slices.Sorted(maps.Keys(header.PAXRecords)) {
		if strings.HasPrefix(key, xattrRecord) {
			writeField(entry, key, header.PAXRecords[key])
		}
	}
	if written, err := io.Copy(entry, content); err != nil || written != header.Size {
		return work.Digest{}, policy()
	}
	var digest work.Digest
	entry.Sum(digest[:0])
	return digest, nil
}

func writeField(h hash.Hash, values ...string) {
	for _, value := range values {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(value)))
		h.Write(size[:])
		h.Write([]byte(value))
	}
}
