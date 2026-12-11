package main

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"github.com/arthneura/arthneura-market/internal/delivery"
)

// guardControl is a net.Dialer.Control function. The dialer calls it for every
// connection attempt after the host name has been resolved, with the literal
// ip:port it is about to connect to. Checking here (and not when the
// descriptor is announced) is what defeats DNS rebinding: a name that looked
// public yesterday cannot send us to a private address today.
func guardControl(allowLocal bool) func(network, address string, c syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		if allowLocal {
			return nil
		}
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("refusing to dial %q: not an ip:port", address)
		}
		if delivery.IsBlockedIP(ap.Addr()) {
			return fmt.Errorf("refusing to connect to %s: not a public address", ap.Addr())
		}
		return nil
	}
}

// newGuardedClient is the HTTP client used to fetch data from a provider named
// in a delivery descriptor. It never follows redirects, ignores proxy
// environment variables (a proxy would resolve the name itself and skip the
// guard) and refuses to connect to non-public addresses unless allowLocal.
func newGuardedClient(timeout time.Duration, allowLocal bool) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: guardControl(allowLocal),
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: timeout,
			MaxIdleConns:          4,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
