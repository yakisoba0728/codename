//go:build !linux

package backupstream

import "os"

func checkScratchSpace(*os.File, int64) error { return nil }
