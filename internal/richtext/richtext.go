// Package richtext turns a twt's tokens (twtxt.ParseText) into the block
// tree the web client renders: paragraphs with line breaks, quotes, bulleted
// lists and fenced code, with mentions resolved to feeds and images routed
// through the image proxy. A bare link to an image shows as the image, and
// paragraphs of nothing but images gather into one gallery.
package richtext

import (
	"net/url"
	"path"
	"slices"
	"strings"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter/twtxt"
)

// Resolver supplies what the tokens alone can't say.
type Resolver interface {
	// Mention resolves @<nick url> (and the bare @nick, whose URL is "").
	Mention(m twtxt.Mention) api.Inline
	// Image returns the same-origin URL an image is shown from.
	Image(src string) string
}

// Build turns tokens into blocks, their words set in typographic
// punctuation (see smarten). It never returns nil: the client maps
// over a twt's body, and JSON has null for a nil slice.
func Build(toks []twtxt.Token, r Resolver) []api.Block {
	if b := blocks(splitLines(smarten(toks)), r); b != nil {
		return b
	}
	return []api.Block{}
}

// Addressing separates a reply's addressing (its subject and the mentions
// around it) from its body, as twtxt.SplitAddressing does. Only a subject
// with a hash makes a reply, as ingest threads twts: a free-text one, such
// as "(This is a test.)", answers no twt, so the whole twt is body.
func Addressing(raw string) (prefix, body string) {
	if s := twtxt.SubjectOf(raw); s == nil || s.Hash == "" {
		return "", raw
	}
	return twtxt.SplitAddressing(raw)
}

// Body is the rich text of a twt without its addressing (see Addressing).
func Body(raw string, r Resolver) []api.Block {
	return Build(bodyTokens(raw), r)
}

// Snippet is one line of plain text for lists: the twt without its
// addressing and without quoted lines, so a reply shows its own words.
// A bare link to an image reads as an image, as the twt shows it.
func Snippet(raw string, nickFor func(twtxt.Mention) string) string {
	var keep []twtxt.Token
	for _, t := range bodyTokens(raw) {
		if t.Quote {
			continue
		}
		if BareImage(t) {
			t = twtxt.Token{Kind: twtxt.KImage, URL: t.URL}
		}
		keep = append(keep, t)
	}
	return twtxt.PlainText(smarten(keep), nickFor)
}

// QuoteLines is twtxt.QuoteLines as the pod shows twts: a bare link to an
// image is quoted as the image it shows as, "[image]", not as its URL.
func QuoteLines(raw string, maxLines, maxChars int) []string {
	return twtxt.QuoteLines(imagesWritten(raw), maxLines, maxChars)
}

// imagesWritten writes each bare link to an image in raw (outside quoted
// lines) as ![](url). Tokens don't say where in raw they came from, so
// each place the URL is written, with or without <>, is tried in turn
// and kept only if raw then parses as before but for that link, now an
// image: the URL of a [text](url) link, a mention, a code span or a
// longer URL is left as it is.
func imagesWritten(raw string) string {
	toks := twtxt.ParseText(raw).Tokens
	for i, t := range toks {
		if t.Quote || !BareImage(t) {
			continue
		}
		want := slices.Clone(toks)
		want[i] = twtxt.Token{Kind: twtxt.KImage, URL: t.URL}
		for at := 0; ; {
			j := strings.Index(raw[at:], t.URL)
			if j < 0 {
				break
			}
			from, to := at+j, at+j+len(t.URL)
			if from > 0 && raw[from-1] == '<' && to < len(raw) && raw[to] == '>' {
				from, to = from-1, to+1
			}
			next := raw[:from] + "![](" + t.URL + ")" + raw[to:]
			if slices.Equal(twtxt.ParseText(next).Tokens, want) {
				raw, toks = next, want
				break
			}
			at += j + 1
		}
	}
	return raw
}

// shield goes in front of a body that ParseText would otherwise search for a
// subject, and comes off the first token again.
const shield = "x"

// bodyTokens tokenizes a twt without its addressing. ParseText takes a
// parenthesized group at the start of what it reads for the subject, but a
// body has none: a reply's went with the addressing, so in "(#hash) (an
// aside)" the aside is the whole message, and a free-text subject is part
// of the body.
func bodyTokens(raw string) []twtxt.Token {
	_, body := Addressing(raw)
	if twtxt.SubjectOf(body) == nil {
		return twtxt.ParseText(body).Tokens
	}
	toks := twtxt.ParseText(shield + body).Tokens
	if len(toks) == 0 || toks[0].Kind != twtxt.KText || !strings.HasPrefix(toks[0].Text, shield) {
		return toks // not reached: a letter can only start plain text
	}
	if rest := strings.TrimLeft(toks[0].Text[len(shield):], " \t"); rest != "" {
		toks[0].Text = rest
		return toks
	}
	return toks[1:]
}

// line is the tokens between two line breaks.
type line struct {
	toks   []twtxt.Token
	quote  bool
	bullet bool
}

func (l line) blank() bool {
	for _, t := range l.toks {
		if t.Kind != twtxt.KText || strings.TrimSpace(t.Text) != "" {
			return false
		}
	}
	return true
}

func splitLines(toks []twtxt.Token) []line {
	var out []line
	cur := line{}
	flush := func() {
		out = append(out, cur)
		cur = line{}
	}
	for _, t := range toks {
		switch t.Kind {
		case twtxt.KBreak:
			flush()
			continue
		case twtxt.KBullet:
			if len(cur.toks) == 0 {
				cur.bullet = true
				continue
			}
		case twtxt.KCodeBlock:
			// A fenced block stands on its own line, wherever it starts.
			if !cur.blank() {
				flush()
			}
			cur = line{toks: []twtxt.Token{t}}
			flush()
			continue
		}
		if t.Quote {
			cur.quote = true
		}
		cur.toks = append(cur.toks, t)
	}
	flush()
	return out
}

func blocks(lines []line, r Resolver) []api.Block {
	var out []api.Block
	var para []api.Inline
	// A paragraph or list item that trims away to nothing is left out, not
	// sent with null for its contents.
	endPara := func() {
		if c := trimInlines(para); len(c) > 0 {
			out = append(out, api.Block{T: "p", C: c})
		}
		para = nil
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		switch {
		case l.blank():
			endPara()
		case len(l.toks) == 1 && l.toks[0].Kind == twtxt.KCodeBlock:
			endPara()
			out = append(out, api.Block{T: "code", Text: l.toks[0].Text})
		case l.quote:
			endPara()
			var inner []line
			for ; i < len(lines) && lines[i].quote; i++ {
				q := lines[i]
				q.quote = false
				for k := range q.toks {
					q.toks[k].Quote = false
				}
				inner = append(inner, q)
			}
			i--
			if b := blocks(inner, r); len(b) > 0 {
				out = append(out, api.Block{T: "quote", B: b})
			}
		case l.bullet:
			endPara()
			var items [][]api.Inline
			for ; i < len(lines) && lines[i].bullet && !lines[i].quote; i++ {
				if it := trimInlines(inlines(lines[i].toks, r)); len(it) > 0 {
					items = append(items, it)
				}
			}
			i--
			if len(items) > 0 {
				out = append(out, api.Block{T: "ul", Items: items})
			}
		default:
			if len(para) > 0 {
				para = append(para, api.Inline{T: "br"})
			}
			para = append(para, inlines(l.toks, r)...)
		}
	}
	endPara()
	return gather(out)
}

// gather makes one gallery of a twt's pictures, posted one to a paragraph
// as often as not: a paragraph of nothing but images joins the one before
// it, across paragraphs of nothing but links (a video, say), which then
// follow the gallery. Any other paragraph ends it.
func gather(bs []api.Block) []api.Block {
	out := make([]api.Block, 0, len(bs))
	gallery := -1
	for _, b := range bs {
		switch {
		case only(b, "img"):
			if gallery >= 0 {
				g := &out[gallery]
				g.C = slices.Clip(g.C)
				for _, in := range b.C {
					if in.T == "img" {
						g.C = append(g.C, in)
					}
				}
				continue
			}
			gallery = len(out)
		case only(b, "link"):
		default:
			gallery = -1
		}
		out = append(out, b)
	}
	return out
}

// only reports whether b is a paragraph of inlines of kind t, with nothing
// else but line breaks and spaces.
func only(b api.Block, t string) bool {
	if b.T != "p" {
		return false
	}
	found := false
	for _, in := range b.C {
		switch {
		case in.T == t:
			found = true
		case in.T == "br", in.T == "text" && strings.TrimSpace(in.V) == "":
		default:
			return false
		}
	}
	return found
}

func inlines(toks []twtxt.Token, r Resolver) []api.Inline {
	var out []api.Inline
	for _, t := range toks {
		switch t.Kind {
		case twtxt.KText:
			if t.Text == "" {
				continue
			}
			// Merge runs of the same style that the tokenizer split.
			if n := len(out); n > 0 && out[n-1].T == "text" && out[n-1].S == int(t.Style) {
				out[n-1].V += t.Text
				continue
			}
			out = append(out, api.Inline{T: "text", V: t.Text, S: int(t.Style)})
		case twtxt.KMention:
			out = append(out, r.Mention(twtxt.Mention{Nick: t.Nick, URL: t.URL}))
		case twtxt.KHashtag:
			in := api.Inline{T: "tag", V: t.Text}
			if safeURL(t.URL) {
				in.URL = t.URL
			}
			out = append(out, in)
		case twtxt.KLink:
			if BareImage(t) {
				out = append(out, api.Inline{T: "img", Src: r.Image(t.URL), Orig: t.URL})
				continue
			}
			text := t.Text
			if text == "" {
				text = t.URL
			}
			if !safeURL(t.URL) {
				out = append(out, api.Inline{T: "text", V: text, S: int(t.Style)})
				continue
			}
			out = append(out, api.Inline{T: "link", Text: text, Href: t.URL, S: int(t.Style)})
		case twtxt.KImage:
			if !imageURL(t.URL) {
				out = append(out, api.Inline{T: "text", V: t.Text})
				continue
			}
			out = append(out, api.Inline{T: "img", Alt: t.Text, Title: t.Title, Src: r.Image(t.URL), Orig: t.URL})
		case twtxt.KCode:
			out = append(out, api.Inline{T: "code", V: t.Text})
		case twtxt.KCodeBlock:
			// Only reached for a block inside a list item or quote line;
			// keep it as inline code rather than losing it.
			out = append(out, api.Inline{T: "code", V: t.Text})
		}
	}
	return out
}

// trimInlines drops the spaces around a paragraph or list item.
func trimInlines(in []api.Inline) []api.Inline {
	for len(in) > 0 && in[0].T == "text" && strings.TrimSpace(in[0].V) == "" {
		in = in[1:]
	}
	for len(in) > 0 && (in[len(in)-1].T == "br" || in[len(in)-1].T == "text" && strings.TrimSpace(in[len(in)-1].V) == "") {
		in = in[:len(in)-1]
	}
	if len(in) > 0 && in[0].T == "text" {
		in[0].V = strings.TrimLeft(in[0].V, " \t")
	}
	if n := len(in); n > 0 && in[n-1].T == "text" {
		in[n-1].V = strings.TrimRight(in[n-1].V, " \t")
	}
	return in
}

// safeURL allows the schemes a twt may link to.
func safeURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "gemini", "gopher":
		return u.Host != ""
	case "mailto":
		return u.Opaque != ""
	}
	return false
}

// imageExts end the path of a bare link that shows as its image: the
// formats the image proxy reads.
var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// BareImage reports whether a link token is a naked URL (or <url>) to an
// image, which a twt shows as the image rather than as a link. Told by the
// path's extension alone, so nothing is fetched to decide and the twt
// doesn't change once its images load. A link with words of its own,
// [text](url), stays a link.
func BareImage(t twtxt.Token) bool {
	if t.Kind != twtxt.KLink || t.Text != t.URL || !imageURL(t.URL) {
		return false
	}
	u, _ := url.Parse(t.URL)
	return imageExts[strings.ToLower(path.Ext(u.Path))]
}

// imageURL allows the schemes the image proxy fetches.
func imageURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "gemini", "gopher":
		return true
	}
	return false
}
