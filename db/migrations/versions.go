package migrations

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
)

var ErrSchema = errors.New("the database schema is outside this release's migrations")

// Versions lists the goose migration numbers embedded in this release.
func Versions() ([]int64, error) {
	names, err := fs.Glob(Files, "*.sql")
	if err != nil || len(names) == 0 {
		return nil, errors.Join(ErrSchema, err)
	}
	versions := make([]int64, 0, len(names))
	for _, name := range names {
		prefix, _, _ := strings.Cut(name, "_")
		version, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil || version < 1 || slices.Contains(versions, version) {
			return nil, fmt.Errorf("%w: embedded migration %s", ErrSchema, name)
		}
		versions = append(versions, version)
	}
	return versions, nil
}

// Check permits missing migrations only before expansion. A restore and the
// post-expansion check both require every embedded migration exactly once.
func Check(versions []int64, applied map[int64]int, complete bool) error {
	for version, count := range applied {
		if !slices.Contains(versions, version) {
			return fmt.Errorf("%w: migration %d is not part of this release", ErrSchema, version)
		}
		if count != 1 {
			return fmt.Errorf("%w: migration %d is recorded %d times", ErrSchema, version, count)
		}
	}
	if complete && len(applied) != len(versions) {
		return fmt.Errorf("%w: %d of %d migrations are applied", ErrSchema, len(applied), len(versions))
	}
	return nil
}
