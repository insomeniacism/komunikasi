package repositories

import (
	"context"
	"database/sql"
	"time"

	apprepo "github.com/insomeniacism/komunikasi/internal/application/repositories"
)

// MariaCollectionRepository stores pinned and bookmarked statuses.
type MariaCollectionRepository struct{ db *sql.DB }

func NewMariaCollectionRepository(db *sql.DB) *MariaCollectionRepository {
	return &MariaCollectionRepository{db: db}
}

func (r *MariaCollectionRepository) Pin(ctx context.Context, actor, uri string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT IGNORE INTO pins (actor, uri, created_at) VALUES (?, ?, ?)`, actor, uri, at)
	return err
}

func (r *MariaCollectionRepository) Unpin(ctx context.Context, actor, uri string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM pins WHERE actor = ? AND uri = ?`, actor, uri)
	return err
}

func (r *MariaCollectionRepository) Pins(ctx context.Context, actor string) ([]apprepo.TimelineEntry, error) {
	return (&MariaStatusRepository{db: r.db}).entries(ctx,
		`SELECT uri, created_at, '' FROM pins WHERE actor = ? ORDER BY created_at DESC LIMIT 20`, actor)
}

func (r *MariaCollectionRepository) Bookmark(ctx context.Context, actor, uri string, at time.Time) error {
	_, err := r.db.ExecContext(ctx, `INSERT IGNORE INTO bookmarks (actor, uri, created_at) VALUES (?, ?, ?)`, actor, uri, at)
	return err
}

func (r *MariaCollectionRepository) Unbookmark(ctx context.Context, actor, uri string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM bookmarks WHERE actor = ? AND uri = ?`, actor, uri)
	return err
}

func (r *MariaCollectionRepository) Bookmarks(ctx context.Context, actor string, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	return (&MariaStatusRepository{db: r.db}).entries(ctx,
		`SELECT uri, created_at, '' FROM bookmarks WHERE actor = ? AND created_at < ? ORDER BY created_at DESC LIMIT ?`,
		actor, before, limit)
}
