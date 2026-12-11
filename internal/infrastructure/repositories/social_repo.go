package repositories

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// placeholders returns "?, ?, ?" and the args for an IN (...) clause.
func placeholders(values []string) (string, []any) {
	args := make([]any, len(values))
	for i, v := range values {
		args[i] = v
	}
	return strings.TrimSuffix(strings.Repeat("?, ", len(values)), ", "), args
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return domerrors.ErrNotFound
	}
	return err
}

// ---- Remote actors ---------------------------------------------------------

type MariaRemoteActorRepository struct{ db *sql.DB }

func NewMariaRemoteActorRepository(db *sql.DB) *MariaRemoteActorRepository {
	return &MariaRemoteActorRepository{db: db}
}

const actorCols = `id, preferred_username, domain, display_name, COALESCE(bio, ''), url, inbox_url, shared_inbox_url,
	outbox_url, followers_url, public_key_pem, key_id, locked, avatar_url, updated_at`

func scanActor(row rowScanner) (*models.RemoteActor, error) {
	var a models.RemoteActor
	err := row.Scan(&a.ID, &a.Username, &a.Domain, &a.DisplayName, &a.Bio, &a.URL, &a.InboxURL, &a.SharedInboxURL,
		&a.OutboxURL, &a.FollowersURL, &a.PublicKeyPEM, &a.KeyID, &a.Locked, &a.AvatarURL, &a.UpdatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &a, nil
}

func (r *MariaRemoteActorRepository) Upsert(ctx context.Context, a *models.RemoteActor) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO remote_actors (id, preferred_username, domain, display_name, bio, url,
		inbox_url, shared_inbox_url, outbox_url, followers_url, public_key_pem, key_id, locked, avatar_url, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE preferred_username = VALUES(preferred_username), domain = VALUES(domain),
			display_name = VALUES(display_name), bio = VALUES(bio), url = VALUES(url), inbox_url = VALUES(inbox_url),
			shared_inbox_url = VALUES(shared_inbox_url), outbox_url = VALUES(outbox_url),
			followers_url = VALUES(followers_url), public_key_pem = VALUES(public_key_pem),
			key_id = VALUES(key_id), locked = VALUES(locked), avatar_url = VALUES(avatar_url), updated_at = VALUES(updated_at)`,
		a.ID, a.Username, a.Domain, a.DisplayName, a.Bio, a.URL, a.InboxURL, a.SharedInboxURL,
		a.OutboxURL, a.FollowersURL, a.PublicKeyPEM, a.KeyID, a.Locked, a.AvatarURL, a.UpdatedAt)
	return err
}

func (r *MariaRemoteActorRepository) FindByID(ctx context.Context, id string) (*models.RemoteActor, error) {
	return scanActor(r.db.QueryRowContext(ctx, `SELECT `+actorCols+` FROM remote_actors WHERE id = ?`, id))
}

func (r *MariaRemoteActorRepository) FindByKeyID(ctx context.Context, keyID string) (*models.RemoteActor, error) {
	return scanActor(r.db.QueryRowContext(ctx, `SELECT `+actorCols+` FROM remote_actors WHERE key_id = ? LIMIT 1`, keyID))
}

func (r *MariaRemoteActorRepository) FindByAcct(ctx context.Context, username, domain string) (*models.RemoteActor, error) {
	return scanActor(r.db.QueryRowContext(ctx,
		`SELECT `+actorCols+` FROM remote_actors WHERE preferred_username = ? AND domain = ? ORDER BY updated_at DESC LIMIT 1`,
		username, domain))
}

func (r *MariaRemoteActorRepository) FindByIDs(ctx context.Context, ids []string) (map[string]*models.RemoteActor, error) {
	out := make(map[string]*models.RemoteActor, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	ph, args := placeholders(ids)
	rows, err := r.db.QueryContext(ctx, `SELECT `+actorCols+` FROM remote_actors WHERE id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanActor(rows)
		if err != nil {
			return nil, err
		}
		out[a.ID] = a
	}
	return out, rows.Err()
}

func (r *MariaRemoteActorRepository) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM remote_actors WHERE id = ?`, id)
	return err
}

// ---- Follows ---------------------------------------------------------------

type MariaFollowRepository struct{ db *sql.DB }

func NewMariaFollowRepository(db *sql.DB) *MariaFollowRepository {
	return &MariaFollowRepository{db: db}
}

func (r *MariaFollowRepository) Upsert(ctx context.Context, f *models.Follow) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO follows (follower, followee, status, activity_id, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE status = VALUES(status), activity_id = VALUES(activity_id)`,
		f.Follower, f.Followee, f.Status, f.ActivityID, f.CreatedAt)
	return err
}

func (r *MariaFollowRepository) Find(ctx context.Context, follower, followee string) (*models.Follow, error) {
	var f models.Follow
	err := r.db.QueryRowContext(ctx, `SELECT follower, followee, status, activity_id, created_at
		FROM follows WHERE follower = ? AND followee = ?`, follower, followee).
		Scan(&f.Follower, &f.Followee, &f.Status, &f.ActivityID, &f.CreatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &f, nil
}

func (r *MariaFollowRepository) Delete(ctx context.Context, follower, followee string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM follows WHERE follower = ? AND followee = ?`, follower, followee)
	return err
}

func (r *MariaFollowRepository) SetStatus(ctx context.Context, follower, followee, status string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE follows SET status = ? WHERE follower = ? AND followee = ?`, status, follower, followee)
	return err
}

func (r *MariaFollowRepository) list(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *MariaFollowRepository) ListFollowers(ctx context.Context, followee string, limit, offset int) ([]string, error) {
	return r.list(ctx, `SELECT follower FROM follows WHERE followee = ? AND status = 'accepted'
		ORDER BY created_at DESC LIMIT ? OFFSET ?`, followee, limit, offset)
}

func (r *MariaFollowRepository) ListFollowing(ctx context.Context, follower string, limit, offset int) ([]string, error) {
	return r.list(ctx, `SELECT followee FROM follows WHERE follower = ? AND status = 'accepted'
		ORDER BY created_at DESC LIMIT ? OFFSET ?`, follower, limit, offset)
}

func (r *MariaFollowRepository) Counts(ctx context.Context, uri string) (int, int, error) {
	var followers, following int
	err := r.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM follows WHERE followee = ? AND status = 'accepted'),
		(SELECT COUNT(*) FROM follows WHERE follower = ? AND status = 'accepted')`, uri, uri).Scan(&followers, &following)
	return followers, following, err
}

func (r *MariaFollowRepository) RemoteFollowerInboxes(ctx context.Context, followee string) ([]string, error) {
	return r.list(ctx, `SELECT DISTINCT IF(a.shared_inbox_url <> '', a.shared_inbox_url, a.inbox_url)
		FROM follows f JOIN remote_actors a ON a.id = f.follower
		WHERE f.followee = ? AND f.status = 'accepted' AND a.inbox_url <> ''`, followee)
}

func (r *MariaFollowRepository) LocalFollowers(ctx context.Context, followee, localPrefix string) ([]string, error) {
	return r.list(ctx, `SELECT follower FROM follows WHERE followee = ? AND status = 'accepted' AND follower LIKE ?`,
		followee, localPrefix+"%")
}

func (r *MariaFollowRepository) ListRequests(ctx context.Context, followee string, limit int) ([]string, error) {
	return r.list(ctx, `SELECT follower FROM follows WHERE followee = ? AND status = 'pending'
		ORDER BY created_at DESC LIMIT ?`, followee, limit)
}

func (r *MariaFollowRepository) DeleteAllFor(ctx context.Context, uri string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM follows WHERE follower = ? OR followee = ?`, uri, uri)
	return err
}

// ---- Remote notes ----------------------------------------------------------

type MariaRemoteNoteRepository struct{ db *sql.DB }

func NewMariaRemoteNoteRepository(db *sql.DB) *MariaRemoteNoteRepository {
	return &MariaRemoteNoteRepository{db: db}
}

func (r *MariaRemoteNoteRepository) Upsert(ctx context.Context, n *models.RemoteNote) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO remote_notes
		(uri, actor, url, content, content_warning, in_reply_to, visibility, is_sensitive, published, edited_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE url = VALUES(url), content = VALUES(content),
			content_warning = VALUES(content_warning), visibility = VALUES(visibility), is_sensitive = VALUES(is_sensitive),
			edited_at = COALESCE(VALUES(edited_at), edited_at)`,
		n.URI, n.Actor, n.URL, n.Content, n.ContentWarning, n.InReplyTo, n.Visibility, n.Sensitive, n.Published, n.EditedAt, time.Now().UTC())
	return err
}

func (r *MariaRemoteNoteRepository) Find(ctx context.Context, uri string) (*models.RemoteNote, error) {
	var n models.RemoteNote
	var edited sql.NullTime
	err := r.db.QueryRowContext(ctx, `SELECT uri, actor, url, content, content_warning, in_reply_to, visibility, published, is_sensitive, edited_at
		FROM remote_notes WHERE uri = ?`, uri).
		Scan(&n.URI, &n.Actor, &n.URL, &n.Content, &n.ContentWarning, &n.InReplyTo, &n.Visibility, &n.Published, &n.Sensitive, &edited)
	if edited.Valid {
		t := edited.Time
		n.EditedAt = &t
	}
	if err != nil {
		return nil, notFound(err)
	}
	return &n, nil
}

func (r *MariaRemoteNoteRepository) Delete(ctx context.Context, uri, actor string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM remote_notes WHERE uri = ? AND actor = ?`, uri, actor)
	return err
}

func (r *MariaRemoteNoteRepository) DeleteByActor(ctx context.Context, actor string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM remote_notes WHERE actor = ?`, actor)
	return err
}

// ---- Interactions ----------------------------------------------------------

type MariaInteractionRepository struct{ db *sql.DB }

func NewMariaInteractionRepository(db *sql.DB) *MariaInteractionRepository {
	return &MariaInteractionRepository{db: db}
}

func (r *MariaInteractionRepository) Add(ctx context.Context, typ, actor, object, activityID string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO interactions (type, actor, object, activity_id, created_at)
		VALUES (?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE activity_id = VALUES(activity_id)`,
		typ, actor, object, activityID, time.Now().UTC())
	return err
}

func (r *MariaInteractionRepository) Remove(ctx context.Context, typ, actor, object string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM interactions WHERE type = ? AND actor = ? AND object = ?`, typ, actor, object)
	return err
}

func (r *MariaInteractionRepository) Find(ctx context.Context, typ, actor, object string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT activity_id FROM interactions WHERE type = ? AND actor = ? AND object = ?`,
		typ, actor, object).Scan(&id)
	return id, notFound(err)
}

func (r *MariaInteractionRepository) RemoveByActivity(ctx context.Context, activityID, actor string) (string, string, error) {
	var typ, object string
	err := r.db.QueryRowContext(ctx, `SELECT type, object FROM interactions WHERE activity_id = ? AND actor = ? LIMIT 1`,
		activityID, actor).Scan(&typ, &object)
	if err != nil {
		return "", "", notFound(err)
	}
	return typ, object, r.Remove(ctx, typ, actor, object)
}

func (r *MariaInteractionRepository) DeleteByActor(ctx context.Context, actor string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM interactions WHERE actor = ?`, actor)
	return err
}

// ---- Notifications ---------------------------------------------------------

type MariaNotificationRepository struct{ db *sql.DB }

func NewMariaNotificationRepository(db *sql.DB) *MariaNotificationRepository {
	return &MariaNotificationRepository{db: db}
}

func (r *MariaNotificationRepository) Create(ctx context.Context, n *models.RawNotification) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO notifications (user_id, type, actor, object, extra, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, n.UserID, n.Type, n.Actor, n.Object, n.Extra, n.CreatedAt)
	return err
}

func (r *MariaNotificationRepository) List(ctx context.Context, userID string, beforeID int64, limit int) ([]*models.RawNotification, error) {
	q := `SELECT id, user_id, type, actor, object, extra, created_at, read_at IS NOT NULL FROM notifications WHERE user_id = ?`
	args := []any{userID}
	if beforeID > 0 {
		q += ` AND id < ?`
		args = append(args, beforeID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*models.RawNotification, 0)
	for rows.Next() {
		var n models.RawNotification
		if err := rows.Scan(&n.ID, &n.UserID, &n.Type, &n.Actor, &n.Object, &n.Extra, &n.CreatedAt, &n.Read); err != nil {
			return nil, err
		}
		out = append(out, &n)
	}
	return out, rows.Err()
}

func (r *MariaNotificationRepository) UnreadCount(ctx context.Context, userID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND read_at IS NULL`, userID).Scan(&n)
	return n, err
}

func (r *MariaNotificationRepository) MarkAllRead(ctx context.Context, userID string, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `UPDATE notifications SET read_at = ? WHERE user_id = ? AND read_at IS NULL`, now, userID)
	return err
}

func (r *MariaNotificationRepository) DeleteFor(ctx context.Context, actor, object string) error {
	var err error
	switch {
	case object == "" && actor == "":
		return nil
	case object == "":
		_, err = r.db.ExecContext(ctx, `DELETE FROM notifications WHERE actor = ?`, actor)
	case actor == "":
		_, err = r.db.ExecContext(ctx, `DELETE FROM notifications WHERE object = ?`, object)
	default:
		_, err = r.db.ExecContext(ctx, `DELETE FROM notifications WHERE actor = ? AND object = ?`, actor, object)
	}
	return err
}

// ---- Deliveries ------------------------------------------------------------

type MariaDeliveryRepository struct{ db *sql.DB }

func NewMariaDeliveryRepository(db *sql.DB) *MariaDeliveryRepository {
	return &MariaDeliveryRepository{db: db}
}

func (r *MariaDeliveryRepository) Enqueue(ctx context.Context, userID string, inboxes []string, payload []byte, now time.Time) error {
	for _, inbox := range inboxes {
		if _, err := r.db.ExecContext(ctx, `INSERT INTO deliveries (inbox, user_id, payload, next_attempt_at, created_at)
			VALUES (?, ?, ?, ?, ?)`, inbox, userID, string(payload), now, now); err != nil {
			return err
		}
	}
	return nil
}

func (r *MariaDeliveryRepository) Due(ctx context.Context, now time.Time, limit int) ([]*models.Delivery, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, inbox, user_id, payload, attempts FROM deliveries
		WHERE next_attempt_at <= ? ORDER BY next_attempt_at, id LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*models.Delivery, 0)
	for rows.Next() {
		var d models.Delivery
		var payload string
		if err := rows.Scan(&d.ID, &d.Inbox, &d.UserID, &payload, &d.Attempts); err != nil {
			return nil, err
		}
		d.Payload = []byte(payload)
		out = append(out, &d)
	}
	return out, rows.Err()
}

func (r *MariaDeliveryRepository) Delete(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM deliveries WHERE id = ?`, id)
	return err
}

func (r *MariaDeliveryRepository) Reschedule(ctx context.Context, id int64, attempts int, next time.Time, lastErr string) error {
	if len(lastErr) > 500 {
		lastErr = lastErr[:500]
	}
	_, err := r.db.ExecContext(ctx, `UPDATE deliveries SET attempts = ?, next_attempt_at = ?, last_error = ? WHERE id = ?`,
		attempts, next, lastErr, id)
	return err
}
