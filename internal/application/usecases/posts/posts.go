package posts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/services"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

const (
	publicTimelineCacheKey = "timeline:public"
	publicTimelineCacheTTL = 30 * time.Second
	maxContentRunes        = 500
)

// Publisher federates posts and resolves mentions (implemented by the social use case).
type Publisher interface {
	ResolveMentions(ctx context.Context, author *models.User, content string) []models.Mention
	Published(ctx context.Context, author *models.User, post *models.Post)
	Deleted(ctx context.Context, author *models.User, post *models.Post)
	// Edited federates an edit; before is the previous version.
	Edited(ctx context.Context, author *models.User, before, after *models.Post)
}

const maxContentWarningRunes = 200

// MediaService links uploads to posts (implemented by the media use case).
type MediaService interface {
	Claim(ctx context.Context, userID string, ids []string) ([]models.Attachment, error)
	Attach(ctx context.Context, ids []string, statusURI string) error
	DeleteForStatus(ctx context.Context, uri string)
	HasMedia(ctx context.Context, uri string) bool
}

type PostUseCases struct {
	users     repositories.UserRepository
	posts     repositories.PostRepository
	cache     services.CacheService
	domain    string
	publisher Publisher
	media     MediaService
}

// SetMedia enables attachments.
func (uc *PostUseCases) SetMedia(m MediaService) { uc.media = m }

// SetPublisher wires federation; without it posts stay local.
func (uc *PostUseCases) SetPublisher(p Publisher) { uc.publisher = p }

func NewPostUseCases(posts repositories.PostRepository, cache services.CacheService, domain string) *PostUseCases {
	return &PostUseCases{
		posts:  posts,
		cache:  cache,
		domain: strings.TrimSuffix(domain, "/"),
	}
}

type CreatePostInput struct {
	Author         *models.User
	Content        string
	Visibility     string
	ReplyToID      string
	ReplyToURI     string // parent status URI (local or remote)
	ContentWarning string
	MediaIDs       []string
	Sensitive      bool
	Poll           *PollInput
}

func (uc *PostUseCases) Create(ctx context.Context, input CreatePostInput) (*models.Post, error) {
	if input.Author == nil {
		return nil, domerrors.ErrUnauthorized
	}

	var attachments []models.Attachment
	if len(input.MediaIDs) > 0 {
		if uc.media == nil {
			return nil, fmt.Errorf("%w: attachments are not enabled", domerrors.ErrValidation)
		}
		var err error
		if attachments, err = uc.media.Claim(ctx, input.Author.ID, input.MediaIDs); err != nil {
			return nil, err
		}
	}

	var poll *models.Poll
	if input.Poll != nil {
		if len(attachments) > 0 {
			return nil, fmt.Errorf("%w: a post cannot have both a poll and attachments", domerrors.ErrValidation)
		}
		var err error
		if poll, err = BuildPoll(input.Poll.Options, input.Poll.ExpiresIn, input.Poll.Multiple, time.Now().UTC()); err != nil {
			return nil, err
		}
	}

	content := strings.TrimSpace(input.Content)
	runeCount := len([]rune(content))
	minRunes := 1
	if len(attachments) > 0 {
		minRunes = 0
	}
	if runeCount < minRunes || runeCount > maxContentRunes {
		return nil, fmt.Errorf("%w: content must be 1-%d characters", domerrors.ErrValidation, maxContentRunes)
	}

	vis := strings.ToLower(strings.TrimSpace(input.Visibility))
	if vis == "" {
		vis = models.VisibilityPublic
	}
	switch vis {
	case models.VisibilityPublic, models.VisibilityUnlisted, models.VisibilityFollowers, models.VisibilityDirect:
	default:
		return nil, fmt.Errorf("%w: visibility must be public, unlisted, followers, or direct", domerrors.ErrValidation)
	}

	cw := strings.TrimSpace(input.ContentWarning)
	if len([]rune(cw)) > maxContentWarningRunes {
		return nil, fmt.Errorf("%w: content warning must be at most %d characters", domerrors.ErrValidation, maxContentWarningRunes)
	}

	replyToID := strings.TrimSpace(input.ReplyToID)
	inReplyTo := strings.TrimSpace(input.ReplyToURI)
	if replyToID != "" {
		parent, err := uc.posts.FindByID(ctx, replyToID)
		if err != nil {
			return nil, fmt.Errorf("%w: reply target not found", domerrors.ErrValidation)
		}
		inReplyTo = parent.URI
	} else if inReplyTo != "" {
		if !strings.HasPrefix(inReplyTo, "https://") {
			return nil, fmt.Errorf("%w: invalid reply target", domerrors.ErrValidation)
		}
		if parent, err := uc.posts.FindByURI(ctx, inReplyTo); err == nil {
			replyToID = parent.ID
		}
	}

	id, err := randomID()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	canonicalURI := fmt.Sprintf("https://%s/users/%s/posts/%s", uc.domain, input.Author.Username, id)
	htmlURL := fmt.Sprintf("https://%s/@%s/%s", uc.domain, input.Author.Username, id)

	post := &models.Post{
		ID:             id,
		UserID:         input.Author.ID,
		AuthorUsername: input.Author.Username,
		AuthorName:     input.Author.DisplayName,
		Content:        content,
		URI:            canonicalURI,
		URL:            htmlURL,
		Visibility:     vis,
		ReplyToID:      replyToID,
		InReplyTo:      inReplyTo,
		ContentWarning: cw,
		Sensitive:      input.Sensitive || cw != "",
		Attachments:    attachments,
		Poll:           poll,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if uc.publisher != nil {
		post.Mentions = uc.publisher.ResolveMentions(ctx, input.Author, content)
	}
	if vis == models.VisibilityDirect && len(post.Mentions) == 0 {
		return nil, fmt.Errorf("%w: direct messages must mention at least one account (@user or @user@domain)", domerrors.ErrValidation)
	}
	if err := uc.posts.Create(ctx, post); err != nil {
		return nil, err
	}
	if len(attachments) > 0 {
		if err := uc.media.Attach(ctx, input.MediaIDs, post.URI); err != nil {
			return nil, err
		}
	}

	if uc.cache != nil {
		_ = uc.cache.Delete(ctx, publicTimelineCacheKey)
	}
	if uc.publisher != nil {
		// Federation must not block or fail the request; it queues deliveries.
		uc.publisher.Published(context.WithoutCancel(ctx), input.Author, post)
	}
	return post, nil
}

// Delete removes the author's own post and federates the deletion.
// EditPostInput is the editable part of a post.
type EditPostInput struct {
	Content        string
	ContentWarning string
	Sensitive      bool
}

// Edit changes the text, content warning and sensitivity of the author's post.
func (uc *PostUseCases) Edit(ctx context.Context, author *models.User, id string, input EditPostInput) (*models.Post, error) {
	post, err := uc.posts.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if author == nil || post.UserID != author.ID {
		return nil, domerrors.ErrForbidden
	}
	content := strings.TrimSpace(input.Content)
	minRunes := 1
	if uc.media != nil && uc.media.HasMedia(ctx, post.URI) {
		minRunes = 0
	}
	if n := len([]rune(content)); n < minRunes || n > maxContentRunes {
		return nil, fmt.Errorf("%w: content must be 1-%d characters", domerrors.ErrValidation, maxContentRunes)
	}
	cw := strings.TrimSpace(input.ContentWarning)
	if len([]rune(cw)) > maxContentWarningRunes {
		return nil, fmt.Errorf("%w: content warning must be at most %d characters", domerrors.ErrValidation, maxContentWarningRunes)
	}
	if content == post.Content && cw == post.ContentWarning && (input.Sensitive || cw != "") == post.Sensitive {
		return post, nil
	}
	before := *post
	now := time.Now().UTC()
	post.Content, post.ContentWarning, post.Sensitive = content, cw, input.Sensitive || cw != ""
	post.EditedAt, post.UpdatedAt = &now, now
	if uc.publisher != nil {
		post.Mentions = uc.publisher.ResolveMentions(ctx, author, content)
	}
	if post.Visibility == models.VisibilityDirect && len(post.Mentions) == 0 {
		return nil, fmt.Errorf("%w: direct messages must mention at least one account", domerrors.ErrValidation)
	}
	if err := uc.posts.Update(ctx, post); err != nil {
		return nil, err
	}
	if uc.cache != nil {
		_ = uc.cache.Delete(ctx, publicTimelineCacheKey)
	}
	if uc.publisher != nil {
		uc.publisher.Edited(context.WithoutCancel(ctx), author, &before, post)
	}
	return post, nil
}

// SetUsers lets moderators delete notes of other local users.
func (uc *PostUseCases) SetUsers(users repositories.UserRepository) { uc.users = users }

func (uc *PostUseCases) Delete(ctx context.Context, author *models.User, id string) error {
	post, err := uc.posts.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if author == nil {
		return domerrors.ErrForbidden
	}
	if post.UserID != author.ID {
		// Moderators may remove other people's notes; federate as the author.
		staff := author.Role == models.RoleAdmin || author.Role == models.RoleModerator
		if !staff || uc.users == nil {
			return domerrors.ErrForbidden
		}
		owner, err := uc.users.FindByID(ctx, post.UserID)
		if err != nil {
			return err
		}
		author = owner
	}
	if err := uc.posts.Delete(ctx, id); err != nil {
		return err
	}
	if uc.media != nil {
		uc.media.DeleteForStatus(context.WithoutCancel(ctx), post.URI)
	}
	if uc.cache != nil {
		_ = uc.cache.Delete(ctx, publicTimelineCacheKey)
	}
	if uc.publisher != nil {
		uc.publisher.Deleted(context.WithoutCancel(ctx), author, post)
	}
	return nil
}

func (uc *PostUseCases) ListPublicTimeline(ctx context.Context, limit int) ([]*models.Post, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}

	if uc.cache != nil {
		if raw, err := uc.cache.Get(ctx, publicTimelineCacheKey); err == nil && raw != "" {
			var cached []*models.Post
			if err := json.Unmarshal([]byte(raw), &cached); err == nil {
				if len(cached) > limit {
					return cached[:limit], nil
				}
				return cached, nil
			}
		}
	}

	items, err := uc.posts.ListPublic(ctx, limit)
	if err != nil {
		return nil, err
	}

	if uc.cache != nil && limit == 30 {
		if b, err := json.Marshal(items); err == nil {
			_ = uc.cache.Set(ctx, publicTimelineCacheKey, string(b), publicTimelineCacheTTL)
		}
	}
	return items, nil
}

// ListUserPosts returns a user's posts. Followers-only posts are included only
// when the viewer is the author (follower delivery is not implemented yet).
func (uc *PostUseCases) ListUserPosts(ctx context.Context, author *models.User, viewer *models.User, limit int) ([]*models.Post, error) {
	if author == nil {
		return nil, domerrors.ErrNotFound
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	listedOnly := viewer == nil || viewer.ID != author.ID
	return uc.posts.ListByUserID(ctx, author.ID, listedOnly, limit)
}

// GetByID returns a post if the viewer (nil for anonymous) is allowed to see it.
func (uc *PostUseCases) GetByID(ctx context.Context, id string, viewer *models.User) (*models.Post, error) {
	if strings.TrimSpace(id) == "" {
		return nil, domerrors.ErrValidation
	}
	post, err := uc.posts.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !post.IsListed() && (viewer == nil || viewer.ID != post.UserID) {
		return nil, domerrors.ErrNotFound
	}
	return post, nil
}

// Count returns the number of local posts (used by NodeInfo).
func (uc *PostUseCases) Count(ctx context.Context) (int, error) {
	return uc.posts.Count(ctx)
}

func randomID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
