package runtime

import (
	"testing"

	"github.com/codename-dev/codename/internal/platform/work"
)

func tmpfsPlacement(tmpfs ...string) ResolvedPlacement {
	return ResolvedPlacement{
		Resource:      ResourceRef{ID: ID{1}, Generation: 1, Fence: 1},
		Target:        TargetRef{Kind: work.RuntimeDocker, TargetID: ID{2}, AgentID: ID{3}},
		ApplicationID: ID{4}, RevisionID: ID{5}, ImageDigest: Digest{6},
		Docker: &DockerPlacement{
			InstallationID: ID{7}, OrganizationID: ID{8}, EnvironmentID: ID{9}, Operation: DockerEnsure,
			Repository: "registry.example/app", Port: 8080, Replicas: 1, Tmpfs: tmpfs,
			Volumes: []DockerVolume{{ClaimID: ID{10}, PinnedTargetID: ID{2}, MountPath: "/var/lib/postgresql/data"}},
		},
	}
}

func TestDockerTmpfsPaths(t *testing.T) {
	for _, tc := range []struct {
		name  string
		paths []string
		valid bool
	}{
		{"none", nil, true},
		{"postgres scratch", []string{"/run/postgresql", "/tmp"}, true},
		{"four", []string{"/a", "/b", "/c", "/d"}, true},
		{"five", []string{"/a", "/b", "/c", "/d", "/e"}, false},
		{"root", []string{"/"}, false},
		{"proc", []string{"/proc/x"}, false},
		{"secret dir", []string{"/run/secrets"}, false},
		{"under secret dir", []string{"/run/secrets/a"}, false},
		{"parent of secret dir", []string{"/run"}, false},
		{"entrypoint wrapper", []string{WorkloadEntrypoint}, false},
		{"parent traversal", []string{"../tmp"}, false},
		{"unclean", []string{"/tmp/"}, false},
		{"relative", []string{"tmp"}, false},
		{"duplicate", []string{"/tmp", "/tmp"}, false},
		{"nested in another tmpfs", []string{"/tmp", "/tmp/x"}, false},
		{"equals volume", []string{"/var/lib/postgresql/data"}, false},
		{"under volume", []string{"/var/lib/postgresql/data/pg_wal"}, false},
		{"parent of volume", []string{"/var/lib/postgresql"}, false},
	} {
		in := tmpfsPlacement(tc.paths...)
		if _, err := NewDockerAction(in); (err == nil) != tc.valid {
			t.Errorf("%s: tmpfs %q, valid=%t, err=%v", tc.name, tc.paths, tc.valid, err)
		}
	}
}

func TestDockerTmpfsIsClonedAndOptionalInSpecDigest(t *testing.T) {
	in := tmpfsPlacement("/tmp")
	action, err := NewDockerAction(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Docker.Tmpfs[0] = "/mutated"
	if got := action.Placement().Docker.Tmpfs; len(got) != 1 || got[0] != "/tmp" {
		t.Fatalf("tmpfs aliases the caller's slice: %q", got)
	}
	clone := action.Placement()
	clone.Docker.Tmpfs[0] = "/mutated"
	if got := action.Placement().Docker.Tmpfs[0]; got != "/tmp" {
		t.Fatalf("Placement leaks its tmpfs slice: %q", got)
	}

	volumes := []DockerVolume{{ClaimID: ID{10}, MountPath: "/data"}}
	legacy := DockerSpecDigest("registry.example/app", Digest{6}, 8080, 2, 9000, volumes)
	if got := legacy.String(); got != "0e3324fd46c267e2cf6bd71f6b82d78f1904556a33bd2da4d3f7757a5b40afa6" {
		t.Fatalf("legacy spec digest changed: %s", got)
	}
	if got := DockerSpecDigestWithTmpfs("registry.example/app", Digest{6}, 8080, 2, 9000, volumes, nil); got != legacy {
		t.Fatal("empty tmpfs must keep the legacy spec digest")
	}
	withTmpfs := DockerSpecDigestWithTmpfs("registry.example/app", Digest{6}, 8080, 2, 9000, volumes, []string{"/tmp", "/run/postgresql"})
	reordered := DockerSpecDigestWithTmpfs("registry.example/app", Digest{6}, 8080, 2, 9000, volumes, []string{"/run/postgresql", "/tmp"})
	other := DockerSpecDigestWithTmpfs("registry.example/app", Digest{6}, 8080, 2, 9000, volumes, []string{"/tmp"})
	if withTmpfs == legacy || withTmpfs != reordered || withTmpfs == other {
		t.Fatal("tmpfs must change the digest, independent of order")
	}
}
