// Package social implements the social graph and ActivityPub federation:
// follows, inbox processing, delivery, timelines, interactions and notifications.
package social

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/services"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

const (
	asPublic      = "https://www.w3.org/ns/activitystreams#Public"
	asContext     = "https://www.w3.org/ns/activitystreams"
	acceptAS      = `application/activity+json, application/ld+json; profile="https://www.w3.org/ns/activitystreams"`
	actorCacheTTL = 24 * time.Hour
)

type Deps struct {
	Users         repositories.UserRepository
	Posts         repositories.PostRepository
	Actors        repositories.RemoteActorRepository
	Follows       repositories.FollowRepository
	Notes         repositories.RemoteNoteRepository
	Interactions  repositories.InteractionRepository
	Notifications repositories.NotificationRepository
	Deliveries    repositories.DeliveryRepository
	Statuses      repositories.StatusRepository
	Moderation    repositories.ModerationRepository
	Meta          repositories.MetaRepository
	Attachments   repositories.AttachmentRepository
	Reactions     repositories.ReactionRepository
	Polls         repositories.PollRepository
	Collections   repositories.CollectionRepository
	Admin         repositories.AdminRepository
	Fetcher       services.RemoteFetcher
	Deliverer     services.ActivityDeliverer
	Cache         services.CacheService
	Logger        *slog.Logger
	// HostDomain serves actors (https://HostDomain/users/x); AccountDomain is used in handles.
	HostDomain    string
	AccountDomain string
	// Keys of the instance actor (/actor), used for relays and forwarded reports.
	InstancePublicKey  string
	InstancePrivateKey string
}

type Service struct {
	Deps
	now func() time.Time

	blockMu   sync.Mutex
	blocked   map[string]bool
	blockedAt time.Time
}

func NewService(d Deps) *Service {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	return &Service{Deps: d, now: func() time.Time { return time.Now().UTC() }}
}

// ---- identities ------------------------------------------------------------

func (s *Service) localPrefix() string { return "https://" + s.HostDomain + "/users/" }

// ActorURI is the ActivityPub id of a local user.
func (s *Service) ActorURI(username string) string { return s.localPrefix() + username }

// LocalUsername returns the username if uri is a local actor.
func (s *Service) LocalUsername(uri string) (string, bool) {
	if !strings.HasPrefix(uri, s.localPrefix()) {
		return "", false
	}
	name := strings.TrimPrefix(uri, s.localPrefix())
	if name == "" || strings.ContainsAny(name, "/#?") {
		return "", false
	}
	return name, true
}

func (s *Service) isLocalDomain(domain string) bool {
	return strings.EqualFold(domain, s.HostDomain) || strings.EqualFold(domain, s.AccountDomain)
}

func (s *Service) isLocalURI(uri string) bool {
	return strings.HasPrefix(uri, "https://"+s.HostDomain+"/")
}

func (s *Service) signer(u *models.User) *services.Signer {
	if u == nil {
		return nil
	}
	if u.ID == InstanceUserID {
		return &services.Signer{KeyID: s.InstanceActorURI() + "#main-key", PrivateKeyPEM: u.PrivateKeyPEM}
	}
	return &services.Signer{KeyID: s.ActorURI(u.Username) + "#main-key", PrivateKeyPEM: u.PrivateKeyPEM}
}

func (s *Service) followersURI(username string) string { return s.ActorURI(username) + "/followers" }

func (s *Service) newActivityID(username string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return s.ActorURI(username) + "#activities/" + hex.EncodeToString(b)
}

// localUser loads a local user from an actor URI.
func (s *Service) localUser(ctx context.Context, uri string) (*models.User, error) {
	name, ok := s.LocalUsername(uri)
	if !ok {
		return nil, errNotLocal
	}
	return s.Users.FindByUsername(ctx, name)
}

func (s *Service) notify(ctx context.Context, userID, typ, actor, object string) {
	if u, err := s.Users.FindByID(ctx, userID); err == nil {
		if hidden, _ := s.Moderation.Hides(ctx, s.ActorURI(u.Username), actor); hidden {
			return // blocked or muted
		}
	}
	if err := s.Deps.Notifications.Create(ctx, &models.RawNotification{
		UserID: userID, Type: typ, Actor: actor, Object: object, CreatedAt: s.now(),
	}); err != nil {
		s.Logger.Warn("notification_failed", "error", err, "type", typ)
	}
}
