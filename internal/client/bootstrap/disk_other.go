//go:build !linux

package bootstrap

func availableDiskBytes(string) (uint64, bool) { return 0, false }
