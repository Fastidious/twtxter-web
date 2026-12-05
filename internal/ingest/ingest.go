// Package ingest turns a fetched feed into what the store keeps: its
// metadata and its twts, hashed and linked to what they answer and
// mention.
package ingest

import (
	"strings"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// MaxTwts is the most twts kept from one fetch: the newest. A feed that
// long rotates into archives, which the pod reads on demand.
const MaxTwts = 5000

// Parse reads the feed fetched from feedURL.
func Parse(feedURL string, body []byte) (store.FeedMeta, []store.NewTwt) {
	f := twtxt.ParseBytes(body)
	m := f.Meta
	meta := store.FeedMeta{
		HashURL:     feedURL,
		Nick:        strings.TrimSpace(m.Nick()),
		Description: strings.TrimSpace(m.Description()),
		Avatar:      m.Avatar(feedURL),
		Kind:        m.Type(),
	}
	// Twts are hashed with the feed's first "# url", its identity.
	if urls := m.URLs(); len(urls) > 0 && strings.TrimSpace(urls[0]) != "" {
		meta.HashURL = strings.TrimSpace(urls[0])
	}
	for _, l := range m.Links() {
		if safeLink(l.URL) {
			meta.Links = append(meta.Links, store.Link{Title: l.Text, URL: l.URL})
		}
	}
	follows := m.Follows()
	seen := map[string]bool{}
	for _, fl := range follows {
		norm := twtxt.NormalizeFeedURL(fl.URL)
		if norm == "" || seen[norm] || !safeLink(fl.URL) {
			continue
		}
		seen[norm] = true
		meta.Follows = append(meta.Follows, store.Follow{Nick: fl.Nick, URL: fl.URL, Norm: norm})
	}
	meta.Following = len(meta.Follows)
	if n, ok := m.Following(); ok {
		meta.Following = n
	}
	if p, ok := m.Prev(); ok {
		meta.Prev = twtxt.ResolveURL(feedURL, p.File)
	}
	if r, ok := m.Refresh(); ok {
		meta.Refresh = int64(r.Seconds())
	}

	twts := f.Twts
	if len(twts) > MaxTwts {
		// Feeds append, so the newest are at the end.
		twts = twts[len(twts)-MaxTwts:]
	}
	out := make([]store.NewTwt, 0, len(twts))
	for _, t := range twts {
		out = append(out, Twt(meta.HashURL, t))
	}
	return meta, out
}

// safeLink keeps links a browser may follow from the pod's pages.
func safeLink(u string) bool {
	l := strings.ToLower(strings.TrimSpace(u))
	for _, p := range []string{"https://", "http://", "gemini://", "gopher://", "mailto:"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

// Twt is a twt as the pod stores it: its hash for the feed's hash URL, the
// twt it answers and whom it mentions.
func Twt(hashURL string, t twtxt.Twt) store.NewTwt {
	hash, ver := twtxt.Hash(hashURL, t.Created, t.Text)
	nt := store.NewTwt{Hash: hash, Version: ver, Created: t.Created, TsRaw: t.TSRaw, Text: t.Text}
	if s := twtxt.SubjectOf(t.Text); s != nil && s.Hash != "" {
		nt.Parent = s.Hash
	}
	seen := map[string]bool{}
	for _, mn := range twtxt.MentionsOf(t.Text) {
		if n := twtxt.NormalizeFeedURL(mn.URL); n != "" && !seen[n] {
			seen[n] = true
			nt.Mentions = append(nt.Mentions, n)
		}
	}
	return nt
}
