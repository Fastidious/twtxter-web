package pod

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/ingest"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Publishing: the pod keeps each person's feed as a plain file, under
// data/feeds/<their id>/, and edits it the way twtxter edits its own feed,
// keeping every line it doesn't change. The file is what the pod serves,
// so a held twt waits in the database instead, until its hold ends. After
// every change the pod takes the feed in as if it had fetched it, so the
// people here see the change at once.

// ErrEmpty: a twt with nothing in it.
var ErrEmpty = errors.New("nothing to post")

// ErrNotOwn: the twt isn't one of the person's own, or is archived.
var ErrNotOwn = errors.New("not one of your twts")

// Change is what a change to a feed did, for the publish hook.
type Change struct {
	Action string   // post | edit | delete | release | follow | unfollow | metadata | import | remove
	Hash   string   // the twt changed, if any
	Was    string   // edit: its hash before
	Files  []string // files that changed, besides the feed

	history bool // the feed's past, as an import brings: no news to anyone
	posted  int  // post: how many twts it publishes
}

// FeedDir is where a person's feed and its archives live.
func (p *Pod) FeedDir(userID int64) string {
	return filepath.Join(p.cfg.FeedsDir, strconv.FormatInt(userID, 10))
}

// FeedPath is a person's feed file.
func (p *Pod) FeedPath(userID int64) string { return filepath.Join(p.FeedDir(userID), "twtxt.txt") }

func (p *Pod) lock(userID int64) func() {
	m, _ := p.locks.LoadOrStore(userID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// owner is a person and their feed.
type owner struct {
	user store.User
	feed store.Feed
}

func (p *Pod) owner(ctx context.Context, userID int64) (owner, error) {
	u, err := p.st.UserByID(ctx, userID)
	if err != nil {
		return owner{}, err
	}
	f, err := p.st.LocalFeed(ctx, userID)
	return owner{u, f}, err
}

// load reads a person's feed file, starting one if there's none yet.
func (p *Pod) load(ctx context.Context, o owner) (*twtxt.FeedFile, bool, error) {
	b, err := os.ReadFile(p.FeedPath(o.user.ID))
	if err == nil {
		return twtxt.LoadFeedFile(b), false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	ff := twtxt.LoadFeedFile(nil)
	ff.SetField("nick", o.user.Nick)
	ff.SetField("url", o.feed.URL)
	if o.user.FollowsPublic {
		subs, err := p.st.Following(ctx, o.user.ID)
		if err != nil {
			return nil, false, err
		}
		for _, s := range subs {
			ff.AddFollow(followNick(s), s.Feed.URL)
		}
	}
	return ff, true, nil
}

func followNick(s store.Followed) string {
	switch {
	case s.Nick != "":
		return s.Nick
	case s.Feed.Nick != "":
		return s.Feed.Nick
	}
	return hostOf(s.Feed.URL)
}

// hashURL is the address a feed's twts are hashed with: its first # url.
func hashURL(ff *twtxt.FeedFile, fallback string) string {
	if urls := ff.Parse().Meta.URLs(); len(urls) > 0 && strings.TrimSpace(urls[0]) != "" {
		return strings.TrimSpace(urls[0])
	}
	return fallback
}

// save writes a file whole or not at all.
func save(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".twtxt-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// EnsureFeedFile starts a person's feed file if they have none, so their
// feed answers from the moment they join.
func (p *Pod) EnsureFeedFile(ctx context.Context, userID int64) error {
	unlock := p.lock(userID)
	defer unlock()
	o, err := p.owner(ctx, userID)
	if err != nil {
		return err
	}
	ff, fresh, err := p.load(ctx, o)
	if err != nil || !fresh {
		return err
	}
	return p.write(ctx, o, ff, Change{Action: "metadata"}, false)
}

// mutate changes a person's feed under its lock: fn edits the file, then
// the pod saves it, takes it in and runs the hook.
func (p *Pod) mutate(ctx context.Context, userID int64, fn func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error)) (Change, error) {
	unlock := p.lock(userID)
	defer unlock()
	return p.mutateLocked(ctx, userID, fn)
}

func (p *Pod) mutateLocked(ctx context.Context, userID int64, fn func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error)) (Change, error) {
	o, err := p.owner(ctx, userID)
	if err != nil {
		return Change{}, err
	}
	ff, _, err := p.load(ctx, o)
	if err != nil {
		return Change{}, err
	}
	ch, err := fn(o, ff, hashURL(ff, o.feed.URL))
	if errors.Is(err, errUnchanged) {
		return ch, nil
	}
	if err != nil {
		return ch, err
	}
	return ch, p.write(ctx, o, ff, ch, true)
}

// errUnchanged: a change that changed nothing, so there's nothing to write.
var errUnchanged = errors.New("unchanged")

// write saves a feed file, stamped with the client that wrote it unless
// its owner would rather not, takes it in and, if hook, runs the publish
// hook.
func (p *Pod) write(ctx context.Context, o owner, ff *twtxt.FeedFile, ch Change, hook bool) error {
	if ch.posted > 0 {
		// The twt goes out whether or not the old ones can be archived:
		// the next post tries again.
		if path, err := p.archive(ctx, o, ff, ch.posted); err != nil {
			p.log.Error("archiving old twts", "user", o.user.Nick, "err", err)
		} else if path != "" {
			ch.Files = append(ch.Files, path)
		}
	}
	setFollowing(ff, o.user.FollowsPublic)
	if o.user.StampClient {
		ff.SetField("client", ClientName+"/"+p.cfg.Version)
	} else {
		ff.RemoveFields("client", func(string) bool { return true })
	}
	b := ff.Bytes()
	if err := save(p.FeedPath(o.user.ID), b); err != nil {
		return err
	}
	if err := p.takeIn(ctx, o.feed, b, ch.history); err != nil {
		return err
	}
	if hook {
		p.hooks.run(o.user, p.FeedPath(o.user.ID), ch)
	}
	return nil
}

// setFollowing keeps "# following" at the number of "# follow" lines,
// right after the last of them, where twtxter keeps it, for clients that
// show the count. A feed that shares no follows, or has none, has no count.
func setFollowing(ff *twtxt.FeedFile, public bool) {
	ff.RemoveFields("following", func(string) bool { return true })
	if !public {
		return
	}
	last := -1
	for i, l := range ff.Lines {
		if _, ok := ff.TwtAt(i); ok {
			break
		}
		if fld, ok := twtxt.ParseMetadataLine(l); ok && fld.Key == "follow" {
			last = i
		}
	}
	if n := len(ff.Follows()); n > 0 && last >= 0 {
		ff.Lines = slices.Insert(ff.Lines, last+1, twtxt.FormatMetadataLine("following", strconv.Itoa(n)))
	}
}

// takeIn reads a feed the pod hosts as if it had fetched it. With
// history, what's new to the pod is the feed's past, as on a first fetch.
func (p *Pod) takeIn(ctx context.Context, f store.Feed, body []byte, history bool) error {
	meta, twts := ingest.Parse(f.URL, body)
	now := p.now()
	applied, err := p.st.ApplyFeed(ctx, f.ID, meta, twts, store.Fetched{At: now, Next: now, First: history})
	if err != nil {
		return err
	}
	updated, err := p.st.FeedByID(ctx, f.ID)
	if err != nil {
		return err
	}
	p.notify.FeedChanged(updated)
	if len(applied.Followed) > 0 {
		p.notify.FollowersChanged(ctx, applied.Followed)
	}
	if len(applied.Gone) > 0 {
		p.notify.TwtsGone(ctx, updated, applied.Gone)
	}
	if len(applied.New) > 0 {
		p.notify.NewTwts(ctx, updated, applied.New, history)
	}
	return nil
}

// nextTime is when a new twt is stamped: now, but always after the feed's
// latest twt and held twt, so no two share a second.
func nextTime(ff *twtxt.FeedFile, held []store.Twt, now time.Time) time.Time {
	at := now.UTC().Truncate(time.Second)
	last := time.Time{}
	for _, t := range ff.Parse().Twts {
		if t.Created.After(last) {
			last = t.Created
		}
	}
	for _, t := range held {
		if c := time.UnixMilli(t.Created); c.After(last) {
			last = c
		}
	}
	if !at.After(last) {
		at = last.Add(time.Second).UTC()
	}
	return at
}

// Post writes a twt to a person's feed. With hold above zero, or while a
// hold is on, it waits instead, and every new twt restarts the wait.
func (p *Pod) Post(ctx context.Context, userID int64, text string, hold time.Duration) (store.Twt, error) {
	text = twtxt.SanitizeText(text)
	if text == "" {
		return store.Twt{}, ErrEmpty
	}
	unlock := p.lock(userID)
	defer unlock()
	o, err := p.owner(ctx, userID)
	if err != nil {
		return store.Twt{}, err
	}
	held, err := p.st.HeldTwts(ctx, o.feed.ID)
	if err != nil {
		return store.Twt{}, err
	}
	if hold <= 0 && len(held) > 0 {
		// Holding was turned off: what waits goes out first.
		if _, err := p.releaseLocked(ctx, userID); err != nil {
			return store.Twt{}, err
		}
		held = nil
	}
	if hold > 0 {
		ff, _, err := p.load(ctx, o)
		if err != nil {
			return store.Twt{}, err
		}
		at := nextTime(ff, held, p.now())
		nt := ingest.Twt(hashURL(ff, o.feed.URL), twtxt.Twt{Created: at, TSRaw: twtxt.FormatTimestamp(at), Text: text})
		t, err := p.st.InsertHeld(ctx, o.feed.ID, nt, p.now())
		if err != nil {
			return t, err
		}
		return t, p.setHold(ctx, userID, p.now().Add(hold), len(held)+1)
	}
	var hash string
	if _, err := p.mutateLocked(ctx, userID, func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error) {
		tw := ff.AppendTwt(nextTime(ff, nil, p.now()), text)
		hash, _ = twtxt.Hash(hashURL, tw.Created, tw.Text)
		return Change{Action: "post", Hash: hash, posted: 1}, nil
	}); err != nil {
		return store.Twt{}, err
	}
	return p.ownTwt(ctx, o.feed.ID, hash)
}

func (p *Pod) ownTwt(ctx context.Context, feedID int64, hash string) (store.Twt, error) {
	t, err := p.st.TwtByHash(ctx, hash)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (t.FeedID != feedID || t.Archived || !t.Present)) {
		return t, ErrNotOwn
	}
	return t, err
}

// editSubject is what an edit keeps of a reply: the "(#hash)" it answers.
// The composer shows the rest, the mentions that address it included, so
// that what's saved is what was shown.
var editSubject = regexp.MustCompile(`^\(#[a-z0-9]+\)`)

// replyPrefix is what an edit from a page older than the whole edit keeps
// of a twt: the "(#hash)" it answers and the mentions that address it,
// which that page's composer left out.
var replyPrefix = regexp.MustCompile(`^(\(#[a-z0-9]+\)\s*)?(@<[^>]+>\s*)*`)

// Edit replaces the text of one of a person's twts, keeping what it
// answers. The hash changes: it covers the text. A whole body holds all
// of the twt but its subject; otherwise it's the text after the mentions,
// which are kept too.
func (p *Pod) Edit(ctx context.Context, userID int64, hash, body string, whole bool, hold time.Duration) (old, edited store.Twt, err error) {
	body = twtxt.SanitizeText(body)
	if body == "" {
		return old, edited, ErrEmpty
	}
	unlock := p.lock(userID)
	defer unlock()
	o, err := p.owner(ctx, userID)
	if err != nil {
		return old, edited, err
	}
	if old, err = p.ownTwt(ctx, o.feed.ID, hash); err != nil {
		return old, edited, err
	}
	// The body goes after the addressing as a new reply's does: a quote on
	// a line of its own, after ", re:" when a mention comes before it.
	text := body
	if whole {
		text = twtxt.JoinEdit(editSubject.FindString(old.Text), body)
	} else if addr := strings.TrimRight(replyPrefix.FindString(old.Text), " \t"); addr != "" {
		text = twtxt.JoinAddressing(addr+" ", body)
	}
	if old.Held {
		ff, _, err := p.load(ctx, o)
		if err != nil {
			return old, edited, err
		}
		at := time.UnixMilli(old.Created).UTC()
		nt := ingest.Twt(hashURL(ff, o.feed.URL), twtxt.Twt{Created: at, TSRaw: old.TsRaw, Text: text})
		if edited, err = p.st.ReplaceHeld(ctx, old.ID, nt); err != nil {
			return old, edited, err
		}
		held, err := p.st.HeldTwts(ctx, o.feed.ID)
		if err != nil {
			return old, edited, err
		}
		return old, edited, p.setHold(ctx, userID, p.now().Add(max(hold, time.Second)), len(held))
	}
	var newHash string
	if _, err := p.mutateLocked(ctx, userID, func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error) {
		i, _, ok := ff.FindTwt(hashURL, hash)
		if !ok {
			return Change{}, ErrNotOwn
		}
		tw, _ := ff.ReplaceTwt(i, text, true, p.now())
		newHash, _ = twtxt.Hash(hashURL, tw.Created, tw.Text)
		return Change{Action: "edit", Hash: newHash, Was: hash}, nil
	}); err != nil {
		return old, edited, err
	}
	edited, err = p.ownTwt(ctx, o.feed.ID, newHash)
	return old, edited, err
}

// Delete removes one of a person's twts.
func (p *Pod) Delete(ctx context.Context, userID int64, hash string) (store.Twt, error) {
	unlock := p.lock(userID)
	defer unlock()
	o, err := p.owner(ctx, userID)
	if err != nil {
		return store.Twt{}, err
	}
	t, err := p.ownTwt(ctx, o.feed.ID, hash)
	if err != nil {
		return t, err
	}
	if t.Held {
		if err := p.st.DeleteHeld(ctx, t.ID); err != nil {
			return t, err
		}
		held, err := p.st.HeldTwts(ctx, o.feed.ID)
		if err != nil {
			return t, err
		}
		if len(held) == 0 {
			return t, p.setHold(ctx, userID, time.Time{}, 0)
		}
		until, err := p.st.HoldUntil(ctx, userID)
		if err != nil {
			return t, err
		}
		return t, p.setHold(ctx, userID, until, len(held))
	}
	_, err = p.mutateLocked(ctx, userID, func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error) {
		i, _, ok := ff.FindTwt(hashURL, hash)
		if !ok {
			return Change{}, ErrNotOwn
		}
		ff.DeleteLine(i)
		return Change{Action: "delete", Hash: hash}, nil
	})
	return t, err
}

// Release publishes a person's held twts now, oldest first, with the times
// they were posted at. It returns how many went out.
func (p *Pod) Release(ctx context.Context, userID int64) (int, error) {
	unlock := p.lock(userID)
	defer unlock()
	return p.releaseLocked(ctx, userID)
}

func (p *Pod) releaseLocked(ctx context.Context, userID int64) (int, error) {
	f, err := p.st.LocalFeed(ctx, userID)
	if err != nil {
		return 0, err
	}
	held, err := p.st.HeldTwts(ctx, f.ID)
	if err != nil {
		return 0, err
	}
	if len(held) > 0 {
		if _, err := p.mutateLocked(ctx, userID, func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error) {
			for _, t := range held {
				ff.AppendTwt(time.UnixMilli(t.Created).UTC(), t.Text)
			}
			return Change{Action: "post", Hash: held[len(held)-1].Hash, posted: len(held)}, nil
		}); err != nil {
			return 0, err
		}
	}
	return len(held), p.setHold(ctx, userID, time.Time{}, 0)
}

// setHold records when a person's held twts go out and tells them.
func (p *Pod) setHold(ctx context.Context, userID int64, until time.Time, pending int) error {
	if err := p.st.SetHoldUntil(ctx, userID, until); err != nil {
		return err
	}
	p.notify.HoldChanged(ctx, userID, pending, until)
	select {
	case p.holdWake <- struct{}{}:
	default:
	}
	return nil
}

// ReleaseDue publishes the holds that have ended and returns how long
// until the next one ends (at most a minute).
func (p *Pod) ReleaseDue(ctx context.Context) time.Duration {
	holds, err := p.st.Holds(ctx)
	if err != nil && ctx.Err() == nil {
		p.log.Error("holds", "err", err)
	}
	wait := idle
	now := p.now()
	for userID, until := range holds {
		if !now.Before(until) {
			if _, err := p.Release(ctx, userID); err != nil && ctx.Err() == nil {
				p.log.Error("releasing a hold", "user", userID, "err", err)
			}
			continue
		}
		wait = min(wait, until.Sub(now))
	}
	return wait
}

// runHolds releases holds as they come due.
func (p *Pod) runHolds(ctx context.Context) {
	for {
		t := time.NewTimer(p.ReleaseDue(ctx))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-p.holdWake:
		case <-t.C:
		}
		t.Stop()
	}
}

// SetFollow adds or removes a "# follow" line, when the person shares whom
// they follow.
func (p *Pod) SetFollow(ctx context.Context, userID int64, nick, url string, on bool) error {
	_, err := p.mutate(ctx, userID, func(o owner, ff *twtxt.FeedFile, _ string) (Change, error) {
		if !o.user.FollowsPublic {
			return Change{Action: "follow"}, nil
		}
		if on {
			if !ff.AddFollow(nick, url) {
				ff.RenameFollow(url, nick)
			}
			return Change{Action: "follow"}, nil
		}
		ff.RemoveFollow(url)
		return Change{Action: "unfollow"}, nil
	})
	return err
}

// moveFollow rewrites the "# follow" line of someone who followed a feed
// merged into a copy of it: the line names the copy, or goes when they
// follow that already or it's their own.
func (p *Pod) moveFollow(ctx context.Context, m store.Merged, from, to store.Feed) error {
	_, err := p.mutate(ctx, m.UserID, func(o owner, ff *twtxt.FeedFile, _ string) (Change, error) {
		if !o.user.FollowsPublic {
			return Change{}, errUnchanged
		}
		removed := ff.RemoveFollow(from.URL)
		added := !m.Had && ff.AddFollow(followNick(store.Followed{Feed: to, Nick: m.Nick}), to.URL)
		if !removed && !added {
			return Change{}, errUnchanged
		}
		return Change{Action: "follow"}, nil
	})
	return err
}

// Remove deletes a person's account for good, with their feed and its
// folder, then runs the publish hook once more, its action "remove", to
// remove the feed's copies. The people here who followed them no longer
// do, in their feed files too. What's left is the uploads' files, which
// are the server's.
func (p *Pod) Remove(ctx context.Context, u store.User) (store.Deleted, error) {
	unlock := p.lock(u.ID)
	defer unlock()
	d, err := p.st.DeleteUser(ctx, u.ID)
	if err != nil {
		return d, err
	}
	// The account is gone already: what fails from here on is logged.
	if err := os.RemoveAll(p.FeedDir(u.ID)); err != nil {
		p.log.Warn("removing a deleted account's feed", "user", u.Nick, "err", err)
	}
	p.hooks.run(u, p.FeedPath(u.ID), Change{Action: "remove"})
	for _, id := range d.Followers {
		if err := p.SetFollow(ctx, id, "", d.FeedURL, false); err != nil {
			p.log.Warn("unfollowing a deleted account's feed", "user", id, "feed", d.FeedURL, "err", err)
		}
	}
	return d, nil
}

// SetFollowsPublic writes or removes every "# follow" line.
func (p *Pod) SetFollowsPublic(ctx context.Context, userID int64, public bool) error {
	if err := p.st.SetFollowsPublic(ctx, userID, public); err != nil {
		return err
	}
	_, err := p.mutate(ctx, userID, func(o owner, ff *twtxt.FeedFile, _ string) (Change, error) {
		subs, err := p.st.Following(ctx, userID)
		if err != nil {
			return Change{}, err
		}
		for _, s := range subs {
			if public {
				ff.AddFollow(followNick(s), s.Feed.URL)
			} else {
				ff.RemoveFollow(s.Feed.URL)
			}
		}
		if !public {
			ff.RemoveFields("follow", func(string) bool { return true })
			ff.RemoveFields("following", func(string) bool { return true })
		}
		return Change{Action: "metadata"}, nil
	})
	return err
}

// Profile is what a person says about their feed.
type Profile struct {
	Description string
	Links       []twtxt.Link
	StampClient *bool // nil leaves it as it is
}

// SetProfile writes a feed's description and links, and its "# client" line
// or none.
func (p *Pod) SetProfile(ctx context.Context, userID int64, pr Profile) error {
	if pr.StampClient != nil {
		if err := p.st.SetStampClient(ctx, userID, *pr.StampClient); err != nil {
			return err
		}
	}
	_, err := p.mutate(ctx, userID, func(o owner, ff *twtxt.FeedFile, _ string) (Change, error) {
		if d := twtxt.SanitizeText(pr.Description); d != "" {
			ff.SetField("description", d)
		} else {
			ff.RemoveFields("description", func(string) bool { return true })
		}
		links := make([]string, 0, len(pr.Links))
		for _, l := range pr.Links {
			links = append(links, strings.TrimSpace(twtxt.SanitizeText(l.Text)+" "+strings.TrimSpace(l.URL)))
		}
		if len(links) > 0 {
			ff.SetField("link", links...)
		} else {
			ff.RemoveFields("link", func(string) bool { return true })
		}
		return Change{Action: "metadata"}, nil
	})
	return err
}

// SetURLs makes a feed's "# url" lines its identity first, then its main
// address, then the rest, once each: when a custom domain is added or
// removed. A feed with twts keeps its identity, which their hashes cover;
// an empty feed's identity is its main address.
func (p *Pod) SetURLs(ctx context.Context, userID int64, extra []string) error {
	_, err := p.mutate(ctx, userID, p.setURLs(ctx, extra))
	return err
}

func (p *Pod) setURLs(ctx context.Context, extra []string) func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error) {
	return func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error) {
		has, err := p.st.HasTwts(ctx, o.feed.ID)
		if err != nil {
			return Change{}, err
		}
		urls := []string{hashURL}
		if !has {
			urls[0] = o.feed.URL
		}
		for _, u := range append([]string{o.feed.URL}, extra...) {
			if !slices.ContainsFunc(urls, func(x string) bool { return twtxt.SameFeedURL(x, u) }) {
				urls = append(urls, u)
			}
		}
		if slices.Equal(ff.Parse().Meta.URLs(), urls) {
			return Change{}, errUnchanged
		}
		ff.SetField("url", urls...)
		return Change{Action: "metadata"}, nil
	}
}

// SetMain makes url a person's main address: the one the pod knows their
// feed by, and its identity. Twts are hashed with the identity, so it can
// change only while the feed has none, or to the identity it already has
// (an imported feed's address). extra are its other addresses, as for
// SetURLs.
func (p *Pod) SetMain(ctx context.Context, userID int64, url string, extra []string) error {
	return p.setMain(ctx, userID, url, extra, true)
}

// ResetMain makes url the main address again when the main one goes away.
// A feed with twts keeps its identity, as an imported feed does.
func (p *Pod) ResetMain(ctx context.Context, userID int64, url string, extra []string) error {
	return p.setMain(ctx, userID, url, extra, false)
}

func (p *Pod) setMain(ctx context.Context, userID int64, url string, extra []string, check bool) error {
	unlock := p.lock(userID)
	defer unlock()
	o, err := p.owner(ctx, userID)
	if err != nil {
		return err
	}
	ff, _, err := p.load(ctx, o)
	if err != nil {
		return err
	}
	if check && !twtxt.SameFeedURL(hashURL(ff, o.feed.URL), url) {
		has, err := p.st.HasTwts(ctx, o.feed.ID)
		if err != nil {
			return err
		}
		if has {
			return ErrNotEmpty
		}
	}
	if err := p.st.SetFeedURL(ctx, o.feed.ID, url, twtxt.NormalizeFeedURL(url)); err != nil {
		return err
	}
	set := p.setURLs(ctx, extra)
	was, now := urlDir(o.feed.URL), urlDir(url)
	_, err = p.mutateLocked(ctx, userID, func(o owner, ff *twtxt.FeedFile, hashURL string) (Change, error) {
		ch, err := set(o, ff, hashURL)
		if err != nil && !errors.Is(err, errUnchanged) {
			return ch, err
		}
		// The avatar beside the feed moves to the main address too.
		rest, ok := strings.CutPrefix(ff.Parse().Meta.Get("avatar"), was)
		if ok && was != now && !strings.Contains(rest, "/") {
			ff.SetField("avatar", now+rest)
			return Change{Action: "metadata"}, nil
		}
		return ch, err
	})
	return err
}

// urlDir is a URL up to its last slash.
func urlDir(u string) string { return u[:strings.LastIndex(u, "/")+1] }

// AvatarFiles are the names an avatar is kept under beside the feed.
var AvatarFiles = []string{"avatar.jpg", "avatar.png"}

// SetAvatar keeps an avatar beside a person's feed, as avatar.<ext>, and
// points the feed's "# avatar" at it; with no data it removes both. The
// address carries a short hash of the image and the time, so readers that
// keep avatars see each upload as new, even of the same image: they may
// have kept something else under the old address.
func (p *Pod) SetAvatar(ctx context.Context, userID int64, data []byte, ext string) error {
	_, err := p.mutate(ctx, userID, func(o owner, ff *twtxt.FeedFile, _ string) (Change, error) {
		dir := p.FeedDir(userID)
		name := ""
		if data != nil {
			name = "avatar." + ext
			if !slices.Contains(AvatarFiles, name) {
				return Change{}, fmt.Errorf("pod: an avatar can't be a .%s", ext)
			}
			if err := save(filepath.Join(dir, name), data); err != nil {
				return Change{}, err
			}
		}
		var files []string
		for _, f := range AvatarFiles {
			if f == name {
				files = append(files, f)
				continue
			}
			if err := os.Remove(filepath.Join(dir, f)); err == nil {
				files = append(files, f)
			} else if !errors.Is(err, os.ErrNotExist) {
				return Change{}, err
			}
		}
		if name == "" {
			if ff.RemoveFields("avatar", func(string) bool { return true }) == 0 && len(files) == 0 {
				return Change{}, errUnchanged
			}
			return Change{Action: "metadata", Files: files}, nil
		}
		sum := sha256.Sum256(append([]byte(p.now().UTC().Format(time.RFC3339Nano)), data...))
		u := strings.TrimSuffix(o.feed.URL, path.Base(o.feed.URL)) + name + "?v=" + hex.EncodeToString(sum[:4])
		ff.SetField("avatar", u)
		return Change{Action: "metadata", Files: files}, nil
	})
	return err
}
