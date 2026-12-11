package httpadapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/social"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// obj is a JSON object of the Mastodon client API.
type obj = map[string]any

// mastoView converts read models to Mastodon API entities, assigning client ids in batches.
type mastoView struct {
	host string
	ids  repositories.ClientIDRepository
	m    map[string]string
}

func reblogKey(booster, uri string) string {
	sum := sha256.Sum256([]byte(booster + " " + uri))
	return "rb:" + hex.EncodeToString(sum[:16])
}

// collect registers every id the statuses will need, then resolves them in one go.
func (p *mastoView) prepare(ctx context.Context, statuses []*models.Status, authors []models.Author) error {
	var items []repositories.IDItem
	now := time.Now().UTC()
	addAuthor := func(a models.Author) {
		if a.URI != "" {
			items = append(items, repositories.IDItem{Key: a.URI, URI: a.URI, At: now})
		}
	}
	for _, s := range statuses {
		if s == nil {
			continue
		}
		items = append(items, repositories.IDItem{Key: s.URI, URI: s.URI, At: s.CreatedAt})
		addAuthor(s.Author)
		if s.InReplyTo != "" {
			items = append(items, repositories.IDItem{Key: s.InReplyTo, URI: s.InReplyTo, At: s.CreatedAt.Add(-time.Millisecond)})
		}
		if s.BoostedBy != nil {
			addAuthor(*s.BoostedBy)
			items = append(items, repositories.IDItem{Key: reblogKey(s.BoostedBy.URI, s.URI), URI: s.URI, Booster: s.BoostedBy.URI, At: s.SortAt})
		}
	}
	for _, a := range authors {
		addAuthor(a)
	}
	m, err := p.ids.IDs(ctx, items)
	if err != nil {
		return err
	}
	if p.m == nil {
		p.m = m
	} else {
		for k, v := range m {
			p.m[k] = v
		}
	}
	return nil
}

func (p *mastoView) id(key string) string { return p.m[key] }

func (p *mastoView) missingAvatar() string {
	return "https://" + p.host + "/avatars/original/missing.png"
}
func (p *mastoView) missingHeader() string {
	return "https://" + p.host + "/headers/original/missing.png"
}

var epoch = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

func ts(t time.Time) string {
	if t.IsZero() {
		t = epoch
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func (p *mastoView) account(a models.Author) obj {
	avatar := a.Avatar
	if avatar == "" {
		avatar = p.missingAvatar()
	}
	profile := a.URL
	if profile == "" {
		profile = "https://" + p.host + "/@" + a.Username
	}
	name := a.DisplayName
	if name == "" {
		name = a.Username
	}
	return obj{
		"id": p.id(a.URI), "username": a.Username, "acct": a.Acct, "display_name": name,
		"locked": false, "bot": false, "discoverable": true, "group": false, "indexable": true,
		"created_at": ts(time.Time{}), "note": "", "url": profile, "uri": a.URI,
		"avatar": avatar, "avatar_static": avatar, "header": p.missingHeader(), "header_static": p.missingHeader(),
		"followers_count": 0, "following_count": 0, "statuses_count": 0, "last_status_at": nil,
		"emojis": []any{}, "fields": []any{},
	}
}

func (p *mastoView) accounts(list []models.Author) []obj {
	out := make([]obj, 0, len(list))
	for _, a := range list {
		out = append(out, p.account(a))
	}
	return out
}

// fullAccount adds profile details and counts to an account.
func (p *mastoView) fullAccount(acc *social.Account) obj {
	o := p.account(acc.Author)
	o["note"] = social.NoteContentHTML(acc.Bio, nil)
	o["locked"] = acc.Locked
	o["created_at"] = ts(acc.CreatedAt)
	if r := acc.Relationship; r != nil {
		o["followers_count"] = r.Followers
		o["following_count"] = r.FollowingCnt
	}
	o["statuses_count"] = len(acc.Statuses)
	if len(acc.Statuses) > 0 {
		o["last_status_at"] = acc.Statuses[0].CreatedAt.UTC().Format("2006-01-02")
	}
	return o
}

func (p *mastoView) relationship(id string, r *models.Relationship) obj {
	return obj{
		"id": id, "following": r.Following, "showing_reblogs": true, "notifying": false, "languages": nil,
		"followed_by": r.FollowedBy, "blocking": r.Blocking, "blocked_by": r.BlockedBy, "muting": r.Muting,
		"muting_notifications": r.Muting, "requested": r.Requested, "requested_by": false,
		"domain_blocking": false, "endorsed": false, "note": "",
	}
}

var mastoVisibility = map[string]string{
	models.VisibilityPublic: "public", models.VisibilityUnlisted: "unlisted",
	models.VisibilityFollowers: "private", models.VisibilityDirect: "direct",
}

func (p *mastoView) attachment(a models.Attachment) obj {
	typ := "unknown"
	switch {
	case a.ContentType == "image/gif":
		typ = "image"
	case strings.HasPrefix(a.ContentType, "image/"):
		typ = "image"
	case strings.HasPrefix(a.ContentType, "video/"):
		typ = "video"
	case strings.HasPrefix(a.ContentType, "audio/"):
		typ = "audio"
	}
	var meta obj
	if a.Width > 0 && a.Height > 0 {
		dim := obj{"width": a.Width, "height": a.Height, "size": strconv.Itoa(a.Width) + "x" + strconv.Itoa(a.Height), "aspect": float64(a.Width) / float64(a.Height)}
		meta = obj{"original": dim, "small": dim}
	}
	var desc any
	if a.Description != "" {
		desc = a.Description
	}
	return obj{"id": a.ID, "type": typ, "url": a.URL, "preview_url": a.URL, "remote_url": nil,
		"text_url": nil, "meta": meta, "description": desc, "blurhash": nil}
}

func (p *mastoView) poll(statusID string, pl *models.Poll) obj {
	if pl == nil {
		return nil
	}
	opts := make([]obj, 0, len(pl.Options))
	votes := 0
	for _, o := range pl.Options {
		opts = append(opts, obj{"title": o.Title, "votes_count": o.Votes})
		votes += o.Votes
	}
	var expires any
	if pl.ExpiresAt != nil {
		expires = ts(*pl.ExpiresAt)
	}
	own := pl.OwnVotes
	if own == nil {
		own = []int{}
	}
	return obj{"id": statusID, "expires_at": expires, "expired": pl.Expired, "multiple": pl.Multiple,
		"votes_count": votes, "voters_count": pl.VotersCount, "voted": pl.Voted, "own_votes": own,
		"options": opts, "emojis": []any{}}
}

func (p *mastoView) reactions(list []models.ReactionCount) []obj {
	out := make([]obj, 0, len(list))
	for _, r := range list {
		out = append(out, obj{"name": r.Emoji, "count": r.Count, "me": r.Me, "url": nil, "static_url": nil, "accounts": []any{}})
	}
	return out
}

func (p *mastoView) status(s *models.Status) obj {
	id := p.id(s.URI)
	var replyID any
	if s.InReplyTo != "" {
		replyID = p.id(s.InReplyTo)
	}
	media := make([]obj, 0, len(s.Attachments))
	for _, a := range s.Attachments {
		media = append(media, p.attachment(a))
	}
	tags := make([]obj, 0)
	for _, t := range social.ExtractTags(s.Content) {
		tags = append(tags, obj{"name": t, "url": "https://" + p.host + "/tags/" + url.PathEscape(t)})
	}
	vis := mastoVisibility[s.Visibility]
	if vis == "" {
		vis = "public"
	}
	statusURL := s.URL
	if statusURL == "" {
		statusURL = s.URI
	}
	var pollObj any
	if s.Poll != nil {
		pollObj = p.poll(id, s.Poll)
	}
	reactions := p.reactions(s.Reactions)
	o := obj{
		"id": id, "uri": s.URI, "url": statusURL, "account": p.account(s.Author),
		"in_reply_to_id": replyID, "in_reply_to_account_id": nil, "reblog": nil,
		"content": social.NoteContentHTML(s.Content, nil), "created_at": ts(s.CreatedAt), "edited_at": editedAt(s.EditedAt),
		"emojis": []any{}, "replies_count": s.Replies, "reblogs_count": s.Boosts, "favourites_count": s.Likes,
		"reblogged": s.Boosted, "favourited": s.Liked, "muted": false, "bookmarked": s.Bookmarked, "pinned": s.Pinned,
		"sensitive": s.Sensitive, "spoiler_text": s.ContentWarning, "visibility": vis,
		"media_attachments": media, "mentions": []any{}, "tags": tags, "card": nil, "poll": pollObj,
		"application": nil, "language": nil, "filtered": []any{},
		"emoji_reactions": reactions,
		"pleroma":         obj{"emoji_reactions": reactions, "local": s.Local, "content": obj{"text/plain": s.Content}},
	}
	if s.BoostedBy == nil {
		return o
	}
	return obj{
		"id": p.id(reblogKey(s.BoostedBy.URI, s.URI)), "uri": s.URI + "#reblog", "url": statusURL,
		"account": p.account(*s.BoostedBy), "in_reply_to_id": nil, "in_reply_to_account_id": nil, "reblog": o,
		"content": "", "created_at": ts(s.SortAt), "edited_at": nil, "emojis": []any{},
		"replies_count": 0, "reblogs_count": 0, "favourites_count": 0, "reblogged": s.Boosted, "favourited": s.Liked,
		"muted": false, "bookmarked": false, "pinned": false, "sensitive": false, "spoiler_text": "",
		"visibility": vis, "media_attachments": []any{}, "mentions": []any{}, "tags": []any{}, "card": nil,
		"poll": nil, "application": nil, "language": nil, "filtered": []any{}, "emoji_reactions": []any{},
	}
}

func (p *mastoView) statuses(list []*models.Status) []obj {
	out := make([]obj, 0, len(list))
	for _, s := range list {
		if s != nil {
			out = append(out, p.status(s))
		}
	}
	return out
}

var mastoNotificationType = map[string]string{
	models.NotifyFollow: "follow", models.NotifyRequest: "follow_request", models.NotifyLike: "favourite",
	models.NotifyAnnounce: "reblog", models.NotifyMention: "mention", models.NotifyReply: "mention",
	models.NotifyReaction: "pleroma:emoji_reaction",
}

func editedAt(t *time.Time) any {
	if t == nil {
		return nil
	}
	return ts(*t)
}
