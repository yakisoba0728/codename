package rest

import (
	"errors"
	"testing"
)

func TestSocketRequiresLocalWindowsPath(t *testing.T) {
	for _, raw := range []string{
		"unix://host/C:/api.sock", "unix:////host/share/api.sock", "unix:///C:/",
		"unix:///C:/a/../api.sock", "unix:///C:/a%5Cb", "unix:///C:/api:stream", "unix:///a/b",
	} {
		if _, err := Origin(raw); !errors.Is(err, ErrOrigin) {
			t.Fatalf("unexpected socket origin %q: %v", raw, err)
		}
	}
}
