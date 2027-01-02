package server

import (
	"context"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/relme"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Verified links: a profile's link has a seal while the page it leads to
// links back to the profile with rel="me". The pod reads those pages in
// the background when a profile is opened, now and then, as it does for
// link previews.

type relmes struct {
	f       *relme.Fetcher
	queue   chan string
	pending sync.Map // URLs queued or being fetched
}

const (
	// relmeWorkers is how many pages the pod checks at once.
	relmeWorkers = 2
	// How long a check lasts before opening the profile asks for another:
	// a link without a seal may get one any day.
	verifiedLasts   = 7 * 24 * time.Hour
	unverifiedLasts = 24 * time.Hour
	// ownLasts is the same for one's own links, in Settings: whoever just
	// added the tag to their page wants to see it work.
	ownLasts = time.Minute
	// A page that's down keeps its seal this long after it last answered.
	downLasts = 30 * 24 * time.Hour
)

// addressesOf are the addresses the pod itself knows a feed by. What the
// feed says its address is ("# url") isn't among them: it can say anyone's.
func (s *Server) addressesOf(ctx context.Context, f store.Feed) ([]string, error) {
	if f.LocalUserID != 0 {
		return s.feedAddresses(ctx, f.LocalUserID)
	}
	as, err := s.st.Aliases(ctx, f.ID)
	return append(as, f.URL), err
}

// verified tells whether what a page said makes the link to it, in the
// profile of the feed at addrs, a verified one.
func (s *Server) verified(l store.LinkMe, addrs []string) bool {
	return s.now().Sub(time.UnixMilli(l.OKAt)) < downLasts && relme.Names(l.Mes, addrs)
}

// links are a feed's links as its profile shows them, and asks for the
// checks that are due.
func (s *Server) links(ctx context.Context, f store.Feed) ([]api.Link, error) {
	return s.checkedLinks(ctx, f, false)
}

func (s *Server) checkedLinks(ctx context.Context, f store.Feed, own bool) ([]api.Link, error) {
	var out []api.Link
	var urls []string
	for _, l := range f.Links {
		out = append(out, api.Link{Title: l.Title, URL: l.URL})
		if relme.Checkable(l.URL) {
			urls = append(urls, l.URL)
		}
	}
	if s.relmes == nil || len(urls) == 0 {
		return out, nil
	}
	known, err := s.st.LinkMes(ctx, urls)
	if err != nil {
		return nil, err
	}
	addrs, err := s.addressesOf(ctx, f)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if !relme.Checkable(out[i].URL) {
			continue
		}
		l, ok := known[out[i].URL]
		out[i].Verified = ok && s.verified(l, addrs)
		lasts := unverifiedLasts
		switch {
		case own:
			lasts = ownLasts
		case out[i].Verified:
			lasts = verifiedLasts
		}
		if !ok || s.now().Sub(time.UnixMilli(l.CheckedAt)) > lasts {
			s.wantRelme(out[i].URL)
		}
	}
	return out, nil
}

// wantRelme queues a page to be checked, unless it's queued already or the
// queue is full (it's asked for again next time the profile is opened).
func (s *Server) wantRelme(u string) {
	if _, dup := s.relmes.pending.LoadOrStore(u, true); dup {
		return
	}
	select {
	case s.relmes.queue <- u:
	default:
		s.relmes.pending.Delete(u)
	}
}

// runRelmes checks queued pages until ctx ends.
func (s *Server) runRelmes(ctx context.Context) {
	if s.relmes == nil {
		return
	}
	var wg sync.WaitGroup
	for range relmeWorkers {
		wg.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case u := <-s.relmes.queue:
					s.checkRelme(ctx, u)
					s.relmes.pending.Delete(u)
				}
			}
		})
	}
	wg.Wait()
}

// checkRelme reads a page's rel="me" links, and tells those online when
// that gives a profile's link its seal, or takes it away.
func (s *Server) checkRelme(ctx context.Context, u string) {
	fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	mes, err := s.relmes.f.Fetch(fctx, u)
	cancel()
	if ctx.Err() != nil {
		return
	}
	known, kerr := s.st.LinkMes(ctx, []string{u})
	if kerr != nil {
		s.log.Warn("verified links", "err", kerr)
		return
	}
	old := known[u]
	now := s.now().UnixMilli()
	l := store.LinkMe{URL: u, Mes: mes, CheckedAt: now, OKAt: now}
	if err != nil { // down: what it said stands for now
		s.log.Debug("verified links", "url", u, "err", err)
		l.Mes, l.OKAt = old.Mes, old.OKAt
	}
	if err := s.st.PutLinkMe(ctx, l); err != nil {
		s.log.Warn("verified links", "err", err)
		return
	}
	users := s.hub.Listeners()
	if len(users) == 0 {
		return
	}
	feeds, err := s.st.FeedsLinking(ctx, u)
	if err != nil {
		s.log.Warn("verified links", "err", err)
		return
	}
	for _, f := range feeds {
		addrs, err := s.addressesOf(ctx, f)
		if err != nil || s.verified(old, addrs) == s.verified(l, addrs) {
			continue
		}
		for _, uid := range users {
			s.feedStatus(ctx, uid, f)
		}
	}
}
