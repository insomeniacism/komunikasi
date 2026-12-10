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

type PostUseCases struct {
	posts  repositories.PostRepository
	cache  services.CacheService
	domain string
}

func NewPostUseCases(posts repositories.PostRepository, cache services.CacheService, domain string) *PostUseCases {
	return &PostUseCases{
		posts:  posts,
		cache:  cache,
		domain: strings.TrimSuffix(domain, "/"),
	}
}

type CreatePostInput struct {
	Author     *models.User
	Content    string
	Visibility string
	ReplyToID  string
}

func (uc *PostUseCases) Create(ctx context.Context, input CreatePostInput) (*models.Post, error) {
	if input.Author == nil {
		return nil, domerrors.ErrUnauthorized
	}

	content := strings.TrimSpace(input.Content)
	runeCount := len([]rune(content))
	if runeCount < 1 || runeCount > maxContentRunes {
		return nil, fmt.Errorf("%w: content must be 1-%d characters", domerrors.ErrValidation, maxContentRunes)
	}

	vis := strings.ToLower(strings.TrimSpace(input.Visibility))
	if vis == "" {
		vis = models.VisibilityPublic
	}
	switch vis {
	case models.VisibilityPublic, models.VisibilityUnlisted, models.VisibilityFollowers:
	default:
		return nil, fmt.Errorf("%w: visibility must be public, unlisted, or followers", domerrors.ErrValidation)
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
		ReplyToID:      strings.TrimSpace(input.ReplyToID),
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if err := uc.posts.Create(ctx, post); err != nil {
		return nil, err
	}

	if uc.cache != nil {
		_ = uc.cache.Delete(ctx, publicTimelineCacheKey)
	}
	return post, nil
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
