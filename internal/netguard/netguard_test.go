package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	g := New(nil)
	for _, tc := range []struct {
		ip string
		ok bool
	}{
		{"1.1.1.1", true},
		{"93.184.215.14", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"127.1.2.3", false},
		{"::1", false},
		{"::ffff:127.0.0.1", false},
		{"0.0.0.0", false},
		{"::", false},
		{"10.0.0.1", false},
		{"172.16.5.4", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false}, // cloud metadata
		{"fd00:ec2::254", false},   // AWS metadata over IPv6
		{"fe80::1", false},
		{"100.64.0.1", false},
		{"198.18.0.1", false},
		{"224.0.0.1", false},
		{"255.255.255.255", false},
		{"64:ff9b::7f00:1", false}, // NAT64 for 127.0.0.1
		{"2002:7f00:1::", false},   // 6to4 for 127.0.0.1
		{"2001:db8::1", false},
	} {
		err := g.Check(netip.MustParseAddr(tc.ip))
		if (err == nil) != tc.ok {
			t.Errorf("Check(%s) = %v, want ok=%v", tc.ip, err, tc.ok)
		}
	}
}

func TestAllowPrivate(t *testing.T) {
	g := New([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	if err := g.Check(netip.MustParseAddr("127.0.0.1")); err != nil {
		t.Errorf("allowed prefix refused: %v", err)
	}
	if err := g.Check(netip.MustParseAddr("127.0.0.2")); err == nil {
		t.Error("127.0.0.2 is outside the allowed prefix")
	}
}

// The transport refuses a loopback server, including through a redirect
// from an allowed one, and a name that resolves to loopback.
func TestTransport(t *testing.T) {
	secret := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("secret")) }))
	defer secret.Close()

	client := &http.Client{Transport: New(nil).Transport()}
	for _, u := range []string{secret.URL, strings.Replace(secret.URL, "127.0.0.1", "localhost", 1)} {
		_, err := client.Get(u)
		if !errors.Is(err, ErrBlocked) {
			t.Errorf("GET %s: err = %v, want ErrBlocked", u, err)
		}
	}

	// Allow 127.0.0.1, where a server redirects to [::1]: the redirect's
	// target is refused.
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("no IPv6 loopback here: %v", err)
	}
	inner := httptest.NewUnstartedServer(secret.Config.Handler)
	inner.Listener = l
	inner.Start()
	defer inner.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inner.URL, http.StatusFound)
	}))
	defer front.Close()
	client = &http.Client{Transport: New([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}).Transport()}
	res, err := client.Get(front.URL + "/hop")
	if !errors.Is(err, ErrBlocked) {
		if res != nil {
			res.Body.Close()
		}
		t.Errorf("redirect to [::1]: err = %v, want ErrBlocked", err)
	}
	// The allowed server itself answers.
	res, err = client.Get(secret.URL)
	if err != nil {
		t.Fatalf("allowed address refused: %v", err)
	}
	res.Body.Close()
}

func TestControlRefusesUDP(t *testing.T) {
	d := New(nil).Dialer()
	_, err := d.DialContext(context.Background(), "udp", "1.1.1.1:53")
	if err == nil {
		t.Error("udp dial allowed")
	}
}
