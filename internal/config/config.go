// Package config reads the pod's configuration: a TOML file, with command
// line flags laid over it.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Config is the pod's configuration. The zero value of a field means its
// default.
type Config struct {
	// PublicURL is where people reach the pod, as the reverse proxy serves
	// it: https://pod.example. Feed URLs, and so twt hashes, are built on
	// it, so it must not change once people post.
	PublicURL string `toml:"public_url"`
	// Listen is the address the pod's plain HTTP server binds, behind the
	// proxy.
	Listen string `toml:"listen"`
	// DataDir holds the database, the feeds and uploads.
	DataDir string `toml:"data_dir"`
	// Name is what the pod calls itself.
	Name string `toml:"name"`
	// TrustedProxies are the addresses whose X-Forwarded-For the pod
	// believes, as addresses or CIDR prefixes.
	TrustedProxies []string `toml:"trusted_proxies"`

	Fetch   Fetch   `toml:"fetch"`
	Sync    Sync    `toml:"sync"`
	Publish Publish `toml:"publish"`

	// Filled by Finish.
	Public  *url.URL       `toml:"-"`
	Proxies []netip.Prefix `toml:"-"`
}

// Fetch configures fetching other feeds and images.
type Fetch struct {
	// AllowPrivate lets the pod fetch from these private or loopback
	// prefixes, which it otherwise refuses. For development, and pods
	// that follow feeds on their own network.
	AllowPrivate []string `toml:"allow_private"`
	// NoPreviews turns off link previews: the pod then never fetches the
	// pages twts link to, nor those profiles do to verify them.
	NoPreviews bool `toml:"no_previews"`

	Private []netip.Prefix `toml:"-"`
}

// Sync configures fetching the feeds people on the pod follow.
type Sync struct {
	// Interval is how often each feed is fetched, however many people
	// follow it. A feed's "# refresh" can only make it longer.
	Interval Duration `toml:"interval"`
	// Contact is how a feed's owner reaches whoever runs the pod, sent in
	// the User-Agent once several people here follow the feed: an email
	// address or a URL. The pod's own URL by default.
	Contact string `toml:"contact"`
}

// Publish configures the admin's publish hook: a shell command run after a
// person's feed changes, to mirror it elsewhere. It runs in the feed's
// folder with TWTXTER_USER, TWTXTER_FEED_FILE, TWTXTER_FEED_DIR,
// TWTXTER_CHANGED_FILES, TWTXTER_ACTION and TWTXTER_TWT_HASH set, and
// otherwise only PATH, HOME, LANG and the variables in Env. When an admin
// deletes an account it runs once more with TWTXTER_ACTION=remove, in the
// folder above the feed's, which is gone by then. People on the pod never
// run commands. Keep this file owned by root and read-only to
// the pod's user.
type Publish struct {
	Hook    string            `toml:"hook"`
	Timeout Duration          `toml:"timeout"` // default 60s
	Env     map[string]string `toml:"env"`
}

// Duration is a time.Duration written as a string, such as "5m".
type Duration struct{ time.Duration }

// UnmarshalText reads "90s", "5m", "1h".
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

// MinInterval is the shortest sync interval a pod may use.
const MinInterval = 10 * time.Second

// Defaults.
const (
	DefaultInterval = 5 * time.Minute
	DefaultListen   = "127.0.0.1:8080"
	DefaultDataDir  = "data"
	DefaultName     = "twtxter"
)

// Load reads the file at path, rejecting keys it doesn't know, so a typo
// doesn't silently leave a default. An empty path means defaults only.
// Call Finish once any flags are applied.
func Load(path string) (*Config, error) {
	c := &Config{}
	if path == "" {
		return c, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dec := toml.NewDecoder(f).DisallowUnknownFields()
	if err := dec.Decode(c); err != nil {
		var strict *toml.StrictMissingError
		if errors.As(err, &strict) {
			return nil, fmt.Errorf("%s: unknown setting:\n%s", path, strict.String())
		}
		var de *toml.DecodeError
		if errors.As(err, &de) {
			row, col := de.Position()
			return nil, fmt.Errorf("%s:%d:%d: %s", path, row, col, de.Error())
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Finish fills in defaults and checks the configuration.
func (c *Config) Finish() error {
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	if c.DataDir == "" {
		c.DataDir = DefaultDataDir
	}
	if c.Name == "" {
		c.Name = DefaultName
	}
	if c.Sync.Interval.Duration == 0 {
		c.Sync.Interval.Duration = DefaultInterval
	}
	if c.Sync.Interval.Duration < MinInterval {
		return fmt.Errorf("sync.interval %s: at least %s", c.Sync.Interval.Duration, MinInterval)
	}
	if c.TrustedProxies == nil {
		c.TrustedProxies = []string{"127.0.0.1", "::1"}
	}
	if c.PublicURL == "" {
		host, _, err := net.SplitHostPort(c.Listen)
		if err != nil {
			return fmt.Errorf("listen %q: %w", c.Listen, err)
		}
		ip, err := netip.ParseAddr(host)
		if host != "localhost" && (err != nil || !ip.IsLoopback()) {
			return errors.New("public_url is required: the address people reach the pod at, such as https://pod.example")
		}
		c.PublicURL = "http://" + c.Listen
	}
	u, err := url.Parse(strings.TrimSuffix(c.PublicURL, "/"))
	if err != nil {
		return fmt.Errorf("public_url: %w", err)
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("public_url %q: want http(s)://host", c.PublicURL)
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("public_url %q: the pod serves from the root of its host, so give just the scheme and host", c.PublicURL)
	}
	c.Public = u
	c.PublicURL = u.String()
	if c.Sync.Contact == "" {
		c.Sync.Contact = c.PublicURL
	}

	if c.Proxies, err = prefixes(c.TrustedProxies); err != nil {
		return fmt.Errorf("trusted_proxies: %w", err)
	}
	if c.Fetch.Private, err = prefixes(c.Fetch.AllowPrivate); err != nil {
		return fmt.Errorf("fetch.allow_private: %w", err)
	}
	return nil
}

// Secure reports whether people reach the pod over HTTPS.
func (c *Config) Secure() bool { return c.Public.Scheme == "https" }

func prefixes(ss []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(ss))
	for _, s := range ss {
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("%q is neither an address nor a prefix", s)
		}
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}
