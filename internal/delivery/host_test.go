package delivery

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func withBase(raw, method string) Descriptor {
	d := validDescriptor()
	d.Method = method
	d.BaseURL = raw
	return d
}

func TestBaseURLValid(t *testing.T) {
	valid := []string{
		"https://example.com",
		"https://example.com:8443",
		"https://provider.example.com/arthneura/v1",
		"https://sub-domain.example.co.in",
		"https://xn--bcher-kva.example",
		"https://203.0.113.5",
		"https://203.0.113.5:8443",
		"https://[2001:db8::1]:8443",
	}
	for _, raw := range valid {
		if err := withBase(raw, "https").Validate(opts()); err != nil {
			t.Errorf("%q should be valid: %v", raw, err)
		}
	}
}

func TestBaseURLInvalid(t *testing.T) {
	invalidURLs := []string{
		"",
		"ftp://example.com",
		"http://example.com",
		"HTTPS://example.com",
		"https://Example.com",
		"https://user:pw@example.com",
		"https://example.com?x=1",
		"https://example.com#frag",
		"https://example.com/",
		"https://example.com/a/",
		"https://example.com/a//b",
		"https://example.com/a/./b",
		"https://example.com/a/../b",
		"https://example.com/%2e%2e/x",
		"https://example.com:",
		"https://example.com:0",
		"https://example.com:70000",
		"https://example.com:abc",
		"https://exa mple.com",
		"https://example.com/\"x",
		"https://example.com.",
		"https://-bad.example.com",
		"https://bad-.example.com",
		"https://a..example.com",
		"https://" + strings.Repeat("a", 64) + ".example.com",
		"https://example.com/" + strings.Repeat("a", 3000),
		// names that only resolve inside a private network
		"https://localhost",
		"https://localhost:8443",
		"https://foo.localhost",
		"https://printer.local",
		"https://db.internal",
		"https://nas.lan",
		"https://box.home.arpa",
		"https://intranet",
		// numeric spellings some stacks read as IPv4
		"https://0x7f.0.0.1",
		"https://127.1",
		"https://2130706433",
		// IPv4
		"https://127.0.0.1",
		"https://127.0.0.1:8090",
		"https://0.0.0.0",
		"https://10.1.2.3",
		"https://172.16.0.1",
		"https://172.31.255.255",
		"https://192.168.0.1",
		"https://169.254.169.254",
		"https://100.64.0.1",
		"https://198.18.0.1",
		"https://224.0.0.1",
		"https://240.0.0.1",
		// IPv6
		"https://[::1]",
		"https://[::]",
		"https://[::ffff:127.0.0.1]",
		"https://[fd00::1]",
		"https://[fe80::1]",
		"https://[ff02::1]",
		"https://[64:ff9b::7f00:1]",
		"https://[2002:7f00:1::]",
		"https://[fe80::1%25eth0]",
	}
	for _, raw := range invalidURLs {
		err := withBase(raw, "https").Validate(opts())
		if err == nil {
			t.Errorf("%q should be rejected", raw)
			continue
		}
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: error should wrap ErrInvalid: %v", raw, err)
		}
	}
}

func TestAllowLocal(t *testing.T) {
	local := Options{Now: testNow, AllowLocal: true}

	ok := []string{
		"http://127.0.0.1:8090",
		"http://localhost:8090",
		"https://localhost",
		"http://192.168.1.20:8090",
		"http://intranet:8090",
		"http://[::1]:8090",
	}
	for _, raw := range ok {
		method := "https"
		if strings.HasPrefix(raw, "http://") {
			method = "http"
		}
		if err := withBase(raw, method).Validate(local); err != nil {
			t.Errorf("%q should be allowed with the dev flag: %v", raw, err)
		}
	}

	stillBad := []string{
		"http://0.0.0.0:8090",
		"http://[::]:8090",
		"http://user:pw@localhost:8090",
		"http://localhost:8090?x=1",
		"http://Localhost:8090",
		"http://localhost:8090/",
	}
	for _, raw := range stillBad {
		if err := withBase(raw, "http").Validate(local); err == nil {
			t.Errorf("%q must stay rejected even with the dev flag", raw)
		}
	}
}

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "0.0.0.0", "10.0.0.1", "172.16.5.5", "192.168.1.1",
		"169.254.169.254", "100.64.0.1", "198.18.0.1", "224.0.0.1", "240.0.0.1",
		"::1", "::", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "fd00::1", "fe80::1",
		"ff02::1", "64:ff9b::7f00:1", "2002:7f00:1::",
	}
	for _, s := range blocked {
		if !IsBlockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	allowed := []string{
		"8.8.8.8", "1.1.1.1", "93.184.216.34", "203.0.113.5",
		"2001:db8::1", "2606:4700:4700::1111",
	}
	for _, s := range allowed {
		if IsBlockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should not be blocked", s)
		}
	}
}
