package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type MariaPostRepository struct {
	db *sql.DB
}

func NewMariaPostRepository(db *sql.DB) *MariaPostRepository {
	return &MariaPostRepository{db: db}
}

func (r *MariaPostRepository) Create(ctx context.Context, p *models.Post) error {
	var replyTo sql.NullString
	if p.ReplyToID != "" {
		replyTo = sql.NullString{String: p.ReplyToID, Valid: true}
	}
	mentions, err := json.Marshal(p.Mentions)
	if err != nil {
		return err
	}
	const q = `INSERT INTO posts (id, user_id, content, uri, url, visibility, reply_to_id, content_warning, in_reply_to, mentions, is_sensitive, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	_, err = r.db.ExecContext(ctx, q,
		p.ID, p.UserID, p.Content, p.URI, p.URL, p.Visibility, replyTo, p.ContentWarning, p.InReplyTo, string(mentions), p.Sensitive, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

const postSelect = `SELECT p.id, p.user_id, u.username, u.display_name, p.content, p.uri, p.url, p.visibility, p.reply_to_id,
	p.content_warning, p.in_reply_to, p.mentions, p.is_sensitive, p.created_at, p.updated_at, p.edited_at
	FROM posts p
	JOIN users u ON u.id = p.user_id `

func (r *MariaPostRepository) FindByID(ctx context.Context, id string) (*models.Post, error) {
	p, err := scanPost(r.db.QueryRowContext(ctx, postSelect+`WHERE p.id = ? LIMIT 1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	return p, err
}

func (r *MariaPostRepository) ListPublic(ctx context.Context, limit int) ([]*models.Post, error) {
	return r.queryPostList(ctx, postSelect+`WHERE p.visibility = 'public' ORDER BY p.created_at DESC LIMIT ?`, limit)
}

func (r *MariaPostRepository) ListByUserID(ctx context.Context, userID string, listedOnly bool, limit int) ([]*models.Post, error) {
	if listedOnly {
		return r.queryPostList(ctx, postSelect+`WHERE p.user_id = ? AND p.visibility IN ('public', 'unlisted') ORDER BY p.created_at DESC LIMIT ?`, userID, limit)
	}
	return r.queryPostList(ctx, postSelect+`WHERE p.user_id = ? ORDER BY p.created_at DESC LIMIT ?`, userID, limit)
}

func (r *MariaPostRepository) FindByURI(ctx context.Context, uri string) (*models.Post, error) {
	p, err := scanPost(r.db.QueryRowContext(ctx, postSelect+`WHERE p.uri = ? LIMIT 1`, uri))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	return p, err
}

func (r *MariaPostRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, id)
	return err
}

func (r *MariaPostRepository) Update(ctx context.Context, p *models.Post) error {
	mentions, err := json.Marshal(p.Mentions)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `UPDATE posts SET content = ?, content_warning = ?, is_sensitive = ?, mentions = ?,
		edited_at = ?, updated_at = ? WHERE id = ?`, p.Content, p.ContentWarning, p.Sensitive, string(mentions), p.EditedAt, p.UpdatedAt, p.ID)
	return err
}

func (r *MariaPostRepository) Count(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM posts`).Scan(&n)
	return n, err
}

func (r *MariaPostRepository) queryPostList(ctx context.Context, query string, args ...any) ([]*models.Post, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]*models.Post, 0)
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanPost(row rowScanner) (*models.Post, error) {
	var p models.Post
	var replyTo, mentions sql.NullString
	var edited sql.NullTime
	err := row.Scan(
		&p.ID, &p.UserID, &p.AuthorUsername, &p.AuthorName, &p.Content,
		&p.URI, &p.URL, &p.Visibility, &replyTo, &p.ContentWarning, &p.InReplyTo, &mentions,
		&p.Sensitive, &p.CreatedAt, &p.UpdatedAt, &edited,
	)
	if err != nil {
		return nil, err
	}
	if edited.Valid {
		t := edited.Time
		p.EditedAt = &t
	}
	p.ReplyToID = replyTo.String
	if mentions.Valid && mentions.String != "" && mentions.String != "null" {
		_ = json.Unmarshal([]byte(mentions.String), &p.Mentions)
	}
	return &p, nil
}
