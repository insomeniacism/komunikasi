package social

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type incoming struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Actor   json.RawMessage `json:"actor"`
	Object  json.RawMessage `json:"object"`
	Content string          `json:"content"`
	// Misskey sends reactions as Like with this field.
	MisskeyReaction string `json:"_misskey_reaction"`
}

// innerObject is the minimal view of an embedded activity/object.
type innerObject struct {
	ID     string          `json:"id"`
	Type   string          `json:"type"`
	Actor  json.RawMessage `json:"actor"`
	Object json.RawMessage `json:"object"`
}

// objectRef returns the id of an object that may be a string or an embedded object.
func objectRef(raw json.RawMessage) string {
	return federation.FirstURL(raw, "")
}

func parseInner(raw json.RawMessage) innerObject {
	var o innerObject
	if federation.IsObject(raw) {
		_ = json.Unmarshal(raw, &o)
	} else {
		_ = json.Unmarshal(raw, &o.ID)
	}
	return o
}

// HandleInbox processes an activity whose HTTP signature was verified for signedBy.
func (s *Service) HandleInbox(ctx context.Context, signedBy string, body []byte) error {
	var act incoming
	if err := json.Unmarshal(body, &act); err != nil || act.Type == "" {
		return fmt.Errorf("%w: invalid activity", domerrors.ErrValidation)
	}
	actor := federation.FirstURL(act.Actor, "")
	if actor == "" || actor != signedBy {
		return fmt.Errorf("%w: activity actor does not match signature", domerrors.ErrUnauthorized)
	}
	if s.isLocalURI(actor) {
		return fmt.Errorf("%w: local actor", domerrors.ErrValidation)
	}
	if s.URIBlocked(ctx, actor) {
		return nil // federation with this domain is suspended
	}

	switch act.Type {
	case "Follow":
		return s.onFollow(ctx, actor, act)
	case "Undo":
		return s.onUndo(ctx, actor, act)
	case "Accept", "Reject":
		if s.onRelayResponse(ctx, actor, act.Type) {
			return nil
		}
		return s.onFollowResponse(ctx, actor, act)
	case "Flag":
		return s.onFlag(ctx, actor, act.Object, act.Content)
	case "Create":
		return s.onCreate(ctx, actor, act.Object)
	case "Update":
		return s.onUpdate(ctx, actor, act.Object)
	case "Delete":
		return s.onDelete(ctx, actor, act.Object)
	case "Like":
		if emoji := firstNonEmpty(act.MisskeyReaction, act.Content); emoji != "" {
			return s.onReaction(ctx, actor, act, emoji)
		}
		return s.onLike(ctx, actor, act)
	case "EmojiReact":
		return s.onReaction(ctx, actor, act, act.Content)
	case "Announce":
		return s.onAnnounce(ctx, actor, act)
	case "Block":
		return s.onBlock(ctx, actor, act)
	default:
		s.Logger.Debug("inbox_ignored", "type", act.Type, "actor", actor)
		return nil
	}
}

func (s *Service) onFollow(ctx context.Context, actor string, act incoming) error {
	target := objectRef(act.Object)
	user, err := s.localUser(ctx, target)
	if err != nil {
		return nil // not for us
	}
	remote, err := s.ResolveActor(ctx, actor, s.signer(user), false)
	if err != nil {
		return err
	}
	follow := Activity{"id": act.ID, "type": "Follow", "actor": actor, "object": target}
	if blocked, _ := s.Moderation.Blocked(ctx, target, actor); blocked {
		s.deliver(ctx, user, s.wrap(user.Username, "Reject", follow, []string{actor}, nil), []string{remote.InboxURL})
		return nil
	}
	existing, findErr := s.Follows.Find(ctx, actor, target)
	alreadyAccepted := findErr == nil && existing.Status == models.FollowAccepted
	status := models.FollowAccepted
	if user.Locked && !alreadyAccepted {
		status = models.FollowPending
	}
	if err := s.Follows.Upsert(ctx, &models.Follow{
		Follower: actor, Followee: target, Status: status, ActivityID: act.ID, CreatedAt: s.now(),
	}); err != nil {
		return err
	}
	if status == models.FollowPending {
		if findErr != nil {
			s.notify(ctx, user.ID, models.NotifyRequest, actor, "")
		}
		return nil // waits for the user to authorize
	}
	if !alreadyAccepted {
		s.notify(ctx, user.ID, models.NotifyFollow, actor, "")
	}
	s.deliver(ctx, user, s.wrap(user.Username, "Accept", follow, []string{actor}, nil), []string{remote.InboxURL})
	return nil
}

func (s *Service) onFollowResponse(ctx context.Context, actor string, act incoming) error {
	inner := parseInner(act.Object)
	follower := federation.FirstURL(inner.Actor, "")
	if follower == "" && inner.ID != "" {
		// Our follow activity ids are https://host/users/{name}#activities/{id}.
		if i := strings.Index(inner.ID, "#"); i > 0 {
			follower = inner.ID[:i]
		}
	}
	if _, ok := s.LocalUsername(follower); !ok {
		return nil
	}
	if _, err := s.Follows.Find(ctx, follower, actor); err != nil {
		return nil // we never asked
	}
	if act.Type == "Accept" {
		if err := s.Follows.SetStatus(ctx, follower, actor, models.FollowAccepted); err != nil {
			return err
		}
		s.backfillAfterFollow(ctx, follower, actor)
		return nil
	}
	return s.Follows.Delete(ctx, follower, actor)
}

func (s *Service) onUndo(ctx context.Context, actor string, act incoming) error {
	inner := parseInner(act.Object)
	if a := federation.FirstURL(inner.Actor, ""); a != "" && a != actor {
		return fmt.Errorf("%w: cannot undo another actor's activity", domerrors.ErrUnauthorized)
	}
	switch inner.Type {
	case "Follow":
		return s.Follows.Delete(ctx, actor, objectRef(inner.Object))
	case "Like", "EmojiReact":
		_ = s.Reactions.RemoveByActivity(ctx, inner.ID, actor)
		return s.Interactions.Remove(ctx, models.InteractionLike, actor, objectRef(inner.Object))
	case "Announce":
		return s.Interactions.Remove(ctx, models.InteractionAnnounce, actor, objectRef(inner.Object))
	case "Block":
		_, err := s.Moderation.Unblock(ctx, actor, objectRef(inner.Object))
		return err
	}
	if inner.ID != "" {
		if _, _, err := s.Interactions.RemoveByActivity(ctx, inner.ID, actor); err != nil && !errors.Is(err, domerrors.ErrNotFound) {
			return err
		}
	}
	return nil
}

// relevant reports whether a remote note should be stored on this server.
func (s *Service) relevant(ctx context.Context, note *models.RemoteNote, addressed []string) bool {
	if locals, _ := s.Follows.LocalFollowers(ctx, note.Actor, s.localPrefix()); len(locals) > 0 {
		return true
	}
	if s.isLocalURI(note.InReplyTo) {
		return true
	}
	for _, a := range addressed {
		if _, ok := s.LocalUsername(a); ok {
			return true
		}
	}
	return false
}

func (s *Service) onCreate(ctx context.Context, actor string, raw json.RawMessage) error {
	if !federation.IsObject(raw) {
		return nil
	}
	var doc noteDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	if federation.FirstURL(doc.AttributedTo, "") == actor && s.onPollVote(ctx, actor, &doc) {
		return nil
	}
	note, addressed := doc.toRemoteNote()
	if note == nil || note.Actor != actor || !s.relevant(ctx, note, addressed) {
		return nil
	}
	if err := s.storeNote(ctx, note, addressed); err != nil {
		return err
	}

	notified := make(map[string]bool)
	for _, a := range addressed {
		if notified[a] {
			continue
		}
		if u, err := s.localUser(ctx, a); err == nil {
			s.notify(ctx, u.ID, models.NotifyMention, actor, note.URI)
			notified[a] = true
		}
	}
	if s.isLocalURI(note.InReplyTo) {
		if parent, err := s.Posts.FindByURI(ctx, note.InReplyTo); err == nil {
			if u, err := s.Users.FindByID(ctx, parent.UserID); err == nil && !notified[s.ActorURI(u.Username)] {
				s.notify(ctx, u.ID, models.NotifyReply, actor, note.URI)
			}
		}
	}
	return nil
}

func (s *Service) onUpdate(ctx context.Context, actor string, raw json.RawMessage) error {
	inner := parseInner(raw)
	switch {
	case inner.ID == actor:
		_, err := s.ResolveActor(ctx, actor, s.signerFor(ctx, actor), true)
		return err
	case noteTypes[inner.Type]:
		existing, err := s.Notes.Find(ctx, inner.ID)
		if err != nil || existing.Actor != actor {
			return nil
		}
		var doc noteDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil
		}
		if note, addressed := doc.toRemoteNote(); note != nil && note.Actor == actor {
			if note.Content != existing.Content || note.ContentWarning != existing.ContentWarning || note.Sensitive != existing.Sensitive {
				prev := existing.Published
				if existing.EditedAt != nil {
					prev = *existing.EditedAt
				}
				_ = s.Meta.AddEdit(ctx, note.URI, models.StatusEdit{Content: existing.Content, ContentWarning: existing.ContentWarning,
					Sensitive: existing.Sensitive, CreatedAt: prev})
				edited := s.now()
				if t, err := time.Parse(time.RFC3339, doc.Updated); err == nil && !t.After(s.now()) {
					edited = t.UTC()
				}
				note.EditedAt = &edited
			}
			return s.storeNote(ctx, note, addressed)
		}
	}
	return nil
}

func (s *Service) onDelete(ctx context.Context, actor string, raw json.RawMessage) error {
	id := objectRef(raw)
	if id == "" {
		return nil
	}
	if id == actor {
		// Account deletion: forget everything about the actor.
		_ = s.Notes.DeleteByActor(ctx, actor)
		_ = s.Interactions.DeleteByActor(ctx, actor)
		_ = s.Reactions.DeleteByActor(ctx, actor)
		_ = s.Follows.DeleteAllFor(ctx, actor)
		_ = s.Deps.Notifications.DeleteFor(ctx, actor, "")
		return s.Actors.Delete(ctx, actor)
	}
	if n, err := s.Notes.Find(ctx, id); err != nil || n.Actor != actor {
		return nil
	}
	if err := s.Notes.Delete(ctx, id, actor); err != nil {
		return err
	}
	return s.Meta.DeleteStatus(ctx, id)
}

func (s *Service) onLike(ctx context.Context, actor string, act incoming) error {
	object := objectRef(act.Object)
	post, err := s.Posts.FindByURI(ctx, object)
	if err != nil {
		return nil // we only track likes on local posts
	}
	if _, err := s.Interactions.Find(ctx, models.InteractionLike, actor, object); err == nil {
		return nil
	}
	if err := s.Interactions.Add(ctx, models.InteractionLike, actor, object, act.ID); err != nil {
		return err
	}
	s.notify(ctx, post.UserID, models.NotifyLike, actor, object)
	return nil
}

func (s *Service) onAnnounce(ctx context.Context, actor string, act incoming) error {
	if s.onRelayAnnounce(ctx, actor, act) {
		return nil
	}
	object := objectRef(act.Object)
	if object == "" {
		return nil
	}
	if post, err := s.Posts.FindByURI(ctx, object); err == nil {
		if !post.IsListed() {
			return nil
		}
		if _, err := s.Interactions.Find(ctx, models.InteractionAnnounce, actor, object); err == nil {
			return nil
		}
		if err := s.Interactions.Add(ctx, models.InteractionAnnounce, actor, object, act.ID); err != nil {
			return err
		}
		s.notify(ctx, post.UserID, models.NotifyAnnounce, actor, object)
		return nil
	}
	// Boost of a remote note: keep it only if someone here follows the booster.
	signer := s.signerFor(ctx, actor)
	if signer == nil {
		return nil
	}
	if _, err := s.Notes.Find(ctx, object); err != nil {
		var doc noteDoc
		if err := s.Fetcher.GetJSON(ctx, object, acceptAS, signer, &doc); err != nil {
			return nil
		}
		note, _ := doc.toRemoteNote()
		if note == nil || !boostable(note.Visibility) {
			return nil
		}
		if _, err := s.ResolveActor(ctx, note.Actor, signer, false); err != nil {
			return nil
		}
		if err := s.storeNote(ctx, note, nil); err != nil {
			return err
		}
	}
	return s.Interactions.Add(ctx, models.InteractionAnnounce, actor, object, act.ID)
}

// onBlock records that a remote actor blocked a local user and severs follows.
func (s *Service) onBlock(ctx context.Context, actor string, act incoming) error {
	target := objectRef(act.Object)
	if _, ok := s.LocalUsername(target); !ok {
		return nil
	}
	_ = s.Follows.Delete(ctx, actor, target)
	_ = s.Follows.Delete(ctx, target, actor)
	return s.Moderation.Block(ctx, actor, target, act.ID, s.now())
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
