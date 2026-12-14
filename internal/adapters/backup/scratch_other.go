//go:build !linux

package backup

import "os"

func checkScratchSpace(*os.File, int64) error { return nil }
