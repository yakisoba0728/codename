package pagination

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/codename-dev/codename/internal/model"
	"github.com/codename-dev/codename/internal/platform/work"
)

const base64URLAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

func fuzzRef() model.ScopeRef {
	return model.ScopeRef{InstallationID: filledID(1), OrganizationID: filledID(2), ProjectID: filledID(3), EnvironmentID: filledID(4)}
}

// filledID keeps every ID non-zero after a single-byte mutation.
func filledID(b byte) (id work.ID) {
	for i := range id {
		id[i] = b
	}
	return id
}

func fuzzBinding(t testing.TB) Binding {
	return Binding{Key: work.Digest{5}, Domain: "fixture/list", Scope: cursorScope(t, fuzzRef(), 6, model.SubjectHuman), Filter: work.ID{7}}
}

func FuzzDecode(f *testing.F) {
	binding := fuzzBinding(f)
	valid := *binding.Encode([]byte{8, 9, 10})
	standard := strings.NewReplacer("-", "+", "_", "/").Replace(*binding.Encode(bytes.Repeat([]byte{0xfb}, 12)))
	for _, seed := range []string{
		"", "=", "!!", valid, valid + "=", valid[:len(valid)-1], strings.Repeat("A", 1<<12),
		strings.ToUpper(valid), strings.ToLower(valid), standard, *binding.Encode(nil), *binding.Encode(bytes.Repeat([]byte{1}, 255)),
	} {
		for _, size := range []uint8{0, 3, 12, 255} {
			f.Add(seed, size)
		}
	}
	f.Fuzz(func(t *testing.T, token string, size uint8) {
		position, ok := binding.Decode(token, int(size))
		if !ok {
			if position != nil {
				t.Fatalf("rejected token returned position %x", position)
			}
			return
		}
		if len(position) != int(size) {
			t.Fatalf("position length = %d, want %d", len(position), size)
		}
		if again := *binding.Encode(bytes.Clone(position)); again != token {
			t.Fatalf("accepted non-canonical token %q, canonical form %q", token, again)
		}
	})
}

func FuzzBindingIsolation(f *testing.F) {
	f.Add([]byte{8, 9, 10}, uint8(0), uint8(1), uint16(0), uint8(1), "other/list")
	f.Add([]byte(nil), uint8(15), uint8(0x80), uint16(40), uint8(0x80), "")
	f.Add(bytes.Repeat([]byte{0xff}, 64), uint8(7), uint8(0xff), uint16(500), uint8(0xff), "fixture/list ")
	f.Fuzz(func(t *testing.T, position []byte, byteIdx, mask uint8, flipIdx uint16, flipMask uint8, domain string) {
		binding := fuzzBinding(t)
		token := *binding.Encode(bytes.Clone(position))
		if got, ok := binding.Decode(token, len(position)); !ok || !bytes.Equal(got, position) {
			t.Fatalf("own token rejected or altered: %x, accepted = %t", got, ok)
		}
		for name, other := range bindingVariants(t, binding, byteIdx, max(mask, 1), domain) {
			if got, ok := other.Decode(token, len(position)); ok {
				t.Fatalf("%s: token accepted by another binding, position %x", name, got)
			}
		}
		data, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil {
			t.Fatal(err)
		}
		data[int(flipIdx)%len(data)] ^= max(flipMask, 1)
		if got, ok := binding.Decode(base64.RawURLEncoding.EncodeToString(data), len(position)); ok {
			t.Fatalf("flipped byte accepted: %x", got)
		}
		chars := []byte(token)
		i := int(flipIdx) % len(chars)
		if repl := base64URLAlphabet[int(flipMask)%len(base64URLAlphabet)]; repl != chars[i] {
			chars[i] = repl
			if got, ok := binding.Decode(string(chars), len(position)); ok {
				t.Fatalf("substituted character accepted: %x", got)
			}
		}
	})
}

// bindingVariants returns bindings that differ from base in exactly one field.
func bindingVariants(t testing.TB, base Binding, byteIdx, mask uint8, domain string) map[string]Binding {
	t.Helper()
	variants := map[string]Binding{}
	add := func(name string, change func(*Binding)) {
		other := base
		change(&other)
		variants[name] = other
	}
	add("key", func(b *Binding) { b.Key[byteIdx%32] ^= mask })
	add("filter", func(b *Binding) { b.Filter[byteIdx%16] ^= mask })
	if domain != base.Domain {
		add("domain", func(b *Binding) { b.Domain = domain })
	}
	ref := fuzzRef()
	for name, field := range map[string]func(*model.ScopeRef) *work.ID{
		"installation": func(r *model.ScopeRef) *work.ID { return &r.InstallationID },
		"organization": func(r *model.ScopeRef) *work.ID { return &r.OrganizationID },
		"project":      func(r *model.ScopeRef) *work.ID { return &r.ProjectID },
		"environment":  func(r *model.ScopeRef) *work.ID { return &r.EnvironmentID },
	} {
		changed := ref
		field(&changed)[byteIdx%16] ^= mask
		add(name, func(b *Binding) { b.Scope = cursorScope(t, changed, 6, model.SubjectHuman) })
	}
	shallow := ref
	shallow.EnvironmentID = work.ID{}
	add("scope depth", func(b *Binding) {
		scope, err := model.NewTenantScope(b.Scope.Subject(), work.ScopeProject, shallow)
		if err != nil {
			t.Fatal(err)
		}
		b.Scope = scope
	})
	if byteIdx != 0 && byteIdx != 6 {
		add("subject", func(b *Binding) { b.Scope = cursorScope(t, ref, byteIdx, model.SubjectHuman) })
	}
	add("subject kind", func(b *Binding) { b.Scope = cursorScope(t, ref, 6, model.SubjectSystem) })
	return variants
}
