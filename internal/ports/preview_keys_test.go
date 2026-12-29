package ports_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/ports"
)

func TestPreviewRuntimeKeys(t *testing.T) {
	var keys []string
	for i := 0; i < 64; i++ {
		keys = append(keys, fmt.Sprintf("PR_KEY_%d", i))
	}
	if !ports.ValidPreviewRuntimeKeys(nil) || !ports.ValidPreviewRuntimeKeys(keys) {
		t.Fatal("empty or maximum file-key selection rejected")
	}
	for _, bad := range [][]string{{""}, {"Key"}, {"1_KEY"}, {"KEY=value"}, {"KEY", "KEY"}, {"KEY_FILE", "KEY"}, {"KEY", "KEY_FILE"},
		{strings.Repeat("K", 65)}, append(keys, "EXTRA")} {
		if ports.ValidPreviewRuntimeKeys(bad) {
			t.Fatal("invalid key set accepted")
		}
	}
}
