package users

import (
	"context"
	"errors"
	"testing"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type fakeUserRepo struct {
	byID       map[string]*models.User
	byUsername map[string]*models.User
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{
		byID:       make(map[string]*models.User),
		byUsername: make(map[string]*models.User),
	}
}

func (r *fakeUserRepo) Create(_ context.Context, user *models.User) error {
	r.byID[user.ID] = user
	r.byUsername[user.Username] = user
	return nil
}

func (r *fakeUserRepo) FindByUsername(_ context.Context, username string) (*models.User, error) {
	u, ok := r.byUsername[username]
	if !ok {
		return nil, domerrors.ErrNotFound
	}
	return u, nil
}

func (r *fakeUserRepo) FindByID(_ context.Context, id string) (*models.User, error) {
	u, ok := r.byID[id]
	if !ok {
		return nil, domerrors.ErrNotFound
	}
	return u, nil
}

func (r *fakeUserRepo) Count(_ context.Context) (int, error) { return len(r.byID), nil }

func (r *fakeUserRepo) SetAvatar(_ context.Context, id, url string) error {
	if u, ok := r.byID[id]; ok {
		u.AvatarURL = url
	}
	return nil
}

func (r *fakeUserRepo) SetLocked(_ context.Context, id string, locked bool) error {
	if u, ok := r.byID[id]; ok {
		u.Locked = locked
	}
	return nil
}

func (r *fakeUserRepo) UpdateProfile(_ context.Context, id, displayName, bio string, _ time.Time) error {
	if u, ok := r.byID[id]; ok {
		u.DisplayName, u.Bio = displayName, bio
	}
	return nil
}

type fakeSessionRepo struct {
	byToken map[string]*models.Session
}

func newFakeSessionRepo() *fakeSessionRepo {
	return &fakeSessionRepo{byToken: make(map[string]*models.Session)}
}

func (r *fakeSessionRepo) Create(_ context.Context, s *models.Session) error {
	r.byToken[s.Token] = s
	return nil
}

func (r *fakeSessionRepo) FindByToken(_ context.Context, token string) (*models.Session, error) {
	s, ok := r.byToken[token]
	if !ok {
		return nil, domerrors.ErrNotFound
	}
	return s, nil
}

func (r *fakeSessionRepo) DeleteByToken(_ context.Context, token string) error {
	delete(r.byToken, token)
	return nil
}

func (r *fakeSessionRepo) DeleteExpired(_ context.Context, now time.Time) (int64, error) {
	var n int64
	for k, s := range r.byToken {
		if now.After(s.ExpiresAt) {
			delete(r.byToken, k)
			n++
		}
	}
	return n, nil
}

type fakeHasher struct{}

func (fakeHasher) Hash(plain string) (string, error) { return "hashed:" + plain, nil }
func (fakeHasher) Compare(hash, plain string) error {
	if hash != "hashed:"+plain {
		return errors.New("mismatch")
	}
	return nil
}

type fakeKeyGen struct{}

func (fakeKeyGen) GenerateRSAKeyPair() (string, string, error) {
	return "PUB_PEM", "PRIV_PEM", nil
}

func TestRegisterAndAuthenticate(t *testing.T) {
	ctx := context.Background()
	uc := NewAuthUseCases(newFakeUserRepo(), newFakeSessionRepo(), fakeHasher{}, fakeKeyGen{}, true)

	res, err := uc.Register(ctx, RegisterInput{
		Username:    "Alice_01",
		DisplayName: "Alice",
		Password:    "supersecret123",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.User.Username != "alice_01" {
		t.Fatalf("expected lowercased username alice_01, got %q", res.User.Username)
	}
	if res.User.PublicKeyPEM != "PUB_PEM" || res.User.PrivateKeyPEM != "PRIV_PEM" {
		t.Fatalf("expected RSA keys to be generated")
	}
	if res.Session.Token == "" {
		t.Fatalf("expected non-empty session token")
	}

	authed, err := uc.Authenticate(ctx, res.Session.Token)
	if err != nil || authed.ID != res.User.ID {
		t.Fatalf("expected authentication to succeed, got user=%v err=%v", authed, err)
	}
}

func TestRegisterDuplicateUsernameConflict(t *testing.T) {
	ctx := context.Background()
	uc := NewAuthUseCases(newFakeUserRepo(), newFakeSessionRepo(), fakeHasher{}, fakeKeyGen{}, true)

	_, err := uc.Register(ctx, RegisterInput{Username: "bob", Password: "password123"})
	if err != nil {
		t.Fatalf("first register failed: %v", err)
	}
	_, err = uc.Register(ctx, RegisterInput{Username: "bob", Password: "password123"})
	if !errors.Is(err, domerrors.ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
}

func TestLoginInvalidPassword(t *testing.T) {
	ctx := context.Background()
	uc := NewAuthUseCases(newFakeUserRepo(), newFakeSessionRepo(), fakeHasher{}, fakeKeyGen{}, true)

	_, err := uc.Register(ctx, RegisterInput{Username: "charlie", Password: "password123"})
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
	_, err = uc.Login(ctx, LoginInput{Username: "charlie", Password: "wrongpassword"})
	if !errors.Is(err, domerrors.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}
