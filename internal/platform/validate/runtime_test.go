package validate

import "testing"

func TestApplicationHostname(t *testing.T) {
	for _, host := range []string{"app.example.com", "a.b", "xn--bcher-kva.example", "a.0x1g", "0xg.example", "a.0b1", "1e.example"} {
		if !ApplicationHostname(host) {
			t.Errorf("ApplicationHostname(%q) = false, want true", host)
		}
	}
	for _, host := range []string{
		"127.1", "0x7f.0.0.1", "0x7f.0x1", "app.123", "a.0x1",
		// WHATWG URL parsers read an empty hexadecimal label as zero.
		"127.0.0.0x", "0x.0x.0x.0x", "127.0x.0x.0x", "0X.0X.0X.0X", "app.0x", "0x.1", "0x7f.0x",
	} {
		if ApplicationHostname(host) {
			t.Errorf("ApplicationHostname(%q) = true, want false", host)
		}
	}
}
