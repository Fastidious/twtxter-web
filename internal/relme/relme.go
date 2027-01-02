// Package relme reads which addresses a page says are its owner's too: its
// links with rel="me". A profile's link is verified when the page it leads
// to links back to the profile that way.
package relme

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"git.mills.io/fastidious/twtxter/twtxt"
)

const (
	maxBytes = 1 << 20 // how much of a page is read
	maxLinks = 100     // how many of its links are kept
	maxURL   = 2000    // and how long each may be
)

// ErrDown: the page couldn't be read this time, which says nothing of what
// it links.
var ErrDown = errors.New("relme: couldn't read the page")

// Checkable tells whether a link can be verified at all: only over https,
// where nobody on the way can answer for the site.
func Checkable(link string) bool {
	u, err := url.Parse(link)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// Fetcher fetches pages for their links.
type Fetcher struct {
	Client    *http.Client // guarded against the private network
	UserAgent string
}

// Fetch returns the addresses the page at link links with rel="me". A page
// that's gone, isn't HTML or redirects to another site has none; one that
// fails to answer is an error.
func (f *Fetcher) Fetch(ctx context.Context, link string) ([]string, error) {
	if !Checkable(link) {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, nil // no page can be there
	}
	req.Header.Set("User-Agent", f.UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9")
	res, err := f.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDown, err)
	}
	defer res.Body.Close()
	// A redirect to another site would lend this one's name to that one's
	// page: many sites have an address that redirects anywhere.
	end := res.Request.URL
	if end.Scheme != "https" || site(end) != site(req.URL) {
		return nil, nil
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return nil, nil
	default:
		return nil, fmt.Errorf("%w: it answered %d", ErrDown, res.StatusCode)
	}
	mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if mt != "text/html" && mt != "application/xhtml+xml" {
		return nil, nil
	}
	body, err := charset.NewReader(io.LimitReader(res.Body, maxBytes), res.Header.Get("Content-Type"))
	if errors.Is(err, io.EOF) {
		return nil, nil // an empty page
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDown, err)
	}
	mes, err := Parse(end, body)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrDown, err)
	}
	return mes, nil
}

// site is a URL's host, "www." aside, with its port if it isn't https's.
func site(u *url.URL) string {
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if p := u.Port(); p != "" && p != "443" {
		h += ":" + p
	}
	return h
}

// Parse reads the addresses a page links with rel="me", in <a> and <link>
// elements anywhere on it, resolved against the page's own.
func Parse(base *url.URL, r io.Reader) ([]string, error) {
	var out []string
	z := html.NewTokenizer(r)
	for {
		switch z.Next() {
		case html.ErrorToken:
			if err := z.Err(); err != io.EOF {
				return nil, err
			}
			return out, nil
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			if n := string(name); n != "a" && n != "link" {
				continue
			}
			var rel, href string
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				switch string(k) {
				case "rel":
					rel = string(v)
				case "href":
					href = strings.TrimSpace(string(v))
				}
			}
			isMe := slices.ContainsFunc(strings.Fields(rel), func(t string) bool { return strings.EqualFold(t, "me") })
			if !isMe || href == "" {
				continue
			}
			u, err := base.Parse(href)
			if err != nil || u.Host == "" {
				continue
			}
			if s := u.String(); len(s) <= maxURL && !slices.Contains(out, s) {
				if out = append(out, s); len(out) == maxLinks {
					return out, nil
				}
			}
		}
	}
}

// Names tells whether mes, a page's rel="me" addresses, name a feed known
// by addrs: one of them, or the folder of one that's called twtxt.txt,
// which is its owner's page or site (https://pod.example/~ada).
func Names(mes, addrs []string) bool {
	own := map[string]bool{}
	for _, a := range addrs {
		own[twtxt.NormalizeFeedURL(a)] = true
		if u, err := url.Parse(a); err == nil && path.Base(u.Path) == "twtxt.txt" {
			u.Path, u.RawPath, u.RawQuery, u.Fragment = path.Dir(u.Path), "", "", ""
			own[twtxt.NormalizeFeedURL(u.String())] = true
		}
	}
	return slices.ContainsFunc(mes, func(m string) bool { return own[twtxt.NormalizeFeedURL(m)] })
}
