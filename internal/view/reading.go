package view

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/richtext"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/video"
)

// Filters.

// Filter is a filter ready to match.
type Filter struct {
	store.Filter
	re *regexp.Regexp
}

// MaxFilterLen bounds a filter's keyword or pattern.
const MaxFilterLen = 500

// CompileFilter checks a filter and prepares it.
func CompileFilter(f store.Filter) (Filter, error) {
	out := Filter{Filter: f}
	switch {
	case strings.TrimSpace(f.Value) == "":
		return out, errors.New("Enter a word or a pattern.")
	case len(f.Value) > MaxFilterLen:
		return out, fmt.Errorf("Keep it under %d characters.", MaxFilterLen)
	case f.Action != "hide" && f.Action != "dim":
		return out, errors.New("A filter hides or dims.")
	}
	switch f.Kind {
	case "keyword":
	case "regex":
		re, err := regexp.Compile(f.Value)
		if err != nil {
			return out, fmt.Errorf("That isn't a regular expression: %s.", strings.TrimPrefix(err.Error(), "error parsing regexp: "))
		}
		out.re = re
	default:
		return out, errors.New("A filter matches a keyword or a regular expression.")
	}
	return out, nil
}

// Match reports whether the filter matches a twt's text: twtxter's
// keyword (in any case) and regex filters.
func (f Filter) Match(text string) bool {
	if f.re != nil {
		return f.re.MatchString(text)
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(f.Value))
}

// Filtered reports whether filters hide a twt's text, and whether a dim
// filter applies to it.
func Filtered(fs []Filter, text string) (hidden, dim bool) {
	for _, f := range fs {
		if !f.Match(text) {
			continue
		}
		if f.Action == "hide" {
			return true, false
		}
		dim = true
	}
	return false, dim
}

// LoadFilters reads a person's filters, ready to match. One that no
// longer compiles is left out.
func LoadFilters(ctx context.Context, st *store.Store, userID int64) ([]Filter, error) {
	fs, err := st.Filters(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Filter, 0, len(fs))
	for _, f := range fs {
		if c, err := CompileFilter(f); err == nil {
			out = append(out, c)
		}
	}
	return out, nil
}

// Hidden reports whether the viewer's filters hide a twt. Their own twts
// are never hidden.
func (v Viewer) Hidden(t store.Twt) bool {
	if t.FeedID == v.Own.ID || len(v.Filters) == 0 {
		return false
	}
	h, _ := Filtered(v.Filters, t.Text)
	return h
}

func (v Viewer) dim(t store.Twt) bool {
	if t.FeedID == v.Own.ID || len(v.Filters) == 0 {
		return false
	}
	_, d := Filtered(v.Filters, t.Text)
	return d
}

// Embeds.

// permalinkPath is a twt's permalink: a pod's /~nick/<hash>, or yarn's
// /twt/<hash>.
var permalinkPath = regexp.MustCompile(`^/(?:~[^/]+|twt)/([a-z2-7]{7}|[a-z2-7]{12})/?$`)

// convPath is a conversation here, opened at one of its twts: the link
// Copy link gives for a twt from elsewhere.
var convPath = regexp.MustCompile(`^/t/([a-z2-7]{7}|[a-z2-7]{12})/?$`)

// QuotedHash is the hash a link to a twt's permalink names, if it is one.
// host is the pod's own: its /t/<hash> links count, while on another site
// such a path may be anything (a forum's topic, say).
func QuotedHash(link, host string) string {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	if m := permalinkPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	if host != "" && strings.EqualFold(u.Host, host) {
		if m := convPath.FindStringSubmatch(u.Path); m != nil {
			return m[1]
		}
	}
	return ""
}

// PreviewURL says whether a link gets a preview card: http(s) links to
// pages, not to twts and not to feeds. host is the pod's own.
func PreviewURL(link, host string) bool {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return QuotedHash(link, host) == "" && !strings.HasSuffix(strings.ToLower(u.Path), ".txt")
}

// links are the links of a twt's text, mentions and images left out, bare
// links to images too: those show as the image. Links on quoted lines are
// left out as well: a reply quoting its parent would otherwise show the
// parent's card in place of its own.
func links(text string) []string {
	var out []string
	for _, tok := range twtxt.ParseText(text).Tokens {
		if tok.Kind == twtxt.KLink && tok.URL != "" && !tok.Quote && !richtext.BareImage(tok) {
			out = append(out, tok.URL)
		}
	}
	return out
}

// embedPlan is what a twt's cards would show: the first video it links,
// the first page it links that isn't a video, and the first twt it quotes.
type embedPlan struct {
	video       string
	vid         video.Video
	link, quote string
}

func planEmbeds(text, host string) embedPlan {
	var p embedPlan
	for _, l := range links(text) {
		if h := QuotedHash(l, host); h != "" {
			if p.quote == "" {
				p.quote = h
			}
		} else if v, ok := video.Parse(l); ok {
			if p.video == "" {
				p.video, p.vid = l, v
			}
		} else if p.link == "" && PreviewURL(l, host) {
			p.link = l
		}
	}
	return p
}

// embeds adds the cards to presented twts: a video, which shows straight
// away and gains its title with its card; a link's preview, when the pod
// has fetched it (and asks for it otherwise); and a quoted twt the pod
// knows, shown without cards of its own.
func (p *Presenter) embeds(ctx context.Context, v Viewer, ts []store.Twt, out []api.Twt) error {
	plans := make([]embedPlan, len(ts))
	var urls []string
	quoted := map[string]bool{}
	for i, t := range ts {
		plans[i] = planEmbeds(t.Text, p.Host)
		for _, u := range []string{plans[i].video, plans[i].link} {
			if u != "" {
				urls = append(urls, u)
			}
		}
		if h := plans[i].quote; h != "" && h != t.Hash {
			quoted[h] = true
		}
	}
	previews, err := p.st.Previews(ctx, urls)
	if err != nil {
		return err
	}
	for _, u := range urls {
		pv, ok := previews[u]
		if p.WantPreview != nil && (!ok || p.Stale != nil && p.Stale(u, pv.FetchedAt)) {
			p.WantPreview(u) // the card it has shows meanwhile
		}
	}
	quotes := map[string]api.Twt{}
	if len(quoted) > 0 {
		var qs []store.Twt
		for h := range quoted {
			q, err := p.st.TwtByHash(ctx, h)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if !q.Present || (q.Held && q.FeedID != v.Own.ID) || v.Hidden(q) {
				continue
			}
			qs = append(qs, q)
		}
		shown, err := p.twts(ctx, v, qs, false)
		if err != nil {
			return err
		}
		for _, q := range shown {
			quotes[q.Hash] = q
		}
	}
	for i := range out {
		if pl := plans[i]; pl.video != "" {
			card := &api.Video{Provider: pl.vid.Provider, ID: pl.vid.ID, URL: pl.video, Start: pl.vid.Start, Vertical: pl.vid.Vertical}
			if p.Image != nil {
				card.Thumb = p.Image(pl.vid.Thumb())
			}
			// A card fetched from the page itself before videos had their
			// own may be a cookie consent page's: only YouTube's is the
			// video's.
			if pv, ok := previews[pl.video]; ok && pv.Status == "ok" && pv.Site == "YouTube" {
				card.Title = pv.Title
			}
			out[i].Embeds = append(out[i].Embeds, api.Embed{Kind: "video", Video: card})
		}
		if pv, ok := previews[plans[i].link]; ok && pv.Status == "ok" {
			lp := &api.LinkPreview{URL: pv.URL, Site: pv.Site, Title: pv.Title, Description: pv.Description}
			if pv.Image != "" && p.Image != nil {
				lp.Image = p.Image(pv.Image)
			}
			out[i].Embeds = append(out[i].Embeds, api.Embed{Kind: "link", Link: lp})
		}
		if q, ok := quotes[plans[i].quote]; ok {
			out[i].Embeds = append(out[i].Embeds, api.Embed{Kind: "twt", Twt: &q})
		}
	}
	return nil
}
