package ports

import (
	"fmt"
	"strings"
	"testing"
)

func TestPreviewRuntimeKeys(t *testing.T) {
	var keys []string
	for i := 0; i < 64; i++ {
		keys = append(keys, fmt.Sprintf("PR_KEY_%d", i))
	}
	if !ValidPreviewRuntimeKeys(nil) || !ValidPreviewRuntimeKeys(keys) {
		t.Fatal("empty or maximum file-key selection rejected")
	}
	for _, bad := range [][]string{{""}, {"Key"}, {"1_KEY"}, {"KEY=value"}, {"KEY", "KEY"}, {"KEY_FILE", "KEY"}, {"KEY", "KEY_FILE"},
		{strings.Repeat("K", 65)}, append(keys, "EXTRA")} {
		if ValidPreviewRuntimeKeys(bad) {
			t.Fatal("invalid key set accepted")
		}
	}
}
