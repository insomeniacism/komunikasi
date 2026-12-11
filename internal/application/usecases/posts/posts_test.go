package posts

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type fakePostRepo struct {
	items []*models.Post
}

func (r *fakePostRepo) Create(_ context.Context, p *models.Post) error {
	r.items = append([]*models.Post{p}, r.items...)
	return nil
}

func (r *fakePostRepo) FindByID(_ context.Context, id string) (*models.Post, error) {
	for _, p := range r.items {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, domerrors.ErrNotFound
}

func (r *fakePostRepo) ListPublic(_ context.Context, limit int) ([]*models.Post, error) {
	if len(r.items) > limit {
		return r.items[:limit], nil
	}
	return r.items, nil
}

func (r *fakePostRepo) Count(_ context.Context) (int, error) { return len(r.items), nil }

func (r *fakePostRepo) FindByURI(_ context.Context, uri string) (*models.Post, error) {
	for _, p := range r.items {
		if p.URI == uri {
			return p, nil
		}
	}
	return nil, domerrors.ErrNotFound
}

func (r *fakePostRepo) Delete(_ context.Context, id string) error {
	for i, p := range r.items {
		if p.ID == id {
			r.items = append(r.items[:i], r.items[i+1:]...)
			return nil
		}
	}
	return nil
}

func (r *fakePostRepo) ListByUserID(_ context.Context, userID string, listedOnly bool, limit int) ([]*models.Post, error) {
	var out []*models.Post
	for _, p := range r.items {
		if p.UserID == userID && (!listedOnly || p.IsListed()) {
			out = append(out, p)
		}
	}
	if len(out) > limit {
		return out[:limit], nil
	}
	return out, nil
}

type fakeCache struct {
	data    map[string]string
	deleted []string
}

func newFakeCache() *fakeCache {
	return &fakeCache{data: make(map[string]string)}
}

func (c *fakeCache) Get(_ context.Context, key string) (string, error) {
	v, ok := c.data[key]
	if !ok {
		return "", domerrors.ErrNotFound
	}
	return v, nil
}

func (c *fakeCache) Set(_ context.Context, key, val string, _ time.Duration) error {
	c.data[key] = val
	return nil
}

func (c *fakeCache) Delete(_ context.Context, key string) error {
	c.deleted = append(c.deleted, key)
	delete(c.data, key)
	return nil
}

func (c *fakeCache) Ping(_ context.Context) error { return nil }

func TestCreatePostSetsCanonicalURIAndInvalidatesCache(t *testing.T) {
	ctx := context.Background()
	repo := &fakePostRepo{}
	cache := newFakeCache()
	cache.data[publicTimelineCacheKey] = "stale"

	uc := NewPostUseCases(repo, cache, "komunikasi.insm.web.id")
	post, err := uc.Create(ctx, CreatePostInput{
		Author:  &models.User{ID: "u1", Username: "r", DisplayName: "R"},
		Content: "  hello wired world  ",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if post.Content != "hello wired world" {
		t.Fatalf("expected trimmed content, got %q", post.Content)
	}
	if !strings.HasPrefix(post.URI, "https://komunikasi.insm.web.id/users/r/posts/") {
		t.Fatalf("unexpected canonical URI: %q", post.URI)
	}
	if len(cache.deleted) != 1 || cache.deleted[0] != publicTimelineCacheKey {
		t.Fatalf("expected cache invalidation for %q", publicTimelineCacheKey)
	}
}

func TestCreatePostValidation(t *testing.T) {
	ctx := context.Background()
	uc := NewPostUseCases(&fakePostRepo{}, newFakeCache(), "komunikasi.insm.web.id")
	author := &models.User{ID: "u1", Username: "r"}

	if _, err := uc.Create(ctx, CreatePostInput{Author: author, Content: "   "}); !errors.Is(err, domerrors.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty content, got %v", err)
	}

	tooLong := strings.Repeat("a", maxContentRunes+1)
	if _, err := uc.Create(ctx, CreatePostInput{Author: author, Content: tooLong}); !errors.Is(err, domerrors.ErrValidation) {
		t.Fatalf("expected ErrValidation for too long content, got %v", err)
	}
}

func TestListPublicTimelineReadsFromCacheOnHit(t *testing.T) {
	ctx := context.Background()
	repo := &fakePostRepo{}
	cache := newFakeCache()

	expected := []*models.Post{{ID: "cached-1", Content: "from redis"}}
	raw, _ := json.Marshal(expected)
	cache.data[publicTimelineCacheKey] = string(raw)

	uc := NewPostUseCases(repo, cache, "komunikasi.insm.web.id")
	got, err := uc.ListPublicTimeline(ctx, 30)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].ID != "cached-1" {
		t.Fatalf("expected cached post, got %+v", got)
	}
}

func TestFollowersOnlyPostsHiddenFromOthers(t *testing.T) {
	ctx := context.Background()
	repo := &fakePostRepo{}
	uc := NewPostUseCases(repo, nil, "komunikasi.insm.web.id")
	author := &models.User{ID: "u1", Username: "r"}
	other := &models.User{ID: "u2", Username: "s"}

	pub, err := uc.Create(ctx, CreatePostInput{Author: author, Content: "public"})
	if err != nil {
		t.Fatal(err)
	}
	priv, err := uc.Create(ctx, CreatePostInput{Author: author, Content: "secret", Visibility: "followers"})
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := uc.ListUserPosts(ctx, author, nil, 30); len(got) != 1 || got[0].ID != pub.ID {
		t.Fatalf("anonymous viewer should only see listed posts, got %d", len(got))
	}
	if got, _ := uc.ListUserPosts(ctx, author, other, 30); len(got) != 1 {
		t.Fatalf("other viewer should only see listed posts, got %d", len(got))
	}
	if got, _ := uc.ListUserPosts(ctx, author, author, 30); len(got) != 2 {
		t.Fatalf("author should see all own posts, got %d", len(got))
	}
	if _, err := uc.GetByID(ctx, priv.ID, other); !errors.Is(err, domerrors.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for followers-only post, got %v", err)
	}
	if _, err := uc.GetByID(ctx, priv.ID, author); err != nil {
		t.Fatalf("author should read own post: %v", err)
	}
}

func (r *fakePostRepo) Update(_ context.Context, p *models.Post) error {
	for i, it := range r.items {
		if it.ID == p.ID {
			r.items[i] = p
		}
	}
	return nil
}

func TestEditPost(t *testing.T) {
	repo := &fakePostRepo{}
	uc := NewPostUseCases(repo, nil, "komunikasi.insm.web.id")
	author := &models.User{ID: "u1", Username: "r"}
	other := &models.User{ID: "u2", Username: "x"}
	post, err := uc.Create(context.Background(), CreatePostInput{Author: author, Content: "halo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Edit(context.Background(), other, post.ID, EditPostInput{Content: "hack"}); !errors.Is(err, domerrors.ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	if _, err := uc.Edit(context.Background(), author, post.ID, EditPostInput{Content: "  "}); !errors.Is(err, domerrors.ErrValidation) {
		t.Fatalf("expected validation error, got %v", err)
	}
	edited, err := uc.Edit(context.Background(), author, post.ID, EditPostInput{Content: "halo dunia", ContentWarning: "cw"})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Content != "halo dunia" || edited.EditedAt == nil || !edited.Sensitive {
		t.Fatalf("unexpected edit result %+v", edited)
	}
}
