//go:build !windows

package validate

import "os"

func allowedHandle(_ *os.File, info os.FileInfo, access FileAccess) bool {
	switch access {
	case PrivateFile:
		return info.Mode().Perm()&0o077 == 0 && OwnedByRootOrUser(info) && SingleLink(info)
	case UserConfigFile:
		return info.Mode() == 0o600 && OwnedByUser(info)
	case UserConfigDir:
		return info.Mode().Perm()&0o022 == 0 && OwnerIs(info, int64(os.Geteuid()))
	case IntegrityFile, IntegrityDir:
		return info.Mode().Perm()&0o022 == 0 && OwnedByRootOrUser(info)
	default:
		return false
	}
}
