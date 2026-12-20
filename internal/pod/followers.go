package pod

import (
	"context"
	"errors"
	"net/http"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"

	"git.mills.io/fastidious/twtxter-web/internal/ingest"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// lookTimeout is how long a follower's feed has to answer.
const lookTimeout = 15 * time.Second

// Looked is what a look at a follower's feed came to.
type Looked struct {
	Changed bool // the person's followers changed
	NotFeed bool // there's no feed at that address
}

// LookAtFollower reads the feed of someone said to follow a person here.
// When its "# follow" lines name the person's, the pod keeps the feed,
// which makes them a confirmed follower; else it keeps only their nick and
// address, so that made-up followers don't fill the pod with feeds.
// claimed is true when a request named them just now, and false for a
// follower the pod has already and looks at again.
func (p *Pod) LookAtFollower(ctx context.Context, c store.FollowerToCheck, claimed bool) (Looked, error) {
	var out Looked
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
		if len(subs) > 0 && f.Status != "new" {
			// The pod keeps it fresh: had it named them, they'd be known.
			if !claimed || f.Status == "gone" {
				return Looked{NotFeed: f.Status == "gone"}, nil
			}
			return p.addFollower(ctx, c, f.Nick, false)
		}
	}

	fctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	res := p.fetcher.Fetch(fctx, fetch.Request{URL: c.URL, UserAgent: ClientName + "/" + p.cfg.Version})
	if ctx.Err() != nil {
		return out, ctx.Err()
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

	named := false
	if found == store.FeedRead {
		if named, err = p.st.NamesFeedOf(ctx, c.UserID, meta.Follows); err != nil {
			return out, err
		}
	}
	// One the pod has is read like any fetch: its follow lines may have
	// changed for others too.
	if has || named {
		if !has {
			if f, err = p.st.EnsureFeed(ctx, c.URL, c.Norm, p.now()); err != nil {
				return out, err
			}
		}
		id, err := p.take(ctx, f, res)
		if err != nil {
			return out, err
		}
		if f, err = p.st.FeedByID(ctx, id); err != nil {
			return out, err
		}
		c.Norm, c.URL = f.Norm, f.URL
	}
	if claimed {
		if found != store.FeedRead {
			return out, nil
		}
		return p.addFollower(ctx, c, meta.Nick, named)
	}
	return out, p.st.FollowerChecked(ctx, c.UserID, c.Norm, found, p.now())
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
