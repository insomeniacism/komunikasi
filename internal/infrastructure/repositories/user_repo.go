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
	role := u.Role
	if role == "" {
		role = models.RoleUser
	}
	const q = `INSERT INTO users (id, username, display_name, password_hash, bio, public_key_pem, private_key_pem, role, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	_, err := r.db.ExecContext(ctx, q,
		u.ID, u.Username, u.DisplayName, u.PasswordHash, u.Bio, u.PublicKeyPEM, u.PrivateKeyPEM, role, u.CreatedAt, u.UpdatedAt,
	)
	return err
}

func (r *MariaUserRepository) FindByUsername(ctx context.Context, username string) (*models.User, error) {
	const q = `SELECT ` + userCols + ` FROM users WHERE username = ? LIMIT 1`
	return scanUser(r.db.QueryRowContext(ctx, q, username))
}

func (r *MariaUserRepository) FindByID(ctx context.Context, id string) (*models.User, error) {
	const q = `SELECT ` + userCols + ` FROM users WHERE id = ? LIMIT 1`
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

const userCols = `id, username, display_name, password_hash, bio, public_key_pem, private_key_pem,
	avatar_url, locked, role, suspended_at, created_at, updated_at`

func (r *MariaUserRepository) SetLocked(ctx context.Context, id string, locked bool) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET locked = ? WHERE id = ?`, locked, id)
	return err
}

func (r *MariaUserRepository) SetAvatar(ctx context.Context, id, url string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE users SET avatar_url = ? WHERE id = ?`, url, id)
	return err
}

func scanUser(row rowScanner) (*models.User, error) {
	var u models.User
	var suspended sql.NullTime
	err := row.Scan(
		&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.Bio,
		&u.PublicKeyPEM, &u.PrivateKeyPEM, &u.AvatarURL, &u.Locked, &u.Role, &suspended, &u.CreatedAt, &u.UpdatedAt,
	)
	if suspended.Valid {
		t := suspended.Time
		u.SuspendedAt = &t
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}
