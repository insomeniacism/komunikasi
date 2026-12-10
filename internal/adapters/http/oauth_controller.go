package httpadapter

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/oauth"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
)

// OAuthController serves app registration and the OAuth 2.0 endpoints.
type OAuthController struct {
	oauth *oauth.UseCases
	auth  *AuthController
	host  string
}

func NewOAuthController(o *oauth.UseCases, auth *AuthController, host string) *OAuthController {
	return &OAuthController{oauth: o, auth: auth, host: host}
}

// RegisterApp implements POST /api/v1/apps.
func (c *OAuthController) RegisterApp(w http.ResponseWriter, r *http.Request) {
	p, err := readParams(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, obj{"error": err.Error()})
		return
	}
	redirect := p.Get("redirect_uris")
	if redirect == "" {
		redirect = strings.Join(p.All("redirect_uris"), " ")
	}
	app, err := c.oauth.RegisterApp(r.Context(), p.Get("client_name"), redirect, p.Get("scopes"), p.Get("website"))
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, obj{"error": err.Error()})
		return
	}
	var website any
	if app.Website != "" {
		website = app.Website
	}
	writeJSON(w, http.StatusOK, obj{
		"id": app.ClientID, "name": app.Name, "website": website, "redirect_uri": strings.Join(app.RedirectURIs, "\n"),
		"redirect_uris": app.RedirectURIs, "scopes": strings.Fields(app.Scopes),
		"client_id": app.ClientID, "client_secret": app.ClientSecret, "vapid_key": "",
	})
}

// VerifyApp implements GET /api/v1/apps/verify_credentials.
func (c *OAuthController) VerifyApp(w http.ResponseWriter, r *http.Request) {
	sess, err := c.auth.oauthSession(r)
	if err != nil || sess == nil {
		writeJSON(w, http.StatusUnauthorized, obj{"error": "The access token is invalid"})
		return
	}
	var website any
	if sess.App.Website != "" {
		website = sess.App.Website
	}
	writeJSON(w, http.StatusOK, obj{"name": sess.App.Name, "website": website, "scopes": strings.Fields(sess.Scopes), "vapid_key": ""})
}

// Metadata implements RFC 8414 discovery (used by some newer clients).
func (c *OAuthController) Metadata(w http.ResponseWriter, r *http.Request) {
	base := "https://" + c.host
	writeJSON(w, http.StatusOK, obj{
		"issuer": base + "/", "authorization_endpoint": base + "/oauth/authorize", "token_endpoint": base + "/oauth/token",
		"revocation_endpoint": base + "/oauth/revoke", "app_registration_endpoint": base + "/api/v1/apps",
		"scopes_supported":                      []string{"read", "write", "follow", "push", "profile"},
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "client_credentials"},
		"code_challenge_methods_supported":      []string{"S256", "plain"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post", "none"},
	})
}

var authorizePage = template.Must(template.New("authorize").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Authorize {{.App}}</title>
<style>
body{font:15px/1.5 system-ui,sans-serif;background:#f5f7fa;color:#0f1419;display:grid;place-items:center;min-height:100vh;margin:0;padding:16px;box-sizing:border-box}
@media (prefers-color-scheme:dark){body{background:#0f1419;color:#e7e9ea}.card{background:#16181c!important;border-color:#2f3336!important}code{background:#2f3336!important}}
.card{background:#fff;border:1px solid #e1e8ed;border-radius:16px;padding:24px;max-width:420px;width:100%;box-sizing:border-box}
h1{font-size:20px;margin:0 0 8px}p{margin:8px 0;overflow-wrap:anywhere}ul{padding-left:20px}
.row{display:flex;gap:8px;margin-top:20px}button{flex:1;padding:10px;border-radius:9999px;font-weight:600;font-size:15px;cursor:pointer;border:1px solid #1d9bf0}
.ok{background:#1d9bf0;color:#fff}.no{background:transparent;color:#1d9bf0}code{display:block;padding:12px;background:#eef3f7;border-radius:8px;font-size:16px;word-break:break-all;user-select:all}
.muted{color:#536471}
</style></head><body><main class="card">
{{if .Code}}
<h1>Authorization code</h1><p>Copy this code into <b>{{.App}}</b>:</p><code>{{.Code}}</code>
{{else if .Error}}
<h1>Cannot authorize</h1><p>{{.Error}}</p>
{{else}}
<h1>Authorize {{.App}}?</h1>
<p><b>{{.App}}</b>{{if .Website}} (<span class="muted">{{.Website}}</span>){{end}} wants to use your account <b>@{{.User}}</b>.</p>
<p>It will be able to:</p><ul>{{range .Scopes}}<li>{{.}}</li>{{end}}</ul>
<p class="muted">You will be sent to {{.Redirect}}</p>
<form method="post" action="/oauth/authorize">
{{range $k, $v := .Hidden}}<input type="hidden" name="{{$k}}" value="{{$v}}">{{end}}
<div class="row"><button class="no" type="submit" name="decision" value="deny">Deny</button>
<button class="ok" type="submit" name="decision" value="allow">Authorize</button></div>
</form>
{{end}}
</main></body></html>`))

var scopeText = map[string]string{
	"read": "read your notes, timelines, notifications and profile", "write": "post, reply, like, boost and change your profile",
	"follow": "follow, block and mute accounts", "push": "receive push notifications", "profile": "see your basic profile",
	"admin": "use moderation tools (if you are staff)",
}

func describeScopes(scopes string) []string {
	var out []string
	for _, s := range strings.Fields(scopes) {
		top := strings.SplitN(s, ":", 2)[0]
		if t, ok := scopeText[s]; ok {
			out = append(out, t)
		} else if t, ok := scopeText[top]; ok {
			out = append(out, t+" ("+s+")")
		}
	}
	return out
}

func (c *OAuthController) render(w http.ResponseWriter, status int, data map[string]any) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	_ = authorizePage.Execute(w, data)
}

// csrf binds the consent form to the browser session.
func csrfFor(session string) string {
	sum := sha256.Sum256([]byte("oauth-authorize|" + session))
	return hex.EncodeToString(sum[:16])
}

func (c *OAuthController) request(r *http.Request, get func(string) string) (*oauth.AuthRequest, error) {
	return c.oauth.ValidateAuthorize(r.Context(), get("client_id"), get("redirect_uri"), get("response_type"),
		get("scope"), get("state"), get("code_challenge"), get("code_challenge_method"))
}

// Authorize shows the consent page (GET) or records the decision (POST).
func (c *OAuthController) Authorize(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		if err := r.ParseForm(); err != nil {
			c.render(w, http.StatusBadRequest, map[string]any{"Error": "Invalid form."})
			return
		}
	}
	get := func(k string) string {
		if r.Method == http.MethodPost {
			return r.PostForm.Get(k)
		}
		return r.URL.Query().Get(k)
	}
	if get("scope") == "" && get("scopes") != "" {
		q := r.URL.Query()
		q.Set("scope", get("scopes"))
		if r.Method == http.MethodGet {
			r.URL.RawQuery = q.Encode()
		}
	}
	req, err := c.request(r, get)
	if err != nil {
		c.render(w, http.StatusBadRequest, map[string]any{"Error": strings.TrimPrefix(err.Error(), domerrors.ErrValidation.Error()+": ")})
		return
	}
	cookie, cerr := r.Cookie(sessionCookieName)
	user, uerr := c.auth.currentUser(r)
	if cerr != nil || uerr != nil {
		if r.Method == http.MethodPost {
			c.render(w, http.StatusUnauthorized, map[string]any{"Error": "Your session expired. Go back and try again."})
			return
		}
		http.Redirect(w, r, "/login/?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	token := csrfFor(cookie.Value)

	if r.Method == http.MethodGet {
		hidden := map[string]string{"client_id": req.App.ClientID, "redirect_uri": req.RedirectURI, "scope": req.Scopes,
			"state": req.State, "code_challenge": req.CodeChallenge, "code_challenge_method": req.CodeChallengeMethod,
			"response_type": "code", "csrf": token}
		c.render(w, http.StatusOK, map[string]any{"App": req.App.Name, "Website": req.App.Website, "User": user.Username,
			"Scopes": describeScopes(req.Scopes), "Redirect": req.RedirectURI, "Hidden": hidden})
		return
	}

	if subtle.ConstantTimeCompare([]byte(get("csrf")), []byte(token)) != 1 {
		c.render(w, http.StatusForbidden, map[string]any{"Error": "The form expired. Go back and try again."})
		return
	}
	if req.RedirectURI == oauth.OOB {
		if get("decision") != "allow" {
			c.render(w, http.StatusOK, map[string]any{"Error": "Access denied."})
			return
		}
		code, err := c.oauth.Approve(r.Context(), req, user)
		if err != nil {
			writeError(w, err)
			return
		}
		c.render(w, http.StatusOK, map[string]any{"App": req.App.Name, "Code": code})
		return
	}
	target, err := url.Parse(req.RedirectURI)
	if err != nil {
		c.render(w, http.StatusBadRequest, map[string]any{"Error": "Invalid redirect URI."})
		return
	}
	q := target.Query()
	if get("decision") != "allow" {
		q.Set("error", "access_denied")
	} else {
		code, err := c.oauth.Approve(r.Context(), req, user)
		if err != nil {
			writeError(w, err)
			return
		}
		q.Set("code", code)
	}
	if req.State != "" {
		q.Set("state", req.State)
	}
	target.RawQuery = q.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, obj{"error": code, "error_description": desc})
}

// clientCreds reads client credentials from Basic auth or the body.
func clientCreds(r *http.Request, p *params) (string, string) {
	if id, secret, ok := r.BasicAuth(); ok {
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
		return id, secret
	}
	return p.Get("client_id"), p.Get("client_secret")
}

// Token implements POST /oauth/token.
func (c *OAuthController) Token(w http.ResponseWriter, r *http.Request) {
	p, err := readParams(w, r)
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	id, secret := clientCreds(r, p)
	scope := p.Get("scope")
	if scope == "" {
		scope = p.Get("scopes")
	}
	tok, err := c.oauth.Exchange(r.Context(), oauth.TokenRequest{
		GrantType: p.Get("grant_type"), ClientID: id, ClientSecret: secret, Code: p.Get("code"),
		RedirectURI: p.Get("redirect_uri"), CodeVerifier: p.Get("code_verifier"), Scope: scope,
	})
	switch {
	case errors.Is(err, oauth.ErrInvalidClient):
		oauthError(w, http.StatusUnauthorized, "invalid_client", "Client authentication failed")
		return
	case errors.Is(err, oauth.ErrInvalidGrant):
		oauthError(w, http.StatusBadRequest, "invalid_grant", "The authorization code is invalid, expired or already used")
		return
	case errors.Is(err, domerrors.ErrValidation):
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", err.Error())
		return
	case err != nil:
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, obj{"access_token": tok.AccessToken, "token_type": "Bearer", "scope": tok.Scopes, "created_at": tok.CreatedAt.Unix()})
}

// Revoke implements POST /oauth/revoke.
func (c *OAuthController) Revoke(w http.ResponseWriter, r *http.Request) {
	p, err := readParams(w, r)
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	id, secret := clientCreds(r, p)
	if err := c.oauth.Revoke(r.Context(), id, secret, p.Get("token")); err != nil {
		if errors.Is(err, oauth.ErrInvalidClient) {
			oauthError(w, http.StatusUnauthorized, "invalid_client", "Client authentication failed")
			return
		}
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, obj{})
}

// ---- placeholder images for accounts without avatar/header -------------------

var placeholderPNG = struct {
	once           sync.Once
	avatar, header []byte
}{}

func solidPNG(w, h int, c color.Color) []byte {
	img := image.NewUniform(c)
	var buf bytes.Buffer
	_ = png.Encode(&buf, &boundedImage{img, image.Rect(0, 0, w, h)})
	return buf.Bytes()
}

type boundedImage struct {
	*image.Uniform
	r image.Rectangle
}

func (b *boundedImage) Bounds() image.Rectangle { return b.r }

func Placeholder(header bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		placeholderPNG.once.Do(func() {
			placeholderPNG.avatar = solidPNG(120, 120, color.RGBA{0x9c, 0xa3, 0xaf, 0xff})
			placeholderPNG.header = solidPNG(600, 200, color.RGBA{0xe5, 0xe7, 0xeb, 0xff})
		})
		data := placeholderPNG.avatar
		if header {
			data = placeholderPNG.header
		}
		h := w.Header()
		h.Set("Content-Type", "image/png")
		h.Set("Cache-Control", "public, max-age=604800")
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Cross-Origin-Resource-Policy", "cross-origin")
		_, _ = w.Write(data)
	}
}
