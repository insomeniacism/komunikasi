package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// ---- Reactions -------------------------------------------------------------

type MariaReactionRepository struct{ db *sql.DB }

func NewMariaReactionRepository(db *sql.DB) *MariaReactionRepository {
	return &MariaReactionRepository{db: db}
}

func (r *MariaReactionRepository) Add(ctx context.Context, object, actor, emoji, activityID string) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO reactions (object, actor, emoji, activity_id, created_at)
		VALUES (?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE activity_id = VALUES(activity_id)`,
		object, actor, emoji, activityID, time.Now().UTC())
	return err
}

func (r *MariaReactionRepository) Remove(ctx context.Context, object, actor, emoji string) (string, error) {
	var id string
	err := r.db.QueryRowContext(ctx, `SELECT activity_id FROM reactions WHERE object = ? AND actor = ? AND emoji = ?`,
		object, actor, emoji).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domerrors.ErrNotFound
	} else if err != nil {
		return "", err
	}
	_, err = r.db.ExecContext(ctx, `DELETE FROM reactions WHERE object = ? AND actor = ? AND emoji = ?`, object, actor, emoji)
	return id, err
}

func (r *MariaReactionRepository) RemoveByActivity(ctx context.Context, activityID, actor string) error {
	if activityID == "" {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM reactions WHERE activity_id = ? AND actor = ?`, activityID, actor)
	return err
}

func (r *MariaReactionRepository) DeleteByActor(ctx context.Context, actor string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM reactions WHERE actor = ?`, actor)
	return err
}

// ---- Polls -----------------------------------------------------------------

type MariaPollRepository struct{ db *sql.DB }

func NewMariaPollRepository(db *sql.DB) *MariaPollRepository { return &MariaPollRepository{db: db} }

func (r *MariaPollRepository) Save(ctx context.Context, p *models.Poll) error {
	opts, err := json.Marshal(p.Options)
	if err != nil {
		return err
	}
	var expires sql.NullTime
	if p.ExpiresAt != nil {
		expires = sql.NullTime{Time: *p.ExpiresAt, Valid: true}
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO polls (status_uri, options, multiple, expires_at, voters_count, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE options = VALUES(options), multiple = VALUES(multiple),
			expires_at = VALUES(expires_at), voters_count = VALUES(voters_count), updated_at = VALUES(updated_at)`,
		p.StatusURI, string(opts), p.Multiple, expires, p.VotersCount, time.Now().UTC())
	return err
}

func (r *MariaPollRepository) Find(ctx context.Context, uri string) (*models.Poll, error) {
	polls, err := r.ForStatuses(ctx, []string{uri})
	if err != nil {
		return nil, err
	}
	p, ok := polls[uri]
	if !ok {
		return nil, domerrors.ErrNotFound
	}
	return p, nil
}

// ForStatuses loads stored polls; counts are the stored ones (see Tally for local polls).
func (r *MariaPollRepository) ForStatuses(ctx context.Context, uris []string) (map[string]*models.Poll, error) {
	out := make(map[string]*models.Poll)
	if len(uris) == 0 {
		return out, nil
	}
	ph, args := placeholders(uris)
	rows, err := r.db.QueryContext(ctx, `SELECT status_uri, options, multiple, expires_at, voters_count
		FROM polls WHERE status_uri IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		p := &models.Poll{OwnVotes: []int{}}
		var opts string
		var expires sql.NullTime
		if err := rows.Scan(&p.StatusURI, &opts, &p.Multiple, &expires, &p.VotersCount); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(opts), &p.Options)
		if expires.Valid {
			t := expires.Time
			p.ExpiresAt = &t
		}
		out[p.StatusURI] = p
	}
	return out, rows.Err()
}

// Tally counts votes recorded on this server (authoritative for local polls).
func (r *MariaPollRepository) Tally(ctx context.Context, uris []string) (map[string]map[int]int, map[string]int, error) {
	counts := make(map[string]map[int]int)
	voters := make(map[string]int)
	if len(uris) == 0 {
		return counts, voters, nil
	}
	ph, args := placeholders(uris)
	rows, err := r.db.QueryContext(ctx, `SELECT status_uri, choice, COUNT(*) FROM poll_votes
		WHERE status_uri IN (`+ph+`) GROUP BY status_uri, choice`, args...)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var uri string
		var choice, n int
		if err := rows.Scan(&uri, &choice, &n); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if counts[uri] == nil {
			counts[uri] = make(map[int]int)
		}
		counts[uri][choice] = n
	}
	rows.Close()
	rows, err = r.db.QueryContext(ctx, `SELECT status_uri, COUNT(DISTINCT actor) FROM poll_votes
		WHERE status_uri IN (`+ph+`) GROUP BY status_uri`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var uri string
		var n int
		if err := rows.Scan(&uri, &n); err != nil {
			return nil, nil, err
		}
		voters[uri] = n
	}
	return counts, voters, rows.Err()
}

func (r *MariaPollRepository) OwnVotes(ctx context.Context, uris []string, actor string) (map[string][]int, error) {
	out := make(map[string][]int)
	if len(uris) == 0 || actor == "" {
		return out, nil
	}
	ph, args := placeholders(uris)
	rows, err := r.db.QueryContext(ctx, `SELECT status_uri, choice FROM poll_votes WHERE actor = ? AND status_uri IN (`+ph+`)
		ORDER BY choice`, append([]any{actor}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var uri string
		var c int
		if err := rows.Scan(&uri, &c); err != nil {
			return nil, err
		}
		out[uri] = append(out[uri], c)
	}
	return out, rows.Err()
}

func (r *MariaPollRepository) Vote(ctx context.Context, uri, actor string, choices []int, now time.Time) error {
	for _, c := range choices {
		if _, err := r.db.ExecContext(ctx, `INSERT IGNORE INTO poll_votes (status_uri, actor, choice, created_at) VALUES (?, ?, ?, ?)`,
			uri, actor, c, now); err != nil {
			return err
		}
	}
	return nil
}

func (r *MariaPollRepository) HasVoted(ctx context.Context, uri, actor string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM poll_votes WHERE status_uri = ? AND actor = ?`, uri, actor).Scan(&n)
	return n > 0, err
}

func (r *MariaPollRepository) AddRemoteVotes(ctx context.Context, uri string, choices []int) error {
	p, err := r.Find(ctx, uri)
	if err != nil {
		return err
	}
	for _, c := range choices {
		if c >= 0 && c < len(p.Options) {
			p.Options[c].Votes++
		}
	}
	p.VotersCount++
	return r.Save(ctx, p)
}
