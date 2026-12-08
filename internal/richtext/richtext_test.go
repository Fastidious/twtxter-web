package richtext

import (
	"encoding/json"
	"strings"
	"testing"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter/twtxt"
)

type testResolver struct{}

func (testResolver) Mention(m twtxt.Mention) api.Inline {
	return api.Inline{T: "mention", Nick: m.Nick, URL: m.URL}
}

func (testResolver) Image(src string) string { return "/img/" + src }

func js(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const ls = " "

func TestMarkdownBlocks(t *testing.T) {
	raw := "Some _markdown_ for the TUI folks:" + ls + ls +
		"- **bold** and *italic*" + ls + "- `inline code` and ~~strike~~" + ls + "- a [link](https://twtxt.dev/x.html)" + ls + ls +
		"> quoting someone wise" + ls + "> across two lines" + ls + ls +
		"```go" + ls + "fmt.Println(\"hello\")" + ls + "```"
	got := Build(twtxt.ParseText(raw).Tokens, testResolver{})
	kinds := []string{}
	for _, b := range got {
		kinds = append(kinds, b.T)
	}
	if strings.Join(kinds, ",") != "p,ul,quote,code" {
		t.Fatalf("blocks = %v\n%s", kinds, js(t, got))
	}
	if n := len(got[1].Items); n != 3 {
		t.Errorf("list items = %d, want 3", n)
	}
	if first := got[1].Items[0][0]; first.T != "text" || first.V != "bold" || first.S != api.StyleBold {
		t.Errorf("first item starts %+v", first)
	}
	q := got[2].B
	if len(q) != 1 || q[0].T != "p" || len(q[0].C) != 3 || q[0].C[1].T != "br" {
		t.Errorf("quote = %s", js(t, q))
	}
	if !strings.Contains(got[3].Text, "fmt.Println") {
		t.Errorf("code = %q", got[3].Text)
	}
}

func TestReplyBodyDropsAddressing(t *testing.T) {
	raw := "(#abcdefghijkl) @<movq https://movq.example/twtxt.txt> Latest master. See `x`."
	got := Body(raw, testResolver{})
	if len(got) != 1 || got[0].C[0].V != "Latest master. See " {
		t.Fatalf("body = %s", js(t, got))
	}
}

// movq writes some replies as one aside: the body is a parenthesized group,
// which a second subject search used to take, leaving body null.
func TestReplyThatIsAnAside(t *testing.T) {
	for _, raw := range []string{
		"(#tte2x7cs5k6j) (I've been a bit quiet lately. 😅)",
		"(#g7lub3ym4e2p) @<lyse https://lyse.example/twtxt.txt> (I've been a bit quiet lately. 😅)",
	} {
		body := Body(raw, testResolver{})
		if len(body) != 1 || len(body[0].C) != 1 || body[0].C[0].V != "(I’ve been a bit quiet lately. 😅)" {
			t.Errorf("%q: body = %s", raw, js(t, body))
		}
		if s := Snippet(raw, nil); s != "(I’ve been a bit quiet lately. 😅)" {
			t.Errorf("%q: snippet = %q", raw, s)
		}
	}
	got := Body("(#abcdefghijkl) (see *this*) and more", testResolver{})
	if j := js(t, got); j != `[{"t":"p","c":[{"t":"text","v":"(see "},{"t":"text","v":"this","s":2},{"t":"text","v":") and more"}]}]` {
		t.Errorf("styled aside = %s", j)
	}
}

// A free-text subject answers no twt: it stays in the body, and the mentions
// around it are the body's too, not a reply's addressing.
func TestFreeTextSubjectIsBody(t *testing.T) {
	raw := "(This is a test. Will this work as it should?)"
	if p, _ := Addressing(raw); p != "" {
		t.Errorf("prefix = %q", p)
	}
	body := Body(raw, testResolver{})
	if j := js(t, body); j != `[{"t":"p","c":[{"t":"text","v":"(This is a test. Will this work as it should?)"}]}]` {
		t.Errorf("body = %s", j)
	}
	if s := Snippet(raw, nil); s != raw {
		t.Errorf("snippet = %q", s)
	}
	raw = "@<lyse https://lyse.example/twtxt.txt> (re: lunch) Pizza?"
	if p, _ := Addressing(raw); p != "" {
		t.Errorf("prefix = %q", p)
	}
	if j := js(t, Body(raw, testResolver{})); j != `[{"t":"p","c":[{"t":"mention","nick":"lyse","url":"https://lyse.example/twtxt.txt"},{"t":"text","v":" (re: lunch) Pizza?"}]}]` {
		t.Errorf("body = %s", j)
	}
}

// The client maps over the body, every paragraph and every list item, so
// none of them may come out as JSON null.
func TestNoNulls(t *testing.T) {
	for _, raw := range []string{
		"(#abcdefghijkl) @<lyse https://lyse.example/twtxt.txt>",
		"(#abcdefghijkl)",
		"- ![](javascript:x)" + ls + "- real item",
		"- ![](javascript:x)",
		"![](javascript:x)",
	} {
		if j := js(t, Body(raw, testResolver{})); strings.Contains(j, "null") {
			t.Errorf("%q: body = %s", raw, j)
		}
	}
}

// A bare link to an image shows as the image, so its snippet says so too;
// a link to anything else, or one with words of its own, stays a link.
func TestSnippetBareImage(t *testing.T) {
	for raw, want := range map[string]string{
		"https://lyse.example/tmp/vimtshirt.jpg Note the reflection!":       "▣ image Note the reflection!",
		"![a cat](https://x.example/cat.png) and <https://x.example/b.PNG>": "▣ a cat and ▣ image",
		"See https://x.example/page.html":                                   "See https://x.example/page.html",
		"[shirt](https://x.example/shirt.jpg)":                              "shirt",
	} {
		if s := Snippet(raw, nil); s != want {
			t.Errorf("%q: snippet = %q, want %q", raw, s, want)
		}
	}
}

// A reply quotes a bare link to an image as the image, wherever else
// its URL is written.
func TestQuoteLinesBareImage(t *testing.T) {
	const lyse = "@<lyse https://lyse.example/twtxt.txt>"
	const jpg = "https://lyse.example/tmp/vimtshirt.jpg"
	for _, tt := range []struct{ raw, want string }{
		{"(#abc) " + lyse + " " + jpg + " Note the reflection!", "[image] Note the reflection!"},
		{"(#abc) look <" + jpg + ">!", "look [image]!"},
		{"(#abc) [shirt](" + jpg + ") or " + jpg, "[shirt](" + jpg + ") or [image]"},
		{"(#abc) `" + jpg + "` is " + jpg, "`" + jpg + "` is [image]"},
		{"(#abc) " + jpg + ".html, " + jpg, jpg + ".html, [image]"},
		{"(#abc) " + jpg + " " + jpg, "[image] [image]"},
		{"(#abc) see https://lyse.example/page.html", "see https://lyse.example/page.html"},
		{"(#abc) > " + jpg + ls + ls + "Mine", "Mine"},
	} {
		if got := strings.Join(QuoteLines(tt.raw, 2, 120), "|"); got != tt.want {
			t.Errorf("%q: quote = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestQuoteReplySnippet(t *testing.T) {
	raw := "(#abcdefghijkl) @<lyse https://lyse.example/twtxt.txt>, re:" + ls + "> Deep threads are fun" + ls + ls + "They are!"
	if s := Snippet(raw, nil); s != "They are!" {
		t.Errorf("snippet = %q", s)
	}
	body := Body(raw, testResolver{})
	if len(body) != 2 || body[0].T != "quote" || body[1].T != "p" {
		t.Errorf("body = %s", js(t, body))
	}
}

func TestUnsafeLinksBecomeText(t *testing.T) {
	got := Build(twtxt.ParseText("[click](javascript:alert(1)) and ![x](data:image/png;base64,AAAA)").Tokens, testResolver{})
	for _, in := range got[0].C {
		if in.T == "link" || in.T == "img" {
			t.Errorf("unsafe %s kept: %+v", in.T, in)
		}
	}
}

func TestImageProxiedAndMentionResolved(t *testing.T) {
	got := Build(twtxt.ParseText("@<lyse https://lyse.example/twtxt.txt> ![Sunset](https://media.example/s.png \"Sun\") #photo").Tokens, testResolver{})
	var seen []string
	for _, in := range got[0].C {
		seen = append(seen, in.T)
		if in.T == "img" && (in.Src != "/img/https://media.example/s.png" || in.Title != "Sun" || in.Alt != "Sunset") {
			t.Errorf("img = %+v", in)
		}
	}
	if j := strings.Join(seen, ","); j != "mention,text,img,text,tag" {
		t.Errorf("inlines = %s", j)
	}
}

func TestBareImageLinks(t *testing.T) {
	// movq's twt, as posted: each picture on its own, a video among them.
	raw := "Enjoy my Vim fangirl-ism. Various old Vims on various old OSes:" + ls + ls +
		"https://movq.de/v/082149bede/vim30-dos-16bit.png" + ls + ls +
		"https://movq.de/v/082149bede/vim46-nt4-32bit.png" + ls + ls +
		"https://movq.de/v/082149bede/vim50-os2-32bit.webp" + ls + ls +
		"https://movq.de/v/082149bede/vim53-dos-32bit.mp4" + ls + ls +
		"https://movq.de/v/082149bede/gvim50-nt4-32bit.PNG" + ls + ls +
		"https://movq.de/v/082149bede/gvim63-nt4-32bit.png"
	got := Body(raw, testResolver{})
	if len(got) != 3 {
		t.Fatalf("blocks = %d, want text, gallery, video link\n%s", len(got), js(t, got))
	}
	var imgs []api.Inline
	for _, in := range got[1].C {
		if in.T == "img" {
			imgs = append(imgs, in)
		}
	}
	if len(imgs) != 5 {
		t.Fatalf("gallery = %s", js(t, got[1]))
	}
	if imgs[2].Orig != "https://movq.de/v/082149bede/vim50-os2-32bit.webp" || imgs[2].Src != "/img/"+imgs[2].Orig {
		t.Errorf("third image = %+v", imgs[2])
	}
	if c := got[2].C; len(c) != 1 || c[0].T != "link" || !strings.HasSuffix(c[0].Href, ".mp4") {
		t.Errorf("after the gallery = %s", js(t, got[2]))
	}
}

func TestBareImageKeepsItsPlace(t *testing.T) {
	cases := []struct{ raw, want string }{
		// A link with words of its own stays a link.
		{"[a cat](https://x.org/cat.png)", "p:link"},
		// So does one to a page, or to an image the proxy doesn't read.
		{"https://x.org/cat.html https://x.org/cat.svg", "p:link,text,link"},
		// One beside words shows below them, in their paragraph.
		{"Look: https://x.org/cat.jpg", "p:text,img"},
		// Prose between pictures keeps them apart.
		{"https://x.org/a.png" + ls + ls + "And then:" + ls + ls + "https://x.org/b.png", "p:img|p:text|p:img"},
		// Pictures on consecutive lines are one paragraph already.
		{"https://x.org/a.png" + ls + "https://x.org/b.gif?w=2", "p:img,br,img"},
	}
	for _, c := range cases {
		var parts []string
		for _, b := range Body(c.raw, testResolver{}) {
			var kinds []string
			for _, in := range b.C {
				kinds = append(kinds, in.T)
			}
			parts = append(parts, b.T+":"+strings.Join(kinds, ","))
		}
		if got := strings.Join(parts, "|"); got != c.want {
			t.Errorf("%q = %s, want %s", c.raw, got, c.want)
		}
	}
}
