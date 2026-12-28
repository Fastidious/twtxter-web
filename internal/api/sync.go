package api

// Sync is what changed for a connected app since it last asked: GET
// /api/sync?since=<cursor>, with no cursor the first time. It comes in
// pages: while More, ask again with Cursor. The last page carries the
// Account.
//
// An app gets the twts of the viewer's own feed, of those they follow and
// of everyone on the pod, the twts that mention or answer them, and the
// conversations they wrote in. GET /api/sync?feed=<id>&since=<cursor>
// pages through all the pod has of one feed, for a feed just followed,
// new on the pod or looked up, whose older twts changed before the app's
// cursor; those pages never carry an Account, and their cursor is their
// own. Asking needs no token: a browser signed in may too.
type Sync struct {
	Cursor string `json:"cursor"`
	More   bool   `json:"more"`
	// Reset: the pod doesn't know the cursor (its database is another
	// one). The app drops what it keeps and starts again without one.
	Reset bool       `json:"reset,omitempty"`
	Twts  []SyncTwt  `json:"twts"`
	Gone  []SyncGone `json:"gone"`
	// Feeds are those of Twts, and the one asked for with ?feed=.
	Feeds   []SyncFeed   `json:"feeds"`
	Account *SyncAccount `json:"account,omitempty"`
}

// SyncTwt is a twt as its feed has it. Text is all of it, its subject
// "(#hash)" included, with line breaks as U+2028.
type SyncTwt struct {
	FeedID      int64  `json:"feedId"`
	Hash        string `json:"hash"`
	HashVersion int    `json:"hashVersion"`
	TsRaw       string `json:"tsRaw"`
	Text        string `json:"text"`
	// Archived: rotated out of the feed, into its archives.
	Archived bool `json:"archived,omitempty"`
	// Held: the viewer's own, waiting for their hold to end.
	Held bool `json:"held,omitempty"`
}

// SyncGone is a twt edited, deleted, or moved to another feed. The app may
// never have had it.
type SyncGone struct {
	FeedID int64  `json:"feedId"`
	Hash   string `json:"hash"`
}

// SyncFeed is a feed, with the metadata it gives itself.
type SyncFeed struct {
	ID          int64      `json:"id"`
	URL         string     `json:"url"`
	HashURL     string     `json:"hashUrl,omitempty"`
	Nick        string     `json:"nick"`
	Description string     `json:"description,omitempty"`
	Avatar      string     `json:"avatar,omitempty"`
	Kind        string     `json:"kind,omitempty"` // "bot", "rss" or what it says
	Links       []SyncLink `json:"links,omitempty"`
	Following   int        `json:"following,omitempty"`
	// Archives: the feed has archived twts the pod can load (see
	// ArchiveLoaded), or has loaded.
	Archives bool `json:"archives,omitempty"`
	// Sub is "own", "follow" or "", and As the nick the viewer gave it.
	Sub string `json:"sub,omitempty"`
	As  string `json:"as,omitempty"`
	// Local: someone on the pod writes it.
	Local bool   `json:"local,omitempty"`
	Error string `json:"error,omitempty"`
}

// SyncLink is a "# link" of a feed.
type SyncLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// SyncAccount is the viewer's side of things, whole each time: what an app
// keeps that isn't in it is no more, but for changes it still has to send.
type SyncAccount struct {
	// Feeds are the feeds whose every twt the app gets. FeedsTag names
	// this state of them: given back as ?feeds=<tag>, they're left out
	// (null) while they're the same.
	Feeds    []SyncFeed `json:"feeds"`
	FeedsTag string     `json:"feedsTag"`
	// Unread and Bookmarks are twts' hashes. Any twt not unread is read.
	Unread    []string `json:"unread"`
	Bookmarks []string `json:"bookmarks"`
	// MutedFeeds are feeds' URLs, and MutedThreads conversations' first
	// hashes.
	MutedFeeds   []string  `json:"mutedFeeds"`
	MutedThreads []string  `json:"mutedThreads"`
	Filters      []Filter  `json:"filters"`
	Hold         HoldState `json:"hold"`
}

// ArchiveLoaded answers POST /api/feeds/{id}/archive, which has the pod
// read the next of a feed's archives: how many twts it added, which come
// with the next ?feed= page after the last, and whether more archives
// remain. Errors: 404 not_found, 502 archive_failed.
type ArchiveLoaded struct {
	Added int  `json:"added"`
	More  bool `json:"more"`
}

// TwtsRequest asks for twts by hash: POST /api/twts/lookup, answered with
// a Sync holding those the pod has (Twts and Feeds only). At most
// MaxLookup hashes. With Conversations, every twt of the conversations
// they're in, or start.
type TwtsRequest struct {
	Hashes        []string `json:"hashes"`
	Conversations bool     `json:"conversations,omitempty"`
}

// MaxLookup is how many hashes a TwtsRequest or ReadRequest may have.
const MaxLookup = 500

// ReadRequest marks twts read: POST /api/read, answered with how many
// changed as {"marked": n}. Either View, every twt in it; or Hashes, at
// most MaxLookup, read, or unread when Unread.
//
// The views are the lists timeline, unread, mentions, pod and bookmarks;
// conversations, all of every conversation in the timeline, the twts of
// people the viewer doesn't follow too; feed, the twts and archive of the
// feed FeedID; and thread, the conversation Hash is in. Errors: 404
// not_found (no such feed), 422 bad_view, 422 too_many.
type ReadRequest struct {
	View   string   `json:"view,omitempty"`
	FeedID int64    `json:"feedId,omitempty"`
	Hash   string   `json:"hash,omitempty"`
	Hashes []string `json:"hashes,omitempty"`
	Unread bool     `json:"unread,omitempty"`
}
