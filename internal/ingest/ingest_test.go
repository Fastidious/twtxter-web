package ingest

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.mills.io/fastidious/twtxter/fixtures"
	"git.mills.io/fastidious/twtxter/twtxt"
)

func fixture(t *testing.T, fx *fixtures.Server, id string) (string, []byte) {
	t.Helper()
	u := fx.URL(id)
	rec := httptest.NewRecorder()
	fx.Handler().ServeHTTP(rec, httptest.NewRequest("GET", u, nil))
	if rec.Code != 200 {
		t.Fatalf("%s: %d", id, rec.Code)
	}
	return u, rec.Body.Bytes()
}

func TestParseFixtures(t *testing.T) {
	fx := fixtures.New("http://fx.test", "http://pod.test/~ada/twtxt.txt", time.Now())

	u, body := fixture(t, fx, "prologic")
	meta, twts := Parse(u, body)
	if meta.Nick != "prologic" || meta.HashURL != u || meta.Refresh != 600 || meta.Following != 4 {
		t.Errorf("prologic meta: %+v", meta)
	}
	if meta.Avatar != "http://fx.test/prologic/avatar.png" {
		t.Errorf("avatar %q, want it resolved against the feed", meta.Avatar)
	}
	if meta.Prev != "http://fx.test/prologic/twtxt-archive-1.txt" {
		t.Errorf("prev %q", meta.Prev)
	}
	if len(meta.Links) != 2 || len(meta.Follows) != 4 {
		t.Errorf("links %v, follows %v", meta.Links, meta.Follows)
	}
	for _, tw := range twts {
		if h, _ := twtxt.Hash(u, tw.Created, tw.Text); h != tw.Hash {
			t.Fatalf("hash of %q: %s, want %s", tw.Text, tw.Hash, h)
		}
	}

	// lyse's replies point at their parents, and mention by normalized URL.
	u, body = fixture(t, fx, "lyse")
	_, twts = Parse(u, body)
	replies := 0
	for _, tw := range twts {
		if strings.HasPrefix(tw.Text, "(#") {
			replies++
			if tw.Parent == "" || !strings.Contains(tw.Text, tw.Parent) {
				t.Errorf("reply %q: parent %q", tw.Text, tw.Parent)
			}
			for _, m := range tw.Mentions {
				if m != twtxt.NormalizeFeedURL(m) {
					t.Errorf("mention %q isn't normalized", m)
				}
			}
		}
	}
	if replies == 0 {
		t.Error("no replies in lyse's feed")
	}

	// newsbot says it's a bridge.
	u, body = fixture(t, fx, "newsbot")
	if meta, _ := Parse(u, body); meta.Kind != "rss" {
		t.Errorf("newsbot kind %q", meta.Kind)
	}
}

func TestParseHostile(t *testing.T) {
	body := "# nick = x\n# url = https://x.example/twtxt.txt\n# url = https://other.example/twtxt.txt\n" +
		"# link = Evil javascript:alert(1)\n# link = Fine https://fine.example\n" +
		"# follow = a https://a.example/twtxt.txt\n# follow = a2 https://A.example/twtxt.txt\n# follow = bad javascript:x\n"
	for i := range MaxTwts + 10 {
		body += time.Unix(int64(1_700_000_000+i), 0).UTC().Format(time.RFC3339) + "\ttwt " + string(rune('a'+i%26)) + "\n"
	}
	meta, twts := Parse("https://x.example/twtxt.txt", []byte(body))
	if meta.HashURL != "https://x.example/twtxt.txt" {
		t.Errorf("hash URL %q: the first # url", meta.HashURL)
	}
	if len(meta.Links) != 1 || meta.Links[0].URL != "https://fine.example" {
		t.Errorf("links %+v: only http(s) and the like", meta.Links)
	}
	if len(meta.Follows) != 1 {
		t.Errorf("follows %+v: one per feed, none unsafe", meta.Follows)
	}
	if len(twts) != MaxTwts || twts[len(twts)-1].Created.Unix() != 1_700_000_000+MaxTwts+9 {
		t.Errorf("%d twts kept, want the newest %d", len(twts), MaxTwts)
	}
}
