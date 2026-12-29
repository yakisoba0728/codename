//go:build !windows

package cli_test

import "os"

func shareInvitationFixture(path string) error {
	return os.Chmod(path, 0o644)
}
