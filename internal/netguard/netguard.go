// Package netguard keeps the pod's outgoing connections on the public
// internet. A feed or image URL is chosen by whoever writes it, so without
// this one could point the pod at its own network: the admin page of a
// router, a cloud metadata service, a database on localhost (SSRF).
//
// The check runs on every address a connection actually dials, after DNS
// and after each redirect, so neither a redirect nor a name that resolves
// differently the second time (DNS rebinding) gets past it.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"
)

// ErrBlocked is the error for an address that isn't on the public internet.
var ErrBlocked = errors.New("not a public internet address")

// Ranges that pass Go's IsGlobalUnicast but aren't the public internet, or
// that lead back into a private one.
var blocked = mustPrefixes(
	"0.0.0.0/8",       // "this network"
	"100.64.0.0/10",   // carrier-grade NAT
	"192.0.0.0/24",    // IETF protocol assignments
	"192.0.2.0/24",    // documentation
	"198.18.0.0/15",   // benchmarking
	"198.51.100.0/24", // documentation
	"203.0.113.0/24",  // documentation
	"240.0.0.0/4",     // reserved
	"64:ff9b::/96",    // NAT64: reaches IPv4 through a gateway
	"64:ff9b:1::/48",  // local NAT64
	"100::/64",        // discard
	"2001::/32",       // Teredo: embeds an IPv4 address
	"2001:db8::/32",   // documentation
	"2002::/16",       // 6to4: embeds an IPv4 address
)

func mustPrefixes(ss ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}

// Guard decides which addresses the pod may connect to.
type Guard struct {
	allow    []netip.Prefix
	resolver *net.Resolver // nil: the system's; tests bring their own DNS
}

// New returns a Guard that also allows the given private prefixes, for
// development or feeds on the pod's own network (fetch.allow_private).
func New(allow []netip.Prefix) *Guard {
	return &Guard{allow: allow}
}

// Check returns ErrBlocked unless ip is on the public internet or allowed.
func (g *Guard) Check(ip netip.Addr) error {
	ip = ip.Unmap() // ::ffff:127.0.0.1 is 127.0.0.1
	for _, p := range g.allow {
		if p.Contains(ip) {
			return nil
		}
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return ErrBlocked
	}
	for _, p := range blocked {
		if p.Contains(ip) {
			return ErrBlocked
		}
	}
	return nil
}

// Control is a net.Dialer Control function: it sees each address after DNS,
// just before the connection is made.
func (g *Guard) Control(network, address string, _ syscall.RawConn) error {
	if network != "tcp4" && network != "tcp6" {
		return fmt.Errorf("netguard: %s connections aren't allowed", network)
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("netguard: %w", err)
	}
	if err := g.Check(ap.Addr()); err != nil {
		return fmt.Errorf("netguard: %s: %w", ap.Addr(), err)
	}
	return nil
}

// Dialer returns a dialer that only connects where Check allows.
func (g *Guard) Dialer() *net.Dialer {
	return &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: g.Control, Resolver: g.resolver}
}

// DialContext dials only where Check allows; for protocols that bring
// their own client, such as Gemini and Gopher.
func (g *Guard) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return g.Dialer().DialContext(ctx, network, address)
}

// Fetcher returns a feed fetcher that only connects where Check allows,
// over HTTP(S), Gemini and Gopher alike.
func (g *Guard) Fetcher(timeout time.Duration, maxBytes int64) *fetch.Fetcher {
	f := fetch.New(timeout, maxBytes)
	tr := g.Transport()
	tr.ResponseHeaderTimeout = timeout
	f.Client = &http.Client{Transport: tr, Timeout: timeout}
	f.NetDialer = g.Dialer()
	return f
}

// Transport returns an HTTP transport that only connects where Check
// allows, and never through a proxy from the environment, which would
// dial for it.
func (g *Guard) Transport() *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           g.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxConnsPerHost:       4,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}
