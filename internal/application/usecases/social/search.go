package social

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// SearchResult groups accounts, statuses and hashtags matching a query.
type SearchResult struct {
	Accounts []models.Author   `json:"accounts"`
	Statuses []*models.Status  `json:"statuses"`
	Hashtags []models.TagCount `json:"hashtags"`
}

// Search looks up accounts (local, known remote, or @user@domain via WebFinger),
// statuses (by URL or public full-text) and hashtags.
func (s *Service) Search(ctx context.Context, viewer *models.User, q string) (*SearchResult, error) {
	q = strings.TrimSpace(q)
	if q == "" || len(q) > 200 {
		return nil, fmt.Errorf("%w: query must be 1-200 characters", domerrors.ErrValidation)
	}
	res := &SearchResult{Accounts: []models.Author{}, Statuses: []*models.Status{}, Hashtags: []models.TagCount{}}
	seen := make(map[string]bool)
	addAccount := func(a models.Author) {
		if !seen[a.URI] {
			seen[a.URI] = true
			res.Accounts = append(res.Accounts, a)
		}
	}

	if strings.HasPrefix(q, "https://") {
		if viewer == nil {
			return nil, fmt.Errorf("%w: sign in to resolve links", domerrors.ErrUnauthorized)
		}
		if st, err := s.Status(ctx, viewer, q); err == nil {
			res.Statuses = append(res.Statuses, st)
		} else if a, err := s.LookupAcct(ctx, viewer, q); err == nil {
			addAccount(*a)
		}
		return res, nil
	}

	name := strings.TrimPrefix(q, "@")
	if user, domain, ok := federation.ParseAcct(q); ok {
		if s.isLocalDomain(domain) {
			name = user
		} else if viewer != nil {
			if a, err := s.LookupAcct(ctx, viewer, q); err == nil {
				addAccount(*a)
			}
			return res, nil
		}
	}

	hidden := s.hiddenFor(ctx, viewer)
	accounts, err := s.Statuses.SearchAccounts(ctx, name, 10)
	if err != nil {
		return nil, err
	}
	for _, a := range accounts {
		if !hidden[a.URI] {
			addAccount(a)
		}
	}
	if tag := NormalizeTag(q); tag != "" {
		if res.Hashtags, err = s.Meta.SearchTags(ctx, tag, 10); err != nil {
			return nil, err
		}
	}
	if !strings.HasPrefix(q, "@") && len([]rune(q)) >= 3 {
		entries, err := s.Statuses.SearchStatuses(ctx, strings.TrimPrefix(q, "#"), 20)
		if err != nil {
			return nil, err
		}
		if res.Statuses, err = s.hydrate(ctx, viewer, entries); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// TagTimeline returns public statuses with a hashtag.
func (s *Service) TagTimeline(ctx context.Context, viewer *models.User, tag string, before time.Time, limit int) ([]*models.Status, error) {
	tag = NormalizeTag(tag)
	if tag == "" {
		return nil, fmt.Errorf("%w: invalid hashtag", domerrors.ErrValidation)
	}
	entries, err := s.Statuses.Tag(ctx, tag, beforeOrNow(before), pageSize(limit))
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, viewer, entries)
}

// DirectTimeline returns direct messages sent by or to viewer.
func (s *Service) DirectTimeline(ctx context.Context, viewer *models.User, before time.Time, limit int) ([]*models.Status, error) {
	entries, err := s.Statuses.Direct(ctx, s.ActorURI(viewer.Username), beforeOrNow(before), pageSize(limit))
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, viewer, entries)
}

// TrendingTags returns the most used hashtags of the last week.
func (s *Service) TrendingTags(ctx context.Context, limit int) ([]models.TagCount, error) {
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	return s.Meta.TrendingTags(ctx, s.now().Add(-7*24*time.Hour), limit)
}
