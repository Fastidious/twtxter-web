package api

// What the pod's admins see and change.

// AdminUser is an account as the pod's admins see it.
type AdminUser struct {
	ID      int64   `json:"id"`
	Nick    string  `json:"nick"`
	Feed    FeedRef `json:"feed"`
	IsAdmin bool    `json:"isAdmin"`
	// InviteQuota is how many more people they may invite; -1 for no
	// limit (admins).
	InviteQuota int    `json:"inviteQuota"`
	Disabled    bool   `json:"disabled"`
	InvitedBy   string `json:"invitedBy,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	// SeenAt is their last request in any session or connected app; none
	// once signed out everywhere.
	SeenAt    int64 `json:"seenAt,omitempty"`
	Twts      int   `json:"twts"`
	Following int   `json:"following"`
	Passkeys  int   `json:"passkeys"`
}

// AdminUserChange changes an account; what it leaves out stays.
type AdminUserChange struct {
	Admin       *bool `json:"admin,omitempty"`
	InviteQuota *int  `json:"inviteQuota,omitempty"`
	Disabled    *bool `json:"disabled,omitempty"`
}

// ResetLink is a link for someone to choose a new password. Only the
// answer to making it has it: the pod keeps a hash.
type ResetLink struct {
	URL       string `json:"url"`
	ExpiresAt int64  `json:"expiresAt"`
}

// ResetDays is how long a reset link works.
const ResetDays = 1

// ResetRequest uses a reset link: with no password, it asks whose it is.
type ResetRequest struct {
	Token    string `json:"token"`
	Password string `json:"password,omitempty"`
}

// ResetInfo says whose password a reset link sets.
type ResetInfo struct {
	Nick string `json:"nick"`
}

// AdminDomain is a custom domain on the pod: someone's own, or (Pod) one
// of the pod's domains, which serves the feed of each person who uses it
// at /~nick/twtxt.txt. GET /api/admin/domains lists both; POST adds a pod
// domain (DomainRequest, its path ignored); DELETE
// /api/admin/domains/{host} removes either. Errors: 422 bad_host, 409
// domain_taken.
type AdminDomain struct {
	Host string `json:"host"`
	// Owner is whose own domain it is; "" for a pod domain.
	Owner string `json:"owner"`
	// FeedURL is the feed it serves; "" for a pod domain.
	FeedURL    string `json:"feedUrl"`
	VerifiedAt int64  `json:"verifiedAt,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
	Pod        bool   `json:"pod,omitempty"`
	// Users is how many use a pod domain.
	Users int `json:"users,omitempty"`
}

// FailingFeed is a feed people read that the pod can't fetch. POST
// /api/admin/feeds/{id}/fetch fetches any feed at once, whatever its
// backoff, and answers with its Feed. Errors: 404 not_found, 409
// cert_changed (review its certificate instead), 422 local_feed.
type FailingFeed struct {
	ID        int64  `json:"id"`
	URL       string `json:"url"`
	Nick      string `json:"nick"`
	Status    string `json:"status"` // error | gone | cert_changed
	Error     string `json:"error"`
	Failures  int    `json:"failures"`
	LastFetch int64  `json:"lastFetch,omitempty"`
	Readers   int    `json:"readers"`
}

// HookRun is a run of the publish hook.
type HookRun struct {
	ID         int64  `json:"id"`
	Nick       string `json:"nick"` // whose feed it published
	Action     string `json:"action"`
	StartedAt  int64  `json:"startedAt"`
	DurationMS int64  `json:"durationMs"`
	OK         bool   `json:"ok"`
	Output     string `json:"output"`
}

// AdminHook is the pod's publish hook and its latest runs.
type AdminHook struct {
	// Command is the hook from the pod's config; empty for none.
	Command   string    `json:"command"`
	TimeoutMS int64     `json:"timeoutMs"`
	Runs      []HookRun `json:"runs"`
}

// OpenReadingRequest turns signed-out reading on or off: PUT
// /api/admin/reading, answered with the Pod.
type OpenReadingRequest struct {
	Open bool `json:"open"`
}

// PodDescriptionRequest sets the pod's description: PUT
// /api/admin/description, answered with the Pod. Whitespace collapses;
// empty removes it. Errors: 422 too_long (over 300 characters).
type PodDescriptionRequest struct {
	Description string `json:"description"`
}

// WordmarkRequest sets the word at the top of the web client: PUT
// /api/admin/wordmark, answered with the Pod. Whitespace collapses; empty
// brings back "twtxter". Errors: 422 too_long (over 16 characters).
type WordmarkRequest struct {
	Wordmark string `json:"wordmark"`
}

// ArchiveSettings are when the pod archives the feeds of the people here:
// with On, a post that takes a feed past Past twts moves all but the newest
// Keep of them into an archive file beside it. GET and PUT
// /api/admin/archives, both answered with them. Archives already made stay
// as they are. Errors: 422 bad_archives, naming the fields.
type ArchiveSettings struct {
	On   bool `json:"on"`
	Past int  `json:"past"` // 10 or more
	Keep int  `json:"keep"` // 1 or more, and fewer than Past
}

// AdminStats count what the pod holds.
type AdminStats struct {
	Version   string `json:"version"`
	StartedAt int64  `json:"startedAt"`
	// Accounts: Disabled ones aside from People and Admins.
	People      int `json:"people"`
	Admins      int `json:"admins"`
	Disabled    int `json:"disabled"`
	OpenInvites int `json:"openInvites"`
	// Feeds the pod fetches because someone reads them, and of those,
	// how many failed their last fetch.
	Feeds   int `json:"feeds"`
	Failing int `json:"failing"`
	// Twts the pod holds, and how many its own people wrote.
	Twts      int `json:"twts"`
	LocalTwts int `json:"localTwts"`
	// Bytes on disk.
	DatabaseBytes int64 `json:"databaseBytes"`
	MediaBytes    int64 `json:"mediaBytes"`
	CacheBytes    int64 `json:"cacheBytes"`
	// PendingCerts counts the servers waiting for a certificate review.
	PendingCerts int `json:"pendingCerts"`
	// SyncMS is how often feeds are fetched, at most.
	SyncMS int64 `json:"syncMs"`
}
