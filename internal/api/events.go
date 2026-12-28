package api

// Server-sent events on GET /api/events. The SSE event name is the type
// below and the data is the JSON payload.

const (
	EventTwtsNew    = "twts.new"    // TwtsNew: grows the "N new twts" pill
	EventTwtUpdated = "twt.updated" // TwtChanged
	EventTwtDeleted = "twt.deleted" // TwtChanged
	EventMention    = "mention"     // Mention
	EventRead       = "read"        // ReadChange
	EventCounts     = "counts"      // Counts
	EventHold       = "hold"        // HoldState
	EventFeedStatus = "feed.status" // FeedRef plus status, as FollowItem
	EventSync       = "sync"        // SyncState
	EventFollowers  = "followers"   // empty object: who follows the viewer changed
	EventImport     = "import"      // ImportProgress
	EventResync     = "resync"      // no payload: refetch everything
	EventAccount    = "account"     // empty object: bookmarks or filters changed, for connected apps to sync
	EventPing       = "ping"        // empty object, every 25 seconds: the stream is alive
)

// TwtsNew says new twts arrived in the viewer's timeline.
type TwtsNew struct {
	Count   int     `json:"count"`
	FeedIDs []int64 `json:"feedIds"`
	// Views lists the lists that grew: timeline, mentions, pod, unread.
	Views []string `json:"views"`
}

// Mention is a twt that mentions the viewer or answers one of their twts.
type Mention struct {
	Twt `tstype:",extends"`
	// Reply: it answers one of the viewer's twts, whoever it mentions.
	Reply bool `json:"reply,omitempty"`
}

// TwtChanged says a twt was edited or deleted.
type TwtChanged struct {
	Hash string `json:"hash"`
	Root string `json:"root"`
	Twt  *Twt   `json:"twt,omitempty"`
}

// ReadChange says twts were marked read or unread elsewhere.
type ReadChange struct {
	Hashes []string `json:"hashes"`
	Read   bool     `json:"read"`
}

// HoldState is the viewer's publishing hold.
type HoldState struct {
	Pending int `json:"pending"`
	// Until is when held twts go out, in Unix milliseconds; 0 when none.
	Until int64 `json:"until"`
}

// SyncState reports the pod's fetching.
type SyncState struct {
	Running bool  `json:"running"`
	At      int64 `json:"at"`
	Feeds   int   `json:"feeds"`
	Failing int   `json:"failing"`
}

// ImportProgress reports an import: Stage is fetching, archives, writing,
// following, done or failed.
type ImportProgress struct {
	Stage    string `json:"stage"`
	Twts     int    `json:"twts"`
	Archives int    `json:"archives"`
	Follows  int    `json:"follows"`
	Error    string `json:"error,omitempty"`
}
