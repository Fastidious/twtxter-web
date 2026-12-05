package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"git.mills.io/fastidious/twtxter/fetch"
)

// rebindingDNS is a DNS server for one name whose first answer is a public
// address and every later one 127.0.0.1, with no time to live: what an
// attacker's name server does to get past a check made before connecting.
func rebindingDNS(t *testing.T, name string) (*net.Resolver, *atomic.Int32) {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	var asked atomic.Int32
	go func() {
		buf := make([]byte, 512)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || len(m.Questions) != 1 {
				continue
			}
			q := m.Questions[0]
			m.Header.Response, m.Header.Authoritative = true, true
			m.Answers = nil
			if q.Type == dnsmessage.TypeA && strings.EqualFold(q.Name.String(), name+".") {
				ip := [4]byte{127, 0, 0, 1}
				if asked.Add(1) == 1 {
					ip = [4]byte{93, 184, 215, 14}
				}
				m.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 0},
					Body:   &dnsmessage.AResource{A: ip},
				}}
			}
			out, err := m.Pack()
			if err == nil {
				_, _ = pc.WriteTo(out, from)
			}
		}
	}()
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp4", pc.LocalAddr().String())
	}}
	return r, &asked
}

// A name that passes a look before the connection, then resolves to the
// pod's own machine, is refused when it's dialed.
func TestDNSRebinding(t *testing.T) {
	var reached atomic.Bool
	secret := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer secret.Close()
	_, port, _ := net.SplitHostPort(secret.Listener.Addr().String())

	g := New(nil)
	r, asked := rebindingDNS(t, "rebind.test")
	g.resolver = r
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// What a check before connecting sees: a public address.
	ips, err := r.LookupNetIP(ctx, "ip4", "rebind.test")
	if err != nil || len(ips) != 1 || g.Check(ips[0]) != nil {
		t.Fatalf("first lookup: %v %v", ips, err)
	}

	// The connection resolves again, and gets 127.0.0.1.
	client := &http.Client{Transport: g.Transport()}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://rebind.test:"+port+"/", nil)
	_, err = client.Do(req)
	if !errors.Is(err, ErrBlocked) {
		t.Errorf("err = %v, want ErrBlocked", err)
	}
	if reached.Load() {
		t.Error("the request reached the server on 127.0.0.1")
	}
	if n := asked.Load(); n < 2 {
		t.Errorf("the name was resolved %d times, want 2 or more", n)
	}

	// Gemini and Gopher dial through the same guard.
	for _, u := range []string{"gemini://rebind.test:" + port + "/twtxt.txt", "gopher://rebind.test:" + port + "/0/twtxt.txt"} {
		res := g.Fetcher(5*time.Second, 1<<20).Fetch(ctx, fetch.Request{URL: u})
		if !errors.Is(res.Err, ErrBlocked) {
			t.Errorf("%s: err = %v, want ErrBlocked", u, res.Err)
		}
	}
}

// The metadata service, loopback and link-local, by address and over each
// protocol the pod fetches.
func TestBlockedTargets(t *testing.T) {
	g := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, host := range []string{"127.0.0.1", "[::1]", "169.254.169.254", "[fe80::1]", "0.0.0.0", "[::ffff:127.0.0.1]"} {
		for _, scheme := range []string{"http", "https", "gemini", "gopher"} {
			u := scheme + "://" + host + ":9/twtxt.txt"
			res := g.Fetcher(5*time.Second, 1<<20).Fetch(ctx, fetch.Request{URL: u})
			if !errors.Is(res.Err, ErrBlocked) {
				t.Errorf("%s: err = %v, want ErrBlocked", u, res.Err)
			}
		}
	}
}
