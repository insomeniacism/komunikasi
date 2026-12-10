package repositories

import (
	"context"
	"database/sql"
	"errors"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type MariaAdminRepository struct{ db *sql.DB }

func NewMariaAdminRepository(db *sql.DB) *MariaAdminRepository { return &MariaAdminRepository{db: db} }

func (r *MariaAdminRepository) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := r.db.QueryRowContext(ctx, `SELECT v FROM instance_settings WHERE k = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domerrors.ErrNotFound
	}
	return v, err
}

func (r *MariaAdminRepository) SetSetting(ctx context.Context, key, value string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO instance_settings (k, v) VALUES (?, ?) ON DUPLICATE KEY UPDATE v = VALUES(v)`, key, value)
	return err
}

func (r *MariaAdminRepository) DomainBlocks(ctx context.Context) ([]models.DomainBlock, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT domain, reason, created_at FROM domain_blocks ORDER BY domain`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.DomainBlock, 0)
	for rows.Next() {
		var b models.DomainBlock
		if err := rows.Scan(&b.Domain, &b.Reason, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *MariaAdminRepository) AddDomainBlock(ctx context.Context, b models.DomainBlock) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO domain_blocks (domain, reason, created_at) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE reason = VALUES(reason)`, b.Domain, b.Reason, b.CreatedAt)
	return err
}

func (r *MariaAdminRepository) RemoveDomainBlock(ctx context.Context, domain string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM domain_blocks WHERE domain = ?`, domain)
	return err
}

func (r *MariaAdminRepository) PurgeDomain(ctx context.Context, domain string) error {
	exact := "https://" + likeEscape(domain) + "/%"
	sub := "https://%." + likeEscape(domain) + "/%"
	// e = this domain, s = its subdomains.
	stmts := []struct {
		q    string
		args []any
	}{
		{`DELETE FROM follows WHERE follower LIKE ? OR follower LIKE ? OR followee LIKE ? OR followee LIKE ?`, []any{exact, sub, exact, sub}},
		{`DELETE FROM status_tags WHERE uri IN (SELECT uri FROM remote_notes WHERE actor LIKE ? OR actor LIKE ?)`, []any{exact, sub}},
		{`DELETE FROM attachments WHERE file_name = '' AND (status_uri LIKE ? OR status_uri LIKE ?)`, []any{exact, sub}},
		{`DELETE FROM polls WHERE status_uri LIKE ? OR status_uri LIKE ?`, []any{exact, sub}},
		{`DELETE FROM remote_notes WHERE actor LIKE ? OR actor LIKE ?`, []any{exact, sub}},
		{`DELETE FROM interactions WHERE actor LIKE ? OR actor LIKE ? OR object LIKE ? OR object LIKE ?`, []any{exact, sub, exact, sub}},
		{`DELETE FROM reactions WHERE actor LIKE ? OR actor LIKE ?`, []any{exact, sub}},
		{`DELETE FROM notifications WHERE actor LIKE ? OR actor LIKE ?`, []any{exact, sub}},
		{`DELETE FROM deliveries WHERE inbox LIKE ? OR inbox LIKE ?`, []any{exact, sub}},
	}
	for _, st := range stmts {
		if _, err := r.db.ExecContext(ctx, st.q, st.args...); err != nil {
			return err
		}
	}
	return nil
}

func (r *MariaAdminRepository) Relays(ctx context.Context) ([]models.Relay, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT actor, inbox, state, follow_id, created_at FROM relays ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.Relay, 0)
	for rows.Next() {
		var rl models.Relay
		if err := rows.Scan(&rl.Actor, &rl.Inbox, &rl.State, &rl.FollowID, &rl.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rl)
	}
	return out, rows.Err()
}

func (r *MariaAdminRepository) FindRelay(ctx context.Context, actor string) (*models.Relay, error) {
	var rl models.Relay
	err := r.db.QueryRowContext(ctx, `SELECT actor, inbox, state, follow_id, created_at FROM relays WHERE actor = ?`, actor).
		Scan(&rl.Actor, &rl.Inbox, &rl.State, &rl.FollowID, &rl.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	return &rl, err
}

func (r *MariaAdminRepository) SaveRelay(ctx context.Context, rl models.Relay) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO relays (actor, inbox, state, follow_id, created_at) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE inbox = VALUES(inbox), state = VALUES(state), follow_id = VALUES(follow_id)`,
		rl.Actor, rl.Inbox, rl.State, rl.FollowID, rl.CreatedAt)
	return err
}

func (r *MariaAdminRepository) SetRelayState(ctx context.Context, actor, state string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE relays SET state = ? WHERE actor = ?`, state, actor)
	return err
}

func (r *MariaAdminRepository) RemoveRelay(ctx context.Context, actor string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM relays WHERE actor = ?`, actor)
	return err
}

func (r *MariaAdminRepository) ListUsers(ctx context.Context, query string, limit int) ([]models.AdminUser, error) {
	q := `SELECT id, username, display_name, role, suspended_at, created_at FROM users`
	var args []any
	if query != "" {
		q += ` WHERE username LIKE ? OR display_name LIKE ?`
		like := "%" + likeEscape(query) + "%"
		args = append(args, like, like)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.AdminUser, 0)
	for rows.Next() {
		var u models.AdminUser
		var susp sql.NullTime
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &susp, &u.CreatedAt); err != nil {
			return nil, err
		}
		if susp.Valid {
			t := susp.Time
			u.SuspendedAt, u.Suspended = &t, true
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (r *MariaAdminRepository) SetRole(ctx context.Context, userID, role string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, role, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE id = ?`, userID).Scan(&exists); err != nil || exists == 0 {
			return domerrors.ErrNotFound
		}
	}
	return nil
}

func (r *MariaAdminRepository) SetSuspended(ctx context.Context, userID string, at *time.Time) error {
	var v sql.NullTime
	if at != nil {
		v = sql.NullTime{Time: *at, Valid: true}
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE users SET suspended_at = ? WHERE id = ?`, v, userID); err != nil {
		return err
	}
	if at != nil {
		if _, err := r.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
			return err
		}
		_, err := r.db.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE user_id = ?`, userID)
		return err
	}
	return nil
}

func (r *MariaAdminRepository) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&n)
	return n, err
}
