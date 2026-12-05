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
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"

	"git.mills.io/fastidious/twtxter-web/internal/ingest"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// ClientName is the product token of the pod's User-Agent.
const ClientName = "twtxter-web"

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
	ua, err := p.UserAgent(ctx, f)
	if err != nil {
		return err
	}
	res := p.fetcher.Fetch(ctx, fetch.Request{URL: f.URL, ETag: f.ETag, LastModified: f.LastModified, UserAgent: ua})
	if ctx.Err() != nil {
		return ctx.Err()
	}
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
			return err
		}
		if f.Status != status {
			f.Status, f.Error = status, res.Err.Error()
			p.notify.FeedChanged(f)
		}
		return nil
	}
	if res.NotModified {
		return p.st.FetchUnchanged(ctx, f.ID, res.PermanentRedirect, now, now.Add(every))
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
		Body: res.Body, ETag: res.ETag, LastModified: res.LastModified, Redirect: res.PermanentRedirect, At: now, Next: now.Add(every),
		First: first,
	})
	if err != nil {
		return err
	}
	updated, err := p.st.FeedByID(ctx, f.ID)
	if err != nil {
		return err
	}
	if first || updated.Nick != f.Nick || updated.Avatar != f.Avatar || updated.Status != f.Status || updated.HashURL != f.HashURL {
		p.notify.FeedChanged(updated)
	}
	if len(applied.New) > 0 {
		p.notify.NewTwts(ctx, updated, applied.New, first)
	}
	return nil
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
	client := ClientName + "/" + p.cfg.Version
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
