package pagination

import (
	"bytes"
	"testing"
)

func TestWriteFieldIsUnambiguousAcrossBoundaries(t *testing.T) {
	encode := func(fields ...string) []byte {
		var buf bytes.Buffer
		for _, field := range fields {
			WriteField(&buf, field)
		}
		return buf.Bytes()
	}
	for _, pair := range [][2][]string{
		{{"a", "\x00b"}, {"a\x00", "b"}},
		{{"ab", ""}, {"a", "b"}},
		{{"", "ab"}, {"a", "b"}},
		{{"ab"}, {"a", "b"}},
	} {
		if bytes.Equal(encode(pair[0]...), encode(pair[1]...)) {
			t.Fatalf("%q and %q encode identically", pair[0], pair[1])
		}
	}
	var fromBytes bytes.Buffer
	WriteField(&fromBytes, []byte("xy"))
	if !bytes.Equal(fromBytes.Bytes(), encode("xy")) {
		t.Fatal("string and []byte fields encode differently")
	}
}
