package validate

import (
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var (
	tailnet             = netip.MustParsePrefix("100.64.0.0/10")
	tailnetMetadata     = netip.MustParseAddr("100.100.100.200")
	repositoryComponent = regexp.MustCompile(`^[a-z0-9]+(([._]|__|-+)[a-z0-9]+)*$`)
)

// PrivateBackendIP accepts addresses suitable for an explicitly approved data path.
func PrivateBackendIP(ip netip.Addr) bool {
	return ip.Zone() == "" && !ip.Is4In6() && ip != tailnetMetadata &&
		(ip.IsPrivate() || tailnet.Contains(ip))
}

// ApplicationHostname accepts a canonical multi-label DNS name that no resolver reads as an address.
func ApplicationHostname(host string) bool {
	name, err := DNSName(host)
	_, ipErr := netip.ParseAddr(name)
	return err == nil && name == host && strings.Contains(name, ".") && ipErr != nil && !numericHost(name)
}

// numericHost reports names that inet_aton-style resolvers parse as an IPv4 address, such as "127.1" or
// "0x7f.0.0.1": a numeric (decimal or hexadecimal) top-level label, or a name whose labels are all decimal or hexadecimal numbers. A bare "0x"
// counts as a hexadecimal number because WHATWG URL parsers read it as zero.
func numericHost(name string) bool {
	labels := strings.Split(name, ".")
	if inetNumber(labels[len(labels)-1]) {
		return true
	}
	for _, label := range labels {
		if !inetNumber(label) {
			return false
		}
	}
	return true
}

// inetNumber reports a decimal label or "0x" followed by any number of hexadecimal digits.
func inetNumber(label string) bool {
	if digits, hex := strings.CutPrefix(label, "0x"); hex {
		return strings.Trim(digits, "0123456789abcdef") == ""
	}
	return label != "" && strings.Trim(label, "0123456789") == ""
}

// OCIRepository requires a registry and a canonical repository name without a tag or digest.
func OCIRepository(repository string) bool {
	registry, components, ok := strings.Cut(repository, "/")
	if !ok || len(repository) > 255 {
		return false
	}
	host, port, hasPort := strings.Cut(registry, ":")
	if !hasPort && !strings.Contains(host, ".") && host != "localhost" {
		return false
	}
	name, err := DNSName(host)
	if err != nil || name != host {
		return false
	}
	if hasPort {
		if _, err := Port(port); err != nil {
			return false
		}
	}
	for component := range strings.SplitSeq(components, "/") {
		if !repositoryComponent.MatchString(component) {
			return false
		}
	}
	return true
}

func HTTPProbePath(value string) bool {
	if Text(value, 4096) != nil || !strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\%#") {
		return false
	}
	target, err := url.ParseRequestURI(value)
	if err != nil || target.IsAbs() || target.RawQuery != "" || target.ForceQuery {
		return false
	}
	clean := path.Clean(target.Path)
	return target.Path == clean || clean != "/" && target.Path == clean+"/"
}
