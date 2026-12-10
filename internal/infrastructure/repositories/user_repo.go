package repositories

import (
	"context"
	"database/sql"
	"errors"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type MariaUserRepository struct {
	db *sql.DB
}

func NewMariaUserRepository(db *sql.DB) *MariaUserRepository {
	return &MariaUserRepository{db: db}
}

func (r *MariaUserRepository) Create(ctx context.Context, u *models.User) error {
	const q = `INSERT INTO users (id, username, display_name, password_hash, bio, public_key_pem, private_key_pem, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q,
		u.ID, u.Username, u.DisplayName, u.PasswordHash, u.Bio, u.PublicKeyPEM, u.PrivateKeyPEM, u.CreatedAt, u.UpdatedAt,
	)
	return err
}

func (r *MariaUserRepository) FindByUsername(ctx context.Context, username string) (*models.User, error) {
	const q = `SELECT id, username, display_name, password_hash, bio, public_key_pem, private_key_pem, created_at, updated_at
		FROM users WHERE username = ? LIMIT 1`
	return scanUser(r.db.QueryRowContext(ctx, q, username))
}

func (r *MariaUserRepository) FindByID(ctx context.Context, id string) (*models.User, error) {
	const q = `SELECT id, username, display_name, password_hash, bio, public_key_pem, private_key_pem, created_at, updated_at
		FROM users WHERE id = ? LIMIT 1`
	return scanUser(r.db.QueryRowContext(ctx, q, id))
}

func (r *MariaUserRepository) Count(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (r *MariaUserRepository) UpdateProfile(ctx context.Context, id, displayName, bio string, updatedAt time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET display_name = ?, bio = ?, updated_at = ? WHERE id = ?`, displayName, bio, updatedAt, id)
	return err
}

func scanUser(row *sql.Row) (*models.User, error) {
	var u models.User
	err := row.Scan(
		&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.Bio,
		&u.PublicKeyPEM, &u.PrivateKeyPEM, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}
