// Package fileaccess prepares disposable permission fixtures for client tests.
package fileaccess

import (
	"golang.org/x/sys/windows"
	"os"
	"testing"
)

// Chmod only toggles the read-only attribute on Windows. Grant the
// corresponding access to Everyone on the disposable fixture instead.
func Share(t testing.TB, path string, mode os.FileMode) error {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	grant := "FR"
	if mode&0o022 != 0 {
		grant = "FW"
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + user.User.Sid.String() + ")(A;;" + grant + ";;;WD)")
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}
