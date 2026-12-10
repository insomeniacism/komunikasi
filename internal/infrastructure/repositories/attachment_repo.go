package repositories

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"time"

	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type MariaAttachmentRepository struct{ db *sql.DB }

func NewMariaAttachmentRepository(db *sql.DB) *MariaAttachmentRepository {
	return &MariaAttachmentRepository{db: db}
}

const attachmentCols = `id, user_id, status_uri, url, file_name, content_type, description, width, height, size, created_at`

func scanAttachment(row rowScanner) (*models.Attachment, error) {
	var a models.Attachment
	err := row.Scan(&a.ID, &a.UserID, &a.StatusURI, &a.URL, &a.FileName, &a.ContentType, &a.Description,
		&a.Width, &a.Height, &a.Size, &a.CreatedAt)
	return &a, err
}

func (r *MariaAttachmentRepository) query(ctx context.Context, q string, args ...any) ([]*models.Attachment, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*models.Attachment, 0)
	for rows.Next() {
		a, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *MariaAttachmentRepository) insert(ctx context.Context, a *models.Attachment, position int) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO attachments
		(id, user_id, status_uri, position, url, file_name, content_type, description, width, height, size, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.UserID, a.StatusURI, position, a.URL, a.FileName, a.ContentType, a.Description, a.Width, a.Height, a.Size, a.CreatedAt)
	return err
}

func (r *MariaAttachmentRepository) Create(ctx context.Context, a *models.Attachment) error {
	return r.insert(ctx, a, 0)
}

func (r *MariaAttachmentRepository) FindUnattached(ctx context.Context, userID string, ids []string) ([]*models.Attachment, error) {
	if len(ids) == 0 {
		return []*models.Attachment{}, nil
	}
	ph, args := placeholders(ids)
	return r.query(ctx, `SELECT `+attachmentCols+` FROM attachments
		WHERE user_id = ? AND status_uri = '' AND id IN (`+ph+`)`, append([]any{userID}, args...)...)
}

func (r *MariaAttachmentRepository) Attach(ctx context.Context, ids []string, statusURI string) error {
	for i, id := range ids {
		if _, err := r.db.ExecContext(ctx, `UPDATE attachments SET status_uri = ?, position = ? WHERE id = ?`, statusURI, i, id); err != nil {
			return err
		}
	}
	return nil
}

func (r *MariaAttachmentRepository) UpdateDescription(ctx context.Context, userID, id, description string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE attachments SET description = ? WHERE id = ? AND user_id = ?`, description, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM attachments WHERE id = ? AND user_id = ?`, id, userID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return notFound(sql.ErrNoRows)
		}
	}
	return nil
}

func (r *MariaAttachmentRepository) ForStatuses(ctx context.Context, uris []string) (map[string][]models.Attachment, error) {
	out := make(map[string][]models.Attachment)
	if len(uris) == 0 {
		return out, nil
	}
	ph, args := placeholders(uris)
	list, err := r.query(ctx, `SELECT `+attachmentCols+` FROM attachments WHERE status_uri IN (`+ph+`)
		ORDER BY status_uri, position`, args...)
	if err != nil {
		return nil, err
	}
	for _, a := range list {
		out[a.StatusURI] = append(out[a.StatusURI], *a)
	}
	return out, nil
}

func (r *MariaAttachmentRepository) ReplaceRemote(ctx context.Context, statusURI string, list []models.Attachment) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM attachments WHERE status_uri = ? AND file_name = ''`, statusURI); err != nil {
		return err
	}
	now := time.Now().UTC()
	for i, a := range list {
		a.ID = newAttachmentID()
		a.StatusURI = statusURI
		a.UserID, a.FileName, a.CreatedAt = "", "", now
		if err := r.insert(ctx, &a, i); err != nil {
			return err
		}
	}
	return nil
}

func (r *MariaAttachmentRepository) DeleteForStatus(ctx context.Context, uri string) ([]string, error) {
	list, err := r.query(ctx, `SELECT `+attachmentCols+` FROM attachments WHERE status_uri = ?`, uri)
	if err != nil {
		return nil, err
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM attachments WHERE status_uri = ?`, uri); err != nil {
		return nil, err
	}
	var files []string
	for _, a := range list {
		if a.FileName != "" {
			files = append(files, a.FileName)
		}
	}
	return files, nil
}

func (r *MariaAttachmentRepository) Orphans(ctx context.Context, before time.Time, limit int) ([]*models.Attachment, error) {
	return r.query(ctx, `SELECT `+attachmentCols+` FROM attachments
		WHERE status_uri = '' AND file_name <> '' AND created_at < ? LIMIT ?`, before, limit)
}

func (r *MariaAttachmentRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM attachments WHERE id = ?`, id)
	return err
}

func newAttachmentID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
