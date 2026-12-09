package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
)

// Visits: "N new since you left" counts from the end of the visit before
// this one, as twtxter counts from the end of its last session.

// VisitStart begins a visit, when the person's first tab opens: if their
// last visit ended more than gap ago, the divider counts from its end;
// a shorter gap (a reload, a dropped connection) continues it.
func (s *Store) VisitStart(ctx context.Context, userID int64, now time.Time, gap time.Duration) error {
	_, err := s.w.ExecContext(ctx, `UPDATE users SET visit_since = CASE
		WHEN session_end > 0 AND ?1 - session_end > ?2 THEN session_end ELSE visit_since END WHERE id = ?3`,
		ms(now), gap.Milliseconds(), userID)
	return err
}

// VisitEnd ends a visit, when the person's last tab closes.
func (s *Store) VisitEnd(ctx context.Context, userID int64, now time.Time) error {
	_, err := s.w.ExecContext(ctx, "UPDATE users SET session_end = ? WHERE id = ?", ms(now), userID)
	return err
}

// SessionEnd is when the person's last visit ended, in Unix
// milliseconds; 0 while it hasn't.
func (s *Store) SessionEnd(ctx context.Context, userID int64) (int64, error) {
	var v int64
	err := s.r.QueryRowContext(ctx, "SELECT session_end FROM users WHERE id = ?", userID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return v, err
}

// VisitSince is when the visit before this one ended, in Unix
// milliseconds; 0 before the person's second visit.
func (s *Store) VisitSince(ctx context.Context, userID int64) (int64, error) {
	var v int64
	err := s.r.QueryRowContext(ctx, "SELECT visit_since FROM users WHERE id = ?", userID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return v, err
}

// NewSince is twtxter's core.NewSince for a list: the unread twts in it
// by others first seen after since (Unix milliseconds), in the list's
// order, newest first. The last of them is the last one above the
// divider.
func (s *Store) NewSince(ctx context.Context, l List, since int64) ([]Twt, error) {
	where, args := l.where()
	args = append(args, sql.Named("since", since))
	return s.twts(ctx, `SELECT `+twtCols+` FROM unread x JOIN twts t ON t.id = x.twt_id JOIN feeds f ON f.id = t.feed_id
		WHERE x.user_id = :u AND `+where+` AND f.local_user_id IS NOT :u AND t.first_seen > :since
		ORDER BY t.created DESC, t.id DESC`, args...)
}

// Filters.

// Filter hides or dims the twts of others that match it.
type Filter struct {
	ID        int64
	Kind      string // keyword | regex
	Value     string
	Action    string // hide | dim
	CreatedAt int64
}

// ErrFilterExists: the person already has that filter.
var ErrFilterExists = errors.New("store: that filter exists")

// Filters lists a person's filters, oldest first.
func (s *Store) Filters(ctx context.Context, userID int64) ([]Filter, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT id, kind, value, action, created_at FROM filters WHERE user_id = ? ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Filter{}
	for rows.Next() {
		var f Filter
		if err := rows.Scan(&f.ID, &f.Kind, &f.Value, &f.Action, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// AddFilter adds a filter and returns it with its id.
func (s *Store) AddFilter(ctx context.Context, userID int64, f Filter, now time.Time) (Filter, error) {
	f.CreatedAt = ms(now)
	err := s.w.QueryRowContext(ctx, "INSERT INTO filters (user_id, kind, value, action, created_at) VALUES (?, ?, ?, ?, ?) RETURNING id",
		userID, f.Kind, f.Value, f.Action, f.CreatedAt).Scan(&f.ID)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return f, ErrFilterExists
	}
	return f, err
}

// DeleteFilter removes one of a person's filters.
func (s *Store) DeleteFilter(ctx context.Context, userID, id int64) error {
	return s.exec1(ctx, "DELETE FROM filters WHERE id = ? AND user_id = ?", id, userID)
}

// UnreadTexts returns the text of each twt by others a person hasn't read,
// by hash, for applying a new hide filter to them.
func (s *Store) UnreadTexts(ctx context.Context, userID int64) (map[string]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT t.hash, t.text FROM unread x JOIN twts t ON t.id = x.twt_id JOIN feeds f ON f.id = t.feed_id
		WHERE x.user_id = ? AND f.local_user_id IS NOT x.user_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var h, t string
		if err := rows.Scan(&h, &t); err != nil {
			return nil, err
		}
		out[h] = t
	}
	return out, rows.Err()
}

// Mutes.

// MutedIDs are the ids of the feeds a person muted.
func (s *Store) MutedIDs(ctx context.Context, userID int64) (map[int64]bool, error) {
	ids, err := s.ids(ctx, "SELECT feed_id FROM mutes WHERE user_id = ?", userID)
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// Muted lists the feeds a person muted.
func (s *Store) Muted(ctx context.Context, userID int64) ([]Feed, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+" FROM mutes m JOIN feeds f ON f.id = m.feed_id WHERE m.user_id = ? ORDER BY lower(f.nick)", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Feed{}
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetThreadMute hides a conversation, by its root, from a person's lists,
// or shows it again.
func (s *Store) SetThreadMute(ctx context.Context, userID int64, root string, on bool, now time.Time) error {
	var err error
	if on {
		_, err = s.w.ExecContext(ctx, "INSERT OR IGNORE INTO thread_mutes (user_id, root, created_at) VALUES (?, ?, ?)", userID, root, ms(now))
	} else {
		_, err = s.w.ExecContext(ctx, "DELETE FROM thread_mutes WHERE user_id = ? AND root = ?", userID, root)
	}
	return err
}

// MutedThread is a conversation a person muted.
type MutedThread struct {
	Root    string
	MutedAt int64
}

// MutedThreads lists the conversations a person muted, latest first.
func (s *Store) MutedThreads(ctx context.Context, userID int64) ([]MutedThread, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT root, created_at FROM thread_mutes WHERE user_id = ? ORDER BY created_at DESC", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MutedThread
	for rows.Next() {
		var m MutedThread
		if err := rows.Scan(&m.Root, &m.MutedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ThreadMuted says whether a person muted the conversation with this root.
func (s *Store) ThreadMuted(ctx context.Context, userID int64, root string) (bool, error) {
	var one int
	err := s.r.QueryRowContext(ctx, "SELECT 1 FROM thread_mutes WHERE user_id = ? AND root = ?", userID, root).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Search.

// ftsQuery turns what someone typed into an FTS5 query: every word must
// appear, each as a prefix, and "quoted words" as a phrase. Punctuation
// separates words, as the index does, so **bold** finds bold.
func ftsQuery(q string) string {
	var terms []string
	add := func(t string, phrase bool) {
		if !strings.ContainsFunc(t, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			return
		}
		t = `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
		if !phrase {
			t += "*"
		}
		terms = append(terms, t)
	}
	for q != "" {
		q = strings.TrimLeftFunc(q, unicode.IsSpace)
		if rest, ok := strings.CutPrefix(q, `"`); ok {
			phrase, after, _ := strings.Cut(rest, `"`)
			add(phrase, true)
			q = after
			continue
		}
		i := strings.IndexFunc(q, unicode.IsSpace)
		if i < 0 {
			i = len(q)
		}
		add(q[:i], false)
		q = q[i:]
	}
	return strings.Join(terms, " ")
}

// Archives.

// ArchiveNext is where a feed's archive chain continues: the URL of the
// next archive to load, "" before the first, "-" once it ends.
func (s *Store) ArchiveNext(ctx context.Context, feedID int64) (string, error) {
	var v string
	err := s.r.QueryRowContext(ctx, "SELECT archive_next FROM feeds WHERE id = ?", feedID).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// SetArchiveNext records where a feed's archive chain continues.
func (s *Store) SetArchiveNext(ctx context.Context, feedID int64, next string) error {
	_, err := s.w.ExecContext(ctx, "UPDATE feeds SET archive_next = ? WHERE id = ?", next, feedID)
	return err
}

// Certificates.

// PendingPin is a Gemini server whose certificate changed before the one
// trusted on first use expired: an admin decides.
type PendingPin struct {
	Server                  string // host:port
	Trusted                 string
	TrustedAt, TrustedUntil int64
	Presented               string
	PresentedUntil          int64
}

// PendingPins lists the certificates waiting for review.
func (s *Store) PendingPins(ctx context.Context) ([]PendingPin, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT server, fingerprint, trusted_at, not_after, pending, pending_not_after FROM tls_pins WHERE pending != '' ORDER BY server")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PendingPin{}
	for rows.Next() {
		var p PendingPin
		if err := rows.Scan(&p.Server, &p.Trusted, &p.TrustedAt, &p.TrustedUntil, &p.Presented, &p.PresentedUntil); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PendingPinOf is the review waiting for one server.
func (s *Store) PendingPinOf(ctx context.Context, server string) (PendingPin, error) {
	p := PendingPin{Server: server}
	err := s.r.QueryRowContext(ctx, "SELECT fingerprint, trusted_at, not_after, pending, pending_not_after FROM tls_pins WHERE server = ? AND pending != ''", server).
		Scan(&p.Trusted, &p.TrustedAt, &p.TrustedUntil, &p.Presented, &p.PresentedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// TrustPending trusts the certificate a server presented in place of the
// pinned one, if it's still the one reviewed.
func (s *Store) TrustPending(ctx context.Context, server, fingerprint string, now time.Time) error {
	return s.exec1(ctx, `UPDATE tls_pins SET fingerprint = pending, not_after = pending_not_after, trusted_at = ?,
		pending = '', pending_not_after = 0 WHERE server = ? AND pending = ? AND pending != ''`, ms(now), server, fingerprint)
}

// KeepPin refuses the certificate a server presented: the pinned one
// stays, and its feeds keep failing until it presents that one again.
func (s *Store) KeepPin(ctx context.Context, server string) error {
	return s.exec1(ctx, "UPDATE tls_pins SET pending = '', pending_not_after = 0 WHERE server = ? AND pending != ''", server)
}

// FeedsWithStatus lists the fetched feeds in a status, such as
// cert_changed.
func (s *Store) FeedsWithStatus(ctx context.Context, status string) ([]Feed, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+" FROM feeds f WHERE local_user_id IS NULL AND status = ?", status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Feed
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Link previews.

// Preview is a page's card, as the pod fetched it.
type Preview struct {
	URL, Site, Title, Description, Image string
	Status                               string // ok | none
	FetchedAt                            int64
}

// Previews returns the previews the pod has for some URLs, fetched or
// found to have none.
func (s *Store) Previews(ctx context.Context, urls []string) (map[string]Preview, error) {
	out := map[string]Preview{}
	if len(urls) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(urls)
	rows, err := s.r.QueryContext(ctx, "SELECT url, site, title, description, image, status, fetched_at FROM link_previews WHERE url IN (SELECT value FROM json_each(?))", string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Preview
		if err := rows.Scan(&p.URL, &p.Site, &p.Title, &p.Description, &p.Image, &p.Status, &p.FetchedAt); err != nil {
			return nil, err
		}
		out[p.URL] = p
	}
	return out, rows.Err()
}

// PutPreview stores what fetching a link found.
func (s *Store) PutPreview(ctx context.Context, p Preview) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO link_previews (url, site, title, description, image, status, fetched_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (url) DO UPDATE SET site = excluded.site, title = excluded.title, description = excluded.description,
			image = excluded.image, status = excluded.status, fetched_at = excluded.fetched_at`,
		p.URL, p.Site, p.Title, p.Description, p.Image, p.Status, p.FetchedAt)
	return err
}

// TwtsLinking returns the twts whose text has a link, to tell the people
// reading them its preview arrived.
func (s *Store) TwtsLinking(ctx context.Context, url string, limit int) ([]Twt, error) {
	return s.twts(ctx, "SELECT "+twtCols+" FROM twts t WHERE t.present = 1 AND t.held = 0 AND instr(t.text, ?) > 0 ORDER BY t.created DESC LIMIT ?", url, limit)
}
