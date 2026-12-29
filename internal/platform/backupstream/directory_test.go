package backupstream

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func TestDirectoryObjectsNeverReplaceOrDiscardForeignArchives(t *testing.T) {
	root, err := os.OpenRoot(privateDir(t))
	must(t, err)
	defer func() { _ = root.Close() }()
	store := &DirectoryObjects{Root: root}
	id := work.Digest{3}
	prefix := "archives/" + id.String() + "/"
	ctx := t.Context()
	for _, path := range []string{"../outside", prefix + "../other", prefix + "00", prefix + "manifest", prefix + "1"} {
		if err := store.Put(ctx, path, []byte("a")); err == nil {
			t.Fatalf("published %s", path)
		}
	}
	must(t, store.Put(ctx, prefix+"0", []byte("a")))
	if ok, err := store.Committed(id); err != nil || ok {
		t.Fatal("incomplete archive marked committed")
	}
	if err := store.Put(ctx, prefix+"0", []byte("bad")); err == nil {
		t.Fatal("part overwritten")
	}
	other := DirectoryObjects{Root: root}
	if err := other.Put(ctx, prefix+"0", []byte("foreign")); err == nil {
		t.Fatal("concurrent writer accepted")
	}
	must(t, other.Abort())
	got, err := store.Get(ctx, prefix+"0")
	if err != nil || !bytes.Equal(got, []byte("a")) {
		t.Fatal("concurrent operation changed content")
	}
	must(t, store.Abort())
	if _, err = root.Lstat(id.String()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unfinished upload left behind")
	}
	must(t, store.Put(ctx, prefix+"0", []byte("a")))
	must(t, store.Put(ctx, prefix+"manifest", []byte("signed")))
	must(t, store.Abort())
	if ok, err := store.Committed(id); err != nil || !ok {
		t.Fatal("published archive discarded")
	}
}
