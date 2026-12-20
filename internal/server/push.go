package server

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Web Push: notifications of mentions and replies, in the browsers where
// people turned them on, while no tab of the app is in view. The payload
// is encrypted to the browser, so the push service never reads it.

func (s *Server) pushRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/push/key", s.authed(s.pushKey))
	mux.HandleFunc("POST /api/push/subscriptions", s.authed(s.subscribe))
	mux.HandleFunc("DELETE /api/push/subscriptions", s.authed(s.unsubscribe))
	mux.HandleFunc("POST /api/push/test", s.authed(s.pushTest))
	mux.HandleFunc("POST /api/presence", s.authed(s.reportPresence))
}

type pusher struct {
	client          *http.Client
	public, private string // the VAPID key pair, base64url
	sem             chan struct{}
	sending         sync.WaitGroup
}

const vapidKeyName = "vapid"

// loadPushKeys reads the pod's VAPID keys, made on first start.
func (s *Server) loadPushKeys(ctx context.Context) error {
	var keys struct{ Public, Private string }
	b, err := s.st.KV(ctx, vapidKeyName)
	if errors.Is(err, store.ErrNotFound) {
		if keys.Private, keys.Public, err = webpush.GenerateVAPIDKeys(); err != nil {
			return err
		}
		if b, err = json.Marshal(keys); err != nil {
			return err
		}
		err = s.st.SetKV(ctx, vapidKeyName, b)
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &keys); err != nil {
		return fmt.Errorf("vapid keys: %w", err)
	}
	s.push.public, s.push.private = keys.Public, keys.Private
	return nil
}

// presence is which of each person's tabs are in view, as they said last.
type presence struct {
	mu   sync.Mutex
	tabs map[int64]map[string]time.Time
}

// presenceTTL is how long a tab counts as in view after it last said so;
// tabs in view say so again every 40 seconds.
const presenceTTL = 90 * time.Second

const maxTabs = 32

func (p *presence) set(uid int64, tab string, visible bool, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tabs == nil {
		p.tabs = map[int64]map[string]time.Time{}
	}
	ts := p.tabs[uid]
	if !visible {
		delete(ts, tab)
		if len(ts) == 0 {
			delete(p.tabs, uid)
		}
		return
	}
	if ts == nil {
		ts = map[string]time.Time{}
		p.tabs[uid] = ts
	}
	if _, ok := ts[tab]; !ok && len(ts) >= maxTabs {
		stalest := ""
		for t, at := range ts {
			if stalest == "" || at.Before(ts[stalest]) {
				stalest = t
			}
		}
		delete(ts, stalest)
	}
	ts[tab] = now
}

func (p *presence) inView(uid int64, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, at := range p.tabs[uid] {
		if now.Sub(at) < presenceTTL {
			return true
		}
	}
	return false
}

func validTab(tab string) bool { return tab != "" && len(tab) <= 64 }

func (s *Server) reportPresence(w http.ResponseWriter, r *http.Request) {
	var in api.Presence
	if !s.decode(w, r, &in) {
		return
	}
	if !validTab(in.Tab) {
		s.problem(w, http.StatusUnprocessableEntity, "bad_tab", "Name the tab", "")
		return
	}
	s.presence.set(viewer(r).ID, in.Tab, in.Visible, s.now())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) pushKey(w http.ResponseWriter, r *http.Request) {
	s.json(w, http.StatusOK, api.PushKey{Key: s.push.public})
}

func (s *Server) subscribe(w http.ResponseWriter, r *http.Request) {
	var in api.PushRegistration
	if !s.decode(w, r, &in) {
		return
	}
	if why := s.checkEndpoint(in.Endpoint); why != "" {
		s.problem(w, http.StatusUnprocessableEntity, "bad_subscription", why, "")
		return
	}
	if !validKey(in.Keys.P256dh, 65) || !validKey(in.Keys.Auth, 16) {
		s.problem(w, http.StatusUnprocessableEntity, "bad_subscription", "The browser's keys for notifications aren't valid", "")
		return
	}
	ctx := r.Context()
	uid := viewer(r).ID
	if in.Replaces != "" && in.Replaces != in.Endpoint {
		if err := s.st.DeletePushSubscription(ctx, uid, in.Replaces); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	err := s.st.PutPushSubscription(ctx, store.PushSubscription{UserID: uid, Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth, CreatedAt: s.now().UnixMilli()})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	var in api.PushRegistration
	if !s.decode(w, r, &in) {
		return
	}
	if err := s.st.DeletePushSubscription(r.Context(), viewer(r).ID, in.Endpoint); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// checkEndpoint says what's wrong with a push endpoint, if anything. It's
// a URL the pod will post to, so it must be https; plain http only to an
// address the config lets the pod reach (development). Every connection
// still goes through the guard.
func (s *Server) checkEndpoint(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > 2048 || u.Host == "" || u.User != nil {
		return "That isn't a push service's address"
	}
	switch u.Scheme {
	case "https":
		return ""
	case "http":
		ip, err := netip.ParseAddr(u.Hostname())
		if err == nil && (ip.IsLoopback() || ip.IsPrivate()) && s.guard.Check(ip) == nil {
			return ""
		}
	}
	return "Push services are reached over https"
}

// validKey tells whether a subscription key is n bytes of base64.
func validKey(k string, n int) bool {
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := enc.DecodeString(k); err == nil {
			return len(b) == n && (n != 65 || b[0] == 4)
		}
	}
	return false
}

// notification is what the service worker shows (web/sw/sw.ts).
type notification struct {
	Title  string `json:"title"`
	Body   string `json:"body,omitempty"`
	URL    string `json:"url,omitempty"`
	Tag    string `json:"tag,omitempty"`
	Icon   string `json:"icon,omitempty"`
	Always bool   `json:"always,omitempty"` // even over a tab in view: a test
	// Unread is how many mentions wait unread, for the app's icon; none
	// leaves the icon as it is.
	Unread *int `json:"unread,omitempty"`
}

func (s *Server) pushTest(w http.ResponseWriter, r *http.Request) {
	subs, err := s.st.PushSubscriptions(r.Context(), viewer(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(subs) == 0 {
		s.problem(w, http.StatusConflict, "no_subscriptions", "Notifications aren't on in any browser", "Turn them on here first.")
		return
	}
	s.sendPush(viewer(r).ID, notification{
		Title:  "Notifications are on",
		Body:   "Mentions and replies arrive like this while twtxter isn't open in front of you.",
		URL:    "/settings",
		Tag:    "test",
		Always: true,
	})
	s.json(w, http.StatusOK, api.PushTest{Sent: len(subs)})
}

// wantsPush tells whether a person should hear of a mention by push: they
// turned notifications on somewhere, and no tab of theirs is in view.
func (s *Server) wantsPush(ctx context.Context, uid int64) bool {
	if s.push.private == "" || s.presence.inView(uid, s.now()) {
		return false
	}
	ok, err := s.st.HasPushSubscription(ctx, uid)
	return err == nil && ok
}

type mentionPush struct {
	twt   api.Twt
	reply bool // to one of their twts, not only a mention
}

// pushMentions tells a person of the mentions and replies one fetch or
// post brought them: one notification, naming the twt if there's one, and
// how many mentions now wait unread, for the app's icon.
func (s *Server) pushMentions(ctx context.Context, uid int64, ps []mentionPush) {
	if len(ps) == 0 {
		return
	}
	unread := s.unreadMentions(ctx, uid)
	if len(ps) == 1 {
		p := ps[0]
		verb := " mentioned you"
		if p.reply {
			verb = " replied"
		}
		body := plainText(p.twt.Body)
		if body == "" {
			body = "An image"
		}
		s.sendPush(uid, notification{
			Title:  p.twt.Feed.Nick + verb,
			Body:   cut(body, 180),
			URL:    "/t/" + p.twt.Hash,
			Tag:    "twt-" + p.twt.Hash,
			Icon:   notificationIcon(p.twt.Feed),
			Unread: unread,
		})
		return
	}
	var nicks []string
	seen := map[string]bool{}
	for _, p := range ps {
		if !seen[p.twt.Feed.Nick] {
			seen[p.twt.Feed.Nick] = true
			nicks = append(nicks, p.twt.Feed.Nick)
		}
	}
	from := "From " + nicks[0]
	switch {
	case len(nicks) == 2:
		from += " and " + nicks[1]
	case len(nicks) > 2:
		from += fmt.Sprintf(", %s and %d more", nicks[1], len(nicks)-2)
	}
	s.sendPush(uid, notification{Title: fmt.Sprintf("%d new mentions and replies", len(ps)), Body: from, URL: "/mentions", Tag: "mentions", Unread: unread})
}

// unreadMentions counts a person's unread mentions as their Mentions tab
// does; none if it can't.
func (s *Server) unreadMentions(ctx context.Context, uid int64) *int {
	set, err := s.settingsOf(ctx, uid)
	if err != nil {
		return nil
	}
	n, err := s.st.Unread(ctx, store.List{UserID: uid, View: "mentions", HideBots: set.HideBots})
	if err != nil {
		s.log.Warn("push", "err", err)
		return nil
	}
	return &n
}

// notificationIcon is the author's avatar, on the pod: theirs, or for
// someone here without one, the one drawn for them. Else the app's.
func notificationIcon(f api.FeedRef) string {
	switch {
	case f.Avatar != "":
		return f.Avatar
	case f.Local:
		return "/~" + cmp.Or(f.OwnNick, f.Nick) + "/avatar"
	}
	return ""
}

// sendPush sends a notification to each of a person's browsers, in the
// background. A browser the push service says is gone is forgotten.
func (s *Server) sendPush(uid int64, n notification) {
	payload, err := json.Marshal(n)
	if err != nil {
		return
	}
	s.push.sending.Add(1)
	go func() {
		defer s.push.sending.Done()
		s.push.sem <- struct{}{}
		defer func() { <-s.push.sem }()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		subs, err := s.st.PushSubscriptions(ctx, uid)
		if err != nil {
			s.log.Warn("push", "err", err)
			return
		}
		for _, sub := range subs {
			s.deliver(ctx, sub, payload)
		}
	}()
}

func (s *Server) deliver(ctx context.Context, sub store.PushSubscription, payload []byte) {
	res, err := webpush.SendNotificationWithContext(ctx, payload,
		&webpush.Subscription{Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth}},
		&webpush.Options{
			HTTPClient:      s.push.client,
			Subscriber:      s.cfg.PublicURL,
			VAPIDPublicKey:  s.push.public,
			VAPIDPrivateKey: s.push.private,
			TTL:             6 * 3600,
			Urgency:         webpush.UrgencyNormal,
			// Enough for any notification, padded to hide its length; some
			// push services refuse the library's 4096.
			RecordSize: 2048,
		})
	if err != nil {
		s.log.Warn("push", "host", hostOf(sub.Endpoint), "err", err)
		return
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4<<10))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		// The browser unsubscribed, or the subscription expired.
		_ = s.st.DeletePushSubscription(ctx, 0, sub.Endpoint)
	case res.StatusCode >= 400:
		s.log.Warn("push", "host", hostOf(sub.Endpoint), "status", res.StatusCode)
	default:
		_ = s.st.PushSent(ctx, sub.ID, s.now().UnixMilli())
	}
}

func hostOf(endpoint string) string {
	if u, err := url.Parse(endpoint); err == nil {
		return u.Host
	}
	return ""
}
