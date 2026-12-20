package server

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/config"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

func (b *browser) postAll(from, to int) (out []api.Twt) {
	b.p.t.Helper()
	for i := from; i <= to; i++ {
		out = append(out, b.post(api.PostRequest{Text: fmt.Sprintf("Number %d", i)}))
	}
	return out
}

// texts are a served feed's twts, oldest first.
func texts(f *twtxt.Feed) string {
	var out []string
	for _, tw := range f.Twts {
		out = append(out, strings.TrimPrefix(tw.Text, "Number "))
	}
	return strings.Join(out, " ")
}

// listed are a list's twts, newest first.
func listed(ts []api.Twt) string {
	var out []string
	for _, tw := range ts {
		out = append(out, strings.TrimPrefix(tw.Raw, "Number "))
	}
	return strings.Join(out, " ")
}

// archived parses an archive as the pod serves it beside a feed.
func (p *testPod) archived(nick, name string) *twtxt.Feed {
	p.t.Helper()
	code, _, body := p.get("/~" + nick + "/" + name)
	if code != 200 {
		p.t.Fatalf("GET /~%s/%s: %d", nick, name, code)
	}
	return twtxt.ParseBytes([]byte(body))
}

func (p *testPod) today(clk *clock, n int) string {
	return twtxt.ArchiveName(clk.now().UTC().Format("2006-01-02"), n)
}

// A post that takes a feed past the limit moves its oldest twts into an
// archive: gone from the feed, and from nowhere else.
func TestArchiving(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	ctx := context.Background()
	p.s.sync.SetArchiving(pod.Archiving{On: true, Past: 5, Keep: 2})
	ref := bob.follow("http://pod.test/~ada/twtxt.txt")
	first := ada.post(api.PostRequest{Text: "Number 1 for @bob", Picked: map[string]string{"bob": "http://pod.test/~bob/twtxt.txt"}})
	posted := append([]api.Twt{first}, ada.postAll(2, 5)...)
	if f, _ := p.served("ada"); len(f.Twts) != 5 || f.Meta.Get("prev") != "" {
		t.Fatalf("at the limit: %d twts, prev %q", len(f.Twts), f.Meta.Get("prev"))
	}
	if code, _ := bob.do("PUT", "/api/twts/"+posted[1].Hash+"/bookmark", nil, nil); code != 204 {
		t.Fatalf("bookmark: %d", code)
	}
	reply := bob.post(api.PostRequest{Text: "Good one", ReplyTo: posted[2].Hash})

	ch, stop := p.s.hub.Subscribe(p.userID("bob"))
	defer stop()
	posted = append(posted, ada.postAll(6, 6)...)
	// What bob hears of it: one new twt, and nothing deleted.
	for heard := true; heard; {
		var e events.Event
		if e, heard = waitFor(ch, 200*time.Millisecond, func(events.Event) bool { return true }); heard && e.Name == api.EventTwtDeleted {
			t.Errorf("archiving told bob of a deletion: %+v", e.Data)
		}
	}

	f, body := p.served("ada")
	one := p.today(clk, 1)
	if got := texts(f); got != "5 6" {
		t.Errorf("the feed keeps %q:\n%s", got, body)
	}
	if want := posted[3].Hash + " " + one; f.Meta.Get("prev") != want {
		t.Errorf("prev %q, want %q", f.Meta.Get("prev"), want)
	}
	arc := p.archived("ada", one)
	if len(arc.Twts) != 4 || arc.Meta.Nick() != "ada" || arc.Meta.Get("prev") != "" {
		t.Errorf("the archive: %d twts, nick %q, prev %q", len(arc.Twts), arc.Meta.Nick(), arc.Meta.Get("prev"))
	}
	have := hashes(arc, arc.Meta.URLs()[0])
	for _, tw := range posted[:4] {
		if !have[tw.Hash] {
			t.Errorf("%q lost its hash", tw.Raw)
		}
	}

	// On the same day again: a second file, the first left as it was.
	posted = append(posted, ada.postAll(7, 10)...)
	two := p.today(clk, 2)
	f, _ = p.served("ada")
	if got := texts(f); got != "9 10" || !strings.HasSuffix(f.Meta.Get("prev"), " "+two) {
		t.Errorf("after the second: %q, prev %q", got, f.Meta.Get("prev"))
	}
	if arc := p.archived("ada", two); texts(arc) != "5 6 7 8" || !strings.HasSuffix(arc.Meta.Get("prev"), " "+one) {
		t.Errorf("the second archive: %q, prev %q", texts(arc), arc.Meta.Get("prev"))
	}
	if arc := p.archived("ada", one); len(arc.Twts) != 4 {
		t.Errorf("the first archive now has %d twts", len(arc.Twts))
	}

	// The pod still has all ten, in their places.
	feed := "/api/feeds/" + itoa(ref.ID)
	var af api.Feed
	bob.do("GET", feed, nil, &af)
	if af.Twts != 10 || !af.HasArchive {
		t.Errorf("the profile: %d twts, archive %v", af.Twts, af.HasArchive)
	}
	if ts, _ := bob.all(feed + "/twts"); listed(ts) != "10 9" {
		t.Errorf("the profile's twts: %q", listed(ts))
	}
	if ts, _ := bob.all(feed + "/twts?archive=1"); len(ts) != 8 || ts[0].Hash != posted[7].Hash || ts[7].Hash != first.Hash {
		t.Errorf("the profile's archive: %q", listed(ts))
	}
	for _, c := range []struct{ list, hash string }{
		{"/api/mentions", first.Hash},
		{"/api/bookmarks", posted[1].Hash},
		{"/api/search?q=" + url.QueryEscape(`"number 4"`), posted[3].Hash},
	} {
		if ts, _ := bob.all(c.list); len(ts) != 1 || ts[0].Hash != c.hash {
			t.Errorf("%s: %q", c.list, listed(ts))
		}
	}
	tl, _ := bob.all("/api/timeline")
	for _, tw := range tl {
		if tw.State.Archived {
			t.Errorf("archived, and in the timeline: %q", tw.Raw)
		}
	}
	var th api.Thread
	bob.do("GET", "/api/threads/"+reply.Hash, nil, &th)
	if th.Root != posted[2].Hash || th.Size != 2 || th.Nodes[0].Twt == nil || th.Nodes[0].Twt.Raw != "Number 3" {
		t.Errorf("a reply to an archived twt: root %s, %d twts", th.Root, th.Size)
	}

	// An archived twt stays as it is.
	code, prob := ada.do("PATCH", "/api/twts/"+first.Hash, api.EditRequest{Text: "Changed"}, nil)
	expect(t, "editing an archived twt", code, prob, 404, "not_found")
	code, prob = ada.do("DELETE", "/api/twts/"+first.Hash, nil, nil)
	expect(t, "deleting an archived twt", code, prob, 404, "not_found")

	// Another pod reads the feed and its archives to the end, as its history.
	q, _, _, others := syncPod(t, func(c *config.Config) { c.PublicURL = "http://other.test" })
	there := others["bob"].follow(p.srv.URL + "/~ada/twtxt.txt")
	q.sync()
	ts, _ := others["bob"].all("/api/feeds/" + itoa(there.ID) + "/twts?archive=1")
	if len(ts) != 8 {
		t.Fatalf("another pod reads %d archived twts, want 8: %q", len(ts), listed(ts))
	}
	for i, tw := range ts {
		if want := posted[7-i].Hash; tw.Hash != want || !tw.State.Read {
			t.Errorf("there, %q is %s (read %v), want %s", tw.Raw, tw.Hash, tw.State.Read, want)
		}
	}
	if next, _ := q.st.ArchiveNext(ctx, there.ID); next != "-" {
		t.Errorf("another pod stops at %q", next)
	}
}

// Held twts going out together archive what's older, never themselves,
// even when they're more than a feed keeps; switched off, nothing moves.
func TestArchivingHeldAndOff(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada := people["ada"]
	p.s.sync.SetArchiving(pod.Archiving{On: false, Past: 5, Keep: 1})
	ada.postAll(1, 6)
	if f, _ := p.served("ada"); len(f.Twts) != 6 {
		t.Fatalf("switched off, the feed has %d of 6 twts", len(f.Twts))
	}
	p.s.sync.SetArchiving(pod.Archiving{On: true, Past: 5, Keep: 1})
	set := ada.session().Settings
	set.HoldSeconds = 60
	if code, prob := ada.do("PUT", "/api/me/settings", set, nil); code != 200 {
		t.Fatalf("settings: %d %v", code, prob)
	}
	ada.postAll(7, 9)
	if f, _ := p.served("ada"); len(f.Twts) != 6 {
		t.Errorf("a held twt archived: %q", texts(f))
	}
	clk.add(2 * time.Minute)
	p.s.sync.ReleaseDue(context.Background())
	f, _ := p.served("ada")
	if got := texts(f); got != "7 8 9" {
		t.Errorf("once the held twts are out: %q", got)
	}
	if got := texts(p.archived("ada", p.today(clk, 1))); got != "1 2 3 4 5 6" {
		t.Errorf("the archive: %q", got)
	}
}

// An imported feed's own archives stay in the chain, after the pod's.
func TestArchivingAnImport(t *testing.T) {
	p, fx, clk, people := syncPod(t)
	carol := people["carol"]
	p.s.sync.SetArchiving(pod.Archiving{On: true, Past: 1, Keep: 1})
	if code, prob := carol.do("POST", "/api/me/import", api.ImportRequest{URL: fx.feed("prologic")}, nil); code != 202 {
		t.Fatalf("import: %d %v", code, prob)
	}
	p.s.imports.Wait()
	before, _ := p.served("carol")
	if len(before.Twts) < 2 {
		t.Fatalf("importing archived by itself: %d twts", len(before.Twts))
	}
	carol.postAll(1, 1)
	after, _ := p.served("carol")
	arc := p.archived("carol", p.today(clk, 1))
	if texts(after) != "1" || len(arc.Twts) != len(before.Twts) || arc.Meta.Get("prev") != before.Meta.Get("prev") {
		t.Errorf("%q in the feed, %d of %d twts archived, prev %q, want %q", texts(after), len(arc.Twts), len(before.Twts), arc.Meta.Get("prev"), before.Meta.Get("prev"))
	}
	have := hashes(arc, arc.Meta.URLs()[0])
	for h := range hashes(before, before.Meta.URLs()[0]) {
		if !have[h] {
			t.Errorf("%s lost its hash", h)
		}
	}
}

// Wherever archiving stops, no twt is lost, and the next post carries on.
func TestArchivingInterrupted(t *testing.T) {
	p, _, clk, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	ctx := context.Background()
	limits := pod.Archiving{On: true, Past: 5, Keep: 2}
	p.s.sync.SetArchiving(limits)
	ref := bob.follow("http://pod.test/~ada/twtxt.txt")
	current, old := "/api/feeds/"+itoa(ref.ID)+"/twts", "/api/feeds/"+itoa(ref.ID)+"/twts?archive=1"
	posted := ada.postAll(1, 5)
	dir := p.s.sync.FeedDir(p.userID("ada"))

	// Stopped once the file was written: it's left alone, and unused.
	stray := filepath.Join(dir, p.today(clk, 1))
	if err := os.WriteFile(stray, []byte("# left over\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Stopped once the twts were marked: the feed still has them, so its
	// next change makes them current again, as no one's news.
	if err := p.st.MarkArchived(ctx, ref.ID, []string{posted[0].Hash, posted[1].Hash}); err != nil {
		t.Fatal(err)
	}
	if ts, _ := bob.all(old); len(ts) != 2 {
		t.Fatalf("marked: %q", listed(ts))
	}
	if code, prob := ada.do("DELETE", "/api/twts/"+posted[4].Hash, nil, nil); code != 204 && code != 200 {
		t.Fatalf("delete: %d %v", code, prob)
	}
	if ts, _ := bob.all(current); listed(ts) != "4 3 2 1" {
		t.Errorf("after the feed's next change: %q", listed(ts))
	}

	// The store refuses: the post goes out all the same, no file stays
	// behind, and the post after it archives.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(p.dir, store.File)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TRIGGER refuse BEFORE UPDATE OF archived ON twts WHEN new.archived > old.archived BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
		t.Fatal(err)
	}
	ada.postAll(5, 6)
	if f, _ := p.served("ada"); texts(f) != "1 2 3 4 5 6" || f.Meta.Get("prev") != "" {
		t.Errorf("a post whose archiving failed: %q, prev %q", texts(f), f.Meta.Get("prev"))
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "twtxt-*.txt")); len(files) != 1 || files[0] != stray {
		t.Errorf("left behind: %q", files)
	}
	if _, err := db.Exec("DROP TRIGGER refuse"); err != nil {
		t.Fatal(err)
	}
	ada.postAll(7, 7)
	if f, _ := p.served("ada"); texts(f) != "6 7" || !strings.HasSuffix(f.Meta.Get("prev"), " "+p.today(clk, 2)) {
		t.Errorf("the post after it: %q, prev %q", texts(f), f.Meta.Get("prev"))
	}
	if b, _ := os.ReadFile(stray); string(b) != "# left over\n" {
		t.Errorf("the file already there was overwritten: %q", b)
	}
	if ts, _ := bob.all(old); listed(ts) != "5 4 3 2 1" {
		t.Errorf("the archive: %q", listed(ts))
	}
}

// The publish hook hears of an archive with the post that made it, before
// the feed, so a mirror that copies in order never points at nothing.
func TestArchivingHook(t *testing.T) {
	p, _, clk, people := syncPod(t, func(c *config.Config) {
		c.Publish.Hook = `echo "$TWTXTER_ACTION:"; echo "$TWTXTER_CHANGED_FILES" | while read -r f; do basename "$f"; done`
	})
	ada := people["ada"]
	p.s.sync.SetArchiving(pod.Archiving{On: true, Past: 2, Keep: 1})
	ada.postAll(1, 2)
	p.s.sync.WaitHooks()
	ada.postAll(3, 3)
	p.s.sync.WaitHooks()
	runs, err := p.st.HookRuns(context.Background(), p.userID("ada"), 10)
	if err != nil || len(runs) < 2 {
		t.Fatalf("hook runs: %v %v", runs, err)
	}
	if want := "post:\n" + p.today(clk, 1) + "\ntwtxt.txt"; runs[0].Output != want {
		t.Errorf("the hook heard %q, want %q", runs[0].Output, want)
	}
	if want := "post:\ntwtxt.txt"; runs[1].Output != want {
		t.Errorf("a post that archives nothing: %q, want %q", runs[1].Output, want)
	}
}

// An admin sets when the pod archives; it holds from the next post, and
// after a restart.
func TestArchiveSettings(t *testing.T) {
	p, _, _, people := syncPod(t)
	ada, bob := people["ada"], people["bob"]
	const path = "/api/admin/archives"
	var a api.ArchiveSettings
	code, prob := ada.do("GET", path, nil, &a)
	expect(t, "ada reading them", code, prob, 200, "")
	if want := (api.ArchiveSettings{On: true, Past: 1000, Keep: 100}); a != want {
		t.Errorf("as they start: %+v, want twtxter's %+v", a, want)
	}
	if code, _ := bob.do("GET", path, nil, nil); code != 403 {
		t.Errorf("bob reading them: %d", code)
	}
	if code, _ := bob.do("PUT", path, api.ArchiveSettings{On: true, Past: 10, Keep: 1}, nil); code != 403 {
		t.Errorf("bob setting them: %d", code)
	}
	for _, c := range []struct {
		past, keep int
		field      string
	}{{9, 1, "past"}, {0, 0, "past"}, {-5, 1, "past"}, {10, 0, "keep"}, {10, 10, "keep"}, {10, 11, "keep"}} {
		code, prob := ada.do("PUT", path, api.ArchiveSettings{On: true, Past: c.past, Keep: c.keep}, nil)
		if code != 422 || prob.Code != "bad_archives" || prob.Fields[c.field] == "" {
			t.Errorf("past %d, keep %d: %d %+v, want the field %s refused", c.past, c.keep, code, prob, c.field)
		}
	}
	if got := p.s.sync.Archiving(); got != pod.DefaultArchiving {
		t.Errorf("refused, yet changed: %+v", got)
	}

	ada.postAll(1, 10)
	set := api.ArchiveSettings{On: true, Past: 10, Keep: 9}
	code, prob = ada.do("PUT", path, set, &a)
	expect(t, "ada setting them", code, prob, 200, "")
	if f, _ := p.served("ada"); a != set || len(f.Twts) != 10 {
		t.Errorf("set: %+v; the feed has %d twts before the next post", a, len(f.Twts))
	}
	ada.postAll(11, 11)
	if f, _ := p.served("ada"); len(f.Twts) != 9 {
		t.Errorf("after the next post: %d twts, want 9", len(f.Twts))
	}
	p.s.sync.SetArchiving(pod.DefaultArchiving)
	if err := p.s.loadArchiving(context.Background()); err != nil || p.s.sync.Archiving() != pod.Archiving(set) {
		t.Errorf("after a restart: %+v %v", p.s.sync.Archiving(), err)
	}
}
