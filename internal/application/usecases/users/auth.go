package users

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/services"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]{2,32}$`)

const (
	sessionTTL         = 7 * 24 * time.Hour
	maxDisplayNameRune = 64
	maxBioRunes        = 300
	maxPasswordBytes   = 72 // bcrypt ignores anything longer
)

type AuthUseCases struct {
	users             repositories.UserRepository
	sessions          repositories.SessionRepository
	hasher            services.PasswordHasher
	keyGen            services.KeyGenerator
	allowRegistration bool
}

func NewAuthUseCases(
	users repositories.UserRepository,
	sessions repositories.SessionRepository,
	hasher services.PasswordHasher,
	keyGen services.KeyGenerator,
	allowRegistration bool,
) *AuthUseCases {
	return &AuthUseCases{
		users:             users,
		sessions:          sessions,
		hasher:            hasher,
		keyGen:            keyGen,
		allowRegistration: allowRegistration,
	}
}

type RegisterInput struct {
	Username    string
	DisplayName string
	Password    string
	Bio         string
}

type LoginInput struct {
	Username string
	Password string
}

type AuthResult struct {
	User    *models.User
	Session *models.Session
}

func (uc *AuthUseCases) Register(ctx context.Context, input RegisterInput) (*AuthResult, error) {
	if !uc.allowRegistration {
		return nil, fmt.Errorf("%w: registration is disabled", domerrors.ErrForbidden)
	}

	username := strings.ToLower(strings.TrimSpace(input.Username))
	if !usernamePattern.MatchString(username) {
		return nil, fmt.Errorf("%w: username must be 2-32 alphanumeric or underscore characters", domerrors.ErrValidation)
	}
	if len(input.Password) < 8 || len(input.Password) > maxPasswordBytes {
		return nil, fmt.Errorf("%w: password must be 8-%d characters", domerrors.ErrValidation, maxPasswordBytes)
	}
	displayName := strings.TrimSpace(input.DisplayName)
	bio := strings.TrimSpace(input.Bio)
	if utf8.RuneCountInString(displayName) > maxDisplayNameRune {
		return nil, fmt.Errorf("%w: display name must be at most %d characters", domerrors.ErrValidation, maxDisplayNameRune)
	}
	if utf8.RuneCountInString(bio) > maxBioRunes {
		return nil, fmt.Errorf("%w: bio must be at most %d characters", domerrors.ErrValidation, maxBioRunes)
	}

	existing, err := uc.users.FindByUsername(ctx, username)
	if err == nil && existing != nil {
		return nil, fmt.Errorf("%w: username already exists", domerrors.ErrConflict)
	}
	if err != nil && !errors.Is(err, domerrors.ErrNotFound) {
		return nil, err
	}

	hash, err := uc.hasher.Hash(input.Password)
	if err != nil {
		return nil, err
	}
	pubPEM, privPEM, err := uc.keyGen.GenerateRSAKeyPair()
	if err != nil {
		return nil, err
	}

	if displayName == "" {
		displayName = username
	}
	now := time.Now().UTC()
	id, err := randomHex(12)
	if err != nil {
		return nil, err
	}

	// The first account on a fresh server administers it.
	role := models.RoleUser
	if n, err := uc.users.Count(ctx); err == nil && n == 0 {
		role = models.RoleAdmin
	}
	user := &models.User{
		Role:          role,
		ID:            id,
		Username:      username,
		DisplayName:   displayName,
		PasswordHash:  hash,
		Bio:           bio,
		PublicKeyPEM:  pubPEM,
		PrivateKeyPEM: privPEM,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := uc.users.Create(ctx, user); err != nil {
		return nil, err
	}

	session, err := uc.createSession(ctx, user.ID, now)
	if err != nil {
		return nil, err
	}

	return &AuthResult{User: user, Session: session}, nil
}

func (uc *AuthUseCases) Login(ctx context.Context, input LoginInput) (*AuthResult, error) {
	username := strings.ToLower(strings.TrimSpace(input.Username))
	if username == "" || input.Password == "" {
		return nil, fmt.Errorf("%w: username and password are required", domerrors.ErrValidation)
	}

	user, err := uc.users.FindByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, domerrors.ErrNotFound) {
			return nil, fmt.Errorf("%w: invalid credentials", domerrors.ErrUnauthorized)
		}
		return nil, err
	}

	if err := uc.hasher.Compare(user.PasswordHash, input.Password); err != nil {
		return nil, fmt.Errorf("%w: invalid credentials", domerrors.ErrUnauthorized)
	}
	if user.SuspendedAt != nil {
		return nil, fmt.Errorf("%w: this account is suspended", domerrors.ErrForbidden)
	}

	session, err := uc.createSession(ctx, user.ID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return &AuthResult{User: user, Session: session}, nil
}

func (uc *AuthUseCases) Logout(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	return uc.sessions.DeleteByToken(ctx, token)
}

func (uc *AuthUseCases) Authenticate(ctx context.Context, token string) (*models.User, error) {
	if strings.TrimSpace(token) == "" {
		return nil, domerrors.ErrUnauthorized
	}

	sess, err := uc.sessions.FindByToken(ctx, token)
	if err != nil {
		if errors.Is(err, domerrors.ErrNotFound) {
			return nil, domerrors.ErrUnauthorized
		}
		return nil, err
	}
	if time.Now().UTC().After(sess.ExpiresAt) {
		_ = uc.sessions.DeleteByToken(ctx, token)
		return nil, fmt.Errorf("%w: session expired", domerrors.ErrUnauthorized)
	}

	user, err := uc.users.FindByID(ctx, sess.UserID)
	if err != nil {
		if errors.Is(err, domerrors.ErrNotFound) {
			return nil, domerrors.ErrUnauthorized
		}
		return nil, err
	}
	if user.SuspendedAt != nil {
		_ = uc.sessions.DeleteByToken(ctx, token)
		return nil, fmt.Errorf("%w: this account is suspended", domerrors.ErrUnauthorized)
	}
	return user, nil
}

func (uc *AuthUseCases) GetByUsername(ctx context.Context, username string) (*models.User, error) {
	clean := strings.ToLower(strings.TrimSpace(username))
	if clean == "" {
		return nil, domerrors.ErrValidation
	}
	return uc.users.FindByUsername(ctx, clean)
}

// RegistrationOpen reports whether new local accounts may be created.
func (uc *AuthUseCases) RegistrationOpen() bool { return uc.allowRegistration }

// CountUsers returns the number of local accounts (used by NodeInfo).
func (uc *AuthUseCases) CountUsers(ctx context.Context) (int, error) {
	return uc.users.Count(ctx)
}

// PurgeExpiredSessions deletes sessions past their expiry.
func (uc *AuthUseCases) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	return uc.sessions.DeleteExpired(ctx, time.Now().UTC())
}

func (uc *AuthUseCases) createSession(ctx context.Context, userID string, now time.Time) (*models.Session, error) {
	token, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	sess := &models.Session{
		Token:     token,
		UserID:    userID,
		ExpiresAt: now.Add(sessionTTL),
		CreatedAt: now,
	}
	if err := uc.sessions.Create(ctx, sess); err != nil {
		return nil, err
	}
	return sess, nil
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
