package validate

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// Windows os.FileMode only reflects the read-only attribute. Inspect the
// descriptor of the already opened object, never a second lookup by name.
func allowedHandle(file *os.File, _ os.FileInfo, access FileAccess) bool {
	conn, err := file.SyscallConn()
	if err != nil {
		return false
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	var ok bool
	err = conn.Control(func(fd uintptr) {
		handle := windows.Handle(fd)
		var info windows.ByHandleFileInformation
		if windows.GetFileInformationByHandle(handle, &info) != nil ||
			info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			(access == UserConfigFile || access == PrivateFile) && info.NumberOfLinks != 1 {
			return
		}
		sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT,
			windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		ok = err == nil && allowedDescriptor(sd, user.User.Sid, access)
	})
	return err == nil && ok
}

func allowedDescriptor(sd *windows.SECURITY_DESCRIPTOR, user *windows.SID, access FileAccess) bool {
	if sd == nil || !sd.IsValid() || user == nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	ownerOnly := access == UserConfigDir || access == UserConfigFile
	if !owner.Equals(user) && (ownerOnly || !(owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid))) {
		return false
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount == 0 {
		return false
	}
	// The system's canonical SDDL supplies trustee SIDs without pointer
	// arithmetic. Accept simple allow/deny ACEs only and check the count
	// and access masks against the native DACL. Unknown forms fail closed.
	_, encoded, found := strings.Cut(sd.String(), "D:")
	if !found {
		return false
	}
	entries := strings.Split(encoded, "(")
	if len(entries) != int(acl.AceCount)+1 {
		return false
	}
	for i, entry := range entries[1:] {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, uint32(i), &ace) != nil || ace == nil || !allowedEntry(ace, entry, user.String(), access) {
			return false
		}
	}
	return true
}

func allowedEntry(ace *windows.ACCESS_ALLOWED_ACE, raw, user string, access FileAccess) bool {
	entry, ok := strings.CutSuffix(raw, ")")
	parts := strings.Split(entry, ";")
	if !ok || len(parts) != 6 || parts[3] != "" || parts[4] != "" || parts[5] == "" {
		return false
	}
	if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
		return parts[0] == "D"
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || parts[0] != "A" {
		return false
	}
	switch parts[5] {
	case user, "SY", "BA", "S-1-5-18", "S-1-5-32-544":
		return true
	}
	if access == PrivateFile || access == UserConfigFile {
		return false
	}
	const readOnly = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE | windows.GENERIC_READ | windows.GENERIC_EXECUTE
	return ace.Mask&^windows.ACCESS_MASK(readOnly) == 0
}
