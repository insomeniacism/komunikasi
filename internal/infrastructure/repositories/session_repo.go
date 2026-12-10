package repositories

import (
	"context"
	"database/sql"
	"errors"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type MariaSessionRepository struct {
	db *sql.DB
}

func NewMariaSessionRepository(db *sql.DB) *MariaSessionRepository {
	return &MariaSessionRepository{db: db}
}

func (r *MariaSessionRepository) Create(ctx context.Context, s *models.Session) error {
	const q = `INSERT INTO sessions (token, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q, s.Token, s.UserID, s.ExpiresAt, s.CreatedAt)
	return err
}

func (r *MariaSessionRepository) FindByToken(ctx context.Context, token string) (*models.Session, error) {
	const q = `SELECT token, user_id, expires_at, created_at FROM sessions WHERE token = ? LIMIT 1`
	var s models.Session
	err := r.db.QueryRowContext(ctx, q, token).Scan(&s.Token, &s.UserID, &s.ExpiresAt, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *MariaSessionRepository) DeleteByToken(ctx context.Context, token string) error {
	const q = `DELETE FROM sessions WHERE token = ?`
	_, err := r.db.ExecContext(ctx, q, token)
	return err
}

func (r *MariaSessionRepository) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
