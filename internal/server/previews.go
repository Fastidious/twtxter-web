package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/preview"
	"git.mills.io/fastidious/twtxter-web/internal/store"
	"git.mills.io/fastidious/twtxter-web/internal/video"
)

// Link previews: the pod fetches each page a twt links once, in the
// background, a couple at a time, and the twt shows its card from then
// on. Readers never fetch the page themselves; its image goes through the
// image proxy. A video's card comes from its site's oEmbed endpoint
// instead, and gives the video its title.

type previews struct {
	f       *preview.Fetcher
	queue   chan string
	pending sync.Map // URLs queued or being fetched
	// oEmbed is where a video's card comes from (video.YouTubeOEmbed).
	oEmbed string
}

// previewWorkers is how many pages the pod fetches at once for previews.
const previewWorkers = 2

// wantPreview queues a link for its preview, unless it's queued already
// or the queue is full (it's asked for again next time the twt is read).
func (s *Server) wantPreview(u string) {
	if s.previews == nil {
		return
	}
	if _, dup := s.previews.pending.LoadOrStore(u, true); dup {
		return
	}
	select {
	case s.previews.queue <- u:
	default:
		s.previews.pending.Delete(u)
	}
}

// runPreviews fetches queued previews until ctx ends.
func (s *Server) runPreviews(ctx context.Context) {
	if s.previews == nil {
		return
	}
	var wg sync.WaitGroup
	for range previewWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case u := <-s.previews.queue:
					s.fetchPreview(ctx, u)
					s.previews.pending.Delete(u)
				}
			}
		}()
	}
	wg.Wait()
}

func (s *Server) fetchPreview(ctx context.Context, u string) {
	fctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	var c preview.Card
	var err error
	if v, ok := video.Parse(u); ok {
		c, err = s.previews.f.OEmbed(fctx, v.OEmbed(s.previews.oEmbed))
	} else {
		c, err = s.previews.f.Fetch(fctx, u)
	}
	cancel()
	if ctx.Err() != nil {
		return
	}
	p := store.Preview{URL: u, Status: "none", FetchedAt: s.now().UnixMilli()}
	if err == nil && c.Title != "" {
		p.Status, p.Site, p.Title, p.Description, p.Image = "ok", c.Site, c.Title, c.Description, c.Image
	} else if err != nil && !errors.Is(err, preview.ErrNotPage) {
		s.log.Debug("preview", "url", u, "err", err)
	}
	if err := s.st.PutPreview(ctx, p); err != nil {
		s.log.Warn("preview", "err", err)
		return
	}
	if p.Status == "ok" {
		s.previewArrived(ctx, u)
	}
}

// previewArrived shows a new card to those reading now: the twts linking
// the page change for them.
func (s *Server) previewArrived(ctx context.Context, u string) {
	users := s.hub.Listeners()
	if len(users) == 0 {
		return
	}
	twts, err := s.st.TwtsLinking(ctx, u, 20)
	if err != nil || len(twts) == 0 {
		return
	}
	for _, uid := range users {
		set, err := s.settingsOf(ctx, uid)
		if err != nil {
			continue
		}
		v, err := s.view.Viewer(ctx, uid, set.HideBots)
		if err != nil {
			continue
		}
		shown, err := s.view.Twts(ctx, v, twts)
		if err != nil {
			continue
		}
		for i := range shown {
			s.hub.Publish(uid, events.Event{Name: api.EventTwtUpdated, Data: api.TwtChanged{Hash: shown[i].Hash, Root: shown[i].Root, Twt: &shown[i]}})
		}
	}
}
