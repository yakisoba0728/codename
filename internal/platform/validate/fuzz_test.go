package validate

import (
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// Every property below is computed with plain string checks and the standard library, never with a helper of
// the validators under test.

var (
	hexDigest  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hostLabel  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	hostPrefix = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?$`)
)

func hasControl(value string) bool {
	return strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) })
}

func hasPathSegment(value string, segments ...string) bool {
	for segment := range strings.SplitSeq(value, "/") {
		for _, banned := range segments {
			if segment == banned {
				return true
			}
		}
	}
	return false
}

func FuzzGitBranch(f *testing.F) {
	for _, seed := range []string{
		"main", "release/v1.2", "feature/a_b-c.d", "refs/heads/main", "refs/heads/refs/heads/x", "@", "-o", "--upload-pack=x",
		"a/../b", "a\x00b", "a b", "a..b", "a.lock", "a.lock/b", "a/.hidden", "a/", "/a", "a//b", "a.", "a@{1}", "a~1", "a^", "a:b",
		"a?", "a*", "a[", "a\\b", "a\r\nb", "HEAD", strings.Repeat("a", 256), "é",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, branch string) {
		if GitBranch(branch) && (unsafeBranch(branch) || !SameGitBranch(branch, branch)) {
			t.Fatalf("GitBranch accepted %q", branch)
		}
		name := strings.TrimPrefix(branch, "refs/heads/")
		if ApprovedGitBranch(branch) && (!GitBranch(name) || len(branch) > 255 ||
			!strings.HasPrefix(name, "refs/heads/") && !SameGitBranch(branch, name)) {
			t.Fatalf("ApprovedGitBranch accepted %q", branch)
		}
		if SameGitBranch(branch, name) != SameGitBranch(name, branch) {
			t.Fatalf("SameGitBranch is not symmetric for %q and %q", branch, name)
		}
	})
}

func unsafeBranch(branch string) bool {
	if branch == "" || branch == "@" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") ||
		strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") || strings.HasSuffix(branch, ".lock") ||
		strings.Contains(branch, "..") || strings.Contains(branch, "@{") || strings.Contains(branch, "//") ||
		strings.ContainsAny(branch, "~^:?*[\\") || hasControl(branch) || len(branch) > 255 {
		return true
	}
	for segment := range strings.SplitSeq(branch, "/") {
		if strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".lock") {
			return true
		}
	}
	return false
}

func FuzzGitSourceURL(f *testing.F) {
	for _, seed := range []string{
		"https://github.com/owner/repo", "https://github.com/owner/repo.git", "https://u:p@github.com/o/r", "https://github.com/o/r#x",
		"https://github.com/o/r?x=1", "https://github.com/o/r?", "http://github.com/o/r", "ssh://github.com/o/r", "git@github.com:o/r",
		"https://GitHub.com/o/r", "https://github.com:443/o/r", "https://github.com./o/r", "https://github.com/o/../r",
		"https://xn--bcher-kva.example/o/r", "https://" + strings.Repeat("a", 254) + "/o/r", "https://github.com/o/r\r\nHost: x",
		"https://github.com/o/r\x00", "https://127.0.0.1/o/r", "https://[::ffff:127.0.0.1]/o/r", "https://github.com/%2e%2e/r", "-o",
		"--upload-pack=x", "https://github.com/o/r/", "https://github.com//r", "https://github.com/o/r/extra",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		if !GitSourceURL(value) {
			return
		}
		u, err := url.Parse(value)
		if err != nil {
			t.Fatalf("GitSourceURL accepted unparsable %q: %v", value, err)
		}
		if u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Host == "" || u.Opaque != "" ||
			strings.ContainsAny(value, "@#?\\%") || hasControl(value) || strings.HasPrefix(value, "-") {
			t.Fatalf("GitSourceURL accepted %q (%+v)", value, u)
		}
		if owner := strings.TrimPrefix(u.Path, "/"); strings.Count(owner, "/") != 1 || hasPathSegment(owner, "", ".", "..") {
			t.Fatalf("GitSourceURL accepted %q with path %q", value, u.Path)
		}
	})
}

func FuzzGitPath(f *testing.F) {
	for _, seed := range []string{
		"", ".", "..", "src", "src/app", "a/b/c.txt", "/abs", "a/../b", "../x", "a//b", "a/./b", "a/", "-o", "--upload-pack=x", "a\x00b", "a\\b",
		"a\nb", ".git", ".git/config", "a/.GIT/x", "a/.gitignore", "CON", "é/x", strings.Repeat("a", 1025), "a b/c",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		if GitBuildContext(value) && value != "" && value != "." && !GitTreePath(value) {
			t.Fatalf("GitBuildContext accepted %q but GitTreePath did not", value)
		}
		if !GitTreePath(value) {
			return
		}
		if value == "" || strings.HasPrefix(value, "/") || path.IsAbs(value) || path.Clean(value) != value ||
			hasPathSegment(value, "", ".", "..") || strings.Contains(value, "\\") || strings.ContainsFunc(value, unicode.IsControl) ||
			len(value) > 1024 {
			t.Fatalf("GitTreePath accepted %q", value)
		}
		for segment := range strings.SplitSeq(value, "/") {
			if strings.EqualFold(segment, ".git") {
				t.Fatalf("GitTreePath accepted %q with a .git segment", value)
			}
		}
	})
}

func FuzzHTTPProbePath(f *testing.F) {
	for _, seed := range []string{
		"/", "/healthz", "/a/b/", "/a/../b", "//evil.example/x", "/a b", "/a\r\nHost: x", "/a\x00", "/a?x=1", "/a#x", "/a%2e%2e/b", "/a\\b",
		"http://h/x", "healthz", "", "/é", "/a/./b", "/a//b", "/a/b//", "*", "/" + strings.Repeat("a", 4096), "/a;x", "/a%00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		if !HTTPProbePath(value) {
			return
		}
		// A space is accepted on purpose: every caller sends the path through url.URL, which escapes it as %20.
		if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.ContainsFunc(value, unicode.IsControl) ||
			strings.ContainsAny(value, "?#\\%") {
			t.Fatalf("HTTPProbePath accepted %q", value)
		}
		u, err := url.Parse(value)
		if err != nil || u.Path != value || u.Scheme != "" || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			t.Fatalf("HTTPProbePath accepted %q, which parses as %+v (%v)", value, u, err)
		}
		if hasPathSegment(value, ".", "..") || strings.Contains(value, "//") {
			t.Fatalf("HTTPProbePath accepted %q with a non-canonical path", value)
		}
	})
}

// inetAtonPart matches one part of an IPv4 address as inet_aton reads it: decimal, octal or hexadecimal.
var inetAtonPart = regexp.MustCompile(`^(0x[0-9a-f]*|[0-9]+)$`)

func FuzzApplicationHostname(f *testing.F) {
	for _, seed := range []string{
		"app.example.com", "a.b", "HOST.Example", "host.example.", "xn--bcher-kva.example", "bücher.example", "localhost", "a", "-a.example",
		"a-.example", "a_b.example", "a..b", ".a.b", "a.b.", "1.2.3.4", "127.1", "::1", "[::1]", "::ffff:127.0.0.1", "a.b:80", "a b.example",
		"a\x00b.example", strings.Repeat("a", 63) + ".example", strings.Repeat("a", 64) + ".example", strings.Repeat("abcd.", 51) + "ab",
		strings.Repeat("a", 254), "a/b.example", "user@a.example", "0x7f.0.0.1", "0x7f.0x1", "a.0x1", "1e.example", "app.123",
		"127.0.0.0x", "0x.0x.0x.0x", "127.0x.0x.0x", "app.0x", "0x.1",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, host string) {
		if !ApplicationHostname(host) {
			return
		}
		if _, err := netip.ParseAddr(host); err == nil || len(host) > 253 || host != strings.ToLower(host) || !strings.Contains(host, ".") {
			t.Fatalf("ApplicationHostname accepted %q", host)
		}
		labels := strings.Split(host, ".")
		numeric := true
		for _, label := range labels {
			if len(label) > 63 || !hostLabel.MatchString(label) {
				t.Fatalf("ApplicationHostname accepted %q with label %q", host, label)
			}
			if !inetAtonPart.MatchString(label) {
				numeric = false
			}
		}
		if inetAtonPart.MatchString(labels[len(labels)-1]) || numeric {
			t.Fatalf("ApplicationHostname accepted %q, which a resolver may read as an IPv4 address", host)
		}
		// runtime.ValidKubernetesHostname only delegates to ApplicationHostname, so there is no second rule to compare.
	})
}

func FuzzRegistryReference(f *testing.F) {
	digest := "sha256:" + strings.Repeat("a1", 32)
	for _, seed := range []string{
		"registry.example.test/team/app", "registry.example.test/app:v1.2_rc-3", "registry.example.test:5000/team/app", "localhost:5000/app",
		"registry.example.test/app@" + digest, "registry.example.test/a/b:T@" + digest, "docker.io/library/nginx", "", "nginx",
		"registry.example.test:443/app", "registry.example.test:05000/app", "user:pass@registry.example.test/app", "https://registry.example.test/app",
		"registry.example.test/app@sha256:" + strings.Repeat("A1", 32), "registry.example.test/app@sha512:" + digest[7:], "registry.example.test/ap p",
		"registry.example.test/app\x00", "registry.example.test/../app", "registry.example.test/a//b", "-o", "--upload-pack=x", "[::1]:5000/app",
		"127.0.0.1:5000/app", "xn--bcher-kva.example/app", "REGISTRY.example.test/app", strings.Repeat("a", 256) + ".example/app",
	} {
		f.Add(seed, "https://"+strings.SplitN(seed, "/", 2)[0])
	}
	f.Fuzz(func(t *testing.T, image, origin string) {
		if OCIRepository(image) {
			_, components, _ := strings.Cut(image, "/")
			if hasControl(image) || strings.ContainsAny(image, "@#?\\") || strings.Contains(components, ":") || strings.Contains(components, "..") ||
				components != strings.ToLower(components) || len(image) > 255 || strings.HasSuffix(image, "/") || strings.Contains(image, "//") {
				t.Fatalf("OCIRepository accepted %q", image)
			}
		}
		if ref, err := RegistryImage(image); err == nil {
			checkImageReference(t, image, ref)
		}
		if base, err := RegistryRepository(origin, image); err == nil {
			if base.Scheme != "https" || base.User != nil || base.Host == "" || base.Hostname() == "" || base.Path != "" || base.RawQuery != "" ||
				base.Fragment != "" || hasControl(origin) || strings.ContainsAny(origin, "@#?\\") || hasControl(image) ||
				strings.ContainsAny(image, ":@\\") || image != strings.ToLower(image) || hasPathSegment(image, "", ".", "..") {
				t.Fatalf("RegistryRepository(%q, %q) accepted", origin, image)
			}
		}
	})
}

func checkImageReference(t *testing.T, image string, ref ImageReference) {
	t.Helper()
	host := strings.TrimPrefix(ref.Origin, "https://")
	if hasControl(image) || host == ref.Origin || !hostPrefix.MatchString(host) || ref.Repository == "" || strings.ContainsAny(image, "\\#?") ||
		ref.Repository != strings.ToLower(ref.Repository) || hasPathSegment(ref.Repository, "", ".", "..") || strings.HasSuffix(host, ":443") ||
		ref.Digest != "" && !hexDigest.MatchString(ref.Digest) || !strings.HasPrefix(image, host+"/") {
		t.Fatalf("RegistryImage(%q) = %+v", image, ref)
	}
	canonical := host + "/" + ref.Repository
	if ref.Digest != "" {
		canonical += "@sha256:" + ref.Digest
	}
	again, err := RegistryImage(canonical)
	if err != nil || again != ref {
		t.Fatalf("RegistryImage(%q) = %+v, %v; canonical form of %q was %+v", canonical, again, err, image, ref)
	}
	if _, err := RegistryRepository(ref.Origin, ref.Repository); err != nil {
		t.Fatalf("RegistryRepository rejects the origin and repository of accepted image %q: %v", image, err)
	}
}

func FuzzParseRegistryCredential(f *testing.F) {
	const marker = "S3cretMarker"
	for _, seed := range []string{
		"user:" + marker, "user:" + marker + "\n", ":" + marker, "user:", marker, marker + "!", "a.b-c_d~e+f/g==", "user:" + marker + "\x00",
		"user:" + marker + "\r\nX: y", "", ":", "::", "u:" + marker + ":x", "tok:" + marker,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		credential, err := ParseRegistryCredential(raw)
		if err == nil {
			checkCredential(t, raw, credential)
			return
		}
		for secret := range strings.SplitSeq(string(raw), ":") {
			if len(secret) > 3 && strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), marker) {
				t.Fatalf("error %q leaks input %q", err, secret)
			}
		}
	})
}

func checkCredential(t *testing.T, raw []byte, credential RegistryCredential) {
	t.Helper()
	input := string(raw)
	user, password, token := string(credential.Username), string(credential.Password), string(credential.Token)
	bearer := token != "" && user == "" && password == "" && token == input && !strings.ContainsAny(input, ":\r\n\x00 ")
	basic := token == "" && user != "" && password != "" && user+":"+password == input &&
		!strings.ContainsAny(input, "\r\n\x00") && !strings.Contains(user, ":")
	if len(raw) == 0 || len(raw) > 8192 || !bearer && !basic {
		t.Fatalf("credential %+v accepted from %q", credential, input)
	}
}

func FuzzEgressIP(f *testing.F) {
	for _, seed := range []string{
		"::", "::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:8.8.8.8", "fe80::1", "ff02::1", "fc00::1", "fd00::1", "2001:4860:4860::8888",
		"2001:db8::1", "2002::1", "64:ff9b::808:808", "100.64.0.1", "100.100.100.200", "169.254.169.254", "168.63.129.16", "255.255.255.255",
		"10.0.0.1", "172.16.0.1", "192.168.0.1", "0.0.0.0", "224.0.0.1", "8.8.8.8",
	} {
		addr := netip.MustParseAddr(seed)
		bytes := addr.As16()
		f.Add(bytes[:])
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) < 16 {
			return
		}
		mapped := netip.AddrFrom16([16]byte(raw))
		for _, address := range []netip.Addr{mapped, mapped.Unmap()} {
			checkEgressVerdicts(t, address)
		}
		if PublicEgressIP(mapped) != PublicEgressIP(mapped.Unmap()) {
			t.Fatalf("PublicEgressIP differs between %v and %v", mapped, mapped.Unmap())
		}
		// PrivateBackendIP deliberately refuses IPv4-mapped spellings, so only the plain form can be accepted.
		if mapped.Is4In6() && PrivateBackendIP(mapped) {
			t.Fatalf("PrivateBackendIP accepted the mapped form %v", mapped)
		}
	})
}

func checkEgressVerdicts(t *testing.T, address netip.Addr) {
	t.Helper()
	plain := address.Unmap()
	special := plain.IsLoopback() || plain.IsUnspecified() || plain.IsMulticast() || plain.IsLinkLocalUnicast()
	if PublicEgressIP(address) && (special || plain.IsPrivate() || PrivateBackendIP(plain) ||
		inAny(plain, "0.0.0.0/8", "100.64.0.0/10", "240.0.0.0/4", "255.255.255.255/32")) {
		t.Fatalf("PublicEgressIP accepted %v", address)
	}
	if PrivateBackendIP(address) && (address.Is4In6() || address.Zone() != "" || special || PublicEgressIP(plain) ||
		!inAny(plain, "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7", "100.64.0.0/10")) {
		t.Fatalf("PrivateBackendIP accepted %v", address)
	}
}

func inAny(address netip.Addr, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if netip.MustParsePrefix(prefix).Contains(address) {
			return true
		}
	}
	return false
}
