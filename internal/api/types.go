// Package api holds the JSON contract between the twtxterd server and its
// web client. tygo generates web/src/api/types.gen.ts from it (make types);
// the client's mock layer implements the same contract.
package api

// FeedRef identifies a feed wherever a twt, mention or list shows it.
type FeedRef struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
	// Nick is what the viewer calls the feed: the name they gave it, if they
	// follow it and did, else its own.
	Nick string `json:"nick"`
	// OwnNick is the feed's own nick, when the viewer calls it something
	// else. Addresses on this pod (/~nick) have this one.
	OwnNick string `json:"ownNick,omitempty"`
	// Handle tells feeds with the same nick apart: the feed's domain
	// ("xuu.example"), or host and path when another feed with the same nick
	// lives on that domain ("pod.example/~xuu").
	Handle string `json:"handle"`
	// Ambiguous is true when another known feed has the same nick, so the
	// handle must be shown even inline.
	Ambiguous bool `json:"ambiguous"`
	// Avatar is a same-origin URL (the image proxy or a generated avatar).
	Avatar string `json:"avatar"`
	// ColorSeed is twtxter's avatar.Seed of the URL (fnv32a of it lower-cased,
	// without a trailing slash): every author color is derived from it.
	ColorSeed uint32 `json:"colorSeed"`
	// Sub is the viewer's relation to the feed: own, follow, peek or "".
	Sub string `json:"sub,omitempty"`
	// Local is true for feeds hosted on this pod.
	Local bool `json:"local"`
	// Bot marks feeds whose metadata says type = bot or bridge.
	Bot bool `json:"bot,omitempty"`
	// Muted is true when the viewer muted the feed.
	Muted bool `json:"muted,omitempty"`
}

// Subject is what a reply answers: the hash of the twt it threads under. A
// free-text subject, which answers no twt, is left in the body instead.
type Subject struct {
	Hash string `json:"hash"`
}

// Held is set on the viewer's own twts that are waiting to be published.
type Held struct {
	// ReleaseAt is when the twt goes out, in Unix milliseconds.
	ReleaseAt int64 `json:"releaseAt"`
}

// TwtState is the viewer's state for a twt.
type TwtState struct {
	Read       bool  `json:"read"`
	Bookmarked bool  `json:"bookmarked"`
	Dim        bool  `json:"dim"`
	Own        bool  `json:"own"`
	Held       *Held `json:"held,omitempty"`
	// Present is false for twts that were deleted from their feed.
	Present  bool `json:"present"`
	Archived bool `json:"archived"`
}

// LinkPreview is the OpenGraph card of a link in a twt.
type LinkPreview struct {
	URL         string `json:"url"`
	Site        string `json:"site"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty"`
}

// Video is a video a twt links, shown in place of a link card and played
// only when the reader asks: until then the client shows its still and
// asks the video's site for nothing.
type Video struct {
	Provider string `json:"provider"` // youtube
	ID       string `json:"id"`
	// URL is the link as the twt has it.
	URL string `json:"url"`
	// Start is where the link starts the video, in seconds.
	Start int `json:"start,omitempty"`
	// Vertical is a 9:16 video: a YouTube Short.
	Vertical bool `json:"vertical,omitempty"`
	// Title arrives once the pod has asked the video's site.
	Title string `json:"title,omitempty"`
	// Thumb is the video's still, through the image proxy.
	Thumb string `json:"thumb,omitempty"`
}

// Embed is a card shown under a twt: a video, a link preview or a quoted
// twt.
type Embed struct {
	Kind  string       `json:"kind"` // video | link | twt
	Video *Video       `json:"video,omitempty"`
	Link  *LinkPreview `json:"link,omitempty"`
	Twt   *Twt         `json:"twt,omitempty"`
}

// Twt is one twt as the viewer sees it.
type Twt struct {
	Hash        string  `json:"hash"`
	HashVersion int     `json:"hashVersion"`
	Feed        FeedRef `json:"feed"`
	// CreatedAt is in Unix milliseconds; TsRaw is the timestamp as written.
	CreatedAt int64    `json:"createdAt"`
	TsRaw     string   `json:"tsRaw"`
	Subject   *Subject `json:"subject,omitempty"`
	// Root is the hash of the twt that starts the conversation (the twt's
	// own hash when it starts one).
	Root string `json:"root"`
	// Parent is the twt this one answers inside the conversation.
	Parent string `json:"parent,omitempty"`
	// To lists the feeds a reply's addressing mentions ("replying to").
	To []FeedRef `json:"to,omitempty"`
	// Body is the rich text, with the reply's leading addressing removed.
	Body []Block `json:"body"`
	// Snippet is one line of plain text for lists: quotes left out.
	Snippet    string   `json:"snippet"`
	Raw        string   `json:"raw"`
	ReplyCount int      `json:"replyCount"`
	Embeds     []Embed  `json:"embeds,omitempty"`
	State      TwtState `json:"state"`
}

// Conversation is a row of the grouped timeline.
type Conversation struct {
	RootHash string `json:"rootHash"`
	// Root is nil while the twt that starts the conversation is unknown.
	Root   *Twt `json:"root,omitempty"`
	Latest *Twt `json:"latest,omitempty"`
	// Replies counts the twts in the conversation besides the root.
	Replies      int       `json:"replies"`
	Unread       int       `json:"unread"`
	Participants []FeedRef `json:"participants"`
	// ActiveAt is the time of the newest twt, in Unix milliseconds.
	ActiveAt int64 `json:"activeAt"`
}

// Divider marks where the viewer stopped reading.
type Divider struct {
	// AfterHash is the newest twt the viewer had seen.
	AfterHash string `json:"afterHash"`
	Count     int    `json:"count"`
	// Hashes are the new twts Count counts, newest first, at most
	// DividerHashes of them: the list counts down as they're read and
	// drops the divider with the last.
	Hashes []string `json:"hashes"`
}

// DividerHashes is the most new twts a divider names.
const DividerHashes = 1000

// Search is a page of what a search finds, newest first. Next pages back
// in time.
type Search struct {
	Items []Twt  `json:"items"`
	Next  string `json:"next,omitempty"`
	// Total counts all the search finds, on its first page.
	Total *int `json:"total,omitempty"`
	// Match is the search but for its dates, as typed: what the twts
	// match. Dates is how its dates read ("on 7 December 2025", "since
	// November 2024"), if it had any.
	Match string `json:"match,omitempty"`
	Dates string `json:"dates,omitempty"`
}

// Page is a page of a list. Next pages back in time, Prev forward.
type Page[T any] struct {
	Items   []T      `json:"items"`
	Next    string   `json:"next,omitempty"`
	Prev    string   `json:"prev,omitempty"`
	Divider *Divider `json:"divider,omitempty"`
}

// ThreadNode is one twt of a thread, in display order.
type ThreadNode struct {
	Hash   string `json:"hash"`
	Parent string `json:"parent,omitempty"`
	Depth  int    `json:"depth"`
	// Twt is nil for a missing twt that others answer.
	Twt *Twt `json:"twt,omitempty"`
}

// Thread is a whole conversation. Folding, zooming into deep branches and
// the flat view are done by the client from Nodes.
type Thread struct {
	Root  string       `json:"root"`
	Nodes []ThreadNode `json:"nodes"`
	Size  int          `json:"size"`
	// Forked is true when some reply opens a sub-thread (R).
	Forked bool `json:"forked"`
	// Muted is true when the viewer muted the conversation.
	Muted bool `json:"muted"`
}

// Link is a "# link" of a feed's metadata.
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	// Verified is true when the page links back to the profile with
	// rel="me". The pod finds out; what a PUT says of it is ignored.
	Verified bool `json:"verified,omitempty"`
}

// Feed is a feed's profile.
type Feed struct {
	FeedRef     `tstype:",extends"`
	Description string `json:"description,omitempty"`
	Links       []Link `json:"links,omitempty"`
	// Following is how many feeds it follows; Followers how many known
	// feeds (and pod users) follow it.
	Following int `json:"following"`
	Followers int `json:"followers"`
	Twts      int `json:"twts"`
	// Status is ok, error, gone or cert_changed.
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	LastFetch int64  `json:"lastFetch,omitempty"`
	// HasArchive is true when an older "# prev" archive can still be loaded.
	HasArchive bool `json:"hasArchive"`
	// FollowsYou is true when the feed follows the viewer, unless it's of
	// someone here who keeps their follows to themselves.
	FollowsYou bool `json:"followsYou"`
	// Cert is the certificate change waiting for review while Status is
	// cert_changed.
	Cert *CertReview `json:"cert,omitempty"`
}

// LookupRequest opens a feed by its URL, known to the pod or not: POST
// /api/feeds/lookup, answered with the Feed. A feed the pod doesn't keep
// fresh is fetched first (a peek), so it shows its twts without being
// followed. Errors: 422 bad_url.
type LookupRequest struct {
	URL string `json:"url"`
}

// CertReview is a Gemini server whose certificate changed before the one
// trusted on first use expired. Its feeds aren't read until an admin
// decides: POST /api/admin/certs/{server}/trust (CertDecision) trusts the
// certificate it presents now and fetches its feeds again; POST
// /api/admin/certs/{server}/keep refuses it. Errors: 403 not_admin,
// 404 not_found, 409 cert_moved (it presented yet another certificate:
// review again).
type CertReview struct {
	Server string `json:"server"` // host:port
	// Name is the server as people know it: the host, with the port when
	// it isn't 1965.
	Name string `json:"name"`
	// Fingerprints are SHA-256 digests of the certificates' public keys,
	// in hex.
	Trusted        string `json:"trusted"`
	TrustedAt      int64  `json:"trustedAt,omitempty"`
	TrustedUntil   int64  `json:"trustedUntil"`
	Presented      string `json:"presented"`
	PresentedUntil int64  `json:"presentedUntil"`
	// Feeds are the addresses of the feeds waiting on it, in the admins'
	// list of reviews.
	Feeds []string `json:"feeds,omitempty"`
}

// CertDecision names the certificate an admin reviewed.
type CertDecision struct {
	Fingerprint string `json:"fingerprint"`
}

// FollowItem is a row of the viewer's following list.
type FollowItem struct {
	Feed   FeedRef `json:"feed"`
	Status string  `json:"status"`
	Unread int     `json:"unread"`
	// LastTwtAt is when the feed last posted, in Unix milliseconds.
	LastTwtAt int64 `json:"lastTwtAt,omitempty"`
	// Attention is set when something needs the viewer's decision: a
	// nick change, a redirect or a changed Gemini certificate.
	Attention string `json:"attention,omitempty"`
}

// Followers is who follows the viewer, for them alone (GET
// /api/followers): the new ones first, then the latest. POST
// /api/followers/seen clears the new marks once they've been shown.
type Followers struct {
	Items []Follower `json:"items"`
	// Private counts the people here who follow the viewer and keep their
	// follows to themselves: they're in the feed's follower count, and not
	// in Items.
	Private int `json:"private"`
}

// Follower is someone who follows the viewer.
type Follower struct {
	Feed FeedRef `json:"feed"` // ID 0 when the pod doesn't have their feed
	// Confirmed is true when their feed's "# follow" lines name the
	// viewer's. Else only requests for the viewer's feed do, which anyone
	// can make up: they aren't in the follower count.
	Confirmed bool `json:"confirmed"`
	// Since is when they were first seen following, in Unix milliseconds;
	// left out for those who did before the pod kept track.
	Since int64 `json:"since,omitempty"`
	New   bool  `json:"new,omitempty"`
}

// Suggestion is a feed the viewer's follows follow.
type Suggestion struct {
	Feed FeedRef `json:"feed"`
	// SharedBy lists some of the viewer's follows who follow it.
	SharedBy []FeedRef `json:"sharedBy"`
	Count    int       `json:"count"`
	Latest   *Twt      `json:"latest,omitempty"`
}

// Card is what a hover card shows about a feed.
type Card struct {
	Feed   Feed `json:"feed"`
	Latest *Twt `json:"latest,omitempty"`
}

// Counts are the unread badges.
type Counts struct {
	Timeline int `json:"timeline"`
	Mentions int `json:"mentions"`
	Pod      int `json:"pod"`
	// Unread counts the twts of all three, each once.
	Unread int `json:"unread"`
	// Admin counts what waits for an admin: certificates to review. Only
	// admins have it.
	Admin int `json:"admin,omitempty"`
}

// User is a pod account.
type User struct {
	ID      int64   `json:"id"`
	Nick    string  `json:"nick"`
	IsAdmin bool    `json:"isAdmin"`
	Feed    FeedRef `json:"feed"`
	// InviteQuota is how many more people the user may invite; -1 for no
	// limit (admins).
	InviteQuota int `json:"inviteQuota"`
}

// Settings are a user's preferences, kept on the server.
type Settings struct {
	Theme       string `json:"theme"`       // twtxter | catppuccin | tokyonight | gruvbox
	Mode        string `json:"mode"`        // auto | dark | light
	ThreadView  string `json:"threadView"`  // tree | flat
	MarkRead    string `json:"markRead"`    // on-select | explicit
	ShowDomain  string `json:"showDomain"`  // always | ambiguous | never
	HideBots    bool   `json:"hideBots"`    // hide feeds marked as bots
	HoldSeconds int    `json:"holdSeconds"` // 0 publishes at once
	SoftLimit   int    `json:"softLimit"`   // 0 shows a plain count
}

// Filter hides or dims the twts of others that match it, as twtxter's
// filters: GET /api/me/filters lists them ({items}, oldest first); POST
// adds one (FilterRequest) and answers with it; DELETE
// /api/me/filters/{id} removes one. Errors: 422 bad_filter (Fields:
// value), 409 filter_exists. A new hide filter marks the unread twts it
// hides read.
type Filter struct {
	ID int64 `json:"id"`
	// Kind is keyword (found in the text, in any case) or regex (Go's
	// syntax, case-sensitive unless it starts with (?i)).
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Action    string `json:"action"` // hide | dim
	CreatedAt int64  `json:"createdAt"`
}

// FilterRequest adds a filter.
type FilterRequest struct {
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Action string `json:"action"`
}

// Mutes are what the viewer muted: GET /api/mutes. PUT and DELETE
// /api/mutes/{feedId} mute and unmute a feed; PUT and DELETE
// /api/threads/{hash}/mute a conversation, named by any twt in it. Muted
// feeds and conversations are left out of every list but a feed's own
// page, and bring no news.
type Mutes struct {
	Feeds   []FeedRef     `json:"feeds"`
	Threads []MutedThread `json:"threads"`
}

// MutedThread is a muted conversation.
type MutedThread struct {
	Root string `json:"root"`
	// Twt is the twt that starts it, when the pod has it.
	Twt     *Twt  `json:"twt,omitempty"`
	MutedAt int64 `json:"mutedAt"`
}

// Pod describes this pod.
type Pod struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Version string `json:"version"`
	// Passkeys tells whether people can sign in with passkeys here: the
	// pod needs a domain name for them, not an IP address.
	Passkeys bool `json:"passkeys"`
	// OpenReading: anyone may read the pod signed out. Its timeline is
	// what the people here write, and what others write in conversations
	// they take part in (GET /api/pod, grouped too); their feeds' pages
	// too (GET /api/feeds/{id} and below). Any conversation
	// or twt the pod has opens by its link, whole, but for a disabled
	// account's twts (GET /api/threads/{hash}, /api/twts/{hash}).
	// Everything else still needs signing in.
	OpenReading bool `json:"openReading"`
	// Description is a line about the pod its admins write (PUT
	// /api/admin/description, PodDescriptionRequest), "" for none: the
	// pod's own pages unfurl with it.
	Description string `json:"description"`
	// Wordmark is the word at the top of the web client, beside the
	// blinking block, if its admins chose one (PUT /api/admin/wordmark,
	// WordmarkRequest); "" for the client's own, "twtxter".
	Wordmark string `json:"wordmark"`
}

// Session is what the client learns on load.
type Session struct {
	Pod      Pod       `json:"pod"`
	User     *User     `json:"user,omitempty"`
	Settings *Settings `json:"settings,omitempty"`
	// SetupNeeded is true until the first admin exists.
	SetupNeeded bool `json:"setupNeeded"`
}

// LoginRequest signs in: POST /api/login, answered with the Session.
// Errors: 401 bad_credentials, 429 rate_limited.
type LoginRequest struct {
	Nick     string `json:"nick"`
	Password string `json:"password"`
}

// SetupRequest creates the first account, an admin: POST /api/setup,
// answered with the Session. The token comes from the setup link the pod
// logs when it starts with no accounts. Errors: 403 bad_token,
// 409 setup_done, 422 invalid (Fields: nick, password).
type SetupRequest struct {
	Token    string `json:"token"`
	Nick     string `json:"nick"`
	Password string `json:"password"`
}

// JoinRequest creates an account with an invite: POST /api/join, answered
// with the Session. Errors: 410 invite_invalid, 409 nick_taken,
// 422 invalid (Fields: nick, password).
type JoinRequest struct {
	Code     string `json:"code"`
	Nick     string `json:"nick"`
	Password string `json:"password"`
}

// InviteInfo is what an invite link shows before signing up:
// GET /api/invites/{code}. Errors: 404 invite_invalid, 410 invite_used,
// invite_revoked or invite_expired.
type InviteInfo struct {
	Inviter   string `json:"inviter"`
	ExpiresAt int64  `json:"expiresAt"`
	Pod       Pod    `json:"pod"`
}

// Invite is one of the viewer's invites. GET /api/me/invites lists them;
// POST /api/me/invites makes one (403 no_invites when none are left);
// DELETE /api/me/invites/{id} withdraws an unused one, giving it back.
type Invite struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"` // open | used | revoked | expired
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
	UsedBy    string `json:"usedBy,omitempty"`
	UsedAt    int64  `json:"usedAt,omitempty"`
	// By is who made it, in the admins' list of the pod's invites.
	By string `json:"by,omitempty"`
	// URL is the link to send. Only the pod's answer to making the invite
	// has it: the pod keeps only a hash of the code.
	URL string `json:"url,omitempty"`
}

// Invites are the viewer's invites, newest first.
type Invites struct {
	Items []Invite `json:"items"`
	// Left is how many more the viewer may make; -1 for no limit.
	Left int `json:"left"`
}

// InviteDays is how long an invite link works.
const InviteDays = 7

// PasswordRequest changes the viewer's password: PUT /api/me/password. It
// signs out the viewer's other sessions and disconnects their apps. Errors: 403 bad_credentials,
// 422 invalid (Fields: new).
type PasswordRequest struct {
	Current string `json:"current"`
	New     string `json:"new"`
}

// PostRequest writes a new twt or a reply.
type PostRequest struct {
	Text string `json:"text"`
	// Picked maps the @nicks the author picked from autocomplete to their
	// feed URLs; other @nicks are expanded only when unambiguous.
	Picked map[string]string `json:"picked,omitempty"`
	// ReplyTo is the hash of the twt answered, if any; Branch starts a
	// sub-thread under it (R) instead of replying in the conversation (r).
	ReplyTo string `json:"replyTo,omitempty"`
	Branch  bool   `json:"branch,omitempty"`
	// Quote is the "> " excerpt of ReplyPrefill the author kept, possibly
	// trimmed; empty drops it.
	Quote string `json:"quote,omitempty"`
	// Whole says a reply's Text starts with the mentions that address it,
	// as the composer shows them: the pod adds only the "(#hash)", and a
	// kept Quote goes after those mentions. A line break ends them, so a
	// mention that starts the next line stays under the quote. Pages from
	// before it leave it out and send the text without them: the pod adds a
	// mention of the answered twt's author, as ReplyPrefill's Prefix has it.
	Whole bool `json:"whole,omitempty"`
	// Images are the author's uploads to append to the text, in order.
	Images []PostImage `json:"images,omitempty"`
}

// PostImage attaches an upload to a twt. The pod appends each image to the
// text on a line of its own, as ![Alt](URL), after checking the upload is
// the author's. At most MaxImagesPerTwt; 422 bad_images otherwise.
type PostImage struct {
	UploadID string `json:"uploadId"`
	// Alt describes the image for people who can't see it, and it's what
	// plain-text readers show. Whitespace collapses to single spaces, square
	// brackets become parentheses, and it's cut at MaxImageAltRunes.
	Alt string `json:"alt,omitempty"`
}

// Upload is an image stored on the pod, ready to attach to a twt.
// POST /api/uploads takes multipart/form-data with one "file": a JPEG, PNG,
// GIF or WebP of at most MaxUploadBytes. The pod applies the EXIF
// orientation, strips metadata, re-encodes it, and serves it at URL.
// Errors: 413 too_large, 415 unsupported_type.
type Upload struct {
	ID string `json:"id"`
	// URL is absolute, on this pod: <public_url>/media/<id>.<ext>.
	URL string `json:"url"`
	// Type is the stored type: image/jpeg, image/png or image/gif.
	Type   string `json:"type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Upload limits, shared with the web client.
const (
	MaxUploadBytes   = 10 << 20
	MaxImagesPerTwt  = 4
	MaxImageAltRunes = 1000
)

// EditRequest replaces the text of one of the viewer's twts.
type EditRequest struct {
	Text string `json:"text"`
	// Picked is as in PostRequest. The composer shows the twt's mentions as
	// @nick and sends their feed URLs here, so each comes back as it was.
	Picked map[string]string `json:"picked,omitempty"`
	// Whole says Text is all of the twt but the "(#hash)" it answers: the
	// composer shows a reply's mentions too, and the edit makes those it
	// starts with its addressing again. Pages from before it leave it out
	// and send the text after the mentions, which the edit then keeps.
	Whole bool `json:"whole,omitempty"`
}

// FollowRequest follows a feed by URL. Nick is the viewer's name for it, as
// in RenameRequest; following a feed again without one keeps the name it has.
type FollowRequest struct {
	URL  string `json:"url"`
	Nick string `json:"nick,omitempty"`
}

// RenameRequest gives a feed the viewer follows a name of their own: PATCH
// /api/follows/{id}, answered with the FeedRef. An empty one, or the feed's
// own nick, goes back to whatever the feed calls itself. Spaces become
// underscores, as in twtxter. Errors: 404 not_found (or not followed), 422
// bad_nick.
type RenameRequest struct {
	Nick string `json:"nick"`
}

// ReplyPrefill is what the composer starts with when replying.
type ReplyPrefill struct {
	// Prefix is the "(#hash) @<nick url> " the reply starts with.
	Prefix string `json:"prefix"`
	// Quote is the "> " excerpt when answering a twt that doesn't start
	// the conversation. In the reply it follows the mention and ", re:".
	Quote string `json:"quote,omitempty"`
}

// Profile is what the viewer says about their feed: GET and PUT
// /api/me/profile.
type Profile struct {
	// URL is the feed's identity, its first "# url": the pod's address for
	// it, or the original address of a feed that was imported. Read-only.
	URL         string `json:"url"`
	Description string `json:"description"`
	Links       []Link `json:"links"`
	// FollowsPublic writes "# follow" lines for whom they follow, and
	// names them to the feeds they follow when the pod fetches.
	FollowsPublic bool `json:"followsPublic"`
	// StampClient names the pod's software and its version in their feed,
	// in a "# client" line. A PUT without it, from a client that doesn't
	// know it, leaves it as it is.
	StampClient *bool `json:"stampClient,omitempty"`
	// CanImport: the feed is still empty, so an existing feed can be
	// imported into it. Read-only.
	CanImport bool `json:"canImport"`
	// Avatar is where the feed's avatar is shown from, "" for none.
	// Read-only: PUT /api/me/avatar (multipart, one "file", as uploads)
	// sets it and DELETE removes it; both answer the Profile.
	Avatar string `json:"avatar,omitempty"`
}

// Domain is a custom domain that serves the viewer's feed. GET
// /api/me/domains lists them; POST adds one (DomainRequest); POST
// /api/me/domains/{host}/verify checks its DNS record; DELETE removes it.
// The list ends with the pod's domains (Pod), which an admin adds for
// everyone: POST /api/me/domains/{host}/use starts using one, answering
// the domains ({items}), and DELETE /api/me/domains/{host} stops.
// POST /api/me/domains/{host}/main makes a verified domain, or a pod
// domain in use, the feed's main address, and DELETE
// /api/me/domains/{host}/main makes the pod's address the main one again;
// both answer the domains ({items}). Errors: 409 not_verified, 409
// not_in_use, 409 feed_not_empty (Switchable was false).
type Domain struct {
	Host string `json:"host"`
	// FeedURL is where the feed answers on it, once verified.
	FeedURL string `json:"feedUrl"`
	// Record is the TXT record that proves the domain is theirs:
	// RecordName with the value RecordValue.
	RecordName  string `json:"recordName"`
	RecordValue string `json:"recordValue"`
	VerifiedAt  int64  `json:"verifiedAt,omitempty"`
	// Pod: one of the pod's domains, which serves the feed of each person
	// who uses it at /~nick/twtxt.txt. It needs no TXT record; FeedURL is
	// the viewer's address on it, and InUse says they use it.
	Pod   bool `json:"pod,omitempty"`
	InUse bool `json:"inUse,omitempty"`
	// Main: FeedURL is the feed's main address, its identity: twts are
	// hashed with it, and people see the feed as nick@host.
	Main bool `json:"main,omitempty"`
	// Switchable: the main address can change now, to this domain, or
	// back to the pod's address for the main one. Twts are hashed with
	// the main address, so only while the feed has none, or to the
	// identity they're hashed with already.
	Switchable bool `json:"switchable,omitempty"`
	// Error is why the last check failed.
	Error string `json:"error,omitempty"`
}

// DomainRequest adds a custom domain.
type DomainRequest struct {
	Host string `json:"host"`
	// Path is where on the domain the feed lives (default /twtxt.txt): an
	// existing feed moving here keeps its address, and so its hashes.
	Path string `json:"path,omitempty"`
}

// ImportRequest brings an existing feed to the pod: POST /api/me/import,
// only while the viewer has posted nothing. Its twts and archives keep
// their hashes, because the feed keeps its first "# url". The pod answers
// 202 and reports progress with import.progress events.
type ImportRequest struct {
	URL string `json:"url"`
}

// Emoji is one entry of the emoji table the composer suggests from.
type Emoji struct {
	Char  string   `json:"c"`
	Codes []string `json:"k"`
	Name  string   `json:"n"`
}

// Problem is an RFC 9457 error body.
type Problem struct {
	Type   string            `json:"type"`
	Title  string            `json:"title"`
	Status int               `json:"status"`
	Detail string            `json:"detail,omitempty"`
	Code   string            `json:"code"`
	Fields map[string]string `json:"fields,omitempty"`
}

// PushKey is the pod's VAPID public key (GET /api/push/key), base64url:
// the applicationServerKey a browser subscribes with.
type PushKey struct {
	Key string `json:"key"`
}

// PushKeys are a subscription's keys, as PushSubscription.toJSON() has
// them: base64url.
type PushKeys struct {
	P256dh string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// PushRegistration is a browser's push subscription, for notifications
// of mentions and replies (POST /api/push/subscriptions; DELETE with the
// endpoint alone). Replaces names an endpoint the browser gave up for this
// one. Errors: 422 bad_subscription.
type PushRegistration struct {
	Endpoint string   `json:"endpoint"`
	Keys     PushKeys `json:"keys,omitzero"`
	Replaces string   `json:"replaces,omitempty"`
}

// PushTest is how many browsers a test notification went to (POST
// /api/push/test). Errors: 409 no_subscriptions.
type PushTest struct {
	Sent int `json:"sent"`
}

// Presence is a tab of the app saying whether it's in view (POST
// /api/presence). The pod pushes notifications only while none is.
type Presence struct {
	Tab     string `json:"tab"`
	Visible bool   `json:"visible"`
}
