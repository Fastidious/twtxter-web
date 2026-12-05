package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pod.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	c, err := Load(write(t, `
public_url = "https://pod.example/"
data_dir = "/var/lib/twtxter-web"
trusted_proxies = ["10.0.0.0/8", "127.0.0.1"]
[fetch]
allow_private = ["192.168.1.0/24"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Finish(); err != nil {
		t.Fatal(err)
	}
	if c.PublicURL != "https://pod.example" || !c.Secure() || c.Listen != DefaultListen || c.Name != DefaultName {
		t.Errorf("config = %+v", c)
	}
	if len(c.Proxies) != 2 || c.Proxies[1].String() != "127.0.0.1/32" || c.Fetch.Private[0].String() != "192.168.1.0/24" {
		t.Errorf("prefixes = %v %v", c.Proxies, c.Fetch.Private)
	}
}

func TestErrors(t *testing.T) {
	if _, err := Load(write(t, "publik_url = \"x\"\n")); err == nil || !strings.Contains(err.Error(), "publik_url") {
		t.Errorf("unknown key: %v", err)
	}
	for _, tc := range []struct {
		c    Config
		want string
	}{
		{Config{Listen: "0.0.0.0:8080"}, "public_url is required"},
		{Config{PublicURL: "https://pod.example/sub"}, "root of its host"},
		{Config{PublicURL: "ftp://pod.example"}, "want http(s)"},
		{Config{PublicURL: "https://pod.example", TrustedProxies: []string{"nope"}}, "trusted_proxies"},
	} {
		if err := tc.c.Finish(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.c, err, tc.want)
		}
	}
	// On loopback, the public URL can be left out.
	c := Config{}
	if err := c.Finish(); err != nil || c.PublicURL != "http://127.0.0.1:8080" {
		t.Errorf("loopback default: %v %q", err, c.PublicURL)
	}
}
