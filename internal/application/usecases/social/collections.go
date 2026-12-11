package social

import (
	"context"
	"fmt"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

const maxPins = 5

func (s *Service) featuredURI(username string) string {
	return s.ActorURI(username) + "/collections/featured"
}

// Pin features one of the viewer's own public or unlisted statuses on their profile.
func (s *Service) Pin(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	me := s.ActorURI(viewer.Username)
	if !st.Local || st.Author.URI != me {
		return nil, fmt.Errorf("%w: only your own statuses can be pinned", domerrors.ErrForbidden)
	}
	if !boostable(st.Visibility) {
		return nil, fmt.Errorf("%w: only public and unlisted statuses can be pinned", domerrors.ErrValidation)
	}
	if st.Pinned {
		return st, nil
	}
	pins, err := s.Collections.Pins(ctx, me)
	if err != nil {
		return nil, err
	}
	if len(pins) >= maxPins {
		return nil, fmt.Errorf("%w: you can pin at most %d statuses", domerrors.ErrValidation, maxPins)
	}
	if err := s.Collections.Pin(ctx, me, st.URI, s.now()); err != nil {
		return nil, err
	}
	s.federateFeatured(ctx, viewer, "Add", st.URI)
	return s.Status(ctx, viewer, uri)
}

func (s *Service) Unpin(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	if !st.Pinned || st.Author.URI != s.ActorURI(viewer.Username) {
		return st, nil
	}
	if err := s.Collections.Unpin(ctx, st.Author.URI, st.URI); err != nil {
		return nil, err
	}
	s.federateFeatured(ctx, viewer, "Remove", st.URI)
	return s.Status(ctx, viewer, uri)
}

// federateFeatured sends Add/Remove for the featured collection to followers.
func (s *Service) federateFeatured(ctx context.Context, viewer *models.User, typ, uri string) {
	activity := s.wrap(viewer.Username, typ, uri, []string{asPublic}, []string{s.followersURI(viewer.Username)})
	activity["target"] = s.featuredURI(viewer.Username)
	s.deliver(ctx, viewer, activity, s.followerInboxes(ctx, viewer))
}

// PinnedStatuses returns the statuses an actor (local) pinned, visible to viewer.
func (s *Service) PinnedStatuses(ctx context.Context, viewer *models.User, actor string) ([]*models.Status, error) {
	if !s.isLocalURI(actor) {
		return []*models.Status{}, nil
	}
	entries, err := s.Collections.Pins(ctx, actor)
	if err != nil {
		return nil, err
	}
	out, err := s.hydrate(ctx, viewer, entries)
	if err != nil {
		return nil, err
	}
	for _, st := range out {
		st.BoostedBy = nil
	}
	return out, nil
}

// FeaturedCollection is the ActivityPub collection of a user's pinned notes.
func (s *Service) FeaturedCollection(ctx context.Context, u *models.User) (Activity, error) {
	entries, err := s.Collections.Pins(ctx, s.ActorURI(u.Username))
	if err != nil {
		return nil, err
	}
	items := make([]Activity, 0, len(entries))
	for _, e := range entries {
		p, err := s.Posts.FindByURI(ctx, e.URI)
		if err != nil || !p.IsListed() {
			continue
		}
		note := s.NoteDocument(ctx, p)
		delete(note, "@context")
		items = append(items, note)
	}
	return Activity{
		"@context":     asContext,
		"id":           s.featuredURI(u.Username),
		"type":         "OrderedCollection",
		"totalItems":   len(items),
		"orderedItems": items,
	}, nil
}

func (s *Service) Bookmark(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	if err := s.Collections.Bookmark(ctx, s.ActorURI(viewer.Username), st.URI, s.now()); err != nil {
		return nil, err
	}
	return s.Status(ctx, viewer, uri)
}

func (s *Service) Unbookmark(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	if err := s.Collections.Unbookmark(ctx, s.ActorURI(viewer.Username), uri); err != nil {
		return nil, err
	}
	return s.Status(ctx, viewer, uri)
}

// Bookmarks lists the viewer's bookmarks, most recently saved first.
func (s *Service) Bookmarks(ctx context.Context, viewer *models.User, before time.Time, limit int) ([]*models.Status, error) {
	entries, err := s.Collections.Bookmarks(ctx, s.ActorURI(viewer.Username), beforeOrNow(before), pageSize(limit))
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, viewer, entries)
}
