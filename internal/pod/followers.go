package pod

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/ingest"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

const (
	// lookTimeout is how long a follower's feed has to answer.
	lookTimeout = 15 * time.Second
	// readerNews is how far back a follower's feed, new to the pod, brings
	// notifications of mentions and replies: as long as it may take the
	// pod to look at a follower's feed again.
	readerNews = 24 * time.Hour
)

// Looked is what a look at a follower's feed came to.
type Looked struct {
	Changed bool // the person's followers changed
	NotFeed bool // there's no feed at that address
	// Elsewhere: the address redirects to a feed the pod has at another,
	// which is the follower's.
	Elsewhere bool
}

// ReadFollower reads what a follower the pod has already wrote since it
// last did, now that a request named them. It's how what they say to the
// people here arrives when nobody here follows them: the pod doesn't
// fetch their feed otherwise, but for the daily look.
func (p *Pod) ReadFollower(ctx context.Context, c store.FollowerToCheck) (Looked, error) {
	f, err := p.st.FeedByNorm(ctx, c.Norm)
	if errors.Is(err, store.ErrNotFound) || err == nil && f.Status == "new" {
		return p.look(ctx, c, false, true)
	}
	if err != nil || f.LocalUserID != 0 {
		return Looked{}, err
	}
	// Followed here, it's fetched anyway. Its next fetch is later than now
	// when its server fails, or the feed asks to be read less often.
	subs, err := p.st.Subscribers(ctx, f.ID)
	if err != nil || len(subs) > 0 || p.now().UnixMilli() < f.NextFetch {
		return Looked{}, err
	}
	return Looked{}, p.Fetch(ctx, f)
}

// LookAtFollower reads the whole feed of someone said to follow a person
// here. When its "# follow" lines name the person's, the pod keeps the
// feed, which makes them a confirmed follower. It also keeps the feed of
// one who mentions or answers someone here, which brings them what it
// says. Else it keeps only their nick and address, so that made-up
// followers don't fill the pod with feeds.
// claimed is true when a request named them just now, and false for a
// follower the pod has already and looks at again.
func (p *Pod) LookAtFollower(ctx context.Context, c store.FollowerToCheck, claimed bool) (Looked, error) {
	return p.look(ctx, c, claimed, false)
}

// look is LookAtFollower. With changes, a feed the pod reads but doesn't
// keep is only read if its server says it changed since.
func (p *Pod) look(ctx context.Context, c store.FollowerToCheck, claimed, changes bool) (Looked, error) {
	var out Looked
	followed := false
	f, err := p.st.FeedByNorm(ctx, c.Norm)
	has := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return out, err
	}
	if has {
		if f.LocalUserID != 0 {
			return out, nil // their own feed here says whom they follow
		}
		c.Norm, c.URL = f.Norm, f.URL
		subs, err := p.st.Subscribers(ctx, f.ID)
		if err != nil {
			return out, err
		}
		followed = len(subs) > 0
		if followed && f.Status != "new" {
			switch {
			case !claimed:
				return p.rereadFollower(ctx, c, f)
			case f.Status == "gone":
				return Looked{NotFeed: true}, nil
			}
			// It may name them since the last fetch, and its server say that
			// nothing changed. Reading it whole adds them if it does.
			out, err := p.rereadFollower(ctx, c, f)
			if err != nil || out.NotFeed {
				return out, err
			}
			return p.addFollower(ctx, c, f.Nick, false)
		}
	}

	fctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	req := fetch.Request{URL: c.URL, UserAgent: ClientName + "/" + p.cfg.Version}
	if changes && !has {
		req.ETag, req.LastModified = p.unkept.get(c.Norm)
	}
	res := p.fetcher.Fetch(fctx, req)
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if res.NotModified {
		return out, nil
	}
	if !has && res.PermanentRedirect != "" {
		g, err := p.st.FeedByNorm(ctx, twtxt.NormalizeFeedURL(res.PermanentRedirect))
		switch {
		case err == nil:
			return p.lookElsewhere(ctx, c, claimed, g)
		case !errors.Is(err, store.ErrNotFound):
			return out, err
		}
	}
	found := store.FeedRead
	meta, twts := ingest.Parse(c.URL, res.Body)
	switch {
	case res.Status == http.StatusNotFound || res.Status == http.StatusGone || res.Status == 51:
		found = store.FeedGone
	case res.Err != nil:
		found = store.FeedFailed
	case len(twts) == 0 && meta.Nick == "" && len(meta.Follows) == 0 && meta.HashURL == c.URL:
		found = store.FeedGone // a page, or nothing: no feed is there
	}
	out.NotFeed = found == store.FeedGone

	named, speaks := false, false
	if found == store.FeedRead {
		if named, err = p.st.NamesFeedOf(ctx, c.UserID, meta.Follows); err != nil {
			return out, err
		}
		if speaks, err = p.st.SpeaksHere(ctx, twts); err != nil {
			return out, err
		}
	}
	// One the pod has is read like any fetch: its follow lines may have
	// changed for others too.
	if has || named || speaks {
		if !has {
			if f, err = p.st.EnsureFeed(ctx, c.URL, c.Norm, p.now()); err != nil {
				return out, err
			}
		}
		id, err := p.take(ctx, f, res, !followed)
		if err != nil {
			return out, err
		}
		if f, err = p.st.FeedByID(ctx, id); err != nil {
			return out, err
		}
		c.Norm, c.URL = f.Norm, f.URL
	} else if found == store.FeedRead {
		p.unkept.set(c.Norm, res.ETag, res.LastModified)
	}
	if claimed {
		if found != store.FeedRead {
			return out, nil
		}
		return p.addFollower(ctx, c, meta.Nick, named)
	}
	if found == store.FeedRead && len(meta.Follows) > 0 {
		found = store.FeedLists
	}
	return out, p.followerChecked(ctx, c.UserID, c.Norm, found)
}

// followerChecked notes what a look at a follower's feed found, and tells
// the people it shows they stopped following.
func (p *Pod) followerChecked(ctx context.Context, userID int64, norm, found string) error {
	left, err := p.st.FollowerChecked(ctx, userID, norm, found, p.now())
	if err == nil && len(left) > 0 {
		p.notify.FollowersChanged(ctx, left)
	}
	return err
}

// rereadFollower looks again at a follower whose feed someone here
// follows. It fetches the whole feed, even one its server says hasn't
// changed: yarnd dates a feed by its last twt, so the usual fetches don't
// see a "# follow" line come or go until the next one.
func (p *Pod) rereadFollower(ctx context.Context, c store.FollowerToCheck, f store.Feed) (Looked, error) {
	f.ETag, f.LastModified = "", ""
	id, err := p.fetch(ctx, f)
	if err != nil {
		return Looked{}, err
	}
	if f, err = p.st.FeedByID(ctx, id); err != nil {
		return Looked{}, err
	}
	found := store.FeedFailed
	switch f.Status {
	case "ok":
		found = store.FeedRead
		lists, err := p.st.ListsFollows(ctx, f.ID)
		if err != nil {
			return Looked{}, err
		}
		if lists {
			found = store.FeedLists
		}
	case "gone":
		found = store.FeedGone
	}
	return Looked{NotFeed: found == store.FeedGone}, p.followerChecked(ctx, c.UserID, f.Norm, found)
}

// lookElsewhere is LookAtFollower for a follower whose address redirects
// to this feed, which the pod has already: a second feed for the address
// would be a copy of it, and could take its place.
func (p *Pod) lookElsewhere(ctx context.Context, c store.FollowerToCheck, claimed bool, f store.Feed) (Looked, error) {
	if !claimed {
		if f.LocalUserID != 0 {
			return Looked{}, p.followerChecked(ctx, c.UserID, c.Norm, store.FeedGone)
		}
		if err := p.st.MoveFollower(ctx, c.Norm, f.ID); err != nil {
			return Looked{}, err
		}
	}
	c.Norm, c.URL = f.Norm, f.URL
	out, err := p.LookAtFollower(ctx, c, claimed)
	out.Elsewhere = true
	return out, err
}

// addFollower adds a follower a request named, by the nick their feed
// gives when it gives one.
func (p *Pod) addFollower(ctx context.Context, c store.FollowerToCheck, nick string, confirmed bool) (Looked, error) {
	if nick == "" {
		nick = c.Nick
	}
	added, err := p.st.AddFollower(ctx, c.UserID, c.Norm, c.URL, nick, confirmed, p.now())
	return Looked{Changed: added}, err
}

// since are the twts written after this.
func since(twts []store.Twt, at time.Time) []store.Twt {
	var out []store.Twt
	for _, t := range twts {
		if t.Created > at.UnixMilli() {
			out = append(out, t)
		}
	}
	return out
}

// maxUnkept is how many feeds unkept remembers.
const maxUnkept = 5000

// unkept remembers what the servers of feeds the pod reads and doesn't
// keep said of their version, so that reading one again costs little when
// nothing changed. A restart forgets it.
type unkept struct {
	mu sync.Mutex
	m  map[string][2]string // normalized URL: ETag, Last-Modified
}

func (u *unkept) get(norm string) (etag, modified string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	v := u.m[norm]
	return v[0], v[1]
}

func (u *unkept) set(norm, etag, modified string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.m == nil || len(u.m) >= maxUnkept {
		u.m = map[string][2]string{}
	}
	u.m[norm] = [2]string{etag, modified}
}
