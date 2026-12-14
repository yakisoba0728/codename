package plans

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/errcode"
	"github.com/codename-dev/codename/internal/platform/work"
)

var canonicalSeeds = []string{
	`{}`,
	` {"nested": [{"z": -0, "a": 1e2}], "number": 9007199254740993, "fraction": 0.00100} `,
	`{"documents":[{"kind":"Service","name":"web","spec":{"image":"nginx:1.27","ports":[80,443]}}],"baseGenerations":{"Service/web":3}}`,
	`{"ключ":"значение","日本語":["語",null,true,false],"é":"😀"}`,
	`{"html":"<a href=\"x\">&</a>","ctl":"\u0000\u001f  "}`,
	`{"a":1e400,"b":1e-400}`,
	`{"a":1e401}`,
	`{"a":-0,"b":-0.0,"c":0e5,"d":1.0,"e":100000000000000000000,"f":0.000000001e9}`,
	`{"a":1,"a":2}`,
	`{"a":1,"a":2}`,
	`{"o":{"x":1,"x":2}}`,
	`{"d":[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[1]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]]}`,
	`[1]`, `"x"`, `1`, `null`, ``, `{`, `{"a":}`, `{}{}`, `{"a":1}x`, "\xff{}", "{\"a\":\"\xff\"}",
}

func FuzzCanonicalObject(f *testing.F) {
	for _, seed := range canonicalSeeds {
		f.Add([]byte(seed))
	}
	f.Add(append([]byte(`{"pad":"`), append(bytes.Repeat([]byte("a"), 1<<20), `"}`...)...))
	f.Fuzz(func(t *testing.T, data []byte) {
		out, err := canonicalObject(data)
		if err != nil {
			if !errors.Is(err, errcode.REQ006) {
				t.Fatalf("rejection of %q is not REQ006: %v", data, err)
			}
			return
		}
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) > 1<<20 || len(out) > 1<<20 || trimmed[0] != '{' {
			t.Fatalf("accepted out-of-contract input %q -> %q", data, out)
		}
		requireStable(t, data, out)
		requireReorderedEquivalent(t, data, out)
	})
}

func requireStable(t *testing.T, data, out []byte) {
	t.Helper()
	if !json.Valid(out) {
		t.Fatalf("canonical output %q is not valid JSON", out)
	}
	again, err := canonicalObject(out)
	if err != nil || !bytes.Equal(again, out) {
		t.Fatalf("canonicalization is not idempotent: %q -> %q -> %q, %v", data, out, again, err)
	}
	if !sameValue(decodeNumbers(t, bytes.TrimSpace(data)), decodeNumbers(t, out)) {
		t.Fatalf("meaning changed: %q -> %q", data, out)
	}
}

func requireReorderedEquivalent(t *testing.T, data, out []byte) {
	t.Helper()
	reordered, err := json.MarshalIndent(decodeNumbers(t, bytes.TrimSpace(data)), "\t", "  ")
	if err != nil {
		t.Fatalf("re-encode %q: %v", data, err)
	}
	other, err := canonicalObject(reordered)
	if err != nil || !bytes.Equal(other, out) {
		t.Fatalf("equivalent document canonicalizes differently: %q vs %q (%v)", other, out, err)
	}
	if digestOf(t, data) != digestOf(t, reordered) {
		t.Fatalf("plan digest differs for equivalent documents %q and %q", data, reordered)
	}
}

func FuzzEqualSpecification(f *testing.F) {
	for _, seed := range canonicalSeeds {
		f.Add([]byte(seed), []byte(seed))
	}
	f.Add([]byte(`{"b":2,"a":1}`), []byte(`{"a":1,"b":2}`))
	f.Add([]byte(`{"a":1.0}`), []byte(`{"a":1}`))
	f.Add([]byte(`{"a":1}`), []byte(`{"a":2}`))
	f.Add([]byte(`{"a":1}`), []byte(`[1]`))
	f.Fuzz(func(t *testing.T, a, b []byte) {
		requireReflexive(t, a)
		requireReflexive(t, b)
		forward, forwardErr := EqualSpecification(a, b)
		backward, backwardErr := EqualSpecification(b, a)
		if forward != backward || (forwardErr == nil) != (backwardErr == nil) {
			t.Fatalf("asymmetric comparison of %q and %q: %t, %v vs %t, %v", a, b, forward, forwardErr, backward, backwardErr)
		}
		for _, err := range []error{forwardErr, backwardErr} {
			if err != nil && !errors.Is(err, errcode.REQ006) {
				t.Fatalf("comparison failed with %v, want REQ006", err)
			}
		}
		if !forward {
			return
		}
		left, leftErr := canonicalObject(a)
		right, rightErr := canonicalObject(b)
		if leftErr != nil || rightErr != nil || !bytes.Equal(left, right) {
			t.Fatalf("equal specifications have different canonical forms: %q vs %q", left, right)
		}
	})
}

func requireReflexive(t *testing.T, spec []byte) {
	t.Helper()
	if _, err := canonicalObject(spec); err != nil {
		return
	}
	if equal, err := EqualSpecification(spec, spec); !equal || err != nil {
		t.Fatalf("%q is not equal to itself: %t, %v", spec, equal, err)
	}
}

func FuzzParseIfMatch(f *testing.F) {
	valid := ETag(work.Digest{0xab, 0x01})
	upper := strings.ToUpper(valid)
	hex64 := strings.Repeat("a", 64)
	for _, seed := range []string{
		"", "*", valid, "W/" + valid, valid + ", " + valid, valid + "," + valid, " " + valid, valid + " ", "\t" + valid,
		strings.Replace(valid, `"`, "", 2), strings.TrimSuffix(valid, `"`), strings.TrimPrefix(valid, `"`),
		`"sha256:` + strings.ToUpper(hex64) + `"`, `"SHA256:` + hex64 + `"`, `"sha256:` + hex64[:63] + `"`, `"sha256:` + hex64 + `a"`,
		`"sha256:` + strings.Repeat("0", 64) + `"`, `"sha256:` + strings.Repeat("g", 64) + `"`, `'sha256:` + hex64 + `'`,
		`sha256:` + hex64, upper, `"sha256:` + hex64 + `"` + "\x00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, header string) {
		digest, err := ParseIfMatch(header)
		switch {
		case err == nil:
			if digest == (work.Digest{}) || ETag(digest) != header {
				t.Fatalf("accepted %q as %x, which does not round-trip", header, digest)
			}
			if body := header[len(planTagPrefix) : len(header)-1]; body != strings.ToLower(body) || len(body) != 64 {
				t.Fatalf("accepted non-canonical tag %q", header)
			}
		case header == "":
			if !errors.Is(err, errcode.PLAN006) {
				t.Fatalf("empty header: %v, want PLAN006", err)
			}
		case !errors.Is(err, errcode.PLAN001):
			t.Fatalf("rejected %q with %v, want PLAN001", header, err)
		}
	})
}

func FuzzETagRoundTrip(f *testing.F) {
	f.Add(bytes.Repeat([]byte{0xff}, 32))
	f.Add(append(bytes.Repeat([]byte{0}, 31), 1))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) != len(work.Digest{}) {
			return
		}
		digest := work.Digest(raw)
		got, err := ParseIfMatch(ETag(digest))
		if digest == (work.Digest{}) {
			if !errors.Is(err, errcode.PLAN001) {
				t.Fatalf("zero digest: %v, want PLAN001", err)
			}
			return
		}
		if err != nil || got != digest {
			t.Fatalf("ETag(%x) parsed back as %x, %v", digest, got, err)
		}
	})
}

func TestCanonicalObjectRejectsDuplicateNamesAndOversizedInput(t *testing.T) {
	for _, raw := range []string{`{"a":1,"a":2}`, `{"a":1,"a":2}`, `{"o":[{"x":1,"x":2}]}`, `{"a":{},"a":{}}`} {
		if _, err := canonicalObject([]byte(raw)); !errors.Is(err, errcode.REQ006) {
			t.Errorf("accepted duplicate names in %s: %v", raw, err)
		}
	}
	atCap := `{"p":"` + strings.Repeat("a", 1<<20-len(`{"p":""}`)) + `"}`
	if _, err := canonicalObject([]byte(atCap)); err != nil {
		t.Errorf("rejected input exactly at the cap: %v", err)
	}
	if _, err := canonicalObject([]byte(atCap[:len(atCap)-2] + `aa"}`)); !errors.Is(err, errcode.REQ006) {
		t.Errorf("accepted input over the cap: %v", err)
	}
}

func TestCanonicalNumberExpansionStaysRecanonicalizable(t *testing.T) {
	for _, tc := range []struct {
		number string
		accept bool
	}{{"1e399", true}, {"1e400", false}, {"1e-399", true}, {"1e-400", false}, {"123e-400", false}, {"123e-399", true}} {
		out, err := canonicalObject([]byte(`{"n":` + tc.number + `}`))
		if (err == nil) != tc.accept {
			t.Errorf("%s: accepted = %t, want %t (%v)", tc.number, err == nil, tc.accept, err)
			continue
		}
		if again, err := canonicalObject(out); tc.accept && (err != nil || !bytes.Equal(again, out)) {
			t.Errorf("%s: canonical form is not stable: %v", tc.number, err)
		}
	}
}

func decodeNumbers(t *testing.T, data []byte) any {
	t.Helper()
	reader := json.NewDecoder(bytes.NewReader(data))
	reader.UseNumber()
	var value map[string]any
	if err := reader.Decode(&value); err != nil {
		t.Fatalf("decode %q: %v", data, err)
	}
	return value
}

func digestOf(t *testing.T, input []byte) work.Digest {
	t.Helper()
	digest, err := reviewDigest(model.ChangePlan{}, Metadata{Input: input})
	if err != nil {
		t.Fatalf("digest of %q: %v", input, err)
	}
	return digest
}

// sameValue compares decoded JSON with numbers compared by exact value, independent of canonicalNumber.
func sameValue(left, right any) bool {
	switch left := left.(type) {
	case map[string]any:
		right, ok := right.(map[string]any)
		return ok && sameObject(left, right)
	case []any:
		right, ok := right.([]any)
		return ok && sameArray(left, right)
	case json.Number:
		right, ok := right.(json.Number)
		return ok && sameNumber(left, right)
	default:
		return left == right
	}
}

func sameObject(left, right map[string]any) bool {
	if len(left) != len(right) {
		return false
	}
	for key, child := range left {
		if other, ok := right[key]; !ok || !sameValue(child, other) {
			return false
		}
	}
	return true
}

func sameArray(left, right []any) bool {
	if len(left) != len(right) {
		return false
	}
	for index, child := range left {
		if !sameValue(child, right[index]) {
			return false
		}
	}
	return true
}

func sameNumber(left, right json.Number) bool {
	a, okA := new(big.Rat).SetString(string(left))
	b, okB := new(big.Rat).SetString(string(right))
	return okA && okB && a.Cmp(b) == 0
}
