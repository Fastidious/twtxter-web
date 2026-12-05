package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Upload is an image someone uploaded, kept as <id>.<ext> in the media
// folder.
type Upload struct {
	ID            string
	UserID        int64
	Ext           string
	Width, Height int
	Bytes         int
	CreatedAt     int64
	UsedAt        int64
}

// Name is the upload's file name.
func (u Upload) Name() string { return u.ID + "." + u.Ext }

const uploadCols = "id, user_id, ext, width, height, bytes, created_at, used_at"

func scanUpload(sc interface{ Scan(...any) error }) (Upload, error) {
	var u Upload
	err := sc.Scan(&u.ID, &u.UserID, &u.Ext, &u.Width, &u.Height, &u.Bytes, &u.CreatedAt, &u.UsedAt)
	return u, err
}

// PutUpload records a stored upload.
func (s *Store) PutUpload(ctx context.Context, u Upload) error {
	_, err := s.w.ExecContext(ctx, "INSERT INTO uploads ("+uploadCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		u.ID, u.UserID, u.Ext, u.Width, u.Height, u.Bytes, u.CreatedAt, u.UsedAt)
	return err
}

// UploadOf returns one of a person's uploads.
func (s *Store) UploadOf(ctx context.Context, userID int64, id string) (Upload, error) {
	u, err := scanUpload(s.r.QueryRowContext(ctx, "SELECT "+uploadCols+" FROM uploads WHERE id = ? AND user_id = ?", id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return Upload{}, ErrNotFound
	}
	return u, err
}

// UseUploads marks uploads as attached to a twt, so they're kept.
func (s *Store) UseUploads(ctx context.Context, ids []string, now int64) error {
	if len(ids) == 0 {
		return nil
	}
	b, _ := json.Marshal(ids)
	_, err := s.w.ExecContext(ctx, "UPDATE uploads SET used_at = ? WHERE used_at = 0 AND id IN (SELECT value FROM json_each(?))", now, string(b))
	return err
}

// UploadSizes returns the sizes of the uploads with these IDs.
func (s *Store) UploadSizes(ctx context.Context, ids []string) (map[string][2]int, error) {
	out := map[string][2]int{}
	if len(ids) == 0 {
		return out, nil
	}
	b, _ := json.Marshal(ids)
	rows, err := s.r.QueryContext(ctx, "SELECT id, width, height FROM uploads WHERE id IN (SELECT value FROM json_each(?))", string(b))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var w, h int
		if err := rows.Scan(&id, &w, &h); err != nil {
			return nil, err
		}
		out[id] = [2]int{w, h}
	}
	return out, rows.Err()
}

// UnusedUploads returns uploads never attached and made before before.
func (s *Store) UnusedUploads(ctx context.Context, before int64) ([]Upload, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT "+uploadCols+" FROM uploads WHERE used_at = 0 AND created_at < ? LIMIT 500", before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Upload
	for rows.Next() {
		u, err := scanUpload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteUpload forgets an upload whose file is gone.
func (s *Store) DeleteUpload(ctx context.Context, id string) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM uploads WHERE id = ?", id)
	return err
}
