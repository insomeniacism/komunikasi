package httpadapter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/oauth"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type AuthController struct {
	auth   *users.AuthUseCases
	tokens *oauth.UseCases
	isProd bool
}

// SetOAuth enables "Authorization: Bearer" tokens issued to client apps.
func (c *AuthController) SetOAuth(t *oauth.UseCases) { c.tokens = t }

func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:]), true
	}
	return "", false
}

// oauthSession resolves the bearer token of r (nil, nil when there is none).
func (c *AuthController) oauthSession(r *http.Request) (*oauth.Session, error) {
	tok, ok := bearerToken(r)
	if !ok || c.tokens == nil {
		return nil, nil
	}
	return c.tokens.Authenticate(r.Context(), tok)
}

func NewAuthController(auth *users.AuthUseCases, isProd bool) *AuthController {
	return &AuthController{auth: auth, isProd: isProd}
}

func (c *AuthController) Register(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		Bio         string `json:"bio"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}

	res, err := c.auth.Register(r.Context(), users.RegisterInput{
		Username:    body.Username,
		DisplayName: body.DisplayName,
		Password:    body.Password,
		Bio:         body.Bio,
	})
	if err != nil {
		writeError(w, err)
		return
	}

	setSessionCookie(w, res.Session.Token, res.Session.ExpiresAt, c.isProd)
	writeJSON(w, http.StatusCreated, map[string]any{"user": res.User})
}

func (c *AuthController) Login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}

	res, err := c.auth.Login(r.Context(), users.LoginInput{
		Username: body.Username,
		Password: body.Password,
	})
	if err != nil {
		writeError(w, err)
		return
	}

	setSessionCookie(w, res.Session.Token, res.Session.ExpiresAt, c.isProd)
	writeJSON(w, http.StatusOK, map[string]any{"user": res.User})
}

func (c *AuthController) Logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		_ = c.auth.Logout(r.Context(), cookie.Value)
	}
	clearSessionCookie(w, c.isProd)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (c *AuthController) Me(w http.ResponseWriter, r *http.Request) {
	user, err := c.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (c *AuthController) currentUser(r *http.Request) (*models.User, error) {
	if _, ok := bearerToken(r); ok && c.tokens != nil {
		sess, err := c.oauthSession(r)
		if err != nil {
			return nil, err
		}
		if sess.User == nil {
			return nil, fmt.Errorf("%w: this token is not authorized for a user", domerrors.ErrUnauthorized)
		}
		write := r.Method != http.MethodGet && r.Method != http.MethodHead
		if !oauth.Allows(sess.Scopes, write) {
			return nil, fmt.Errorf("%w: this action is outside the token's scopes", domerrors.ErrForbidden)
		}
		return sess.User, nil
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return nil, domerrors.ErrUnauthorized
	}
	return c.auth.Authenticate(r.Context(), cookie.Value)
}

// optionalUser returns the signed-in user, or nil for anonymous requests.
func (c *AuthController) optionalUser(r *http.Request) *models.User {
	user, err := c.currentUser(r)
	if err != nil {
		return nil
	}
	return user
}
