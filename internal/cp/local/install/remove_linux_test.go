package install

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServiceRemovalOnlyUnlinksExactBootEntries(t *testing.T) {
	base := installationEtc(t)
	wants := filepath.Join(base, "multi-user.target.wants")
	if err := os.Mkdir(wants, 0755); err != nil {
		t.Fatal(err)
	}
	if !freshServiceInstall(base) {
		t.Fatal("empty installation already owned")
	}
	link := filepath.Join(wants, unit("worker"))
	if err := os.Symlink("../other.service", link); err != nil {
		t.Fatal(err)
	}
	if freshServiceInstall(base) || serviceLink(base, "worker", true) == nil {
		t.Fatal("accepted unmanaged entry")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	checkManagedBootLinks(t, base, link)
	if err := os.WriteFile(link, []byte("local"), 0644); err != nil {
		t.Fatal(err)
	}
	if serviceLink(base, "worker", true) == nil || missing(link) {
		t.Fatal("removed a regular file")
	}
}

func checkManagedBootLinks(t *testing.T, base, link string) {
	t.Helper()
	for _, target := range []string{"../" + unit(""), filepath.Join(base, unit(""))} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if err := serviceLink(base, "worker", false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(link); err != nil {
			t.Fatal("plan removed a link")
		}
		for range 2 {
			if err := serviceLink(base, "worker", true); err != nil {
				t.Fatal(err)
			}
		}
		if !missing(link) {
			t.Fatal("managed link was retained")
		}
	}
}
