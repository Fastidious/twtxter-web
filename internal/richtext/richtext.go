// Package richtext turns a twt's tokens (twtxt.ParseText) into the block
// tree the web client renders: paragraphs with line breaks, quotes, bulleted
// lists and fenced code, with mentions resolved to feeds and images routed
// through the image proxy.
package richtext

import (
	"net/url"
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

// Build turns tokens into blocks.
func Build(toks []twtxt.Token, r Resolver) []api.Block {
	return blocks(splitLines(toks), r)
}

// Body is the rich text of a twt without its addressing (the subject and the
// mentions a reply starts with, see twtxt.SplitAddressing).
func Body(raw string, r Resolver) []api.Block {
	_, body := twtxt.SplitAddressing(raw)
	return Build(twtxt.ParseText(body).Tokens, r)
}

// Snippet is one line of plain text for lists: the twt without its
// addressing and without quoted lines, so a reply shows its own words.
func Snippet(raw string, nickFor func(twtxt.Mention) string) string {
	_, body := twtxt.SplitAddressing(raw)
	var keep []twtxt.Token
	for _, t := range twtxt.ParseText(body).Tokens {
		if !t.Quote {
			keep = append(keep, t)
		}
	}
	return twtxt.PlainText(keep, nickFor)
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
	endPara := func() {
		if len(para) > 0 {
			out = append(out, api.Block{T: "p", C: trimInlines(para)})
			para = nil
		}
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
				items = append(items, trimInlines(inlines(lines[i].toks, r)))
			}
			i--
			out = append(out, api.Block{T: "ul", Items: items})
		default:
			if len(para) > 0 {
				para = append(para, api.Inline{T: "br"})
			}
			para = append(para, inlines(l.toks, r)...)
		}
	}
	endPara()
	return out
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
