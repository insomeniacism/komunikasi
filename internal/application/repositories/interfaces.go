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
	UpdateProfile(ctx context.Context, id, displayName, bio string, updatedAt time.Time) error
}

type PostRepository interface {
	Create(ctx context.Context, post *models.Post) error
	FindByID(ctx context.Context, id string) (*models.Post, error)
	ListPublic(ctx context.Context, limit int) ([]*models.Post, error)
	// ListByUserID returns a user's posts, newest first. When listedOnly is true
	// followers-only posts are excluded.
	ListByUserID(ctx context.Context, userID string, listedOnly bool, limit int) ([]*models.Post, error)
	Count(ctx context.Context) (int, error)
	FindByURI(ctx context.Context, uri string) (*models.Post, error)
	Delete(ctx context.Context, id string) error
}

type SessionRepository interface {
	Create(ctx context.Context, session *models.Session) error
	FindByToken(ctx context.Context, token string) (*models.Session, error)
	DeleteByToken(ctx context.Context, token string) error
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
}

type RemoteActorRepository interface {
	Upsert(ctx context.Context, a *models.RemoteActor) error
	FindByID(ctx context.Context, id string) (*models.RemoteActor, error)
	FindByKeyID(ctx context.Context, keyID string) (*models.RemoteActor, error)
	FindByAcct(ctx context.Context, username, domain string) (*models.RemoteActor, error)
	FindByIDs(ctx context.Context, ids []string) (map[string]*models.RemoteActor, error)
	Delete(ctx context.Context, id string) error
}

type FollowRepository interface {
	Upsert(ctx context.Context, f *models.Follow) error
	Find(ctx context.Context, follower, followee string) (*models.Follow, error)
	Delete(ctx context.Context, follower, followee string) error
	SetStatus(ctx context.Context, follower, followee, status string) error
	// ListFollowers/ListFollowing return accepted relationships, newest first.
	ListFollowers(ctx context.Context, followee string, limit, offset int) ([]string, error)
	ListFollowing(ctx context.Context, follower string, limit, offset int) ([]string, error)
	Counts(ctx context.Context, uri string) (followers, following int, err error)
	// RemoteFollowerInboxes returns distinct delivery inboxes of accepted remote followers.
	RemoteFollowerInboxes(ctx context.Context, followee string) ([]string, error)
	// LocalFollowers returns accepted followers whose URI starts with localPrefix.
	LocalFollowers(ctx context.Context, followee, localPrefix string) ([]string, error)
	DeleteAllFor(ctx context.Context, uri string) error
}

type RemoteNoteRepository interface {
	Upsert(ctx context.Context, n *models.RemoteNote) error
	Find(ctx context.Context, uri string) (*models.RemoteNote, error)
	Delete(ctx context.Context, uri, actor string) error
	DeleteByActor(ctx context.Context, actor string) error
}

type InteractionRepository interface {
	Add(ctx context.Context, typ, actor, object, activityID string) error
	Remove(ctx context.Context, typ, actor, object string) error
	Find(ctx context.Context, typ, actor, object string) (activityID string, err error)
	// RemoveByActivity deletes the interaction created by activityID and returns it.
	RemoveByActivity(ctx context.Context, activityID, actor string) (typ, object string, err error)
	DeleteByActor(ctx context.Context, actor string) error
}

type NotificationRepository interface {
	Create(ctx context.Context, n *models.RawNotification) error
	List(ctx context.Context, userID string, beforeID int64, limit int) ([]*models.RawNotification, error)
	UnreadCount(ctx context.Context, userID string) (int, error)
	MarkAllRead(ctx context.Context, userID string, now time.Time) error
	// DeleteFor removes notifications about an object (any actor when actor is empty)
	// or, when object is empty, everything caused by the actor.
	DeleteFor(ctx context.Context, actor, object string) error
}

type DeliveryRepository interface {
	Enqueue(ctx context.Context, userID string, inboxes []string, payload []byte, now time.Time) error
	Due(ctx context.Context, now time.Time, limit int) ([]*models.Delivery, error)
	Delete(ctx context.Context, id int64) error
	Reschedule(ctx context.Context, id int64, attempts int, next time.Time, lastErr string) error
}

// TimelineEntry points at a status, optionally boosted by another actor.
type TimelineEntry struct {
	URI       string
	SortAt    time.Time
	BoostedBy string
}

// StatusRepository is the read side that hydrates local posts and remote notes.
type StatusRepository interface {
	// ByURIs hydrates statuses; viewer (actor URI, may be empty) sets liked/boosted.
	ByURIs(ctx context.Context, uris []string, viewer string) (map[string]*models.Status, error)
	// Home returns entries authored or boosted by viewer or the accounts it follows.
	Home(ctx context.Context, viewer string, before time.Time, limit int) ([]TimelineEntry, error)
	// Public returns public statuses; localOnly restricts to this server.
	Public(ctx context.Context, localOnly bool, before time.Time, limit int) ([]TimelineEntry, error)
	// ByAuthor returns statuses by an actor (local or remote) with the given visibilities.
	ByAuthor(ctx context.Context, actor string, visibilities []string, before time.Time, limit int) ([]TimelineEntry, error)
	Replies(ctx context.Context, uri string, limit int) ([]string, error)
	// Authors hydrates display info for actor URIs (local and remote).
	Authors(ctx context.Context, uris []string) (map[string]models.Author, error)
}
