//go:build unix

package validate_test

import (
	"os"
	"testing"

	"github.com/codename-dev/codename/internal/platform/validate"
	"github.com/codename-dev/codename/internal/testkit"
)

func TestOwnershipUsesEffectiveUID(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(".")
	if err != nil {
		t.Fatal(err)
	}
	foreign := testkit.FileInfoWithOwner(t, info, uint32(os.Geteuid())+1)
	if !validate.AllowsDirectory(root, validate.UserConfigDir) || validate.OwnerIs(foreign, int64(os.Geteuid())) {
		t.Fatal("configuration ownership check did not match the effective UID")
	}
}
