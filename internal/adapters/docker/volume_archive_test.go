package docker

import (
	"archive/tar"
	"bytes"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

type tarEntry struct {
	header  tar.Header
	content string
}

func volumeTar(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := tar.NewWriter(&out)
	for _, entry := range entries {
		header := entry.header
		header.Size = int64(len(entry.content))
		if header.ModTime.IsZero() {
			header.ModTime = time.Unix(1, 0)
		}
		if err := writer.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func sampleVolume() []tarEntry {
	return []tarEntry{
		{header: tar.Header{Name: "cn-volume/", Typeflag: tar.TypeDir, Mode: 0o700, Uid: 999, Gid: 999}},
		{header: tar.Header{Name: "cn-volume/db/", Typeflag: tar.TypeDir, Mode: 0o750, Uid: 999, Gid: 999}},
		{header: tar.Header{Name: "cn-volume/db/data", Typeflag: tar.TypeReg, Mode: 0o600, Uid: 999, Gid: 999,
			PAXRecords: map[string]string{"SCHILY.xattr.user.tag": "v1"}}, content: "rows"},
		{header: tar.Header{Name: "cn-volume/db/copy", Typeflag: tar.TypeLink, Linkname: "cn-volume/db/data", Mode: 0o600, Uid: 999, Gid: 999}},
		{header: tar.Header{Name: "cn-volume/current", Typeflag: tar.TypeSymlink, Linkname: "db", Mode: 0o777}},
	}
}

func evidenceOf(t *testing.T, entries ...tarEntry) (work.Digest, error) {
	t.Helper()
	evidence, err := inspectVolumeArchive(t.Context(), bytes.NewReader(volumeTar(t, entries...)), work.ID{1})
	if err == nil && (evidence.Claim != work.ID{1} || evidence.Entries != int64(len(entries))) {
		t.Fatalf("evidence = %+v", evidence)
	}
	return evidence.Content, err
}

func TestVolumeArchiveDigestCoversContentOwnershipAndPermissions(t *testing.T) {
	want, err := evidenceOf(t, sampleVolume()...)
	if err != nil {
		t.Fatal(err)
	}
	reordered := sampleVolume()
	reordered[0], reordered[4] = reordered[4], reordered[0]
	reordered[1].header.ModTime = time.Unix(99, 0)
	if got, err := evidenceOf(t, reordered...); err != nil || got != want {
		t.Fatalf("order or mtime changed the digest: %v", err)
	}
	for name, change := range map[string]func([]tarEntry){
		"content": func(e []tarEntry) { e[2].content = "rowz" },
		"uid":     func(e []tarEntry) { e[2].header.Uid = 0 },
		"gid":     func(e []tarEntry) { e[0].header.Gid = 0 },
		"mode":    func(e []tarEntry) { e[0].header.Mode = 0o755 },
		"setgid":  func(e []tarEntry) { e[1].header.Mode |= 0o2000 },
		"xattr":   func(e []tarEntry) { e[2].header.PAXRecords["SCHILY.xattr.user.tag"] = "v2" },
		"symlink": func(e []tarEntry) { e[4].header.Linkname = "db/data" },
	} {
		entries := sampleVolume()
		change(entries)
		if got, err := evidenceOf(t, entries...); err != nil || got == want {
			t.Errorf("%s change was not detected: %v", name, err)
		}
	}
}

func TestVolumeArchiveRejectsUnsafeEntries(t *testing.T) {
	root := tarEntry{header: tar.Header{Name: "cn-volume/", Typeflag: tar.TypeDir, Mode: 0o755}}
	file := func(name string) tarEntry {
		return tarEntry{header: tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644}, content: "x"}
	}
	link := tarEntry{header: tar.Header{Name: "cn-volume/out", Typeflag: tar.TypeSymlink, Linkname: "/etc"}}
	for name, entries := range map[string][]tarEntry{
		"missing root":    {file("cn-volume/a")},
		"outside root":    {root, file("other/a")},
		"parent":          {root, file("cn-volume/../a")},
		"unclean":         {root, file("cn-volume/a//b")},
		"duplicate":       {root, file("cn-volume/a"), file("cn-volume/a")},
		"device":          {root, {header: tar.Header{Name: "cn-volume/dev", Typeflag: tar.TypeChar, Mode: 0o600}}},
		"fifo":            {root, {header: tar.Header{Name: "cn-volume/fifo", Typeflag: tar.TypeFifo, Mode: 0o600}}},
		"through symlink": {root, link, file("cn-volume/out/passwd")},
		"dangling link":   {root, {header: tar.Header{Name: "cn-volume/h", Typeflag: tar.TypeLink, Linkname: "cn-volume/none"}}},
		"outside link":    {root, {header: tar.Header{Name: "cn-volume/h", Typeflag: tar.TypeLink, Linkname: "etc/passwd"}}},
	} {
		if _, err := evidenceOf(t, entries...); !errors.Is(err, errcode.RUN002) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	if _, err := inspectVolumeArchive(t.Context(), bytes.NewReader([]byte("not a tar archive at all")), work.ID{1}); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("garbage archive error = %v", err)
	}
}

func TestVolumeArchiveBoundsRetainedPathNames(t *testing.T) {
	const nameLen = 1 << 16
	long := func(entries int) []tarEntry {
		out := []tarEntry{{header: tar.Header{Name: "cn-volume/", Typeflag: tar.TypeDir, Mode: 0o755}}}
		for i := range entries {
			name := "cn-volume/" + strconv.Itoa(i) + "-" + strings.Repeat("a", nameLen)
			out = append(out, tarEntry{header: tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644}})
		}
		return out
	}
	if _, err := evidenceOf(t, long(maxVolumeNameBytes/nameLen-1)...); err != nil {
		t.Fatalf("archive within the name budget: %v", err)
	}
	if _, err := evidenceOf(t, long(maxVolumeNameBytes/nameLen+1)...); !errors.Is(err, errcode.RUN002) {
		t.Fatalf("archive over the name budget: error = %v", err)
	}
}
