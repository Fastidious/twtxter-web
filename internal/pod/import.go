package pod

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"git.mills.io/fastidious/twtxter/fetch"
	"git.mills.io/fastidious/twtxter/twtxt"

	"git.mills.io/fastidious/twtxter-web/internal/ingest"
	"git.mills.io/fastidious/twtxter-web/internal/store"
)

// Import: someone brings the feed they had elsewhere. The feed keeps its
// first "# url", which every twt's hash covers, so its twts and archives
// keep their hashes and the conversations around them hold together; the
// pod's address is added after it. Its "# follow"s become follows here.

// ErrNotEmpty: an import goes only into a feed with nothing in it.
var ErrNotEmpty = errors.New("your feed here already has twts")

// ImportProgress reports how an import is going.
type ImportProgress struct {
	Stage    string // fetching | archives | writing | following | done | failed
	Twts     int
	Archives int
	Follows  int
	Err      string
}

// maxArchives is the longest archive chain an import follows.
const maxArchives = 50

// archiveName is an archive the pod can serve beside the feed.
var archiveName = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*\.txt$`)

// fetched is one file of the feed being imported.
type fetched struct {
	name string // archive file name; "" for the feed
	ff   *twtxt.FeedFile
}

// CanImport says whether a person's feed is empty enough to import into.
func (p *Pod) CanImport(ctx context.Context, userID int64) error {
	f, err := p.st.LocalFeed(ctx, userID)
	if err != nil {
		return err
	}
	has, err := p.st.HasTwts(ctx, f.ID)
	if err == nil && has {
		return ErrNotEmpty
	}
	return err
}

func (p *Pod) fetchFile(ctx context.Context, u string) (*twtxt.FeedFile, error) {
	res := p.fetcher.Fetch(ctx, fetch.Request{URL: u, UserAgent: ClientName + "/" + p.cfg.Version})
	switch {
	case res.Err != nil:
		return nil, res.Err
	case res.Status == http.StatusNotFound || res.Status == http.StatusGone || res.Status == 51 || res.Status == 52:
		return nil, fmt.Errorf("nothing is at %s", u)
	case res.Status >= 300 && res.Status != 20:
		return nil, fmt.Errorf("%s answered %d", u, res.Status)
	case len(strings.TrimSpace(string(res.Body))) == 0:
		return nil, fmt.Errorf("%s is empty", u)
	}
	return twtxt.LoadFeedFile(res.Body), nil
}

// Import brings the feed at src into a person's empty feed, reporting how
// it goes to progress.
func (p *Pod) Import(ctx context.Context, userID int64, src string, progress func(ImportProgress)) (ImportProgress, error) {
	var pr ImportProgress
	report := func(stage string) {
		pr.Stage = stage
		progress(pr)
	}
	fail := func(err error) (ImportProgress, error) {
		pr.Err = err.Error()
		report("failed")
		return pr, err
	}
	unlock := p.lock(userID)
	defer unlock()
	if err := p.CanImport(ctx, userID); err != nil {
		return fail(err)
	}
	o, err := p.owner(ctx, userID)
	if err != nil {
		return fail(err)
	}

	report("fetching")
	main, err := p.fetchFile(ctx, src)
	if err != nil {
		return fail(err)
	}
	parsed := main.Parse()
	identity := src
	if urls := parsed.Meta.URLs(); len(urls) > 0 && strings.TrimSpace(urls[0]) != "" {
		identity = strings.TrimSpace(urls[0])
	}
	pr.Twts = len(parsed.Twts)

	// The archives, as far along the chain as the pod can serve them: in
	// the feed's folder, under names it can serve.
	report("archives")
	files := []fetched{{ff: main}}
	seen := map[string]bool{"twtxt.txt": true}
	base := src
	prev, ok := parsed.Meta.Prev()
	for ok && len(files) <= maxArchives {
		name := prev.File
		if !archiveName.MatchString(name) || seen[name] {
			break
		}
		seen[name] = true
		u := twtxt.PrevURL(base, prev)
		ff, err := p.fetchFile(ctx, u)
		if err != nil {
			pr.Err = "Stopped at an archive: " + err.Error()
			break
		}
		files = append(files, fetched{name: name, ff: ff})
		pr.Archives++
		pr.Twts += len(ff.Parse().Twts)
		progress(pr)
		base = u
		prev, ok = ff.Parse().Meta.Prev()
	}
	// The chain ends where the import stopped following it.
	if last := files[len(files)-1].ff; ok {
		last.RemoveFields("prev", func(string) bool { return true })
	}

	// The pod knows the feed by its old addresses from now on: a copy it
	// was fetching from there becomes this feed, read marks and all.
	for _, u := range []string{identity, src} {
		if u == o.feed.URL {
			continue
		}
		if err := p.st.AddAlias(ctx, o.feed.ID, u, twtxt.NormalizeFeedURL(u)); errors.Is(err, store.ErrAliasTaken) {
			return fail(fmt.Errorf("someone on this pod already has the feed at %s", u))
		} else if err != nil {
			return fail(err)
		}
	}

	report("following")
	var follows []twtxt.Follow
	for _, fl := range parsed.Meta.Follows() {
		f, err := p.st.EnsureFeed(ctx, fl.URL, twtxt.NormalizeFeedURL(fl.URL), p.now())
		if err != nil || f.LocalUserID == userID {
			continue
		}
		if err := p.st.Subscribe(ctx, userID, f.ID, fl.Nick, p.now()); err != nil {
			return fail(err)
		}
		if f.LocalUserID == 0 && f.Status == "new" {
			_ = p.FetchSoon(ctx, f.ID)
		}
		follows = append(follows, fl)
		pr.Follows++
	}

	report("writing")
	main.SetField("nick", o.user.Nick)
	urls := []string{identity, o.feed.URL}
	for _, u := range parsed.Meta.URLs() {
		if u = strings.TrimSpace(u); u != "" && !slices.ContainsFunc(urls, func(x string) bool { return twtxt.SameFeedURL(x, u) }) {
			urls = append(urls, u)
		}
	}
	main.SetField("url", urls...)
	main.RemoveFields("follow", func(string) bool { return true })
	main.RemoveFields("following", func(string) bool { return true })
	if o.user.FollowsPublic {
		for _, fl := range follows {
			main.AddFollow(fl.Nick, fl.URL)
		}
	}
	var changed []string
	for _, f := range files[1:] {
		path := filepath.Join(p.FeedDir(userID), f.name)
		if err := save(path, f.ff.Bytes()); err != nil {
			return fail(err)
		}
		changed = append(changed, path)
		var twts []store.NewTwt
		for _, t := range f.ff.Parse().Twts {
			twts = append(twts, ingest.Twt(identity, t))
		}
		if _, err := p.st.ApplyArchive(ctx, o.feed.ID, twts, p.now()); err != nil {
			return fail(err)
		}
	}
	if err := p.write(ctx, o, main, Change{Action: "import", Files: changed, history: true}, true); err != nil {
		return fail(err)
	}
	report("done")
	return pr, nil
}
