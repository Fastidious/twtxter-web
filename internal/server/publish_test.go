package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/events"
)

// get fetches a public path the way a twtxt client would, with no cookies.
func (p *testPod) get(path string, hdr ...string) (int, http.Header, string) {
	p.t.Helper()
	req, _ := http.NewRequest("GET", p.srv.URL+path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}

// served parses a person's feed as the pod serves it.
func (p *testPod) served(nick string) (*twtxt.Feed, string) {
	p.t.Helper()
	code, _, body := p.get("/~" + nick + "/twtxt.txt")
	if code != 200 {
		p.t.Fatalf("GET /~%s/twtxt.txt: %d", nick, code)
	}
	f, err := twtxt.Parse(strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	return f, body
}

func (b *browser) post(req api.PostRequest) api.Twt {
	b.p.t.Helper()
	var tw api.Twt
	if code, prob := b.do("POST", "/api/twts", req, &tw); code != 201 {
		b.p.t.Fatalf("post %q: %d %v", req.Text, code, prob)
	}
	return tw
}

// waitFor waits up to d for an event that ok accepts.
func waitFor(ch <-chan events.Event, d time.Duration, ok func(events.Event) bool) (events.Event, bool) {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case e := <-ch:
			if ok(e) {
				return e, true
			}
		case <-t.C:
			return events.Event{}, false
		}
	}
}

// hashOf finds a twt's line in a served feed and hashes it the way any
// twtxt client would.
func hashOf(t *testing.T, f *twtxt.Feed, url, text string) string {
	t.Helper()
	for _, tw := range f.Twts {
		if strings.HasSuffix(tw.Text, text) {
			h, _ := twtxt.Hash(url, tw.Created, tw.Text)
			return h
		}
	}
	t.Fatalf("no twt ending %q in the feed", text)
	return ""
}

// Writing: people here see a post at once, with no fetch; the feed file
// is what a twtxt client reads and hashes the same; held twts stay out of
// it until they go out.
func TestPublish(t *testing.T) {
	p, fx, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	ctx := context.Background()
	bobUser, _ := p.st.UserByNick(ctx, "bob")
	adaURL, bobURL := "http://pod.test/~ada/twtxt.txt", "http://pod.test/~bob/twtxt.txt"

	// A feed answers as soon as its person joins.
	f, body := p.served("bob")
	if f.Meta.Nick() != "bob" || len(f.Meta.URLs()) == 0 || f.Meta.URLs()[0] != bobURL || len(f.Twts) != 0 {
		t.Fatalf("bob's new feed:\n%s", body)
	}

	// bob follows ada; ada mentions bob. He hears of it within a second,
	// and nothing was fetched.
	bob.follow(adaURL)
	bobEvents, stop := p.s.hub.Subscribe(bobUser.ID)
	defer stop()
	before := fx.counts()
	start := time.Now()
	hello := ada.post(api.PostRequest{Text: "Hello pod, and @bob", Picked: map[string]string{"bob": bobURL}})
	heard, ok := waitFor(bobEvents, time.Second, func(e events.Event) bool { return e.Name == api.EventMention })
	if !ok {
		t.Fatal("bob heard nothing of ada's mention within a second")
	}
	if m := heard.Data.(api.Mention); m.Hash != hello.Hash || m.Reply {
		t.Errorf("bob heard %+v, want a mention of him that isn't a reply", m)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("bob heard after %s", d)
	}
	if after := fx.counts(); len(after) != len(before) {
		t.Errorf("posting fetched: %v then %v", before, after)
	}
	var tl api.Page[api.Twt]
	bob.do("GET", "/api/timeline", nil, &tl)
	if len(tl.Items) == 0 || tl.Items[0].Hash != hello.Hash || tl.Items[0].State.Read {
		t.Fatalf("bob's timeline doesn't start with ada's unread twt: %+v", tl.Items)
	}
	if !strings.HasPrefix(hello.Raw, "Hello pod, and @<bob "+bobURL+">") {
		t.Errorf("mention not expanded: %q", hello.Raw)
	}

	// The served file: a twtxt client computes the same hash.
	af, _ := p.served("ada")
	if h := hashOf(t, af, adaURL, "@<bob "+bobURL+">"); h != hello.Hash {
		t.Errorf("hash from the file %s, pod says %s", h, hello.Hash)
	}

	// The ETag spares readers a download when nothing changed.
	code, hdr, _ := p.get("/~ada/twtxt.txt")
	etag := hdr.Get("ETag")
	if code != 200 || etag == "" || hdr.Get("Content-Type") != "text/plain; charset=utf-8" || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("feed headers: %d %v", code, hdr)
	}
	if code, _, body := p.get("/~ada/twtxt.txt", "If-None-Match", etag); code != 304 || body != "" {
		t.Errorf("If-None-Match: %d %q", code, body)
	}
	if code, _, _ := p.get("/~nobody/twtxt.txt"); code != 404 {
		t.Errorf("unknown feed: %d", code)
	}

	// bob replies: the reply threads under ada's twt for any client, and
	// ada hears it as a reply.
	adaUser, _ := p.st.UserByNick(ctx, "ada")
	adaEvents, stopAda := p.s.hub.Subscribe(adaUser.ID)
	defer stopAda()
	reply := bob.post(api.PostRequest{Text: "Hi ada!", ReplyTo: hello.Hash})
	if reply.Parent != hello.Hash {
		t.Errorf("reply's parent %q, want %q", reply.Parent, hello.Hash)
	}
	if e, ok := waitFor(adaEvents, time.Second, func(e events.Event) bool { return e.Name == api.EventMention }); !ok {
		t.Error("ada heard nothing of bob's reply")
	} else if m := e.Data.(api.Mention); m.Hash != reply.Hash || !m.Reply {
		t.Errorf("ada heard %+v, want bob's reply as a reply", m)
	}
	bf, _ := p.served("bob")
	if len(bf.Twts) != 1 {
		t.Fatalf("bob's feed has %d twts", len(bf.Twts))
	}
	if s := twtxt.SubjectOf(bf.Twts[0].Text); s == nil || s.Hash != hello.Hash {
		t.Errorf("reply's subject %+v, want %s", s, hello.Hash)
	}
	if !strings.Contains(bf.Twts[0].Text, "@<ada "+adaURL+">") {
		t.Errorf("reply doesn't address ada: %q", bf.Twts[0].Text)
	}
	var th api.Thread
	ada.do("GET", "/api/threads/"+hello.Hash, nil, &th)
	if th.Size != 2 {
		t.Errorf("ada's thread has %d twts, want 2", th.Size)
	}
	// A twt never shares its second with the one before.
	again := bob.post(api.PostRequest{Text: "Same second?"})
	if again.CreatedAt <= reply.CreatedAt {
		t.Errorf("second twt at %d, first at %d", again.CreatedAt, reply.CreatedAt)
	}

	// Edits keep what the reply answers, and change the hash: readers hear
	// the old one is gone. The composer shows the rest, the mention that
	// addresses it too, as @nick, and sends the feeds back as picked, as
	// when posting.
	var edited api.Twt
	zed := api.EditRequest{Text: "@ada Hi ada, welcome! Ask @zed too.", Picked: map[string]string{"zed": "https://zed.example/twtxt.txt"}, Whole: true}
	if code, prob := bob.do("PATCH", "/api/twts/"+reply.Hash, zed, &edited); code != 200 {
		t.Fatalf("edit: %d %v", code, prob)
	}
	if edited.Hash == reply.Hash || edited.Parent != hello.Hash || edited.Raw != "(#"+hello.Hash+") @<ada "+adaURL+"> Hi ada, welcome! Ask @<zed https://zed.example/twtxt.txt> too." {
		t.Errorf("edited: %+v", edited)
	}
	if _, ok := waitFor(adaEvents, time.Second, func(e events.Event) bool {
		return e.Name == api.EventTwtDeleted && e.Data.(api.TwtChanged).Hash == reply.Hash
	}); !ok {
		t.Error("ada didn't hear the old reply went")
	}
	if code, _ := ada.do("PATCH", "/api/twts/"+edited.Hash, api.EditRequest{Text: "Not mine"}, nil); code != 404 {
		t.Errorf("ada edited bob's twt: %d", code)
	}
	if code, _ := bob.do("DELETE", "/api/twts/"+again.Hash, nil, nil); code != 204 {
		t.Errorf("delete: %d", code)
	}
	bf, body = p.served("bob")
	if len(bf.Twts) != 1 || strings.Contains(body, "Same second?") {
		t.Errorf("after the edit and delete bob's feed is:\n%s", body)
	}
	// Both are gone for whoever asks by hash, their author too, and the pod
	// keeps nothing of what they said.
	for _, was := range []api.Twt{reply, again} {
		for who, b := range map[string]*browser{"ada": ada, "bob": bob} {
			code, prob := b.do("GET", "/api/twts/"+was.Hash, nil, nil)
			expect(t, who+" asks for "+was.Raw, code, prob, 404, "not_found")
		}
		if tw, err := p.st.TwtByHash(ctx, was.Hash); err != nil || tw.Text != "" {
			t.Errorf("the pod still has %q: %v", tw.Text, err)
		}
	}
	// A reply being written to the one edited still joins the conversation,
	// to its author.
	late := ada.post(api.PostRequest{Text: "Thanks!", ReplyTo: reply.Hash})
	if want := "(#" + hello.Hash + ") @<bob " + bobURL + "> Thanks!"; late.Raw != want || late.Root != hello.Hash {
		t.Errorf("a late reply: %q in %s, want %q", late.Raw, late.Root, want)
	}

	// Holding: the twt waits in the pod, not in the file, seen by bob
	// alone, with its hash known from the start.
	set := bob.session().Settings
	set.HoldSeconds = 60
	if code, prob := bob.do("PUT", "/api/me/settings", set, nil); code != 200 {
		t.Fatalf("settings: %d %v", code, prob)
	}
	held := bob.post(api.PostRequest{Text: "Wait for it"})
	if held.State.Held == nil || held.State.Held.ReleaseAt != clk.now().Add(time.Minute).UnixMilli() {
		t.Fatalf("held state: %+v", held.State.Held)
	}
	if _, ok := waitFor(bobEvents, time.Second, func(e events.Event) bool {
		return e.Name == api.EventHold && e.Data.(api.HoldState).Pending == 1
	}); !ok {
		t.Error("bob heard nothing of his hold")
	}
	if _, body := p.served("bob"); strings.Contains(body, "Wait for it") {
		t.Errorf("the held twt is in the file:\n%s", body)
	}
	if code, _ := ada.do("GET", "/api/twts/"+held.Hash, nil, nil); code != 404 {
		t.Errorf("ada sees bob's held twt: %d", code)
	}
	var pod api.Page[api.Twt]
	ada.do("GET", "/api/pod", nil, &pod)
	for _, tw := range pod.Items {
		if tw.Hash == held.Hash {
			t.Error("the held twt is in ada's Pod tab")
		}
	}
	// Editing it restarts the wait; the new hash is the one that goes out.
	clk.add(30 * time.Second)
	var heldEdit api.Twt
	if code, prob := bob.do("PATCH", "/api/twts/"+held.Hash, api.EditRequest{Text: "Wait for it, edited"}, &heldEdit); code != 200 {
		t.Fatalf("edit held: %d %v", code, prob)
	}
	if heldEdit.State.Held == nil || heldEdit.State.Held.ReleaseAt != clk.now().Add(time.Minute).UnixMilli() {
		t.Errorf("edit didn't restart the hold: %+v", heldEdit.State.Held)
	}
	clk.add(59 * time.Second)
	p.s.sync.ReleaseDue(ctx)
	if _, body := p.served("bob"); strings.Contains(body, "Wait for it") {
		t.Fatal("released before the hold ended")
	}
	clk.add(2 * time.Second)
	p.s.sync.ReleaseDue(ctx)
	bf, _ = p.served("bob")
	if h := hashOf(t, bf, bobURL, "Wait for it, edited"); h != heldEdit.Hash {
		t.Errorf("released hash %s, held as %s", h, heldEdit.Hash)
	}
	if code, _ := ada.do("GET", "/api/twts/"+heldEdit.Hash, nil, nil); code != 200 {
		t.Errorf("ada can't see the released twt: %d", code)
	}
	// Release now, from the composer's countdown.
	second := bob.post(api.PostRequest{Text: "Go now"})
	var rel map[string]int
	if code, _ := bob.do("POST", "/api/holds/release", nil, &rel); code != 200 || rel["released"] != 1 {
		t.Errorf("release: %d %v", code, rel)
	}
	bf, _ = p.served("bob")
	if h := hashOf(t, bf, bobURL, "Go now"); h != second.Hash {
		t.Errorf("released hash %s, held as %s", h, second.Hash)
	}

	// Follows are in the feed for others to see, while bob shares them.
	if !strings.Contains(body, "# follow = ada "+adaURL) {
		_, body = p.served("bob")
		if !strings.Contains(body, "# follow = ada "+adaURL) {
			t.Errorf("bob's feed doesn't show he follows ada:\n%s", body)
		}
	}
	// "# following" counts them, right after the last of them.
	lines := strings.Split(body, "\n")
	last := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "# follow = ") {
			last = i
		}
	}
	if want := fmt.Sprintf("# following = %d", strings.Count(body, "\n# follow = ")); last < 0 || last+1 >= len(lines) || lines[last+1] != want {
		t.Errorf("bob's feed should have %q after its follows:\n%s", want, body)
	}
	var prof api.Profile
	if code, prob := bob.do("PUT", "/api/me/profile", api.Profile{Description: "Bob's corner", Links: []api.Link{{Title: "Home", URL: "https://bob.example"}}}, &prof); code != 200 {
		t.Fatalf("profile: %d %v", code, prob)
	}
	_, body = p.served("bob")
	for _, want := range []string{"# description = Bob's corner", "# link = Home https://bob.example"} {
		if !strings.Contains(body, want) {
			t.Errorf("bob's feed lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "# follow") {
		t.Errorf("bob stopped sharing his follows, but:\n%s", body)
	}
}

// A feed names the pod's software in "# client" unless its owner turns that
// off, and a client that doesn't know the setting leaves it alone.
func TestClientLineIsOptional(t *testing.T) {
	p, _, _, people := syncPod(t)
	bob := people["bob"]
	on, off := true, false
	put := func(body any, want bool) string {
		t.Helper()
		for _, method := range []string{"PUT", "GET"} {
			var prof api.Profile
			if method == "GET" {
				body = nil
			}
			if code, prob := bob.do(method, "/api/me/profile", body, &prof); code != 200 {
				t.Fatalf("%s: %d %v", method, code, prob)
			}
			if prof.StampClient == nil || *prof.StampClient != want {
				t.Fatalf("%s answers %+v, want stampClient %v", method, prof, want)
			}
		}
		_, feed := p.served("bob")
		lines := 0
		if want {
			lines = 1
		}
		if n := strings.Count(feed, "# client = twtxterd/"); n != lines || strings.Count(feed, "# client") != lines {
			t.Errorf("%d client lines, want %d:\n%s", n, lines, feed)
		}
		return feed
	}
	// What a client from before the setting sends.
	older := func(description string) map[string]any {
		return map[string]any{"description": description, "links": []any{}, "followsPublic": true}
	}
	put(older("one"), true)
	put(api.Profile{Description: "two", Links: []api.Link{}, FollowsPublic: true, StampClient: &off}, false)
	if feed := put(older("three"), false); !strings.Contains(feed, "# description = three") {
		t.Errorf("the profile wasn't saved:\n%s", feed)
	}
	// Nor does anything else written to the feed bring it back.
	bob.follow("http://pod.test/~ada/twtxt.txt")
	if _, feed := p.served("bob"); !strings.Contains(feed, "# follow = ada ") || strings.Contains(feed, "# client") {
		t.Errorf("after a follow:\n%s", feed)
	}
	put(api.Profile{Description: "four", Links: []api.Link{}, FollowsPublic: true, StampClient: &on}, true)
}

// A reply mid-conversation quotes what it answers: after ", re:" when it
// names that twt's author, on the next line alone when the twt is one's own.
// An edit lays the body out the same way, whether it keeps the quote or not,
// and so mends a reply that has ", re:" with no mention before it.
func TestQuotedReply(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	adaURL := "http://pod.test/~ada/twtxt.txt"
	bob.follow(adaURL)
	ls := string(twtxt.LineSeparator)
	edit := func(who *browser, hash, text string) api.Twt {
		t.Helper()
		var tw api.Twt
		if code, prob := who.do("PATCH", "/api/twts/"+hash, api.EditRequest{Text: text, Whole: true}, &tw); code != 200 {
			t.Fatalf("edit %q: %d %v", text, code, prob)
		}
		return tw
	}
	check := func(what string, got api.Twt, want, snippet string) {
		t.Helper()
		if got.Raw != want {
			t.Errorf("%s reads\n%q, want\n%q", what, got.Raw, want)
		}
		quoted := strings.Contains(want, string(twtxt.LineSeparator)+"> ")
		if (len(got.Body) == 2 && got.Body[0].T == "quote") != quoted || got.Snippet != snippet {
			t.Errorf("%s shows %+v, snippet %q", what, got.Body, got.Snippet)
		}
	}

	root := ada.post(api.PostRequest{Text: "Lunch?"})
	more := ada.post(api.PostRequest{Text: "Pizza, I think", ReplyTo: root.Hash})
	for _, c := range []struct {
		who  *browser
		addr string // before the body, when it doesn't start with a quote
		re   string // before the quote
		box  string // what the edit box shows of the addressing
	}{
		{bob, "(#" + root.Hash + ") @<ada " + adaURL + "> ", "(#" + root.Hash + ") @<ada " + adaURL + ">, re:" + ls, "@ada"},
		{ada, "(#" + root.Hash + ") ", "(#" + root.Hash + ")" + ls, ""},
	} {
		lead := func(sep, body string) string {
			if c.box == "" {
				return body
			}
			return c.box + sep + body
		}
		var pre api.ReplyPrefill
		c.who.do("GET", "/api/twts/"+more.Hash+"/reply", nil, &pre)
		if pre.Quote == "" {
			t.Fatalf("no quote in %+v", pre)
		}
		got := c.who.post(api.PostRequest{Text: "Yes!", ReplyTo: more.Hash, Quote: pre.Quote})
		check("reply", got, c.re+"> Pizza, I think"+ls+ls+"Yes!", "Yes!")
		// The edit box shows all but the subject: the mention on its own
		// line before the quote, without ", re:".
		got = edit(c.who, got.Hash, lead("\n", "> Pizza, I think\n\nYes, pizza!"))
		check("edit keeping the quote", got, c.re+"> Pizza, I think"+ls+ls+"Yes, pizza!", "Yes, pizza!")
		got = edit(c.who, got.Hash, lead(" ", "Pizza it is"))
		check("edit dropping the quote", got, c.addr+"Pizza it is", "Pizza it is")
		got = edit(c.who, got.Hash, lead("\n", "> Pizza, I think\n\nYes!"))
		check("edit quoting again", got, c.re+"> Pizza, I think"+ls+ls+"Yes!", "Yes!")
		// A page from before whole edits sends the text after the mentions,
		// which stay.
		var older api.Twt
		if code, prob := c.who.do("PATCH", "/api/twts/"+got.Hash, api.EditRequest{Text: "Pizza it is"}, &older); code != 200 {
			t.Fatalf("older page's edit: %d %v", code, prob)
		}
		check("older page's edit", older, c.addr+"Pizza it is", "Pizza it is")
		got = older
		// A quote typed by hand, without the composer's, is laid out alike.
		got = c.who.post(api.PostRequest{Text: "> Pizza, I think\n\nSure", ReplyTo: more.Hash})
		check("reply quoting by hand", got, c.re+"> Pizza, I think"+ls+ls+"Sure", "Sure")
	}

	// Written before the pod knew better.
	adaUser, _ := p.st.UserByNick(context.Background(), "ada")
	old, err := p.s.sync.Post(context.Background(), adaUser.ID, "(#"+root.Hash+"), re:"+ls+"> Pizza, I think"+ls+ls+"Mine", 0)
	if err != nil {
		t.Fatal(err)
	}
	got := edit(ada, old.Hash, "> Pizza, I think\n\nMine")
	check("mended reply", got, "(#"+root.Hash+")"+ls+"> Pizza, I think"+ls+ls+"Mine", "Mine")
}

// A reply may start with a mention that's part of its first sentence,
// "@bob, can you…": written onto what follows it, it isn't addressing, so
// it shows in the text, not as whom the reply is to. One followed by a
// space addresses the reply. The edit box shows both as written.
func TestReplyStartingWithMention(t *testing.T) {
	_, _, _, people := syncPod(t)
	ada := people["ada"]
	bobURL := "http://pod.test/~bob/twtxt.txt"
	bob := map[string]string{"bob": bobURL}
	root := ada.post(api.PostRequest{Text: "Lunch?"})
	subject := "(#" + root.Hash + ") "
	shows := func(what string, got api.Twt, raw string, to int, first string) {
		t.Helper()
		if got.Raw != raw {
			t.Errorf("%s reads\n%q, want\n%q", what, got.Raw, raw)
		}
		if len(got.To) != to {
			t.Errorf("%s is to %+v, want %d", what, got.To, to)
		}
		if len(got.Body) == 0 || len(got.Body[0].C) == 0 {
			t.Fatalf("%s shows nothing: %+v", what, got.Body)
		}
		in := got.Body[0].C[0]
		if s := in.T + ":" + in.Nick + in.V; s != first {
			t.Errorf("%s starts with %q, want %q (snippet %q)", what, s, first, got.Snippet)
		}
	}

	comma := ada.post(api.PostRequest{Text: "@bob, can you come?", ReplyTo: root.Hash, Picked: bob})
	shows("@bob, can you…", comma, subject+"@<bob "+bobURL+">, can you come?", 0, "mention:bob")
	if comma.Snippet != "@bob, can you come?" {
		t.Errorf("snippet %q", comma.Snippet)
	}
	space := ada.post(api.PostRequest{Text: "@bob can you come?", ReplyTo: root.Hash, Picked: bob})
	shows("@bob can you…", space, subject+"@<bob "+bobURL+"> can you come?", 1, "text:can you come?")

	edit := func(hash, text string) api.Twt {
		t.Helper()
		var tw api.Twt
		if code, prob := ada.do("PATCH", "/api/twts/"+hash, api.EditRequest{Text: text, Picked: bob, Whole: true}, &tw); code != 200 {
			t.Fatalf("edit %q: %d %v", text, code, prob)
		}
		return tw
	}
	got := edit(comma.Hash, "Hey @bob, can you come?")
	shows("edited to Hey @bob", got, subject+"Hey @<bob "+bobURL+">, can you come?", 0, "text:Hey ")
	got = edit(space.Hash, "Can you come?")
	shows("edited without the mention", got, subject+"Can you come?", 0, "text:Can you come?")
}

// The composer shows the mention that addresses a reply, so its text comes
// whole: the pod adds only the subject, and a kept quote goes after the
// mentions the text starts with. The mention may be dropped, or written
// onto the text's first words.
func TestWholeReply(t *testing.T) {
	_, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	adaURL := "http://pod.test/~ada/twtxt.txt"
	picked := map[string]string{"ada": adaURL}
	ls := string(twtxt.LineSeparator)
	root := ada.post(api.PostRequest{Text: "Lunch?"})
	more := ada.post(api.PostRequest{Text: "Pizza, I think", ReplyTo: root.Hash})
	var pre api.ReplyPrefill
	bob.do("GET", "/api/twts/"+more.Hash+"/reply", nil, &pre)
	if pre.Quote == "" {
		t.Fatalf("no quote in %+v", pre)
	}
	subject, mention := "(#"+root.Hash+")", "@<ada "+adaURL+">"
	quoted := ls + "> Pizza, I think" + ls + ls

	for _, c := range []struct {
		what string
		who  *browser
		req  api.PostRequest
		raw  string
		to   int
	}{
		{"addressed", bob, api.PostRequest{Text: "@ada I think so", ReplyTo: root.Hash}, subject + " " + mention + " I think so", 1},
		{"mention onto a comma", bob, api.PostRequest{Text: "@ada, I think so", ReplyTo: root.Hash}, subject + " " + mention + ", I think so", 0},
		{"mention dropped", bob, api.PostRequest{Text: "I think so", ReplyTo: root.Hash}, subject + " I think so", 0},
		{"quote after the mention", bob, api.PostRequest{Text: "@ada Yes!", ReplyTo: more.Hash, Quote: pre.Quote}, subject + " " + mention + ", re:" + quoted + "Yes!", 1},
		{"quote after the mention's own line", bob, api.PostRequest{Text: "@ada\nYes!", ReplyTo: more.Hash, Quote: pre.Quote}, subject + " " + mention + ", re:" + quoted + "Yes!", 1},
		{"a second mention, under the quote", bob, api.PostRequest{Text: "@ada\n@ada yes!", ReplyTo: more.Hash, Quote: pre.Quote}, subject + " " + mention + ", re:" + quoted + mention + " yes!", 1},
		{"quote, mention dropped", bob, api.PostRequest{Text: "Yes!", ReplyTo: more.Hash, Quote: pre.Quote}, subject + quoted + "Yes!", 0},
		{"quote before a mention onto a comma", bob, api.PostRequest{Text: "@ada, yes!", ReplyTo: more.Hash, Quote: pre.Quote}, subject + quoted + mention + ", yes!", 0},
		{"own twt", ada, api.PostRequest{Text: "Yes!", ReplyTo: more.Hash, Quote: pre.Quote}, subject + quoted + "Yes!", 0},
		{"branch", bob, api.PostRequest{Text: "@ada Which one?", ReplyTo: more.Hash, Branch: true}, "(#" + more.Hash + ") " + mention + " Which one?", 1},
	} {
		c.req.Whole, c.req.Picked = true, picked
		got := c.who.post(c.req)
		if got.Raw != c.raw {
			t.Errorf("%s reads\n%q, want\n%q", c.what, got.Raw, c.raw)
		}
		if len(got.To) != c.to {
			t.Errorf("%s is to %+v, want %d", c.what, got.To, c.to)
		}
	}
}

// The admin's publish hook runs after a change, and a timeout kills it
// whole, with everything it started.
func TestPublishHook(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	p, _, _, people := syncPod(t, func(c *config.Config) {
		c.Publish.Hook = `echo "$TWTXTER_ACTION $TWTXTER_USER $(basename "$TWTXTER_FEED_FILE")"; sleep 100 & echo $! > "$PIDFILE"; wait`
		c.Publish.Timeout = config.Duration{Duration: 500 * time.Millisecond}
		c.Publish.Env = map[string]string{"PIDFILE": pidFile}
	})
	start := time.Now()
	people["ada"].post(api.PostRequest{Text: "Hooked"})
	p.s.sync.WaitHooks()
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the hook ran for %s", d)
	}
	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid == 0 {
		t.Fatalf("pid file: %q", b)
	}
	// The background sleep died with the hook.
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("the hook's background sleep outlived its timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
	ada, _ := p.st.UserByNick(context.Background(), "ada")
	runs, err := p.st.HookRuns(context.Background(), ada.ID, 10)
	if err != nil || len(runs) == 0 {
		t.Fatalf("hook runs: %v %v", runs, err)
	}
	r := runs[0]
	if r.OK || r.Action != "post" || !strings.Contains(r.Output, "post ada twtxt.txt") || !strings.Contains(r.Output, "timed out") {
		t.Errorf("hook run: %+v", r)
	}
}
