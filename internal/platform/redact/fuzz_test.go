package redact

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func invisible(char rune) bool { return unicode.IsControl(char) || unicode.Is(unicode.Cf, char) }

// interleave puts separator around every rune of value, so no surrounding escape sequence can absorb the first rune.
func interleave(value, separator string) string {
	var out strings.Builder
	out.WriteString(separator)
	for _, char := range value {
		out.WriteRune(char)
		out.WriteString(separator)
	}
	return out.String()
}

type redactCase struct {
	t        *testing.T
	redactor Redactor
	budget   int
	big      int
}

// check applies the invariants every output must keep and returns the untruncated Text and Tail.
func (c redactCase) check(name, in string) (text, tail string) {
	c.t.Helper()
	text, tail = c.redactor.Text(in, c.big), c.redactor.Tail(in, c.big)
	cut, last := c.redactor.Text(in, c.budget), c.redactor.Tail(in, c.budget)
	for _, out := range []string{text, tail, cut, last} {
		if strings.IndexFunc(out, invisible) >= 0 {
			c.t.Fatalf("%s %q: output %q keeps a control character", name, in, out)
		}
		if utf8.ValidString(in) && !utf8.ValidString(out) {
			c.t.Fatalf("%s %q: invalid UTF-8 output %q", name, in, out)
		}
	}
	if len(cut) > c.budget || !strings.HasPrefix(text, cut) || len(last) > c.budget || !strings.HasSuffix(tail, last) {
		c.t.Fatalf("%s %q: budget %d gave Text %q and Tail %q of %q / %q", name, in, c.budget, cut, last, text, tail)
	}
	return text, tail
}

func (c redactCase) planted(secret, prefix, suffix string) {
	c.t.Helper()
	in := prefix + secret + suffix
	if text, tail := c.check("planted", in); text != Mask || tail != Mask {
		c.t.Fatalf("planted secret %q in %q: got %q / %q", secret, in, text, tail)
	}
}

func (c redactCase) interleaved(secret, prefix, suffix string) {
	c.t.Helper()
	for _, separator := range []string{"\x1b[0m", "\u200b", "\x00"} {
		in := prefix + interleave(secret, separator) + suffix
		text, tail := c.check("interleaved", in)
		// Every truncation is a prefix of text or a suffix of tail, so scanning these two covers all budgets.
		for k := len(secret)/2 + 1; k <= len(secret); k++ {
			leak := secret[:k]
			if strings.Contains(prefix, leak) || strings.Contains(suffix, leak) || strings.Contains(Mask, leak) {
				continue
			}
			if strings.Contains(text, leak) || strings.Contains(tail, leak) {
				c.t.Fatalf("separator %q: %q leaks the start of the secret %q in %q", separator, text, leak, in)
			}
		}
	}
}

func (c redactCase) privateKey(body, prefix, suffix string) {
	c.t.Helper()
	in := prefix + "-----BEGIN PRIVATE KEY-----\n" + body + "\n-----END PRIVATE KEY-----" + suffix
	if text, tail := c.check("pem", in); strings.Contains(text, body) || strings.Contains(tail, body) {
		c.t.Fatalf("PEM body survived in %q: %q", in, text)
	}
}

func FuzzRedact(f *testing.F) {
	for _, seed := range []string{
		"secret-long secret", "secret=another-value", "se\x1b[31mcret", "\x1b]0;hidden\x07\x1bPdiscard\x1b\\visible\x1b[31m",
		"user\x1b]unterminated", "\x1b[2Jééé", "Authorization: Other value\ntext", "Authorization: Bearer abc.def\r\n continued\r\nnext",
		"proxy-authorization: basic credentials", "bearer token-value", "https://user:password@example.com/a",
		`"password": "with space"`, "token=abcd&foo=bar", "k=tskey-thing", "ghp_abcdef0123", "pass\x00word=secret",
		"-----BEGIN PRIVATE KEY-----\nkeymaterial\n-----END PRIVATE KEY-----", "-----BEGIN PRIVATE KEY-----\nkeymaterial",
		"\x1b[ -----BEG\x1b[0mIN RSA PRIVATE KEY-----\nkeymaterial\n-----END RSA PRIVATE KEY-----",
		"safe\u202etext", "\xffé", "line one\r\nline two\rline three\n",
	} {
		f.Add(seed, "secret-long", uint16(64))
		f.Add(seed, "synthetic-canary", uint16(6))
	}
	f.Fuzz(func(t *testing.T, input, secret string, maxBytes uint16) {
		if len(secret) < 4 {
			t.Skip()
		}
		c := redactCase{t: t, redactor: New(secret), budget: int(maxBytes), big: 10*len(input) + 4096}
		c.check("input", input)
		cut := c.budget % (len(input) + 1)
		prefix, suffix := input[:cut], input[cut:]
		if !strings.Contains(Mask, secret) {
			c.planted(secret, prefix, suffix)
			// A secret holding its own escape sequences would merge with the interleaved separators.
			if utf8.ValidString(secret) && strings.IndexFunc(secret, invisible) < 0 {
				c.interleaved(secret, prefix, suffix)
			}
		}
		body := base64.StdEncoding.EncodeToString([]byte(secret))
		// A prefix ending in dashes can merge with the END marker of an earlier block and shorten the BEGIN line.
		if !strings.HasSuffix(prefix, "-") && !strings.Contains(prefix, body) && !strings.Contains(suffix, body) && !strings.Contains(Mask, body) {
			c.privateKey(body, prefix, suffix)
		}
	})
}
