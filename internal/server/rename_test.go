package server

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"git.mills.io/fastidious/twtxter/fixtures"

	"git.mills.io/fastidious/twtxter-web/internal/api"
)

func (b *browser) rename(id int64, nick string) api.FeedRef {
	b.p.t.Helper()
	var ref api.FeedRef
	if code, prob := b.do("PATCH", "/api/follows/"+itoa(id), api.RenameRequest{Nick: nick}, &ref); code != 200 {
		b.p.t.Fatalf("rename to %q: %d %v", nick, code, prob)
	}
	return ref
}

// follows is the names in someone's "# follow" lines, by address.
func (p *testPod) follows(nick string) map[string]string {
	p.t.Helper()
	f, _ := p.served(nick)
	out := map[string]string{}
	for _, fl := range f.Meta.Follows() {
		out[fl.URL] = fl.Nick
	}
	return out
}

// A name of one's own for a feed, as twtxter's N gives it: it's what they
// see wherever the feed shows, and what their own feed calls it, in its
// "# follow" line and in mentions. Everyone else sees the feed's nick.
func TestRenameFollow(t *testing.T) {
	p, fx, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	for _, f := range fixtures.Follows {
		ada.follow(fx.feed(f[1]), f[0])
	}
	lyse := bob.follow(fx.feed("lyse"), "lyse")
	p.sync()

	ref := ada.rename(lyse.ID, "  my   lyse ")
	if ref.Nick != "my_lyse" || ref.OwnNick != "lyse" || ref.Sub != "follow" {
		t.Fatalf("renamed: %+v", ref)
	}
	if got := p.follows("ada")[lyse.URL]; got != "my_lyse" {
		t.Errorf("ada's feed follows her as %q", got)
	}
	if got := p.follows("bob")[lyse.URL]; got != "lyse" {
		t.Errorf("bob's feed follows her as %q", got)
	}

	// Her twts, and the mentions of her in others'.
	seen := func(b *browser) (authors, mentions map[string]bool, hash string) {
		authors, mentions = map[string]bool{}, map[string]bool{}
		items, _ := b.all("/api/pod")
		if b == ada {
			items, _ = b.all("/api/timeline")
		}
		more, _ := b.all("/api/feeds/" + itoa(lyse.ID) + "/twts")
		for _, tw := range append(items, more...) {
			if tw.Feed.ID == lyse.ID {
				authors[tw.Feed.Nick], hash = true, tw.Hash
			}
			for _, to := range tw.To {
				if to.ID == lyse.ID {
					mentions[to.Nick] = true
				}
			}
		}
		return authors, mentions, hash
	}
	authors, mentions, hash := seen(ada)
	if len(authors) != 1 || !authors["my_lyse"] || len(mentions) != 1 || !mentions["my_lyse"] {
		t.Errorf("ada sees %v, mentioned as %v", authors, mentions)
	}
	if authors, _, _ := seen(bob); len(authors) != 1 || !authors["lyse"] {
		t.Errorf("bob sees %v", authors)
	}

	// Writing to her: the reply's mention, the suggestions, and @names.
	var pre api.ReplyPrefill
	ada.do("GET", "/api/twts/"+hash+"/reply", nil, &pre)
	if !strings.Contains(pre.Prefix, "@<my_lyse "+lyse.URL+">") {
		t.Errorf("reply starts with %q", pre.Prefix)
	}
	for _, q := range []string{"my", "lys"} {
		var refs []api.FeedRef
		ada.do("GET", "/api/nicks?q="+q, nil, &refs)
		if len(refs) != 1 || refs[0].ID != lyse.ID || refs[0].Nick != "my_lyse" {
			t.Errorf("@%s suggests %+v", q, refs)
		}
	}
	tw := ada.post(api.PostRequest{Text: "Hi @my_lyse, or @lyse"})
	if want := "Hi @<my_lyse " + lyse.URL + ">, or @<lyse " + lyse.URL + ">"; tw.Raw != want {
		t.Errorf("posted %q, want %q", tw.Raw, want)
	}

	// Searching by either.
	count := func(b *browser, q string) int {
		items, _ := b.all("/api/search?q=" + url.QueryEscape(q))
		return len(items)
	}
	if n := count(ada, "from:lyse"); n == 0 || count(ada, "from:My_Lyse") != n || count(bob, "from:my_lyse") != 0 {
		t.Errorf("from:lyse finds %d, from:My_Lyse %d, for bob %d", n, count(ada, "from:My_Lyse"), count(bob, "from:my_lyse"))
	}

	// twtxter, connected to the account, has it too, and can change it.
	app := newReplica(ada.connect("tui")).sync()
	if f := app.feeds[lyse.ID]; f.As != "my_lyse" || f.Nick != "lyse" {
		t.Errorf("the app has %q, called %q", f.Nick, f.As)
	}
	app.app.follow(lyse.URL, "sunsets")
	if got := p.follows("ada")[lyse.URL]; got != "sunsets" {
		t.Errorf("renamed in the app, ada's feed has %q", got)
	}
	// Following again says nothing of the name.
	if ref := ada.follow(lyse.URL); ref.Nick != "sunsets" {
		t.Errorf("followed again: %q", ref.Nick)
	}

	// A name another feed has: told apart, and not guessed at.
	if ref := ada.rename(lyse.ID, "movq"); !ref.Ambiguous {
		t.Errorf("a second movq: %+v", ref)
	}
	if tw := ada.post(api.PostRequest{Text: "Which @movq is it?"}); strings.Contains(tw.Raw, "@<") {
		t.Errorf("posted %q", tw.Raw)
	}

	// Back to her own nick, left empty or typed.
	for _, nick := range []string{"", "lyse"} {
		ada.rename(lyse.ID, "x")
		if ref := ada.rename(lyse.ID, nick); ref.Nick != "lyse" || ref.OwnNick != "" || ref.Ambiguous {
			t.Errorf("renamed to %q: %+v", nick, ref)
		}
		if got := p.follows("ada")[lyse.URL]; got != "lyse" {
			t.Errorf("renamed to %q, ada's feed has %q", nick, got)
		}
		if sub, err := p.st.Subscriptions(context.Background(), p.userID("ada")); err != nil || sub[lyse.ID].Nick != "" {
			t.Errorf("renamed to %q, the pod keeps %q, %v", nick, sub[lyse.ID].Nick, err)
		}
	}

	for _, nick := range []string{"a>b", "<a", "a\x00b", strings.Repeat("a", 65)} {
		code, prob := ada.do("PATCH", "/api/follows/"+itoa(lyse.ID), api.RenameRequest{Nick: nick}, nil)
		expect(t, "rename to "+nick, code, prob, 422, "bad_nick")
	}
	code, prob := people["carol"].do("PATCH", "/api/follows/"+itoa(lyse.ID), api.RenameRequest{Nick: "x"}, nil)
	expect(t, "rename a feed not followed", code, prob, 404, "not_found")
}

// Someone here keeps their address, whatever others call them.
func TestRenameSomeoneHere(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada := people["ada"]
	bob := ada.follow(people["bob"].ownFeed().URL)
	ref := ada.rename(bob.ID, "bobby")
	if ref.Nick != "bobby" || ref.OwnNick != "bob" {
		t.Fatalf("renamed: %+v", ref)
	}
	if got := notificationIcon(api.FeedRef{Nick: "bobby", OwnNick: "bob", Local: true}); got != "/~bob/avatar" {
		t.Errorf("icon %q", got)
	}
	if code, _, _ := p.get("/~bob"); code != 200 {
		t.Errorf("his page: %d", code)
	}
}
