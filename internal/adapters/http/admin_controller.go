package httpadapter

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/social"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// AdminController serves /api/v1/admin/*: reports, users, domain blocks and relays.
type AdminController struct {
	social *social.Service
	posts  *posts.PostUseCases
	auth   *AuthController
}

func NewAdminController(s *social.Service, p *posts.PostUseCases, auth *AuthController) *AdminController {
	return &AdminController{social: s, posts: p, auth: auth}
}

func (c *AdminController) user(w http.ResponseWriter, r *http.Request) *models.User {
	u, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return nil
	}
	return u
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		writeError(w, domerrors.ErrValidation)
		return false
	}
	return true
}

func (c *AdminController) done(w http.ResponseWriter, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (c *AdminController) Reports(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	items, err := c.social.AdminReports(r.Context(), u, r.URL.Query().Get("resolved") == "true")
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *AdminController) ResolveReport(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}
	c.done(w, c.social.ResolveReport(r.Context(), u, id))
}

func (c *AdminController) Users(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	items, err := c.social.AdminUsers(r.Context(), u, r.URL.Query().Get("q"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Suspend: POST suspends, DELETE reinstates /api/v1/admin/users/{username}/suspend.
func (c *AdminController) Suspend(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	c.done(w, c.social.Suspend(r.Context(), u, r.PathValue("username"), r.Method == http.MethodPost))
}

func (c *AdminController) SetRole(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	c.done(w, c.social.SetRole(r.Context(), u, r.PathValue("username"), body.Role))
}

// DeleteStatus removes any note (?uri=): local ones are deleted and federated, remote ones dropped.
func (c *AdminController) DeleteStatus(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	if !social.IsStaff(u) {
		writeError(w, domerrors.ErrForbidden)
		return
	}
	uri := strings.TrimSpace(r.URL.Query().Get("uri"))
	st, err := c.social.Status(r.Context(), u, uri)
	if err != nil {
		writeError(w, err)
		return
	}
	if st.Local {
		c.done(w, c.posts.Delete(r.Context(), u, st.ID))
		return
	}
	c.done(w, c.social.AdminDeleteRemote(r.Context(), u, uri))
}

func (c *AdminController) DomainBlocks(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	items, err := c.social.DomainBlocks(r.Context(), u)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *AdminController) BlockDomain(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	var body struct {
		Domain string `json:"domain"`
		Reason string `json:"reason"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	b, err := c.social.BlockDomain(r.Context(), u, body.Domain, body.Reason)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"block": b})
}

func (c *AdminController) UnblockDomain(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	c.done(w, c.social.UnblockDomain(r.Context(), u, r.URL.Query().Get("domain")))
}

func (c *AdminController) Relays(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	items, err := c.social.Relays(r.Context(), u)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *AdminController) AddRelay(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	var body struct {
		Actor string `json:"actor"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	rl, err := c.social.AddRelay(r.Context(), u, body.Actor)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"relay": rl})
}

func (c *AdminController) RemoveRelay(w http.ResponseWriter, r *http.Request) {
	u := c.user(w, r)
	if u == nil {
		return
	}
	c.done(w, c.social.RemoveRelay(r.Context(), u, r.URL.Query().Get("actor")))
}
