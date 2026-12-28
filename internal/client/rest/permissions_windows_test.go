package rest

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

// Chmod only toggles the read-only attribute on Windows. Grant the
// corresponding access to Everyone on the disposable fixture instead.
func shareSSHFixture(path string, mode os.FileMode) error {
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

func TestSocketRequiresLocalWindowsPath(t *testing.T) {
	for _, raw := range []string{
		"unix://host/C:/api.sock", "unix:////host/share/api.sock", "unix:///C:/",
		"unix:///C:/a/../api.sock", "unix:///C:/a%5Cb", "unix:///C:/api:stream", "unix:///a/b",
	} {
		if _, err := Origin(raw); !errors.Is(err, ErrOrigin) {
			t.Fatalf("unexpected socket origin %q: %v", raw, err)
		}
	}
}
