//go:build !linux

package backup

import "os"

// Outside the Linux executor, rely on the scratch writer's I/O errors.
func checkScratchSpace(*os.File, int64) error { return nil }
