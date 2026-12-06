package pod

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/ingest"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// LoadArchive follows a feed's archive chain ("# prev") one file further,
// as twtxter's LoadArchive does: its twts keep the hashes the main feed's
// identity gives them, and arrive read, as history. It returns how many
// twts the file added and whether more archives remain.
func (p *Pod) LoadArchive(ctx context.Context, feedID int64) (added int, more bool, err error) {
	f, err := p.st.FeedByID(ctx, feedID)
	if err != nil {
		return 0, false, err
	}
	if f.LocalUserID != 0 {
		return 0, false, nil // the pod's own feeds: archives are already in
	}
	next, err := p.st.ArchiveNext(ctx, f.ID)
	if err != nil || next == "-" {
		return 0, false, err
	}
	if next == "" {
		if f.Prev == "" {
			return 0, false, nil
		}
		next = f.Prev
	}
	ua, err := p.UserAgent(ctx, f)
	if err != nil {
		return 0, true, err
	}
	res := p.fetcher.Fetch(ctx, fetch.Request{URL: next, UserAgent: ua})
	switch {
	case res.Err != nil && (res.Status == http.StatusNotFound || res.Status == http.StatusGone || res.Status == 51):
		// A chain that points at nothing ends there.
		return 0, false, p.st.SetArchiveNext(ctx, f.ID, "-")
	case res.Err != nil:
		return 0, true, fmt.Errorf("loading the archive %s: %w", next, res.Err)
	}
	parsed := twtxt.ParseBytes(res.Body)
	hashURL := f.HashURL
	if hashURL == "" {
		hashURL = f.URL
	}
	twts := make([]store.NewTwt, 0, len(parsed.Twts))
	for _, t := range parsed.Twts {
		twts = append(twts, ingest.Twt(hashURL, t))
	}
	if added, err = p.st.ApplyArchive(ctx, f.ID, twts, p.now()); err != nil {
		return 0, true, err
	}
	after := "-"
	if prev, ok := parsed.Meta.Prev(); ok {
		if u := twtxt.PrevURL(next, prev); u != next && u != f.URL {
			after = u
		}
	}
	if err := p.st.SetArchiveNext(ctx, f.ID, after); err != nil {
		return added, true, err
	}
	if added > 0 {
		p.notify.FeedChanged(f)
	}
	return added, after != "-", nil
}

// peekAge is how fresh a feed nobody here follows must be to show it
// without fetching it again.
const peekAge = 10 * time.Minute

// Peek fetches a feed nobody here follows when what the pod has of it is
// stale, so it can be looked at before following: its twts arrive as
// history. Feeds the pod keeps fresh, and its own, are left alone.
func (p *Pod) Peek(ctx context.Context, f store.Feed) (store.Feed, error) {
	if f.LocalUserID != 0 {
		return f, nil
	}
	followed, err := p.st.Subscribers(ctx, f.ID)
	if err != nil {
		return f, err
	}
	if len(followed) > 0 && f.Status != "new" {
		return f, nil
	}
	if f.LastFetch != 0 && p.now().Sub(time.UnixMilli(f.LastFetch)) < peekAge {
		return f, nil
	}
	// A copy of a feed the pod keeps is that feed from now on.
	id, err := p.fetch(ctx, f)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return f, err
	}
	return p.st.FeedByID(ctx, id)
}

// TrustCert trusts the certificate a Gemini server presents now, as an
// admin decided, and fetches its feeds again at once.
func (p *Pod) TrustCert(ctx context.Context, server, fingerprint string) error {
	if err := p.st.TrustPending(ctx, server, fingerprint, p.now()); err != nil {
		return err
	}
	feeds, err := p.st.FeedsWithStatus(ctx, "cert_changed")
	if err != nil {
		return err
	}
	for _, f := range feeds {
		if fetch.PinKey(f.URL) == server {
			if err := p.FetchSoon(ctx, f.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
