// Package media handles uploads: validation, storage and linking to statuses.
package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/services"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

const (
	MaxAttachments = 4
	maxDescription = 1500
	maxImageSide   = 2560
	avatarSide     = 400
)

type UseCases struct {
	repo    repositories.AttachmentRepository
	users   repositories.UserRepository
	store   services.MediaStore
	images  services.ImageProcessor
	baseURL string // https://domain/media/
	logger  *slog.Logger
}

func NewUseCases(repo repositories.AttachmentRepository, users repositories.UserRepository, store services.MediaStore,
	images services.ImageProcessor, hostDomain string, logger *slog.Logger) *UseCases {
	if logger == nil {
		logger = slog.Default()
	}
	return &UseCases{repo: repo, users: users, store: store, images: images,
		baseURL: "https://" + hostDomain + "/media/", logger: logger}
}

func randomName(ext string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b) + "." + ext
}

func cleanDescription(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxDescription {
		return "", fmt.Errorf("%w: description must be at most %d characters", domerrors.ErrValidation, maxDescription)
	}
	return s, nil
}

// Upload stores an image for later attachment to a post.
func (uc *UseCases) Upload(ctx context.Context, user *models.User, data []byte, description string) (*models.Attachment, error) {
	desc, err := cleanDescription(description)
	if err != nil {
		return nil, err
	}
	img, err := uc.images.Process(data, maxImageSide, false)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domerrors.ErrValidation, err)
	}
	name := randomName(img.Ext)
	if err := uc.store.Save(ctx, name, img.Data); err != nil {
		return nil, err
	}
	a := &models.Attachment{
		ID: strings.TrimSuffix(name, "."+img.Ext), URL: uc.baseURL + name, ContentType: img.ContentType,
		Description: desc, Width: img.Width, Height: img.Height,
		UserID: user.ID, FileName: name, Size: len(img.Data), CreatedAt: time.Now().UTC(),
	}
	if err := uc.repo.Create(ctx, a); err != nil {
		_ = uc.store.Delete(ctx, name)
		return nil, err
	}
	return a, nil
}

func (uc *UseCases) Describe(ctx context.Context, user *models.User, id, description string) error {
	desc, err := cleanDescription(description)
	if err != nil {
		return err
	}
	return uc.repo.UpdateDescription(ctx, user.ID, id, desc)
}

// HasMedia reports whether a status has attachments.
func (uc *UseCases) HasMedia(ctx context.Context, uri string) bool {
	m, err := uc.repo.ForStatuses(ctx, []string{uri})
	return err == nil && len(m[uri]) > 0
}

// Get returns one of the user's uploads that is not attached to a note yet.
func (uc *UseCases) Get(ctx context.Context, user *models.User, id string) (*models.Attachment, error) {
	list, err := uc.repo.FindUnattached(ctx, user.ID, []string{id})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, domerrors.ErrNotFound
	}
	return list[0], nil
}

// Claim returns the user's unattached uploads in the requested order.
func (uc *UseCases) Claim(ctx context.Context, userID string, ids []string) ([]models.Attachment, error) {
	if len(ids) > MaxAttachments {
		return nil, fmt.Errorf("%w: at most %d attachments", domerrors.ErrValidation, MaxAttachments)
	}
	found, err := uc.repo.FindUnattached(ctx, userID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*models.Attachment, len(found))
	for _, a := range found {
		byID[a.ID] = a
	}
	out := make([]models.Attachment, 0, len(ids))
	seen := make(map[string]bool)
	for _, id := range ids {
		a, ok := byID[id]
		if !ok || seen[id] {
			return nil, fmt.Errorf("%w: unknown or already used media %q", domerrors.ErrValidation, id)
		}
		seen[id] = true
		out = append(out, *a)
	}
	return out, nil
}

func (uc *UseCases) Attach(ctx context.Context, ids []string, statusURI string) error {
	return uc.repo.Attach(ctx, ids, statusURI)
}

// DeleteForStatus removes attachments of a deleted status and their files.
func (uc *UseCases) DeleteForStatus(ctx context.Context, uri string) {
	files, err := uc.repo.DeleteForStatus(ctx, uri)
	if err != nil {
		uc.logger.Warn("attachment_cleanup_failed", "error", err)
	}
	for _, f := range files {
		_ = uc.store.Delete(ctx, f)
	}
}

// PurgeOrphans deletes uploads that were never attached within maxAge.
func (uc *UseCases) PurgeOrphans(ctx context.Context, maxAge time.Duration) (int, error) {
	list, err := uc.repo.Orphans(ctx, time.Now().UTC().Add(-maxAge), 500)
	if err != nil {
		return 0, err
	}
	for _, a := range list {
		if err := uc.store.Delete(ctx, a.FileName); err != nil {
			continue
		}
		_ = uc.repo.Delete(ctx, a.ID)
	}
	return len(list), nil
}

// SetAvatar stores a square avatar and returns the updated user.
func (uc *UseCases) SetAvatar(ctx context.Context, user *models.User, data []byte) (*models.User, error) {
	img, err := uc.images.Process(data, avatarSide, true)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domerrors.ErrValidation, err)
	}
	name := randomName(img.Ext)
	if err := uc.store.Save(ctx, name, img.Data); err != nil {
		return nil, err
	}
	url := uc.baseURL + name
	if err := uc.users.SetAvatar(ctx, user.ID, url); err != nil {
		_ = uc.store.Delete(ctx, name)
		return nil, err
	}
	if old, ok := strings.CutPrefix(user.AvatarURL, uc.baseURL); ok && old != "" {
		_ = uc.store.Delete(ctx, old)
	}
	updated := *user
	updated.AvatarURL = url
	return &updated, nil
}

var ErrTooLarge = errors.New("file too large")
