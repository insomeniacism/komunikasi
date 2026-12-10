// Package oauth implements the OAuth 2.0 flows used by Mastodon-compatible clients:
// app registration, authorization code (with optional PKCE), client credentials,
// token revocation and bearer-token authentication.
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// OOB is the out-of-band redirect: the code is shown to the user instead.
const OOB = "urn:ietf:wg:oauth:2.0:oob"

const codeTTL = 10 * time.Minute

var (
	ErrInvalidClient = errors.New("invalid_client")
	ErrInvalidGrant  = errors.New("invalid_grant")
)

type UseCases struct {
	repo  repositories.OAuthRepository
	users repositories.UserRepository
	now   func() time.Time
}

func New(repo repositories.OAuthRepository, users repositories.UserRepository) *UseCases {
	return &UseCases{repo: repo, users: users, now: func() time.Time { return time.Now().UTC() }}
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// knownScopes are the top-level Mastodon scopes; sub-scopes like "read:statuses" are accepted too.
var knownScopes = map[string]bool{"read": true, "write": true, "follow": true, "push": true, "admin": true, "profile": true}

// NormalizeScopes validates a space/plus separated scope list (default "read").
func NormalizeScopes(s string) (string, error) {
	s = strings.ReplaceAll(s, "+", " ")
	var out []string
	seen := make(map[string]bool)
	for _, sc := range strings.Fields(s) {
		top := strings.SplitN(sc, ":", 2)[0]
		if !knownScopes[top] || len(sc) > 64 {
			return "", fmt.Errorf("%w: unknown scope %q", domerrors.ErrValidation, sc)
		}
		if !seen[sc] {
			seen[sc] = true
			out = append(out, sc)
		}
	}
	if len(out) == 0 {
		return "read", nil
	}
	return strings.Join(out, " "), nil
}

// subset reports whether every requested scope is covered by allowed.
func subset(requested, allowed string) bool {
	have := strings.Fields(allowed)
	for _, r := range strings.Fields(requested) {
		ok := false
		for _, h := range have {
			if r == h || strings.HasPrefix(r, h+":") {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

// Allows reports whether a token with scopes may make a request of this kind.
func Allows(scopes string, write bool) bool {
	need := "read"
	if write {
		need = "write"
	}
	for _, s := range strings.Fields(scopes) {
		if s == need || strings.HasPrefix(s, need+":") || (write && s == "follow") {
			return true
		}
	}
	return false
}

// RegisterApp creates a client (POST /api/v1/apps).
func (uc *UseCases) RegisterApp(ctx context.Context, name, redirectURIs, scopes, website string) (*models.OAuthApp, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return nil, fmt.Errorf("%w: client_name is required (max 200 characters)", domerrors.ErrValidation)
	}
	var uris []string
	for _, u := range strings.Fields(redirectURIs) {
		if u != OOB {
			p, err := url.Parse(u)
			if err != nil || p.Scheme == "" || p.Fragment != "" || len(u) > 2000 || strings.EqualFold(p.Scheme, "javascript") || strings.EqualFold(p.Scheme, "data") {
				return nil, fmt.Errorf("%w: invalid redirect_uri %q", domerrors.ErrValidation, u)
			}
		}
		uris = append(uris, u)
	}
	if len(uris) == 0 || len(uris) > 10 {
		return nil, fmt.Errorf("%w: redirect_uris is required", domerrors.ErrValidation)
	}
	scopes, err := NormalizeScopes(scopes)
	if err != nil {
		return nil, err
	}
	if website != "" {
		if p, err := url.Parse(website); err != nil || (p.Scheme != "https" && p.Scheme != "http") || len(website) > 500 {
			website = ""
		}
	}
	id, err := randomToken()
	if err != nil {
		return nil, err
	}
	secret, err := randomToken()
	if err != nil {
		return nil, err
	}
	app := &models.OAuthApp{
		ClientID: id, ClientSecret: secret, SecretHash: hash(secret), Name: name, Website: website,
		RedirectURIs: uris, Scopes: scopes, CreatedAt: uc.now(),
	}
	if err := uc.repo.CreateApp(ctx, app); err != nil {
		return nil, err
	}
	return app, nil
}

// AuthRequest is a validated /oauth/authorize request.
type AuthRequest struct {
	App                 *models.OAuthApp
	RedirectURI         string
	Scopes              string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
}

// ValidateAuthorize checks an authorization request before showing the consent page.
func (uc *UseCases) ValidateAuthorize(ctx context.Context, clientID, redirectURI, responseType, scopes, state, challenge, method string) (*AuthRequest, error) {
	app, err := uc.repo.FindApp(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("%w: unknown client_id", domerrors.ErrValidation)
	}
	if responseType != "" && responseType != "code" {
		return nil, fmt.Errorf("%w: response_type must be code", domerrors.ErrValidation)
	}
	if redirectURI == "" && len(app.RedirectURIs) == 1 {
		redirectURI = app.RedirectURIs[0]
	}
	ok := false
	for _, u := range app.RedirectURIs {
		if u == redirectURI {
			ok = true
		}
	}
	if !ok {
		return nil, fmt.Errorf("%w: redirect_uri does not match the registered ones", domerrors.ErrValidation)
	}
	if scopes == "" {
		scopes = app.Scopes
	}
	scopes, err = NormalizeScopes(scopes)
	if err != nil {
		return nil, err
	}
	if !subset(scopes, app.Scopes) {
		return nil, fmt.Errorf("%w: requested scopes exceed the app's scopes", domerrors.ErrValidation)
	}
	if challenge != "" {
		if method == "" {
			method = "plain"
		}
		if method != "S256" && method != "plain" || len(challenge) < 43 || len(challenge) > 128 {
			return nil, fmt.Errorf("%w: invalid code_challenge", domerrors.ErrValidation)
		}
	}
	return &AuthRequest{App: app, RedirectURI: redirectURI, Scopes: scopes, State: state, CodeChallenge: challenge, CodeChallengeMethod: method}, nil
}

// Approve issues an authorization code for user.
func (uc *UseCases) Approve(ctx context.Context, req *AuthRequest, user *models.User) (string, error) {
	code, err := randomToken()
	if err != nil {
		return "", err
	}
	err = uc.repo.CreateCode(ctx, &models.OAuthCode{
		CodeHash: hash(code), ClientID: req.App.ClientID, UserID: user.ID, RedirectURI: req.RedirectURI,
		Scopes: req.Scopes, CodeChallenge: req.CodeChallenge, ChallengeMethod: req.CodeChallengeMethod,
		ExpiresAt: uc.now().Add(codeTTL),
	})
	return code, err
}

// TokenRequest carries /oauth/token parameters.
type TokenRequest struct {
	GrantType    string
	ClientID     string
	ClientSecret string
	Code         string
	RedirectURI  string
	CodeVerifier string
	Scope        string
}

// Token is an issued access token.
type Token struct {
	AccessToken string
	Scopes      string
	CreatedAt   time.Time
}

func (uc *UseCases) client(ctx context.Context, id, secret string, requireSecret bool) (*models.OAuthApp, error) {
	app, err := uc.repo.FindApp(ctx, id)
	if err != nil {
		return nil, ErrInvalidClient
	}
	if secret == "" && !requireSecret {
		return app, nil
	}
	if subtle.ConstantTimeCompare([]byte(hash(secret)), []byte(app.SecretHash)) != 1 {
		return nil, ErrInvalidClient
	}
	return app, nil
}

// Exchange implements the token endpoint.
func (uc *UseCases) Exchange(ctx context.Context, req TokenRequest) (*Token, error) {
	switch req.GrantType {
	case "authorization_code":
		code, err := uc.repo.TakeCode(ctx, hash(req.Code))
		if err != nil || code.ClientID != req.ClientID || uc.now().After(code.ExpiresAt) {
			return nil, ErrInvalidGrant
		}
		// Public clients using PKCE may omit the secret; others must send it.
		if _, err := uc.client(ctx, req.ClientID, req.ClientSecret, code.CodeChallenge == ""); err != nil {
			return nil, err
		}
		if req.RedirectURI != "" && req.RedirectURI != code.RedirectURI {
			return nil, ErrInvalidGrant
		}
		if code.CodeChallenge != "" {
			v := req.CodeVerifier
			if code.ChallengeMethod == "S256" {
				sum := sha256.Sum256([]byte(v))
				v = base64.RawURLEncoding.EncodeToString(sum[:])
			}
			if req.CodeVerifier == "" || subtle.ConstantTimeCompare([]byte(v), []byte(code.CodeChallenge)) != 1 {
				return nil, ErrInvalidGrant
			}
		}
		if u, err := uc.users.FindByID(ctx, code.UserID); err != nil || u.SuspendedAt != nil {
			return nil, ErrInvalidGrant
		}
		return uc.issue(ctx, code.ClientID, code.UserID, code.Scopes)
	case "client_credentials":
		app, err := uc.client(ctx, req.ClientID, req.ClientSecret, true)
		if err != nil {
			return nil, err
		}
		scopes := app.Scopes
		if req.Scope != "" {
			if scopes, err = NormalizeScopes(req.Scope); err != nil || !subset(scopes, app.Scopes) {
				return nil, ErrInvalidGrant
			}
		}
		return uc.issue(ctx, app.ClientID, "", scopes)
	default:
		return nil, fmt.Errorf("%w: unsupported grant_type", domerrors.ErrValidation)
	}
}

func (uc *UseCases) issue(ctx context.Context, clientID, userID, scopes string) (*Token, error) {
	tok, err := randomToken()
	if err != nil {
		return nil, err
	}
	now := uc.now()
	if err := uc.repo.CreateToken(ctx, &models.OAuthToken{TokenHash: hash(tok), ClientID: clientID, UserID: userID, Scopes: scopes, CreatedAt: now}); err != nil {
		return nil, err
	}
	return &Token{AccessToken: tok, Scopes: scopes, CreatedAt: now}, nil
}

// Revoke deletes a token (RFC 7009: unknown tokens are not an error).
func (uc *UseCases) Revoke(ctx context.Context, clientID, clientSecret, token string) error {
	if _, err := uc.client(ctx, clientID, clientSecret, false); err != nil {
		return err
	}
	return uc.repo.DeleteToken(ctx, hash(token), clientID)
}

// Session is what a bearer token grants.
type Session struct {
	User   *models.User // nil for app-only tokens
	App    *models.OAuthApp
	Scopes string
}

// Authenticate resolves a bearer token.
func (uc *UseCases) Authenticate(ctx context.Context, token string) (*Session, error) {
	if token == "" || len(token) > 200 {
		return nil, domerrors.ErrUnauthorized
	}
	t, err := uc.repo.FindToken(ctx, hash(token))
	if err != nil {
		if errors.Is(err, domerrors.ErrNotFound) {
			return nil, fmt.Errorf("%w: invalid access token", domerrors.ErrUnauthorized)
		}
		return nil, err
	}
	app, err := uc.repo.FindApp(ctx, t.ClientID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid access token", domerrors.ErrUnauthorized)
	}
	s := &Session{App: app, Scopes: t.Scopes}
	if t.UserID != "" {
		u, err := uc.users.FindByID(ctx, t.UserID)
		if err != nil || u.SuspendedAt != nil {
			return nil, fmt.Errorf("%w: invalid access token", domerrors.ErrUnauthorized)
		}
		s.User = u
	}
	return s, nil
}
