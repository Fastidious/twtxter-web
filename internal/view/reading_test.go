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
	p := planEmbeds(text)
	if p.link != "https://www.teepublic.com/t-shirts/vim" {
		t.Errorf("link = %q, want the reply's own", p.link)
	}
	if p.video != "" || p.quote != "" {
		t.Errorf("video = %q, quote = %q: both are on the quoted line", p.video, p.quote)
	}

	// A twt with nothing but a quote gets no cards.
	if p := planEmbeds("> https://www.freewear.org/Vim"); p != (embedPlan{}) {
		t.Errorf("quote only: %+v", p)
	}
}
