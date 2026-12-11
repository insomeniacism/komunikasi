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
	SetLocked(ctx context.Context, id string, locked bool) error
	SetAvatar(ctx context.Context, id, url string) error
}

// AttachmentRepository stores media metadata for local uploads and remote notes.
type AttachmentRepository interface {
	Create(ctx context.Context, a *models.Attachment) error
	// FindUnattached returns the user's uploads with these ids that are not yet in a status.
	FindUnattached(ctx context.Context, userID string, ids []string) ([]*models.Attachment, error)
	// Attach links uploads to a status, keeping the given order.
	Attach(ctx context.Context, ids []string, statusURI string) error
	UpdateDescription(ctx context.Context, userID, id, description string) error
	ForStatuses(ctx context.Context, uris []string) (map[string][]models.Attachment, error)
	// ReplaceRemote stores the attachments of a remote note, replacing older ones.
	ReplaceRemote(ctx context.Context, statusURI string, list []models.Attachment) error
	// DeleteForStatus removes a status's attachments and returns local file names.
	DeleteForStatus(ctx context.Context, uri string) ([]string, error)
	// Orphans returns local uploads never attached and created before t.
	Orphans(ctx context.Context, before time.Time, limit int) ([]*models.Attachment, error)
	Delete(ctx context.Context, id string) error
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
	// Update stores edited content, warning, sensitivity and mentions of a post.
	Update(ctx context.Context, p *models.Post) error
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
	// ListRequests returns pending followers of followee, newest first.
	ListRequests(ctx context.Context, followee string, limit int) ([]string, error)
}

// ModerationRepository stores blocks, mutes and reports (actors are URIs).
type ModerationRepository interface {
	Block(ctx context.Context, actor, target, activityID string, now time.Time) error
	// Unblock removes the block and returns the Block activity id (may be empty).
	Unblock(ctx context.Context, actor, target string) (string, error)
	Blocked(ctx context.Context, actor, target string) (bool, error)
	ListBlocks(ctx context.Context, actor string, limit int) ([]string, error)
	Mute(ctx context.Context, actor, target string, now time.Time) error
	Unmute(ctx context.Context, actor, target string) error
	Muted(ctx context.Context, actor, target string) (bool, error)
	ListMutes(ctx context.Context, actor string, limit int) ([]string, error)
	// Hidden returns actors viewer should not see: blocked by or blocking viewer, or muted.
	Hidden(ctx context.Context, viewer string) (map[string]bool, error)
	// Hides reports whether actor is hidden from viewer (see Hidden).
	Hides(ctx context.Context, viewer, actor string) (bool, error)
	CreateReport(ctx context.Context, r *models.Report) error
	ListReports(ctx context.Context, open bool, limit int) ([]*models.Report, error)
	ResolveReport(ctx context.Context, id int64, now time.Time) error
}

// MetaRepository stores per-status hashtags and explicit recipients.
type MetaRepository interface {
	SetRecipients(ctx context.Context, uri string, actors []string) error
	IsRecipient(ctx context.Context, uri, actor string) (bool, error)
	SetTags(ctx context.Context, uri string, tags []string, at time.Time) error
	// DeleteStatus removes tags, recipients, interactions and notifications of a status.
	DeleteStatus(ctx context.Context, uri string) error
	TrendingTags(ctx context.Context, since time.Time, limit int) ([]models.TagCount, error)
	SearchTags(ctx context.Context, prefix string, limit int) ([]models.TagCount, error)
	// AddEdit records an earlier version of an edited status; Edits lists them oldest first.
	AddEdit(ctx context.Context, uri string, e models.StatusEdit) error
	Edits(ctx context.Context, uri string) ([]models.StatusEdit, error)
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

// AdminRepository stores instance-wide settings and moderation state.
type AdminRepository interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error

	DomainBlocks(ctx context.Context) ([]models.DomainBlock, error)
	AddDomainBlock(ctx context.Context, b models.DomainBlock) error
	RemoveDomainBlock(ctx context.Context, domain string) error
	// PurgeDomain removes follows, remote content and interactions of actors on domain.
	PurgeDomain(ctx context.Context, domain string) error

	Relays(ctx context.Context) ([]models.Relay, error)
	FindRelay(ctx context.Context, actor string) (*models.Relay, error)
	SaveRelay(ctx context.Context, r models.Relay) error
	SetRelayState(ctx context.Context, actor, state string) error
	RemoveRelay(ctx context.Context, actor string) error

	ListUsers(ctx context.Context, query string, limit int) ([]models.AdminUser, error)
	SetRole(ctx context.Context, userID, role string) error
	// SetSuspended suspends (non-nil time) or reinstates a user; suspending ends sessions.
	SetSuspended(ctx context.Context, userID string, at *time.Time) error
	// FirstUser reports whether there are no users yet.
	CountAdmins(ctx context.Context) (int, error)
}

// OAuthRepository stores client apps, authorization codes and access tokens.
type OAuthRepository interface {
	CreateApp(ctx context.Context, a *models.OAuthApp) error
	FindApp(ctx context.Context, clientID string) (*models.OAuthApp, error)
	CreateCode(ctx context.Context, c *models.OAuthCode) error
	// TakeCode returns and deletes a code (single use).
	TakeCode(ctx context.Context, codeHash string) (*models.OAuthCode, error)
	CreateToken(ctx context.Context, t *models.OAuthToken) error
	FindToken(ctx context.Context, tokenHash string) (*models.OAuthToken, error)
	DeleteToken(ctx context.Context, tokenHash, clientID string) error
	DeleteTokensForUser(ctx context.Context, userID string) error
}

// IDItem asks for the client id of key (a URI, or a reblog key) created at At.
type IDItem struct {
	Key     string
	URI     string
	Booster string
	At      time.Time
}

// ClientIDRepository assigns stable, time-ordered numeric ids to URIs for the client API.
type ClientIDRepository interface {
	IDs(ctx context.Context, items []IDItem) (map[string]string, error)
	Resolve(ctx context.Context, id string) (*models.ClientID, error)
	// ResolveKey finds the id already assigned to key.
	ResolveKey(ctx context.Context, key string) (string, error)
}

// ReactionRepository stores emoji reactions (actors and objects are URIs).
type ReactionRepository interface {
	Add(ctx context.Context, object, actor, emoji, activityID string) error
	// Remove deletes a reaction and returns its activity id.
	Remove(ctx context.Context, object, actor, emoji string) (string, error)
	RemoveByActivity(ctx context.Context, activityID, actor string) error
	DeleteByActor(ctx context.Context, actor string) error
}

// PollRepository stores polls and votes.
type PollRepository interface {
	// Save creates or updates a poll (options with counts for remote polls).
	Save(ctx context.Context, p *models.Poll) error
	Find(ctx context.Context, uri string) (*models.Poll, error)
	Vote(ctx context.Context, uri, actor string, choices []int, now time.Time) error
	HasVoted(ctx context.Context, uri, actor string) (bool, error)
	// AddRemoteVotes optimistically bumps stored counts of a remote poll.
	AddRemoteVotes(ctx context.Context, uri string, choices []int) error
}

// TimelineEntry points at a status, optionally boosted by another actor.
type TimelineEntry struct {
	URI       string
	SortAt    time.Time
	BoostedBy string
}

// CollectionRepository stores pinned (per author) and bookmarked (per viewer) statuses.
type CollectionRepository interface {
	Pin(ctx context.Context, actor, uri string, at time.Time) error
	Unpin(ctx context.Context, actor, uri string) error
	// Pins returns an actor's pinned statuses, newest pin first.
	Pins(ctx context.Context, actor string) ([]TimelineEntry, error)
	Bookmark(ctx context.Context, actor, uri string, at time.Time) error
	Unbookmark(ctx context.Context, actor, uri string) error
	Bookmarks(ctx context.Context, actor string, before time.Time, limit int) ([]TimelineEntry, error)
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
	// Tag returns public statuses carrying a hashtag.
	Tag(ctx context.Context, tag string, before time.Time, limit int) ([]TimelineEntry, error)
	// Direct returns direct statuses written by or addressed to viewer.
	Direct(ctx context.Context, viewer string, before time.Time, limit int) ([]TimelineEntry, error)
	SearchStatuses(ctx context.Context, q string, limit int) ([]TimelineEntry, error)
	SearchAccounts(ctx context.Context, q string, limit int) ([]models.Author, error)
}
