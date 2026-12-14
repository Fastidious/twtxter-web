package richtext

import (
	"testing"

	"git.mills.io/fastidious/twtxter/twtxt"
)

func TestSmartText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`He said "it's fine" -- really... --- ok`, `He said “it’s fine” – really… — ok`},
		{`'single' and "double"`, `‘single’ and “double”`},
		{`"'Hi,' she said."`, `“‘Hi,’ she said.”`},
		{`("quoted") ["this"]`, `(“quoted”) [“this”]`},
		{`the dogs' bowls, rock 'n' roll, 'tis so`, `the dogs’ bowls, rock ’n’ roll, ’tis so`},
		{`back in the '90s, '99 too, not '12'`, `back in the ’90s, ’99 too, not ‘12’`},
		{`5'10" tall`, `5’10” tall`},
		{`this--that and this---that`, `this–that and this—that`},
		{`a --> b <-- c <--> d`, `a → b ← c ↔ d`},
		{`a-->b<--c<-->d`, `a→b←c↔d`},
		{`-->"quoted" <--"this"`, `→“quoted” ←“this”`},
		{`a -> b <- c, a ---> b <--- c <---> d, 1 < 2`, `a -> b <- c, a ---> b <--- c <---> d, 1 < 2`},
		{`use --force, not ----`, `use --force, not ----`},
		{`wait.... or .. or ...`, `wait.... or .. or …`},
		{`¡"Hola"!`, `¡“Hola”!`},
		{`—"quote"`, `—“quote”`},
		{`"yes, but-" and "-"`, `“yes, but-” and “-”`},
		{`I get " f o o " back`, `I get “ f o o ” back`},
		{`so funny :'-D and sad :'( ;')`, `so funny :'-D and sad :'( ;')`},
		{`good 'ol days, 'ne Sache`, `good ’ol days, ’ne Sache`},
		{`nothing to change`, `nothing to change`},
	} {
		if got := new(smart).text(c.in); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

// A quote next to styled words, a mention or code curls by what the line
// shows before it, across tokens; code, tags and naked URLs stay as typed.
func TestSmartAcrossTokens(t *testing.T) {
	raw := `"*this*" and "@<nick https://example.com/twtxt.txt>" said ` + "`it's \"raw\"`" +
		` #tag's https://example.com/a--b... [see "here"](https://example.com/x)`
	got := Build(twtxt.ParseText(raw).Tokens, testResolver{})
	want := `[{"t":"p","c":[{"t":"text","v":"“"},{"t":"text","v":"this","s":2},{"t":"text","v":"” and “"},` +
		`{"t":"mention","nick":"nick","url":"https://example.com/twtxt.txt"},{"t":"text","v":"” said "},` +
		`{"t":"code","v":"it's \"raw\""},{"t":"text","v":" "},{"t":"tag","v":"tag"},{"t":"text","v":"’s "},` +
		`{"t":"link","text":"https://example.com/a--b","href":"https://example.com/a--b"},{"t":"text","v":"… "},` +
		`{"t":"link","text":"see “here”","href":"https://example.com/x"}]}]`
	if s := js(t, got); s != want {
		t.Fatalf("\n got %s\nwant %s", s, want)
	}
}

// Each line starts afresh: a quote at a line's start opens.
func TestSmartLines(t *testing.T) {
	raw := `ends here"` + ls + `"starts here` + ls + `- "item"`
	if s := Snippet(raw, nil); s != `ends here” “starts here • “item”` {
		t.Errorf("snippet = %q", s)
	}
}

// Plain text, as a profile's description is shown, curls like a twt's
// words; what twtxt would read as code, a mention, a tag or a link stays
// as typed, and a quote next to one curls by it.
func TestSmartPlain(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{`He said "it's fine" -- really...`, `He said “it’s fine” – really…`},
		{`see https://example.com/a--b... and "this"`, `see https://example.com/a--b… and “this”`},
		{`"https://example.com/x" or 'https://example.com/y'`, `“https://example.com/x” or ‘https://example.com/y’`},
		{`(https://example.com/a_(b)--c), then`, `(https://example.com/a_(b)--c), then`},
		{`[see "here"](https://example.com/a--b) and <gemini://example.com/a...>`, `[see “here”](https://example.com/a--b) and <gemini://example.com/a...>`},
		{"run `it's --raw`, it's fine", "run `it's --raw`, it’s fine"},
		{`"@<nick https://example.com/a--b/twtxt.txt>" says`, `“@<nick https://example.com/a--b/twtxt.txt>” says`},
		{`"@foo--bar" and #a--b's, @nick... wait`, `“@foo--bar” and #a--b’s, @nick… wait`},
		{`@ada@pod.example's feed`, `@ada@pod.example’s feed`},
		{`no-scheme.example/a--b and https:// alone`, `no-scheme.example/a–b and https:// alone`},
		{`¡"Hola"! — café's`, `¡“Hola”! — café’s`},
		{`nothing to change`, `nothing to change`},
		{``, ``},
	} {
		if got := SmartPlain(c.in); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}
