package validate

import "os"

// A private client file must be unreadable by other users. Public material
// (such as a verification key) only needs protection from other writers.
type FileAccess uint8

const (
	PrivateFile    FileAccess = iota + 1 // user or root, no permissions for others
	UserConfigFile                       // user-owned, mode 0600 on Unix
	IntegrityFile                        // user or root, no other writers
	UserConfigDir                        // user-owned, no other writers
	IntegrityDir                         // user or root, no other writers
)

// AllowsFile examines the open handle. The path must already have passed
// the caller's no-symlink and same-file checks.
func AllowsFile(file *os.File, access FileAccess) bool {
	if file == nil || access < PrivateFile || access > IntegrityDir {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	directory := access == UserConfigDir || access == IntegrityDir
	if directory && !info.IsDir() || !directory && !info.Mode().IsRegular() {
		return false
	}
	return allowedHandle(file, info, access)
}

func AllowsDirectory(root *os.Root, access FileAccess) bool {
	if access != UserConfigDir && access != IntegrityDir {
		return false
	}
	file, err := root.Open(".")
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }()
	return AllowsFile(file, access)
}
