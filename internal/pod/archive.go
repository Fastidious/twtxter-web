package pod

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"git.mills.io/fastidious/twtxter/twtxt"
)

// Archiving the feeds of the people here (the Archive Feeds extension): a
// post that takes a feed past the limit moves its oldest twts into a file
// beside it, which the feed's "# prev" then points at. twtxter waits until
// that file is online before it trims the feed; the pod serves both files
// itself, so it does all of it at once.

// Archiving is when the pod archives a feed's oldest twts.
type Archiving struct {
	On   bool
	Past int // a feed with more twts than this is archived
	Keep int // the newest twts, which stay in it
}

// DefaultArchiving is twtxter's own default.
var DefaultArchiving = Archiving{On: true, Past: 1000, Keep: 100}

// Archiving is when the pod archives.
func (p *Pod) Archiving() Archiving {
	if a := p.archiving.Load(); a != nil {
		return *a
	}
	return DefaultArchiving
}

// SetArchiving changes when the pod archives, from the next post on.
func (p *Pod) SetArchiving(a Archiving) { p.archiving.Store(&a) }

// archive moves the oldest twts of a feed past the limit into a new file
// beside it, and returns the file's path, or "" when there's nothing to
// move. The twts just posted, posted of them, always stay. It changes ff,
// which the caller saves.
//
// The order keeps every twt safe, wherever it stops: the file is written
// first, then the store hears that its twts are archived, and only then do
// they leave the feed. A twt missing from a feed is otherwise taken for
// deleted, and its text erased; one marked too early is current again as
// soon as the feed that still has it is taken in.
func (p *Pod) archive(ctx context.Context, o owner, ff *twtxt.FeedFile, posted int) (string, error) {
	a := p.Archiving()
	if !a.On {
		return "", nil
	}
	url := hashURL(ff, o.feed.URL)
	arc := ff.PlanArchive(a.Past, max(a.Keep, posted), url)
	if arc == nil {
		return "", nil
	}
	dir := p.FeedDir(o.user.ID)
	date := p.now().UTC().Format("2006-01-02")
	var name, path string
	for n := 1; ; n++ {
		name = twtxt.ArchiveName(date, n)
		path = filepath.Join(dir, name)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return "", err
		}
	}
	if err := save(path, arc.Bytes()); err != nil {
		return "", err
	}
	var hashes []string
	for _, t := range arc.Parse().Twts {
		h, _ := twtxt.Hash(url, t.Created, t.Text)
		hashes = append(hashes, h)
	}
	if err := p.st.MarkArchived(ctx, o.feed.ID, hashes); err != nil {
		_ = os.Remove(path) // nothing points at it
		return "", err
	}
	ff.TrimArchived(arc, url, name)
	return path, nil
}
