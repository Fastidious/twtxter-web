package api

// Connected apps: a program, such as twtxter in a terminal, uses the pod
// as someone who approved it. It shows a link and a code, waits, and gets
// a token, which it sends as "Authorization: Bearer <token>" from then on.
// A token reads and writes twts, uploads images for them, follows and
// marks; it can't change how people sign in, invite, administer the pod or
// connect more apps (403 app_not_allowed). Once disconnected it's answered
// 401 app_disconnected.

// ConnectRequest asks to connect an app: POST /api/connect, answered with
// ConnectCode. Name says what's asking, and where: "twtxter on laptop".
type ConnectRequest struct {
	Name string `json:"name"`
}

// ConnectCode is what an app shows while it waits: the link to open and
// the code to compare. It asks POST /api/connect/poll with DeviceCode, a
// secret, every Interval seconds, until ExpiresAt.
type ConnectCode struct {
	DeviceCode string `json:"deviceCode"`
	Code       string `json:"code"`
	URL        string `json:"url"`
	ExpiresAt  int64  `json:"expiresAt"`
	Interval   int    `json:"interval"`
}

// ConnectPoll asks whether the app was approved: POST /api/connect/poll,
// answered with Connected. Errors: 403 connect_denied, 410
// connect_expired.
type ConnectPoll struct {
	DeviceCode string `json:"deviceCode"`
}

// Connected is an app's answer: pending until someone approves it, then,
// once, its token and whose account it's for.
type Connected struct {
	Pending bool   `json:"pending,omitempty"`
	Token   string `json:"token,omitempty"`
	Nick    string `json:"nick,omitempty"`
	FeedURL string `json:"feedUrl,omitempty"`
}

// ConnectPending is an app waiting for approval (GET /api/connect/{code}):
// what it says it is, and the address it asked from. Errors: 404
// connect_unknown.
type ConnectPending struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	IP        string `json:"ip"`
	ExpiresAt int64  `json:"expiresAt"`
}

// ConnectDecision approves an app, or turns it away: POST
// /api/connect/{code}, answered 204.
type ConnectDecision struct {
	Approve bool `json:"approve"`
}

// App is an app connected to the viewer's account (GET /api/apps; DELETE
// /api/apps/{id} disconnects it, and an app itself with /api/apps/current).
type App struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"createdAt"`
	UsedAt    int64  `json:"usedAt,omitempty"`
	IP        string `json:"ip,omitempty"`
}
