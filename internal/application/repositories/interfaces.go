package repositories

import (
	"context"
	"time"

	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type UserRepository interface {
	Create(ctx context.Context, user *models.User) error
	FindByUsername(ctx context.Context, username string) (*models.User, error)
	FindByID(ctx context.Context, id string) (*models.User, error)
	Count(ctx context.Context) (int, error)
}

type PostRepository interface {
	Create(ctx context.Context, post *models.Post) error
	FindByID(ctx context.Context, id string) (*models.Post, error)
	ListPublic(ctx context.Context, limit int) ([]*models.Post, error)
	// ListByUserID returns a user's posts, newest first. When listedOnly is true
	// followers-only posts are excluded.
	ListByUserID(ctx context.Context, userID string, listedOnly bool, limit int) ([]*models.Post, error)
	Count(ctx context.Context) (int, error)
}

type SessionRepository interface {
	Create(ctx context.Context, session *models.Session) error
	FindByToken(ctx context.Context, token string) (*models.Session, error)
	DeleteByToken(ctx context.Context, token string) error
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
}
