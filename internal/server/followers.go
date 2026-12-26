package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/api"
	"git.mills.io/fastidious/twtxter-web/internal/events"
	"git.mills.io/fastidious/twtxter-web/internal/pod"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Who follows the people here. twtxt clients say it when they fetch a
// feed, in the User-Agent: the one follower, or a link to the list of them
// (https://twtxt.dev/exts/multiuser-user-agent.html). Anyone can send
// such a header, so the pod looks at each follower's feed, in the
// background and within limits, before it lists them.

const (
	followerWorkers = 2
	followerQueue   = 256
	// lookEvery is how long the same follower, or the same server's list,
	// isn't looked at again.
	lookEvery = time.Hour
	// readEvery is that for reading what a known follower wrote, whomever
	// of the people here they follow. It's shorter than lookEvery, which
	// already holds back each one's requests, so as not to skip a turn.
	readEvery = lookEvery / 2
	// rejectFor is how long an address with no feed isn't looked at again.
	rejectFor = 24 * time.Hour
	// recheckEvery is how often the pod looks again at each follower.
	recheckEvery = 24 * time.Hour
	// silentAfter is how long after requests last named one of them it
	// looks sooner: their client may have stopped because they unfollowed.
	silentAfter = 3 * time.Hour
	// recheckBatch is how many of them, at most, an hour.
	recheckBatch = 64

	maxWhoFollows     = 256 << 10
	maxWhoFollowsFeed = 1000
	maxHeld           = 20000
)

// followJob is a list of followers to ask for, or a follower to look at.
type followJob struct {
	who      string // the list's URL; "" for a follower
	follower store.FollowerToCheck
	claimed  bool // a request named them just now
	known    bool // the pod has them: it's only for what they wrote since
}

type followers struct {
	client *http.Client
	queue  chan followJob
	limits *limiter

	mu   sync.Mutex
	held map[string]time.Time // what not to look at again, until when
}

func (f *followers) init(tr http.RoundTripper) {
	f.client = &http.Client{Transport: tr, Timeout: 10 * time.Second, CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		return nil
	}}
	f.queue = make(chan followJob, followerQueue)
	// A pod elsewhere asks for each feed here it follows, all at once.
	f.limits = newLimiterEvery(5*time.Second, 120)
	f.held = map[string]time.Time{}
}

// hold is true when a key isn't held, and holds it from then on.
func (f *followers) hold(key string, now time.Time, d time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if until, ok := f.held[key]; ok && now.Before(until) {
		return false
	}
	if len(f.held) >= maxHeld {
		clear(f.held)
	}
	f.held[key] = now.Add(d)
	return true
}

func (f *followers) isHeld(key string, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return now.Before(f.held[key])
}

func (f *followers) release(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.held, key)
}

// tidy forgets what's held no more.
func (f *followers) tidy(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, until := range f.held {
		if !now.Before(until) {
			delete(f.held, k)
		}
	}
}

// reader is who a User-Agent says reads a feed: one person, by their
// feed's address and nick, or the people on a list.
type reader struct{ url, nick, list string }

var (
	uaOne  = regexp.MustCompile(`^\S.*\s\(\+(\S+?);\s*@(\S+?)\)`)
	uaList = regexp.MustCompile(`^\S.*\s\(~(\S+?)(?:;\s*contact=\S+?)?\)`)
)

// readerOf finds the reader in a User-Agent of either form in
// https://twtxt.dev/exts/multiuser-user-agent.html. The client names
// itself first, and not always as "name/version" alone, which is all
// twtxt.ParseUserAgent takes: yarnd adds when and with which Go it was
// built, and twtxterd its commit in parentheses.
func readerOf(ua string) reader {
	if m := uaOne.FindStringSubmatch(ua); m != nil {
		return reader{url: m[1], nick: m[2]}
	}
	if m := uaList.FindStringSubmatch(ua); m != nil {
		return reader{list: m[1]}
	}
	return reader{}
}

// sawReader takes note of who a request for a person's feed says follows
// it. It only queues the look at them: serving the feed never waits. A
// request the queue has no room for is no loss, as clients come back.
func (s *Server) sawReader(r *http.Request, userID int64) {
	ua := r.UserAgent()
	if r.Method != http.MethodGet || len(ua) > 2048 {
		return
	}
	who := readerOf(ua)
	if who == (reader{}) {
		return
	}
	job := followJob{claimed: true, follower: store.FollowerToCheck{UserID: userID}}
	var key string
	if who.list != "" {
		u, err := url.Parse(who.list)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.EqualFold(u.Host, s.cfg.Public.Host) {
			return
		}
		job.who = who.list
		key = fmt.Sprintf("who %d %s%s", userID, strings.ToLower(u.Host), u.Path) // the query has a token, new each time
	} else {
		norm, ok := followerNorm(who.url)
		if !ok {
			return
		}
		job.follower.Norm, job.follower.URL, job.follower.Nick = norm, who.url, who.nick
		key = fmt.Sprintf("one %d %s", userID, job.follower.Norm)
	}
	now := s.now()
	if !s.followers.hold(key, now, lookEvery) {
		return
	}
	if ok, _ := s.followers.limits.allow(state(r).ip, now); !ok || !s.queueFollow(job) {
		s.followers.release(key)
	}
}

// followerNorm is the normalized address of a follower's feed, if it's one
// the pod can fetch.
func followerNorm(u string) (string, bool) {
	if len(u) > 2048 || !fetch.Supported(u) {
		return "", false
	}
	norm := twtxt.NormalizeFeedURL(u)
	return norm, norm != ""
}

func (s *Server) queueFollow(j followJob) bool {
	select {
	case s.followers.queue <- j:
		return true
	default:
		return false
	}
}

// runFollowers looks at queued followers until ctx ends, and once an hour
// at those due another look.
func (s *Server) runFollowers(ctx context.Context) {
	var wg sync.WaitGroup
	for range followerWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case j := <-s.followers.queue:
					s.doFollow(ctx, j)
				}
			}
		}()
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for ctx.Err() == nil {
		s.sweepFollowers(ctx)
		s.recheckFollowers(ctx)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
	wg.Wait()
}

// sweepFollowers ends the followers whose time is up.
func (s *Server) sweepFollowers(ctx context.Context) {
	s.followers.tidy(s.now())
	changed, err := s.st.SweepFollowers(ctx, s.now())
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("followers", "err", err)
		}
		return
	}
	s.FollowersChanged(ctx, changed)
}

// recheckFollowers queues a look at the followers last looked at long ago,
// and at those whose clients went silent.
func (s *Server) recheckFollowers(ctx context.Context) {
	due, err := s.st.FollowersToCheck(ctx, s.now(), recheckEvery, silentAfter, recheckBatch)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("followers", "err", err)
		}
		return
	}
	for _, c := range due {
		if !s.queueFollow(followJob{follower: c}) {
			return
		}
	}
}

func (s *Server) doFollow(ctx context.Context, j followJob) {
	var err error
	if j.who != "" {
		err = s.askWhoFollows(ctx, j)
	} else {
		err = s.lookAtFollower(ctx, j)
	}
	if err != nil && ctx.Err() == nil {
		s.log.Debug("followers", "list", j.who, "follower", j.follower.URL, "err", err)
	}
}

// askWhoFollows gets the list of followers another pod's User-Agent links
// to, and queues a look at each. The link is used at once: yarnd's works
// one time only, and for half an hour.
func (s *Server) askWhoFollows(ctx context.Context, j followJob) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.who, nil)
	if err != nil {
		return err
	}
	// yarnd answers with a page unless this is the whole header.
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", pod.ClientName+"/"+s.version)
	res, err := s.followers.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("whoFollows: %s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxWhoFollows+1))
	if err != nil {
		return err
	}
	if len(b) > maxWhoFollows {
		return errors.New("whoFollows: the list is too long")
	}
	var who map[string]string
	if err := json.Unmarshal(b, &who); err != nil {
		return fmt.Errorf("whoFollows: %w", err)
	}
	n := 0
	for nick, u := range who {
		if n++; n > maxWhoFollowsFeed {
			break
		}
		norm, ok := followerNorm(u)
		if !ok {
			continue
		}
		job, ok, err := s.sawFollower(ctx, store.FollowerToCheck{UserID: j.follower.UserID, Norm: norm, URL: u, Nick: nick})
		if err != nil {
			return err
		}
		if ok {
			s.queueFollow(job) // no room: at the next list, or the daily look
		}
	}
	return nil
}

// sawFollower notes a follower a request named, and returns what to do
// about them, if anything. One the pod doesn't know gets a look. So does
// one who's back after they left: their feed may name the person once
// more. One it knows is read, since they may have written to someone here.
func (s *Server) sawFollower(ctx context.Context, c store.FollowerToCheck) (job followJob, ok bool, err error) {
	f, err := s.st.FeedByNorm(ctx, c.Norm)
	switch {
	case err == nil && f.LocalUserID != 0:
		return job, false, nil // their feed here says whom they follow
	case err == nil:
		c.Norm = f.Norm
	case !errors.Is(err, store.ErrNotFound):
		return job, false, err
	}
	known, back, err := s.st.SawFollower(ctx, c.UserID, c.Norm, s.now())
	if err != nil {
		return job, false, err
	}
	if back {
		s.FollowersChanged(ctx, []int64{c.UserID})
	}
	switch {
	case s.followers.isHeld("no "+c.Norm, s.now()) || s.followers.isHeld(elsewhere(c), s.now()):
		return job, false, nil
	case known && !back:
		return followJob{follower: c, known: true}, s.followers.hold("read "+c.Norm, s.now(), readEvery), nil
	}
	return followJob{follower: c, claimed: !back}, true, nil
}

func (s *Server) lookAtFollower(ctx context.Context, j followJob) error {
	if j.claimed {
		var ok bool
		var err error
		if j, ok, err = s.sawFollower(ctx, j.follower); err != nil || !ok {
			return err
		}
	}
	c := j.follower
	var got pod.Looked
	var err error
	if j.known {
		got, err = s.sync.ReadFollower(ctx, c)
	} else {
		got, err = s.sync.LookAtFollower(ctx, c, j.claimed)
	}
	if err != nil {
		return err
	}
	if got.NotFeed {
		s.followers.hold("no "+c.Norm, s.now(), rejectFor)
	}
	if got.Elsewhere {
		s.followers.hold(elsewhere(c), s.now(), rejectFor)
	}
	if got.Changed {
		s.FollowersChanged(ctx, []int64{c.UserID})
	}
	return nil
}

// elsewhere is the key that holds an address which redirects to a feed
// the pod has. It's per person followed: the others may not have this
// follower yet.
func elsewhere(c store.FollowerToCheck) string {
	return fmt.Sprintf("elsewhere %d %s", c.UserID, c.Norm)
}

// FollowersChanged implements pod.Notifier: a list that's open shows it.
func (s *Server) FollowersChanged(_ context.Context, userIDs []int64) {
	for _, id := range userIDs {
		s.hub.Publish(id, events.Event{Name: api.EventFollowers, Data: struct{}{}})
	}
}

func (s *Server) listFollowers(w http.ResponseWriter, r *http.Request) {
	v, err := s.who(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	fs, err := s.st.Followers(ctx, v.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var ids []int64
	for _, f := range fs {
		if f.FeedID != 0 {
			ids = append(ids, f.FeedID)
		}
	}
	feeds, err := s.st.FeedsByID(ctx, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := api.Followers{Items: make([]api.Follower, 0, len(fs))}
	for _, f := range fs {
		it := api.Follower{Feed: s.view.Unknown(f.Nick, f.URL), Confirmed: f.Confirmed, Since: f.Since, New: f.New}
		if feed, ok := feeds[f.FeedID]; ok {
			if it.Feed, err = s.view.Ref(ctx, v, feed); err != nil {
				s.fail(w, r, err)
				return
			}
		}
		out.Items = append(out.Items, it)
	}
	if out.Private, err = s.st.PrivateFollowers(ctx, v.UserID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.json(w, http.StatusOK, out)
}

func (s *Server) followersSeen(w http.ResponseWriter, r *http.Request) {
	if err := s.st.FollowersSeen(r.Context(), viewer(r).ID, s.now()); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
