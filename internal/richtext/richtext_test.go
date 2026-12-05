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
		if len(body) != 1 || len(body[0].C) != 1 || body[0].C[0].V != "(I've been a bit quiet lately. 😅)" {
			t.Errorf("%q: body = %s", raw, js(t, body))
		}
		if s := Snippet(raw, nil); s != "(I've been a bit quiet lately. 😅)" {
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
