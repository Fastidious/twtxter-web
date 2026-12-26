// Package pod fetches the feeds people on the pod follow: each feed once
// per interval, however many follow it, and tells the server what came in.
package pod

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/ingest"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// ClientName is the product token of the pod's User-Agent.
const ClientName = "twtxterd"

// Notifier hears what fetching changed.
type Notifier interface {
	// NewTwts reports twts the pod hadn't seen. first is true for a feed's
	// first fetch, whose twts are its history rather than news.
	NewTwts(ctx context.Context, feed store.Feed, twts []store.Twt, first bool)
	// FeedChanged reports new metadata for a feed, such as its nick.
	FeedChanged(feed store.Feed)
	// TwtsGone reports twts no longer in their feed: deleted or edited.
	TwtsGone(ctx context.Context, feed store.Feed, hashes []string)
	// HoldChanged reports a person's hold: how many twts wait, and until
	// when (zero when none do).
	HoldChanged(ctx context.Context, userID int64, pending int, until time.Time)
	// FollowersChanged reports people here whom someone started or stopped
	// following.
	FollowersChanged(ctx context.Context, userIDs []int64)
}

// Config sets up a Pod.
type Config struct {
	PublicURL string        // the pod's URL, for its User-Agent
	Contact   string        // the User-Agent's contact
	Version   string        // the pod's version, for its User-Agent
	Interval  time.Duration // how often each feed is fetched
	Workers   int           // feeds fetched at once (default 8)
	PerHost   int           // of them, at most this many from one host (default 2)
	FeedsDir  string        // where the feeds of the people here live
	Hook      Hook          // the admin's publish hook, if any
}

// Pod schedules fetches.
type Pod struct {
	cfg     Config
	st      *store.Store
	fetcher *fetch.Fetcher
	notify  Notifier
	log     *slog.Logger
	now     func() time.Time
	wake    chan struct{}
	unkept  unkept

	archiving atomic.Pointer[Archiving] // nil for DefaultArchiving

	locks    sync.Map // user id: *sync.Mutex, one writer per feed
	holdWake chan struct{}
	hooks    *hooks
}

// New returns a Pod that fetches with f.
func New(cfg Config, st *store.Store, f *fetch.Fetcher, n Notifier, log *slog.Logger) *Pod {
	if cfg.Workers <= 0 {
		cfg.Workers = 8
	}
	if cfg.PerHost <= 0 {
		cfg.PerHost = 2
	}
	return &Pod{cfg: cfg, st: st, fetcher: f, notify: n, log: log, now: time.Now, wake: make(chan struct{}, 1),
		holdWake: make(chan struct{}, 1), hooks: newHooks(cfg.Hook, st, log)}
}

// WaitHooks blocks until no publish hook is running.
func (p *Pod) WaitHooks() { p.hooks.wait() }

// SetClock replaces the pod's clock, for tests that move time.
func (p *Pod) SetClock(now func() time.Time) { p.now = now }

// FetchSoon fetches a feed at the next chance, as when someone follows it.
func (p *Pod) FetchSoon(ctx context.Context, feedID int64) error {
	if err := p.st.FetchDue(ctx, feedID, p.now()); err != nil {
		return err
	}
	select {
	case p.wake <- struct{}{}:
	default:
	}
	return nil
}

// FetchNow fetches a feed at once, whatever its schedule or backoff, as
// when an admin checks on one that kept failing, and returns the feed as
// the fetch left it. A failure counts like any other.
func (p *Pod) FetchNow(ctx context.Context, f store.Feed) (store.Feed, error) {
	id, err := p.fetch(ctx, f)
	if err != nil {
		return f, err
	}
	return p.st.FeedByID(ctx, id)
}

// idle is the longest the scheduler sleeps without looking for due feeds.
const idle = time.Minute

// Run fetches due feeds, and releases holds as they come due, until ctx
// ends.
func (p *Pod) Run(ctx context.Context) {
	go p.runHolds(ctx)
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	for {
		n, err := p.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			p.log.Error("sync", "err", err)
		}
		wait := idle
		if n == 0 {
			if at, ok, err := p.st.NextDue(ctx); err == nil && ok {
				wait = min(max(at.Sub(p.now()), 0), idle)
			}
		} else {
			wait = 0 // there may be more due
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-p.wake:
		case <-prune.C:
			_ = p.st.PruneWhoFollows(ctx, p.now())
		case <-t.C:
		}
		t.Stop()
	}
}

// batch is how many due feeds one round takes on.
const batch = 64

// RunOnce fetches the feeds due now and returns how many it fetched.
func (p *Pod) RunOnce(ctx context.Context) (int, error) {
	due, err := p.st.DueFeeds(ctx, p.now(), batch)
	if err != nil || len(due) == 0 {
		return 0, err
	}
	var wg sync.WaitGroup
	workers := make(chan struct{}, p.cfg.Workers)
	var mu sync.Mutex
	hosts := map[string]chan struct{}{}
	for _, f := range due {
		host := hostOf(f.URL)
		mu.Lock()
		h := hosts[host]
		if h == nil {
			h = make(chan struct{}, p.cfg.PerHost)
			hosts[host] = h
		}
		mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			h <- struct{}{}
			defer func() { <-h }()
			workers <- struct{}{}
			defer func() { <-workers }()
			if err := p.Fetch(ctx, f); err != nil && ctx.Err() == nil {
				p.log.Warn("fetch", "feed", f.URL, "err", err)
			}
		}()
	}
	wg.Wait()
	return len(due), ctx.Err()
}

// Fetch fetches one feed and stores what it finds.
func (p *Pod) Fetch(ctx context.Context, f store.Feed) error {
	_, err := p.fetch(ctx, f)
	return err
}

// fetch is Fetch, and returns the feed's id afterwards: another's when it
// turned out to be a copy of a feed the pod keeps instead.
func (p *Pod) fetch(ctx context.Context, f store.Feed) (int64, error) {
	ua, err := p.UserAgent(ctx, f)
	if err != nil {
		return f.ID, err
	}
	res := p.fetcher.Fetch(ctx, fetch.Request{URL: f.URL, ETag: f.ETag, LastModified: f.LastModified, UserAgent: ua})
	if ctx.Err() != nil {
		return f.ID, ctx.Err()
	}
	return p.take(ctx, f, res, false)
}

// take stores what fetching a feed found, and returns the feed's id
// afterwards, as fetch does. reader is true for the feed of someone who
// reads a feed here and nobody here follows: what they wrote lately is
// news, even in the feed's first fetch.
func (p *Pod) take(ctx context.Context, f store.Feed, res fetch.Result, reader bool) (int64, error) {
	now := p.now()
	every := p.interval(f)
	if res.Err != nil {
		status := "error"
		var cc *fetch.CertChangedError
		switch {
		case errors.As(res.Err, &cc):
			// Not read until an admin reviews the new certificate.
			status = "cert_changed"
		case res.Status == http.StatusNotFound || res.Status == http.StatusGone || res.Status == 51: // Gemini 51: not found
			status = "gone"
		}
		next := now.Add(fetch.Backoff(every, f.Failures+1))
		if err := p.st.FetchFailed(ctx, f.ID, status, res.Err.Error(), now, next); err != nil {
			return f.ID, err
		}
		if f.Status != status {
			f.Status, f.Error = status, res.Err.Error()
			p.notify.FeedChanged(f)
		}
		return f.ID, nil
	}
	if res.NotModified {
		if err := p.st.FetchUnchanged(ctx, f.ID, res.PermanentRedirect, now, now.Add(every)); err != nil {
			return f.ID, err
		}
		if err := p.followRedirect(ctx, f, res.PermanentRedirect); err != nil {
			return f.ID, err
		}
		kept, merged, err := p.mergeCopies(ctx, f.ID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			return f.ID, nil // merged into a copy of it meanwhile
		case err != nil:
			return f.ID, err
		case merged || kept.URL != f.URL:
			p.notify.FeedChanged(kept)
		}
		return kept.ID, nil
	}
	meta, twts := ingest.Parse(f.URL, res.Body)
	if meta.Refresh > 0 {
		f.Refresh = meta.Refresh
		every = p.interval(f)
	}
	// A first fetch brings the feed's history: read, like the backlog of
	// a feed followed after the pod knew it.
	first := f.LastFetch == 0 || f.Status == "new"
	applied, err := p.st.ApplyFeed(ctx, f.ID, meta, twts, store.Fetched{
		ETag: res.ETag, LastModified: res.LastModified, Redirect: res.PermanentRedirect, At: now, Next: now.Add(every),
		First: first,
	})
	if errors.Is(err, store.ErrNotFound) {
		return f.ID, nil // merged into a copy of it meanwhile
	}
	if err != nil {
		return f.ID, err
	}
	if len(applied.Followed) > 0 {
		p.notify.FollowersChanged(ctx, applied.Followed)
	}
	if err := p.followRedirect(ctx, f, res.PermanentRedirect); err != nil {
		return f.ID, err
	}
	kept, merged, err := p.mergeCopies(ctx, f.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return f.ID, nil
	case err != nil:
		return f.ID, err
	case merged:
		// The copies hold the same twts, so the one that brought them
		// first told everyone: they're no news now.
		p.notify.FeedChanged(kept)
		return kept.ID, nil
	}
	if first || kept.URL != f.URL || kept.Nick != f.Nick || kept.Avatar != f.Avatar || kept.Status != f.Status || kept.HashURL != f.HashURL {
		p.notify.FeedChanged(kept)
	}
	if len(applied.Gone) > 0 {
		p.notify.TwtsGone(ctx, kept, applied.Gone)
	}
	if len(applied.New) > 0 {
		p.notify.NewTwts(ctx, kept, applied.New, first)
		if first && reader {
			if late := since(applied.New, now.Add(-readerNews)); len(late) > 0 {
				p.notify.NewTwts(ctx, kept, late, false)
			}
		}
	}
	return f.ID, nil
}

// followRedirect moves a feed that redirects for good to another address
// the pod knows as its own, one a copy merged into it had: it's fetched
// and followed there from then on. Where any other redirect leads is for
// its followers to decide.
func (p *Pod) followRedirect(ctx context.Context, f store.Feed, to string) error {
	if to == "" {
		return nil
	}
	followers, err := p.st.MoveFeed(ctx, f.ID, twtxt.NormalizeFeedURL(to))
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	moved, err := p.st.FeedByID(ctx, f.ID)
	if err != nil {
		return err
	}
	p.log.Info("a feed moved to its other address", "from", f.URL, "to", moved.URL)
	for _, m := range followers {
		if err := p.moveFollow(ctx, m, f, moved); err != nil {
			p.log.Warn("moving a follow to the feed's other address", "user", m.UserID, "feed", moved.URL, "err", err)
		}
	}
	return nil
}

// mergeCopies keeps one of the copies of a feed the pod knows, the feed
// with this id among them, and merges the others into it: the same feed
// followed at two addresses, as one that redirects to the other, would
// show each twt twice. It returns the feed kept, and whether there were
// copies.
func (p *Pod) mergeCopies(ctx context.Context, feedID int64) (store.Feed, bool, error) {
	f, err := p.st.FeedByID(ctx, feedID)
	if err != nil {
		return f, false, err
	}
	copies, err := p.st.Copies(ctx, f.ID)
	if err != nil || len(copies) == 0 {
		return f, false, err
	}
	keep := f
	for _, c := range copies {
		if keepFirst(c, keep) {
			keep = c
		}
	}
	for _, c := range append(copies, f) {
		if c.ID == keep.ID || c.LocalUserID != 0 {
			continue
		}
		merged, err := p.st.MergeFeed(ctx, c.ID, keep.ID)
		if err != nil {
			return f, false, err
		}
		p.log.Info("merged copies of a feed", "kept", keep.URL, "merged", c.URL)
		for _, m := range merged {
			if err := p.moveFollow(ctx, m, c, keep); err != nil {
				p.log.Warn("moving a follow to the copy kept", "user", m.UserID, "feed", keep.URL, "err", err)
			}
		}
	}
	return keep, true, nil
}

// keepFirst tells which of two copies of a feed to keep: a feed someone
// here has, then one that fetches, then one that doesn't redirect, then
// https over the same address in http, then the one at the address the
// feed gives as its own, then the one the pod knew first.
func keepFirst(a, b store.Feed) bool {
	if (a.LocalUserID != 0) != (b.LocalUserID != 0) {
		return a.LocalUserID != 0
	}
	if (a.Status == "ok") != (b.Status == "ok") {
		return a.Status == "ok"
	}
	if (a.Redirect == "") != (b.Redirect == "") {
		return a.Redirect == ""
	}
	if a.Norm == overHTTPS(b.Norm) || b.Norm == overHTTPS(a.Norm) {
		return a.Norm == overHTTPS(b.Norm)
	}
	if atOwnAddress(a) != atOwnAddress(b) {
		return atOwnAddress(a)
	}
	return a.ID < b.ID
}

// overHTTPS is an http address in https, and "" for any other.
func overHTTPS(u string) string {
	if rest, ok := strings.CutPrefix(u, "http://"); ok {
		return "https://" + rest
	}
	return ""
}

// atOwnAddress: the feed is fetched from the address its twts are hashed
// with, its first "# url".
func atOwnAddress(f store.Feed) bool {
	return f.HashURL != "" && twtxt.NormalizeFeedURL(f.HashURL) == f.Norm
}

// interval is how long until a feed is fetched again: the pod's interval,
// or the feed's "# refresh" if that's longer, up to a day.
func (p *Pod) interval(f store.Feed) time.Duration {
	d := p.cfg.Interval
	if r := time.Duration(f.Refresh) * time.Second; r > d {
		d = min(r, 24*time.Hour)
	}
	return d
}

// UserAgent is what the pod sends a feed, following
// https://twtxt.dev/exts/multiuser-user-agent.html: the follower when one
// person here follows it, a link to the list of them when several do, and
// only the client otherwise. People who keep their follows private count
// as nobody.
func (p *Pod) UserAgent(ctx context.Context, f store.Feed) (string, error) {
	followers, err := p.st.PublicFollowers(ctx, f.ID)
	if err != nil {
		return "", err
	}
	// Without the commit: some readers, twtxter's among them, take only
	// "name/version" before the follower.
	version, _, _ := strings.Cut(p.cfg.Version, " ")
	client := ClientName + "/" + version
	switch len(followers) {
	case 0:
		return client, nil
	case 1:
		for nick, u := range followers {
			return fmt.Sprintf("%s (+%s; @%s)", client, u, nick), nil
		}
	}
	token, err := p.st.WhoFollowsToken(ctx, f.ID, p.now())
	if err != nil {
		return "", err
	}
	who := p.cfg.PublicURL + "/whoFollows?token=" + url.QueryEscape(token)
	if p.cfg.Contact == "" {
		return fmt.Sprintf("%s (~%s)", client, who), nil
	}
	return fmt.Sprintf("%s (~%s; contact=%s)", client, who, p.cfg.Contact), nil
}

func hostOf(u string) string {
	if pu, err := url.Parse(u); err == nil {
		return pu.Hostname()
	}
	return u
}
