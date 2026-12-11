package social

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// Account is a profile (local or remote) as shown to a viewer.
type Account struct {
	Author       models.Author        `json:"author"`
	Bio          string               `json:"bio"`
	CreatedAt    time.Time            `json:"created_at,omitzero"`
	Relationship *models.Relationship `json:"relationship"`
	Statuses     []*models.Status     `json:"statuses"`
	Pinned       []*models.Status     `json:"pinned"`
	Self         bool                 `json:"self"`
	Locked       bool                 `json:"locked"`
}

const outboxRefreshTTL = 10 * time.Minute

// Account resolves acct ("user" or "user@domain") with relationship and recent statuses.
// Remote accounts require a signed-in viewer (fetches are signed with their key).
func (s *Service) Account(ctx context.Context, viewer *models.User, acct string, before time.Time) (*Account, error) {
	if _, domain, ok := federation.ParseAcct(acct); ok && !s.isLocalDomain(domain) && viewer == nil {
		return nil, fmt.Errorf("%w: sign in to view remote accounts", domerrors.ErrUnauthorized)
	}
	t, err := s.resolveTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	out := &Account{}
	if t.User != nil {
		out.Author = s.localAuthor(t.User)
		out.Bio = t.User.Bio
		out.CreatedAt = t.User.CreatedAt
		out.Locked = t.User.Locked
	} else {
		out.Author = authorFromRemote(t.Remote)
		out.Bio = t.Remote.Bio
		out.Locked = t.Remote.Locked
		if before.IsZero() {
			s.refreshOutbox(ctx, viewer, t.Remote)
		}
	}
	out.Self = viewer != nil && t.URI == s.ActorURI(viewer.Username)
	if out.Relationship, err = s.Relationship(ctx, viewer, t.URI); err != nil {
		return nil, err
	}

	visibilities := []string{models.VisibilityPublic, models.VisibilityUnlisted}
	if out.Self || out.Relationship.Following {
		visibilities = append(visibilities, models.VisibilityFollowers)
	}
	entries, err := s.Statuses.ByAuthor(ctx, t.URI, visibilities, beforeOrNow(before), defaultPage)
	if err != nil {
		return nil, err
	}
	if out.Statuses, err = s.hydrate(ctx, viewer, entries); err != nil {
		return nil, err
	}
	out.Pinned = []*models.Status{}
	if before.IsZero() && s.Collections != nil {
		if out.Pinned, err = s.PinnedStatuses(ctx, viewer, t.URI); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// backfillAfterFollow stores the followee's recent posts once a follow is
// accepted, so the home timeline is not empty until they post again.
func (s *Service) backfillAfterFollow(ctx context.Context, follower, followee string) {
	user, err := s.localUser(ctx, follower)
	if err != nil {
		return
	}
	a, err := s.Actors.FindByID(ctx, followee)
	if err != nil {
		return
	}
	if s.Cache != nil {
		_ = s.Cache.Delete(ctx, "outbox:fetched:"+a.ID)
	}
	go func() {
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		s.refreshOutbox(bctx, user, a)
	}()
}

// refreshOutbox stores recent public notes from a remote outbox (rate-limited via cache).
func (s *Service) refreshOutbox(ctx context.Context, viewer *models.User, a *models.RemoteActor) {
	if a.OutboxURL == "" {
		return
	}
	key := "outbox:fetched:" + a.ID
	if s.Cache != nil {
		if v, err := s.Cache.Get(ctx, key); err == nil && v != "" {
			return
		}
		_ = s.Cache.Set(ctx, key, "1", outboxRefreshTTL)
	}
	signer := s.signer(viewer)
	var outbox struct {
		OrderedItems []json.RawMessage `json:"orderedItems"`
		Items        []json.RawMessage `json:"items"`
		First        json.RawMessage   `json:"first"`
	}
	if err := s.Fetcher.GetJSON(ctx, a.OutboxURL, acceptAS, signer, &outbox); err != nil {
		return
	}
	items := append(outbox.OrderedItems, outbox.Items...)
	if len(items) == 0 && len(outbox.First) > 0 {
		var page struct {
			OrderedItems []json.RawMessage `json:"orderedItems"`
			Items        []json.RawMessage `json:"items"`
		}
		if federation.IsObject(outbox.First) {
			_ = json.Unmarshal(outbox.First, &page)
		} else if u := federation.FirstURL(outbox.First, ""); u != "" {
			_ = s.Fetcher.GetJSON(ctx, u, acceptAS, signer, &page)
		}
		items = append(page.OrderedItems, page.Items...)
	}
	for i, raw := range items {
		if i >= 30 {
			break
		}
		var act incoming
		if json.Unmarshal(raw, &act) != nil || act.Type != "Create" || !federation.IsObject(act.Object) {
			continue
		}
		var doc noteDoc
		if json.Unmarshal(act.Object, &doc) != nil {
			continue
		}
		if note, _ := doc.toRemoteNote(); note != nil && note.Actor == a.ID {
			_ = s.storeNote(ctx, note, nil)
		}
	}
}

// LookupAcct resolves a handle for search; local handles return the username only.
func (s *Service) LookupAcct(ctx context.Context, viewer *models.User, acct string) (*models.Author, error) {
	t, err := s.resolveTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	if t.User != nil {
		a := s.localAuthor(t.User)
		return &a, nil
	}
	a := authorFromRemote(t.Remote)
	return &a, nil
}

// ---- notifications ---------------------------------------------------------

func (s *Service) Notifications(ctx context.Context, viewer *models.User, beforeID int64, limit int) ([]*models.Notification, error) {
	raw, err := s.Deps.Notifications.List(ctx, viewer.ID, beforeID, pageSize(limit))
	if err != nil {
		return nil, err
	}
	var actors []string
	var entries []repositories.TimelineEntry
	for _, n := range raw {
		actors = append(actors, n.Actor)
		if n.Object != "" {
			entries = append(entries, repositories.TimelineEntry{URI: n.Object})
		}
	}
	authors, err := s.Statuses.Authors(ctx, actors)
	if err != nil {
		return nil, err
	}
	statuses, err := s.hydrate(ctx, viewer, entries)
	if err != nil {
		return nil, err
	}
	byURI := make(map[string]*models.Status, len(statuses))
	for _, st := range statuses {
		byURI[st.URI] = st
	}
	hidden := s.hiddenFor(ctx, viewer)
	out := make([]*models.Notification, 0, len(raw))
	for _, n := range raw {
		if hidden[n.Actor] {
			continue
		}
		item := &models.Notification{ID: n.ID, Type: n.Type, Actor: authors[n.Actor], Emoji: n.Extra, CreatedAt: n.CreatedAt, Read: n.Read}
		if n.Object != "" {
			item.Status = byURI[n.Object]
			if item.Status == nil {
				continue // deleted or no longer visible
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) UnreadNotifications(ctx context.Context, viewer *models.User) (int, error) {
	return s.Deps.Notifications.UnreadCount(ctx, viewer.ID)
}

func (s *Service) MarkNotificationsRead(ctx context.Context, viewer *models.User) error {
	return s.Deps.Notifications.MarkAllRead(ctx, viewer.ID, s.now())
}

// ---- profile ---------------------------------------------------------------

const (
	maxDisplayName = 64
	maxBio         = 300
)

// UpdateProfile changes display name and bio and federates an Update.
func (s *Service) UpdateProfile(ctx context.Context, viewer *models.User, displayName, bio string, locked *bool) (*models.User, error) {
	displayName = strings.TrimSpace(displayName)
	bio = strings.TrimSpace(bio)
	if displayName == "" {
		displayName = viewer.Username
	}
	if utf8.RuneCountInString(displayName) > maxDisplayName || utf8.RuneCountInString(bio) > maxBio {
		return nil, fmt.Errorf("%w: display name max %d and bio max %d characters", domerrors.ErrValidation, maxDisplayName, maxBio)
	}
	now := s.now()
	if err := s.Users.UpdateProfile(ctx, viewer.ID, displayName, bio, now); err != nil {
		return nil, err
	}
	updated := *viewer
	updated.DisplayName, updated.Bio, updated.UpdatedAt = displayName, bio, now
	if locked != nil && *locked != viewer.Locked {
		if err := s.Users.SetLocked(ctx, viewer.ID, *locked); err != nil {
			return nil, err
		}
		updated.Locked = *locked
	}
	s.PublishProfile(ctx, &updated)
	return &updated, nil
}

// PublishProfile federates the user's current actor document to followers.
func (s *Service) PublishProfile(ctx context.Context, u *models.User) {
	s.deliver(ctx, u, s.wrap(u.Username, "Update", s.ActorObject(u), []string{asPublic}, nil), s.followerInboxes(ctx, u))
}

func (s *Service) localAuthor(u *models.User) models.Author {
	return models.Author{URI: s.ActorURI(u.Username), Username: u.Username, Acct: u.Username,
		DisplayName: u.DisplayName, Local: true, Avatar: u.AvatarURL}
}

// withAttachments loads attachments (and polls with current counts) for local posts.
func (s *Service) withAttachments(ctx context.Context, posts ...*models.Post) {
	if s.Attachments == nil {
		return
	}
	if s.Statuses != nil {
		uris := make([]string, 0, len(posts))
		for _, p := range posts {
			uris = append(uris, p.URI)
		}
		if byURI, err := s.Statuses.ByURIs(ctx, uris, ""); err == nil {
			for _, p := range posts {
				if st := byURI[p.URI]; st != nil && st.Poll != nil {
					p.Poll = st.Poll
				}
			}
		}
	}
	uris := make([]string, 0, len(posts))
	for _, p := range posts {
		if p.Attachments == nil {
			uris = append(uris, p.URI)
		}
	}
	byURI, err := s.Attachments.ForStatuses(ctx, uris)
	if err != nil {
		s.Logger.Warn("attachments_load_failed", "error", err)
		return
	}
	for _, p := range posts {
		if p.Attachments == nil {
			p.Attachments = byURI[p.URI]
		}
	}
}

// ---- ActivityPub documents for local users ---------------------------------

// NoteDocument is the standalone Note served at a post's URI.
func (s *Service) NoteDocument(ctx context.Context, p *models.Post) Activity {
	s.withAttachments(ctx, p)
	note := s.NoteObject(p)
	note["@context"] = asContext
	return note
}

// OutboxItems returns Create activities for the user's public and unlisted posts.
func (s *Service) OutboxItems(ctx context.Context, u *models.User, limit int) ([]Activity, error) {
	posts, err := s.Posts.ListByUserID(ctx, u.ID, true, pageSize(limit))
	if err != nil {
		return nil, err
	}
	s.withAttachments(ctx, posts...)
	out := make([]Activity, 0, len(posts))
	for _, p := range posts {
		note := s.NoteObject(p)
		out = append(out, Activity{
			"id": p.URI + "/activity", "type": "Create", "actor": s.ActorURI(u.Username),
			"published": note["published"], "to": note["to"], "cc": note["cc"], "object": note,
		})
	}
	return out, nil
}

// CollectionItems returns the total and first page of followers/following URIs.
func (s *Service) CollectionItems(ctx context.Context, u *models.User, followers bool) (int, []string, error) {
	uri := s.ActorURI(u.Username)
	followersCount, followingCount, err := s.Follows.Counts(ctx, uri)
	if err != nil {
		return 0, nil, err
	}
	if followers {
		items, err := s.Follows.ListFollowers(ctx, uri, 100, 0)
		return followersCount, items, err
	}
	items, err := s.Follows.ListFollowing(ctx, uri, 100, 0)
	return followingCount, items, err
}
