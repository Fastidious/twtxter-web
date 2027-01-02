package store

import (
	"context"
	"encoding/json"
)

// LinkMe is what a page a profile links to says is its owner's too.
type LinkMe struct {
	URL       string
	Mes       []string // the addresses it links with rel="me"
	CheckedAt int64
	OKAt      int64 // when it last answered; 0 is never
}

// LinkMes returns what the pod knows of some pages, by their URL.
func (s *Store) LinkMes(ctx context.Context, urls []string) (map[string]LinkMe, error) {
	out := map[string]LinkMe{}
	if len(urls) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(urls)
	rows, err := s.r.QueryContext(ctx, "SELECT url, mes, checked_at, ok_at FROM link_mes WHERE url IN (SELECT value FROM json_each(?))", string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l LinkMe
		var mes string
		if err := rows.Scan(&l.URL, &mes, &l.CheckedAt, &l.OKAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(mes), &l.Mes)
		out[l.URL] = l
	}
	return out, rows.Err()
}

// PutLinkMe stores what checking a page found.
func (s *Store) PutLinkMe(ctx context.Context, l LinkMe) error {
	if l.Mes == nil {
		l.Mes = []string{}
	}
	mes, _ := json.Marshal(l.Mes)
	_, err := s.w.ExecContext(ctx, `INSERT INTO link_mes (url, mes, checked_at, ok_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (url) DO UPDATE SET mes = excluded.mes, checked_at = excluded.checked_at, ok_at = excluded.ok_at`,
		l.URL, string(mes), l.CheckedAt, l.OKAt)
	return err
}

// FeedsLinking returns the feeds whose profile links to a page.
func (s *Store) FeedsLinking(ctx context.Context, url string) ([]Feed, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+feedCols+` FROM feeds f
		WHERE EXISTS (SELECT 1 FROM json_each(f.links) l WHERE json_extract(l.value, '$.url') = ?)`, url)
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
