package view

import (
	"strings"
	"testing"

	"git.mills.io/fastidious/twtxter/twtxt"
)

// A reply that quotes its parent gets its cards from its own words: links
// on its quoted lines are the parent's, which has their cards already.
func TestPlanEmbedsSkipsQuotedLines(t *testing.T) {
	ls := string(twtxt.LineSeparator)
	text := strings.Join([]string{
		"(#mnhrwy5pspen)",
		"> Check [this](https://www.freewear.org/Vim) out! Or https://www.youtube.com/watch?v=dQw4w9WgXcQ, or https://pod.test/~ada/abcdefghijkl",
		"",
		"Wow! [More!](https://www.teepublic.com/t-shirts/vim). Oh boy.",
	}, ls)
	p := planEmbeds(text, "pod.test")
	if p.link != "https://www.teepublic.com/t-shirts/vim" {
		t.Errorf("link = %q, want the reply's own", p.link)
	}
	if p.video != "" || p.quote != "" {
		t.Errorf("video = %q, quote = %q: both are on the quoted line", p.video, p.quote)
	}

	// A twt with nothing but a quote gets no cards.
	if p := planEmbeds("> https://www.freewear.org/Vim", "pod.test"); p != (embedPlan{}) {
		t.Errorf("quote only: %+v", p)
	}
}

// A link to a conversation here quotes its twt, as a permalink does; the
// same path on another site is just a page.
func TestPlanEmbedsConversationLinks(t *testing.T) {
	for _, c := range []struct{ text, quote, link string }{
		{"See https://pod.test/t/abcdefghijkl", "abcdefghijkl", ""},
		{"See HTTP://Pod.Test/t/abcdefg/ too", "abcdefg", ""},
		{"See https://pod.test/~ada/abcdefghijkl", "abcdefghijkl", ""},
		{"See https://forum.example/t/introduction", "", "https://forum.example/t/introduction"},
		{"See https://pod.test/t/abcdefghijkl/more", "", "https://pod.test/t/abcdefghijkl/more"},
	} {
		p := planEmbeds(c.text, "pod.test")
		if p.quote != c.quote || p.link != c.link {
			t.Errorf("%q: quote %q, link %q; want %q, %q", c.text, p.quote, p.link, c.quote, c.link)
		}
	}
}
