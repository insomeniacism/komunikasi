package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// ---- Moderation (blocks, mutes, reports) -----------------------------------

type MariaModerationRepository struct{ db *sql.DB }

func NewMariaModerationRepository(db *sql.DB) *MariaModerationRepository {
	return &MariaModerationRepository{db: db}
}

func (r *MariaModerationRepository) exists(ctx context.Context, q string, args ...any) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n > 0, err
}

func (r *MariaModerationRepository) list(ctx context.Context, q string, args ...any) ([]string, error) {
	return (&MariaFollowRepository{db: r.db}).list(ctx, q, args...)
}

func (r *MariaModerationRepository) Block(ctx context.Context, actor, target, activityID string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO blocks (actor, target, activity_id, created_at) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE activity_id = VALUES(activity_id)`, actor, target, activityID, now)
	return err
}

func (r *MariaModerationRepository) Unblock(ctx context.Context, actor, target string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT activity_id FROM blocks WHERE actor = ? AND target = ?`, actor, target).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	_, err = r.db.ExecContext(ctx, `DELETE FROM blocks WHERE actor = ? AND target = ?`, actor, target)
	return id, err
}

func (r *MariaModerationRepository) Blocked(ctx context.Context, actor, target string) (bool, error) {
	return r.exists(ctx, `SELECT COUNT(*) FROM blocks WHERE actor = ? AND target = ?`, actor, target)
}

func (r *MariaModerationRepository) ListBlocks(ctx context.Context, actor string, limit int) ([]string, error) {
	return r.list(ctx, `SELECT target FROM blocks WHERE actor = ? ORDER BY created_at DESC LIMIT ?`, actor, limit)
}

func (r *MariaModerationRepository) Mute(ctx context.Context, actor, target string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT IGNORE INTO mutes (actor, target, created_at) VALUES (?, ?, ?)`, actor, target, now)
	return err
}

func (r *MariaModerationRepository) Unmute(ctx context.Context, actor, target string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM mutes WHERE actor = ? AND target = ?`, actor, target)
	return err
}

func (r *MariaModerationRepository) Muted(ctx context.Context, actor, target string) (bool, error) {
	return r.exists(ctx, `SELECT COUNT(*) FROM mutes WHERE actor = ? AND target = ?`, actor, target)
}

func (r *MariaModerationRepository) ListMutes(ctx context.Context, actor string, limit int) ([]string, error) {
	return r.list(ctx, `SELECT target FROM mutes WHERE actor = ? ORDER BY created_at DESC LIMIT ?`, actor, limit)
}

func (r *MariaModerationRepository) Hidden(ctx context.Context, viewer string) (map[string]bool, error) {
	ids, err := r.list(ctx, `SELECT target FROM blocks WHERE actor = ?
		UNION SELECT actor FROM blocks WHERE target = ?
		UNION SELECT target FROM mutes WHERE actor = ?`, viewer, viewer, viewer)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (r *MariaModerationRepository) Hides(ctx context.Context, viewer, actor string) (bool, error) {
	return r.exists(ctx, `SELECT
		(SELECT COUNT(*) FROM blocks WHERE (actor = ? AND target = ?) OR (actor = ? AND target = ?)) +
		(SELECT COUNT(*) FROM mutes WHERE actor = ? AND target = ?)`, viewer, actor, actor, viewer, viewer, actor)
}

func (r *MariaModerationRepository) CreateReport(ctx context.Context, rep *models.Report) error {
	statuses, err := json.Marshal(rep.Statuses)
	if err != nil {
		return err
	}
	res, err := r.db.ExecContext(ctx, `INSERT INTO reports (reporter, target, statuses, comment, created_at)
		VALUES (?, ?, ?, ?, ?)`, rep.Reporter, rep.Target, string(statuses), rep.Comment, rep.CreatedAt)
	if err != nil {
		return err
	}
	rep.ID, _ = res.LastInsertId()
	return nil
}

func (r *MariaModerationRepository) ListReports(ctx context.Context, open bool, limit int) ([]*models.Report, error) {
	q := `SELECT id, reporter, target, statuses, comment, created_at, resolved_at FROM reports `
	if open {
		q += `WHERE resolved_at IS NULL `
	}
	rows, err := r.db.QueryContext(ctx, q+`ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*models.Report, 0)
	for rows.Next() {
		var rep models.Report
		var statuses string
		var resolved sql.NullTime
		if err := rows.Scan(&rep.ID, &rep.Reporter, &rep.Target, &statuses, &rep.Comment, &rep.CreatedAt, &resolved); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(statuses), &rep.Statuses)
		if rep.Statuses == nil {
			rep.Statuses = []string{}
		}
		if resolved.Valid {
			t := resolved.Time
			rep.ResolvedAt = &t
		}
		out = append(out, &rep)
	}
	return out, rows.Err()
}

func (r *MariaModerationRepository) ResolveReport(ctx context.Context, id int64, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE reports SET resolved_at = ? WHERE id = ? AND resolved_at IS NULL`, now, id)
	return err
}

// ---- Status metadata (hashtags, recipients) --------------------------------

type MariaMetaRepository struct{ db *sql.DB }

func NewMariaMetaRepository(db *sql.DB) *MariaMetaRepository { return &MariaMetaRepository{db: db} }

func (r *MariaMetaRepository) SetRecipients(ctx context.Context, uri string, actors []string) error {
	for _, a := range actors {
		if _, err := r.db.ExecContext(ctx, `INSERT IGNORE INTO status_recipients (uri, actor) VALUES (?, ?)`, uri, a); err != nil {
			return err
		}
	}
	return nil
}

func (r *MariaMetaRepository) IsRecipient(ctx context.Context, uri, actor string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_recipients WHERE uri = ? AND actor = ?`, uri, actor).Scan(&n)
	return n > 0, err
}

func (r *MariaMetaRepository) SetTags(ctx context.Context, uri string, tags []string, at time.Time) error {
	for _, t := range tags {
		if _, err := r.db.ExecContext(ctx, `INSERT IGNORE INTO status_tags (tag, uri, created_at) VALUES (?, ?, ?)`, t, uri, at); err != nil {
			return err
		}
	}
	return nil
}

func (r *MariaMetaRepository) DeleteStatus(ctx context.Context, uri string) error {
	for _, q := range []string{
		`DELETE FROM status_tags WHERE uri = ?`,
		`DELETE FROM status_recipients WHERE uri = ?`,
		`DELETE FROM interactions WHERE object = ?`,
		`DELETE FROM notifications WHERE object = ?`,
		`DELETE FROM attachments WHERE status_uri = ? AND file_name = ''`,
		`DELETE FROM reactions WHERE object = ?`,
		`DELETE FROM status_edits WHERE uri = ?`,
		`DELETE FROM pins WHERE uri = ?`,
		`DELETE FROM bookmarks WHERE uri = ?`,
		`DELETE FROM polls WHERE status_uri = ?`,
		`DELETE FROM poll_votes WHERE status_uri = ?`,
	} {
		if _, err := r.db.ExecContext(ctx, q, uri); err != nil {
			return err
		}
	}
	return nil
}

func (r *MariaMetaRepository) tagCounts(ctx context.Context, q string, args ...any) ([]models.TagCount, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.TagCount, 0)
	for rows.Next() {
		var t models.TagCount
		if err := rows.Scan(&t.Tag, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *MariaMetaRepository) TrendingTags(ctx context.Context, since time.Time, limit int) ([]models.TagCount, error) {
	return r.tagCounts(ctx, `SELECT tag, COUNT(*) c FROM status_tags WHERE created_at > ?
		GROUP BY tag ORDER BY c DESC, tag LIMIT ?`, since, limit)
}

func (r *MariaMetaRepository) SearchTags(ctx context.Context, prefix string, limit int) ([]models.TagCount, error) {
	return r.tagCounts(ctx, `SELECT tag, COUNT(*) c FROM status_tags WHERE tag LIKE ?
		GROUP BY tag ORDER BY c DESC, tag LIMIT ?`, likeEscape(prefix)+"%", limit)
}

// likeEscape escapes LIKE wildcards in user input.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (r *MariaMetaRepository) AddEdit(ctx context.Context, uri string, e models.StatusEdit) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO status_edits (uri, content, content_warning, is_sensitive, created_at) VALUES (?, ?, ?, ?, ?)`,
		uri, e.Content, e.ContentWarning, e.Sensitive, e.CreatedAt)
	return err
}

func (r *MariaMetaRepository) Edits(ctx context.Context, uri string) ([]models.StatusEdit, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT content, content_warning, is_sensitive, created_at FROM status_edits
		WHERE uri = ? ORDER BY id LIMIT 100`, uri)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]models.StatusEdit, 0)
	for rows.Next() {
		var e models.StatusEdit
		if err := rows.Scan(&e.Content, &e.ContentWarning, &e.Sensitive, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
