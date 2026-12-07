package richtext

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"git.mills.io/fastidious/twtxter/twtxt"
)

// smarten sets a twt's words in typographic punctuation, as SmartyPants
// does: straight quotes curl by what stands before them, "--" and "---"
// become en and em dashes, "..." an ellipsis. Only what the pod shows
// changes: the raw twt, which its hash and every other client read, keeps
// what was typed. Code, URLs, mentions and tags are left as they are; a
// link's own words, [like this](url), and an image's alt text are set too.
func smarten(toks []twtxt.Token) []twtxt.Token {
	out := slices.Clone(toks)
	var s smart
	for i := range out {
		t := &out[i]
		switch t.Kind {
		case twtxt.KText:
			t.Text = s.text(t.Text)
		case twtxt.KLink:
			if t.Text != "" && t.Text != t.URL {
				t.Text = s.text(t.Text)
			} else {
				s.word()
			}
		case twtxt.KImage:
			t.Text = new(smart).text(t.Text)
			t.Title = new(smart).text(t.Title)
			s.word()
		case twtxt.KBreak, twtxt.KBullet, twtxt.KCodeBlock:
			s = smart{}
		default:
			s.word()
		}
	}
	return out
}

// smart carries what came last across a line's tokens, so a quote next to
// a styled word or a mention, as in "*this*" or "@nick", still curls the
// right way.
type smart struct {
	prev rune // the last rune shown on the line; 0 at its start
	open bool // a double quote opened on the line hasn't closed
}

// word says something like a word was shown that isn't text (a mention, a
// tag, code): a quote after it closes.
func (s *smart) word() { s.prev = 'a' }

func (s *smart) text(v string) string {
	if !strings.ContainsAny(v, `"'-.`) {
		if r, _ := utf8.DecodeLastRuneInString(v); r != utf8.RuneError {
			s.prev = r
		}
		return v
	}
	rs := []rune(v)
	var b strings.Builder
	b.Grow(len(v) + 8)
	put := func(r rune) {
		b.WriteRune(r)
		s.prev = r
	}
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; r {
		case '"':
			// One with spaces on both sides, as in " foo ", closes
			// the quote it ends.
			if opens(s.prev) && !(s.open && ends(at(rs, i+1))) {
				put('“')
				s.open = true
			} else {
				put('”')
				s.open = false
			}
		case '\'':
			switch {
			case strings.ContainsRune(":;=", s.prev) && strings.ContainsRune("-()DPpOo", at(rs, i+1)): // :'-D
				put('\'')
			case opens(s.prev) && !elided(rs[i+1:]):
				put('‘')
			default:
				put('’')
			}
		case '-':
			n := run(rs, i, '-')
			next := at(rs, i+n)
			switch {
			case n > 3, s.prev == '<', next == '>': // a rule or an arrow: <--, -->
			case n == 2 && opens(s.prev) && unicode.IsLetter(next): // a flag: --force
			case n == 2:
				put('–')
				i++
				continue
			case n == 3:
				put('—')
				i += 2
				continue
			}
			for range n {
				put('-')
			}
			i += n - 1
		case '.':
			n := run(rs, i, '.')
			if n == 3 {
				put('…')
			} else {
				for range n {
					put('.')
				}
			}
			i += n - 1
		default:
			put(r)
		}
	}
	return b.String()
}

// opens reports whether a quote after r opens: at a line's start, after a
// space, an opening bracket, a dash or another opening quote. Not after a
// hyphen, which ends words as often as not: "yes, but-".
func opens(r rune) bool {
	return r == 0 || unicode.IsSpace(r) || strings.ContainsRune("([{<–—“‘¡¿", r)
}

// ends reports whether r, after a quote, ends what it quotes.
func ends(r rune) bool {
	return r == 0 || unicode.IsSpace(r) || strings.ContainsRune(".,;:!?)]}", r)
}

// elisions are the words that keep an apostrophe in front where a quote
// would open: 'tis, 'em, rock 'n' roll, good 'ol, and the German 'ne.
var elisions = map[string]bool{
	"tis": true, "twas": true, "til": true, "em": true, "cause": true, "n": true, "ol": true,
	"ne": true, "nen": true, "nem": true,
}

// elided reports whether an apostrophe at a word's start stands for
// something left out, before rest: one of the elisions, or a decade ('90s).
func elided(rest []rune) bool {
	if len(rest) >= 2 && unicode.IsDigit(rest[0]) && unicode.IsDigit(rest[1]) {
		next := at(rest, 2)
		return next != '\'' && !unicode.IsDigit(next)
	}
	n := 0
	for n < len(rest) && unicode.IsLetter(rest[n]) {
		n++
	}
	return n > 0 && elisions[strings.ToLower(string(rest[:n]))]
}

// run counts the runes equal to r from i on.
func run(rs []rune, i int, r rune) int {
	n := 0
	for i+n < len(rs) && rs[i+n] == r {
		n++
	}
	return n
}

// at is rs[i], or 0 past its end.
func at(rs []rune, i int) rune {
	if i < len(rs) {
		return rs[i]
	}
	return 0
}
