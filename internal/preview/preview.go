// Package preview reads the card of a link in a twt: the page's OpenGraph
// title, description, site name and image, else its <title> and meta
// description.
package preview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// Card is what a link preview shows.
type Card struct {
	Site, Title, Description, Image string
}

// Fetcher fetches pages for their cards.
type Fetcher struct {
	Client    *http.Client // guarded against the private network
	UserAgent string
	// MaxBytes is how much of a page is read looking for its card.
	MaxBytes int64
}

// ErrNotPage: the link isn't to an HTML page.
var ErrNotPage = errors.New("preview: not an HTML page")

// Fetch reads the card of the page at u.
func (f *Fetcher) Fetch(ctx context.Context, u string) (Card, error) {
	base, err := url.Parse(u)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") {
		return Card{}, fmt.Errorf("preview: bad URL %q", u)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Card{}, err
	}
	req.Header.Set("User-Agent", f.UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9")
	res, err := f.Client.Do(req)
	if err != nil {
		return Card{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Card{}, fmt.Errorf("preview: %s answered %d", u, res.StatusCode)
	}
	mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if mt != "text/html" && mt != "application/xhtml+xml" {
		return Card{}, ErrNotPage
	}
	max := f.MaxBytes
	if max <= 0 {
		max = 512 << 10
	}
	body, err := charset.NewReader(io.LimitReader(res.Body, max), res.Header.Get("Content-Type"))
	if err != nil {
		return Card{}, err
	}
	// Redirects end somewhere else: relative images resolve against it.
	return Parse(res.Request.URL, body), nil
}

// OEmbed reads the card a site's oEmbed endpoint gives for one of its
// pages (the address names both): its title, the site's name, the author
// as the description, and the thumbnail. A video site tells a server more
// this way than its pages do.
func (f *Fetcher) OEmbed(ctx context.Context, endpoint string) (Card, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Card{}, fmt.Errorf("preview: bad oEmbed URL %q", endpoint)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Card{}, err
	}
	req.Header.Set("User-Agent", f.UserAgent)
	req.Header.Set("Accept", "application/json")
	res, err := f.Client.Do(req)
	if err != nil {
		return Card{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Card{}, fmt.Errorf("preview: %s answered %d", endpoint, res.StatusCode)
	}
	var o struct {
		Title        string `json:"title"`
		AuthorName   string `json:"author_name"`
		ProviderName string `json:"provider_name"`
		ThumbnailURL string `json:"thumbnail_url"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&o); err != nil {
		return Card{}, fmt.Errorf("preview: %s: %w", endpoint, err)
	}
	c := Card{Site: clean(o.ProviderName, 80), Title: clean(o.Title, 200), Description: clean(o.AuthorName, 300)}
	if c.Site == "" {
		c.Site = strings.TrimPrefix(u.Hostname(), "www.")
	}
	if t, err := url.Parse(strings.TrimSpace(o.ThumbnailURL)); err == nil && (t.Scheme == "http" || t.Scheme == "https") && t.Host != "" {
		c.Image = t.String()
	}
	return c, nil
}

// Parse reads a card from a page's head.
func Parse(base *url.URL, r io.Reader) Card {
	var c Card
	var title, desc string
	og := map[string]string{} // og:* and, as a fallback, twitter:*
	z := html.NewTokenizer(r)
	inTitle := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return finish(base, c, og, title, desc)
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			switch string(name) {
			case "title":
				inTitle = title == ""
			case "meta":
				var prop, content, mname string
				for hasAttr {
					var k, v []byte
					k, v, hasAttr = z.TagAttr()
					switch string(k) {
					case "property":
						prop = strings.ToLower(string(v))
					case "name":
						mname = strings.ToLower(string(v))
					case "content":
						content = string(v)
					}
				}
				if prop == "" && strings.HasPrefix(mname, "og:") {
					prop = mname // some pages say name="og:title"
				}
				switch {
				case strings.HasPrefix(prop, "og:"):
					if _, seen := og[prop]; !seen {
						og[prop] = content
					}
				case mname == "description" && desc == "":
					desc = content
				case strings.HasPrefix(mname, "twitter:"):
					if _, seen := og[mname]; !seen {
						og[mname] = content
					}
				}
			case "body":
				return finish(base, c, og, title, desc)
			}
		case html.TextToken:
			if inTitle {
				title += string(z.Text())
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "title":
				inTitle = false
			case "head":
				return finish(base, c, og, title, desc)
			}
		}
	}
}

func finish(base *url.URL, c Card, og map[string]string, title, desc string) Card {
	c.Title = clean(first(og["og:title"], og["twitter:title"], title), 200)
	c.Description = clean(first(og["og:description"], og["twitter:description"], desc), 300)
	c.Site = clean(og["og:site_name"], 80)
	if c.Site == "" {
		c.Site = strings.TrimPrefix(base.Hostname(), "www.")
	}
	if img := strings.TrimSpace(first(og["og:image:secure_url"], og["og:image"])); img != "" {
		if u, err := base.Parse(img); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			c.Image = u.String()
		}
	}
	return c
}

func first(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// clean collapses whitespace and cuts at max runes. The tokenizer has
// already decoded entities: decoding again would turn a page's "&amp;lt;"
// into "<".
func clean(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max-1])) + "…"
}
