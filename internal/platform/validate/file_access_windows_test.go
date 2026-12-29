package validate

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsClientPermissions(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	id := user.User.Sid.String()
	prefix := "O:" + id + "D:P(A;;FA;;;" + id + ")"
	for _, tc := range []struct {
		name, acl string
		policy    FileAccess
		want      bool
	}{
		{"private", prefix + "(A;;FA;;;BA)(A;;FA;;;SY)", PrivateFile, true},
		{"config", prefix, UserConfigFile, true},
		{"public read on secret", prefix + "(A;;FR;;;WD)", PrivateFile, false},
		{"inherited read on secret", prefix + "(A;ID;FR;;;AU)", PrivateFile, false},
		{"public read on CA", prefix + "(A;;FR;;;WD)", IntegrityFile, true},
		{"public write on CA", prefix + "(A;;FW;;;WD)", IntegrityFile, false},
		{"other writers on profile", prefix + "(A;;GA;;;BU)", UserConfigDir, false},
		{"untrusted owner", "O:WDD:P(A;;FA;;;" + id + ")", PrivateFile, false},
		{"system owned context", "O:SYD:P(A;;FA;;;" + id + ")", UserConfigFile, false},
		{"absent ACL", "O:" + id, PrivateFile, false},
		{"empty ACL", "O:" + id + "D:P", PrivateFile, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(tc.acl)
			if err != nil {
				t.Fatal(err)
			}
			if got := allowedDescriptor(sd, user.User.Sid, tc.policy); got != tc.want {
				t.Fatalf("permission decision = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestWindowsPrivateHandleRejectsSharedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample")
	if err := os.WriteFile(path, []byte("example"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	if !AllowsFile(file, PrivateFile) || AllowsFile(file, UserConfigDir) {
		t.Fatal("expected a private regular file")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + user.User.Sid.String() + ")(A;;FR;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	if AllowsFile(file, PrivateFile) {
		t.Fatal("a shared file passed the private-file check")
	}
}
