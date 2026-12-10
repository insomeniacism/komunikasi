package social

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// target is a resolved account: either local (User) or remote (Remote).
type target struct {
	URI    string
	User   *models.User
	Remote *models.RemoteActor
}

// resolveTarget accepts "user", "@user", "user@domain" or an actor URI.
func (s *Service) resolveTarget(ctx context.Context, viewer *models.User, acct string) (*target, error) {
	acct = strings.TrimSpace(acct)
	if strings.HasPrefix(acct, "https://") {
		if name, ok := s.LocalUsername(acct); ok {
			acct = name
		} else {
			a, err := s.ResolveActor(ctx, acct, s.signer(viewer), false)
			if err != nil {
				return nil, err
			}
			return &target{URI: a.ID, Remote: a}, nil
		}
	}
	if user, domain, ok := federation.ParseAcct(acct); ok && !s.isLocalDomain(domain) {
		a, err := s.ResolveAcct(ctx, user, domain, s.signer(viewer))
		if err != nil {
			return nil, err
		}
		return &target{URI: a.ID, Remote: a}, nil
	} else if ok {
		acct = user
	}
	u, err := s.Users.FindByUsername(ctx, strings.ToLower(strings.TrimPrefix(acct, "@")))
	if err != nil {
		return nil, err
	}
	return &target{URI: s.ActorURI(u.Username), User: u}, nil
}

// Follow makes viewer follow acct. Local follows are accepted immediately;
// remote follows stay pending until the remote server sends Accept.
func (s *Service) Follow(ctx context.Context, viewer *models.User, acct string) (*models.Relationship, error) {
	t, err := s.resolveTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	me := s.ActorURI(viewer.Username)
	if t.URI == me {
		return nil, fmt.Errorf("%w: you cannot follow yourself", domerrors.ErrValidation)
	}
	if f, err := s.Follows.Find(ctx, me, t.URI); err == nil && (f.Status == models.FollowAccepted || t.User != nil) {
		return s.Relationship(ctx, viewer, t.URI)
	}
	if s.blockedEither(ctx, me, t.URI) {
		return nil, fmt.Errorf("%w: this account is blocked", domerrors.ErrForbidden)
	}

	if t.User != nil {
		status, kind := models.FollowAccepted, models.NotifyFollow
		if t.User.Locked {
			status, kind = models.FollowPending, models.NotifyRequest
		}
		if err := s.Follows.Upsert(ctx, &models.Follow{Follower: me, Followee: t.URI, Status: status, CreatedAt: s.now()}); err != nil {
			return nil, err
		}
		s.notify(ctx, t.User.ID, kind, me, "")
		return s.Relationship(ctx, viewer, t.URI)
	}

	activity := s.wrap(viewer.Username, "Follow", t.URI, []string{t.URI}, nil)
	if err := s.Follows.Upsert(ctx, &models.Follow{
		Follower: me, Followee: t.URI, Status: models.FollowPending,
		ActivityID: activity["id"].(string), CreatedAt: s.now(),
	}); err != nil {
		return nil, err
	}
	s.deliver(ctx, viewer, activity, []string{t.Remote.InboxURL})
	return s.Relationship(ctx, viewer, t.URI)
}

// Unfollow removes the follow (and cancels pending requests).
func (s *Service) Unfollow(ctx context.Context, viewer *models.User, acct string) (*models.Relationship, error) {
	t, err := s.resolveTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	me := s.ActorURI(viewer.Username)
	f, err := s.Follows.Find(ctx, me, t.URI)
	if errors.Is(err, domerrors.ErrNotFound) {
		return s.Relationship(ctx, viewer, t.URI)
	} else if err != nil {
		return nil, err
	}
	if err := s.Follows.Delete(ctx, me, t.URI); err != nil {
		return nil, err
	}
	s.undoFollow(ctx, viewer, t, f)
	return s.Relationship(ctx, viewer, t.URI)
}

// undoFollow tells a remote server that viewer no longer follows t.
func (s *Service) undoFollow(ctx context.Context, viewer *models.User, t *target, f *models.Follow) {
	if t.Remote == nil {
		return
	}
	me := s.ActorURI(viewer.Username)
	follow := Activity{"id": f.ActivityID, "type": "Follow", "actor": me, "object": t.URI}
	if f.ActivityID == "" {
		delete(follow, "id")
	}
	s.deliver(ctx, viewer, s.wrap(viewer.Username, "Undo", follow, []string{t.URI}, nil), []string{t.Remote.InboxURL})
}

func (s *Service) blockedEither(ctx context.Context, a, b string) bool {
	x, _ := s.Moderation.Blocked(ctx, a, b)
	y, _ := s.Moderation.Blocked(ctx, b, a)
	return x || y
}

// Relationship describes how viewer (may be nil) relates to the actor at uri.
func (s *Service) Relationship(ctx context.Context, viewer *models.User, uri string) (*models.Relationship, error) {
	rel := &models.Relationship{URI: uri}
	var err error
	if rel.Followers, rel.FollowingCnt, err = s.Follows.Counts(ctx, uri); err != nil {
		return nil, err
	}
	if viewer == nil {
		return rel, nil
	}
	me := s.ActorURI(viewer.Username)
	if f, err := s.Follows.Find(ctx, me, uri); err == nil {
		rel.Following = f.Status == models.FollowAccepted
		rel.Requested = f.Status == models.FollowPending
	}
	if f, err := s.Follows.Find(ctx, uri, me); err == nil {
		rel.FollowedBy = f.Status == models.FollowAccepted
	}
	rel.Blocking, _ = s.Moderation.Blocked(ctx, me, uri)
	rel.BlockedBy, _ = s.Moderation.Blocked(ctx, uri, me)
	rel.Muting, _ = s.Moderation.Muted(ctx, me, uri)
	return rel, nil
}

// FollowList returns followers or following of acct, as known to this server.
func (s *Service) FollowList(ctx context.Context, viewer *models.User, acct string, followers bool, page int) ([]models.Author, error) {
	t, err := s.resolveTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	const perPage = 40
	if page < 1 {
		page = 1
	}
	var uris []string
	if followers {
		uris, err = s.Follows.ListFollowers(ctx, t.URI, perPage, (page-1)*perPage)
	} else {
		uris, err = s.Follows.ListFollowing(ctx, t.URI, perPage, (page-1)*perPage)
	}
	if err != nil {
		return nil, err
	}
	authors, err := s.Statuses.Authors(ctx, uris)
	if err != nil {
		return nil, err
	}
	out := make([]models.Author, 0, len(uris))
	for _, u := range uris {
		if a, ok := authors[u]; ok {
			out = append(out, a)
		}
	}
	return out, nil
}

// isFollowing reports whether follower (actor URI) has an accepted follow on followee.
func (s *Service) isFollowing(ctx context.Context, follower, followee string) bool {
	f, err := s.Follows.Find(ctx, follower, followee)
	return err == nil && f.Status == models.FollowAccepted
}
