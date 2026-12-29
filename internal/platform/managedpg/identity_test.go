package managedpg

import (
	"bytes"
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func TestOnlyAnExactProfileIsManaged(t *testing.T) {
	spec := Spec{Engine: PostgreSQL, Version: "18", VolumeClaimRef: work.ID{1}, GroupRef: work.ID{2}}
	server, password := work.ID{3}, work.ID{4}
	raw, err := Render("main", spec, Volume{AccessMode: "ReadWriteOnce", ServerRef: server}, password)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := Inspect("main", raw)
	if !ok || got.Spec != spec || got.Server != server || got.Password != password {
		t.Fatalf("wrong profile %+v", got)
	}
	for _, edit := range [][2]string{
		{"docker.io", "untrusted.example"}, {"5432", "8080"}, {"stateful", "replicated"}, {"file", "compat"},
		{MountPath, "/data"}, {"POSTGRES_PASSWORD", "DB_KEY"}, {"\"replicas\":1", "\"replicas\":2"},
		{"\"ports\":", "\"resources\":{},\"ports\":"}, {"\"source\":", "\"source\":{},\"source\":"},
	} {
		changed := bytes.Replace(raw, []byte(edit[0]), []byte(edit[1]), 1)
		if _, valid := Inspect("main", changed); valid {
			t.Errorf("accepted change to %s", edit[0])
		}
	}
	repo, digest, err := got.Release.PinnedImage()
	if err != nil || repo != "docker.io/library/postgres" || !CatalogImage(repo, digest) || CatalogImage("elsewhere.test/postgres", digest) {
		t.Fatal("catalog repository not bound")
	}
	digest[0] ^= 1
	if CatalogImage(repo, digest) {
		t.Fatal("catalog digest not bound")
	}
}
