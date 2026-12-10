package repositories

import (
	"context"
	"database/sql"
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
	const q = `INSERT INTO posts (id, user_id, content, uri, url, visibility, reply_to_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q,
		p.ID, p.UserID, p.Content, p.URI, p.URL, p.Visibility, replyTo, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

func (r *MariaPostRepository) FindByID(ctx context.Context, id string) (*models.Post, error) {
	const q = `SELECT p.id, p.user_id, u.username, u.display_name, p.content, p.uri, p.url, p.visibility, p.reply_to_id, p.created_at, p.updated_at
		FROM posts p
		JOIN users u ON u.id = p.user_id
		WHERE p.id = ? LIMIT 1`
	p, err := scanPostRow(r.db.QueryRowContext(ctx, q, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	return p, err
}

func (r *MariaPostRepository) ListPublic(ctx context.Context, limit int) ([]*models.Post, error) {
	const q = `SELECT p.id, p.user_id, u.username, u.display_name, p.content, p.uri, p.url, p.visibility, p.reply_to_id, p.created_at, p.updated_at
		FROM posts p
		JOIN users u ON u.id = p.user_id
		WHERE p.visibility = 'public'
		ORDER BY p.created_at DESC
		LIMIT ?`
	return r.queryPostList(ctx, q, limit)
}

func (r *MariaPostRepository) ListByUserID(ctx context.Context, userID string, limit int) ([]*models.Post, error) {
	const q = `SELECT p.id, p.user_id, u.username, u.display_name, p.content, p.uri, p.url, p.visibility, p.reply_to_id, p.created_at, p.updated_at
		FROM posts p
		JOIN users u ON u.id = p.user_id
		WHERE p.user_id = ?
		ORDER BY p.created_at DESC
		LIMIT ?`
	return r.queryPostList(ctx, q, userID, limit)
}

func (r *MariaPostRepository) queryPostList(ctx context.Context, query string, args ...any) ([]*models.Post, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]*models.Post, 0)
	for rows.Next() {
		p, err := scanPostRows(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func scanPostRow(row *sql.Row) (*models.Post, error) {
	var p models.Post
	var replyTo sql.NullString
	err := row.Scan(
		&p.ID, &p.UserID, &p.AuthorUsername, &p.AuthorName, &p.Content,
		&p.URI, &p.URL, &p.Visibility, &replyTo, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.ReplyToID = replyTo.String
	return &p, nil
}

func scanPostRows(rows *sql.Rows) (*models.Post, error) {
	var p models.Post
	var replyTo sql.NullString
	err := rows.Scan(
		&p.ID, &p.UserID, &p.AuthorUsername, &p.AuthorName, &p.Content,
		&p.URI, &p.URL, &p.Visibility, &replyTo, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.ReplyToID = replyTo.String
	return &p, nil
}
