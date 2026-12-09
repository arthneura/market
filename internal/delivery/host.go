package delivery

import (
	"net/netip"
	"strings"
)

// blockedPrefixes are ranges that are not ordinary public addresses but are
// not covered by the netip helper methods.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),     // "this network"
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),  // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"), // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),   // reserved
	netip.MustParsePrefix("64:ff9b::/96"),  // NAT64: can embed a private IPv4
	netip.MustParsePrefix("2002::/16"),     // 6to4: can embed a private IPv4
}

// blockedSuffixes are names that only ever resolve inside a private network.
var blockedSuffixes = []string{"localhost", "local", "localdomain", "internal", "lan", "home.arpa"}

// IsBlockedIP reports whether addr is not a public, routable address:
// loopback, unspecified, private, link-local, multicast, carrier-grade NAT and
// a few reserved or embedding ranges. IPv4-mapped IPv6 is unmapped first.
//
// A hostname can pass CheckHost and still resolve to a blocked address (DNS
// rebinding), so a client that fetches data must call this on the address it
// actually connects to, not only when the descriptor is announced.
func IsBlockedIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	if addr.Zone() != "" {
		return true
	}
	if addr.IsUnspecified() || addr.IsLoopback() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() || addr.IsMulticast() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// CheckHost validates the host part of a base_url (no brackets, no port).
// With allowLocal it accepts localhost, single-label names and private
// addresses, but never the unspecified address (0.0.0.0, ::).
func CheckHost(host string, allowLocal bool) error {
	if host == "" {
		return invalid("host is empty")
	}
	if strings.Contains(host, "%") {
		return invalid("host must not contain a zone or escape")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.IsUnspecified() {
			return invalid("host %s is the unspecified address", host)
		}
		if !allowLocal && IsBlockedIP(addr) {
			return invalid("host %s is not a public address", host)
		}
		return nil
	}
	return checkHostname(host, allowLocal)
}

func checkHostname(host string, allowLocal bool) error {
	if len(host) > 253 {
		return invalid("host is longer than 253 characters")
	}
	if strings.HasSuffix(host, ".") {
		return invalid("host must not end with a dot")
	}
	labels := strings.Split(host, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 {
			return invalid("host has an empty or over-long label")
		}
		if l[0] == '-' || l[len(l)-1] == '-' {
			return invalid("host label must not start or end with a hyphen")
		}
		for _, c := range l {
			ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-'
			if !ok {
				return invalid("host contains a character that is not allowed: %q", c)
			}
		}
	}
	if allowLocal {
		return nil
	}
	if len(labels) < 2 {
		return invalid("host must be a fully qualified domain name")
	}
	// Real top-level domains contain letters. This rejects 127.1, 2130706433,
	// 0x7f.0.0.1 and other numeric spellings some stacks read as IPv4.
	if !hasLetter(labels[len(labels)-1]) {
		return invalid("top-level domain must contain a letter")
	}
	for _, bad := range blockedSuffixes {
		if host == bad || strings.HasSuffix(host, "."+bad) {
			return invalid("host %s is a private-network name", host)
		}
	}
	return nil
}

func hasLetter(s string) bool {
	for _, c := range s {
		if c >= 'a' && c <= 'z' {
			return true
		}
	}
	return false
}
