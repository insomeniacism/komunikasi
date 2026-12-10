package social

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// NormalizeEmoji accepts a single Unicode emoji (with modifiers/ZWJ sequences)
// or a custom :shortcode:; it returns "" otherwise.
func NormalizeEmoji(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 || utf8.RuneCountInString(s) > 16 {
		return ""
	}
	if strings.HasPrefix(s, ":") && strings.HasSuffix(s, ":") && len(s) > 2 {
		for _, r := range s[1 : len(s)-1] {
			if !(r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '+')) {
				return ""
			}
		}
		return s
	}
	hasSymbol := false
	for _, r := range s {
		switch {
		case r < 0x80:
			if r != '#' && r != '*' && !unicode.IsDigit(r) {
				return "" // plain text is not a reaction
			}
		case unicode.IsSpace(r):
			return ""
		case unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) || (r >= 0x1F000 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF):
			hasSymbol = true
		}
	}
	if !hasSymbol {
		return ""
	}
	return s
}

// React adds an emoji reaction (federated as EmojiReact, understood by Pleroma/Akkoma/Misskey).
func (s *Service) React(ctx context.Context, viewer *models.User, uri, emoji string) (*models.Status, error) {
	emoji = NormalizeEmoji(emoji)
	if emoji == "" {
		return nil, fmt.Errorf("%w: invalid emoji", domerrors.ErrValidation)
	}
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	for _, r := range st.Reactions {
		if r.Emoji == emoji && r.Me {
			return st, nil
		}
	}
	me := s.ActorURI(viewer.Username)
	activity := s.wrap(viewer.Username, "EmojiReact", st.URI, []string{st.Author.URI}, nil)
	activity["content"] = emoji
	if err := s.Reactions.Add(ctx, st.URI, me, emoji, activity["id"].(string)); err != nil {
		return nil, err
	}
	s.deliver(ctx, viewer, activity, []string{s.statusAuthorInbox(ctx, viewer, st)})
	if st.Local && st.Author.URI != me {
		if u, err := s.localUser(ctx, st.Author.URI); err == nil {
			s.notifyExtra(ctx, u.ID, models.NotifyReaction, me, st.URI, emoji)
		}
	}
	return s.Status(ctx, viewer, uri)
}

func (s *Service) Unreact(ctx context.Context, viewer *models.User, uri, emoji string) (*models.Status, error) {
	emoji = NormalizeEmoji(emoji)
	me := s.ActorURI(viewer.Username)
	activityID, err := s.Reactions.Remove(ctx, uri, me, emoji)
	if errors.Is(err, domerrors.ErrNotFound) {
		return s.Status(ctx, viewer, uri)
	} else if err != nil {
		return nil, err
	}
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	inner := Activity{"id": activityID, "type": "EmojiReact", "actor": me, "object": uri, "content": emoji}
	s.deliver(ctx, viewer, s.wrap(viewer.Username, "Undo", inner, []string{st.Author.URI}, nil),
		[]string{s.statusAuthorInbox(ctx, viewer, st)})
	return st, nil
}

// onReaction stores an incoming reaction on a local post.
func (s *Service) onReaction(ctx context.Context, actor string, act incoming, emoji string) error {
	emoji = NormalizeEmoji(emoji)
	object := objectRef(act.Object)
	post, err := s.Posts.FindByURI(ctx, object)
	if emoji == "" || err != nil {
		return nil
	}
	if err := s.Reactions.Add(ctx, object, actor, emoji, act.ID); err != nil {
		return err
	}
	s.notifyExtra(ctx, post.UserID, models.NotifyReaction, actor, object, emoji)
	return nil
}

func (s *Service) notifyExtra(ctx context.Context, userID, typ, actor, object, extra string) {
	if u, err := s.Users.FindByID(ctx, userID); err == nil {
		if hidden, _ := s.Moderation.Hides(ctx, s.ActorURI(u.Username), actor); hidden {
			return
		}
	}
	if err := s.Deps.Notifications.Create(ctx, &models.RawNotification{
		UserID: userID, Type: typ, Actor: actor, Object: object, Extra: extra, CreatedAt: s.now(),
	}); err != nil {
		s.Logger.Warn("notification_failed", "error", err, "type", typ)
	}
}
