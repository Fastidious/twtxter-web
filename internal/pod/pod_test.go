package pod

import (
	"testing"

	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Of two copies of a feed, the pod keeps the one its followers are best
// off with, whichever it's asked about first.
func TestKeepFirst(t *testing.T) {
	const own, bare = "https://amy.example/twtxt.txt", "http://amy.example/twtxt.txt"
	feed := func(id int64, url string, change func(*store.Feed)) store.Feed {
		f := store.Feed{ID: id, URL: url, Norm: url, HashURL: url, Status: "ok"}
		if change != nil {
			change(&f)
		}
		return f
	}
	for name, c := range map[string]struct{ keep, other store.Feed }{
		"one someone here has": {
			feed(2, own, func(f *store.Feed) { f.LocalUserID = 1; f.Status = "new" }), feed(1, bare, nil)},
		"one that fetches": {
			feed(2, "https://b.example/amy.txt", nil), feed(1, own, func(f *store.Feed) { f.Status = "gone" })},
		"one that doesn't redirect, wherever the feed says it is": {
			feed(2, "https://b.example/amy.txt", func(f *store.Feed) { f.HashURL = own }), feed(1, own, func(f *store.Feed) { f.Redirect = "https://b.example/amy.txt" })},
		"https, when the feed still says http": {
			feed(2, own, func(f *store.Feed) { f.HashURL = bare }), feed(1, bare, nil)},
		"the address the feed gives": {
			feed(2, own, nil), feed(1, "http://b.example/amy.txt", func(f *store.Feed) { f.HashURL = own })},
		"the first": {
			feed(1, "https://b.example/amy.txt", func(f *store.Feed) { f.HashURL = own }), feed(2, "https://c.example/amy.txt", func(f *store.Feed) { f.HashURL = own })},
	} {
		if !keepFirst(c.keep, c.other) || keepFirst(c.other, c.keep) {
			t.Errorf("%s: keeps %s over %s", name, c.other.URL, c.keep.URL)
		}
	}
}
