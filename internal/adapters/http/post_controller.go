package httpadapter

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
)

type PostController struct {
	posts *posts.PostUseCases
	users *users.AuthUseCases
	auth  *AuthController
}

func NewPostController(posts *posts.PostUseCases, users *users.AuthUseCases, auth *AuthController) *PostController {
	return &PostController{posts: posts, users: users, auth: auth}
}

func queryLimit(r *http.Request) int {
	if parsed, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil {
		return parsed
	}
	return 30
}

func (c *PostController) Timeline(w http.ResponseWriter, r *http.Request) {
	items, err := c.posts.ListPublicTimeline(r.Context(), queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *PostController) Create(w http.ResponseWriter, r *http.Request) {
	user, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}

	var body struct {
		Content        string           `json:"content"`
		Visibility     string           `json:"visibility"`
		ReplyToID      string           `json:"reply_to_id"`
		InReplyTo      string           `json:"in_reply_to"`
		ContentWarning string           `json:"content_warning"`
		MediaIDs       []string         `json:"media_ids"`
		Sensitive      bool             `json:"sensitive"`
		Poll           *posts.PollInput `json:"poll"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}

	post, err := c.posts.Create(r.Context(), posts.CreatePostInput{
		Author:         user,
		Content:        body.Content,
		Visibility:     body.Visibility,
		ReplyToID:      body.ReplyToID,
		ReplyToURI:     body.InReplyTo,
		ContentWarning: body.ContentWarning,
		MediaIDs:       body.MediaIDs,
		Sensitive:      body.Sensitive,
		Poll:           body.Poll,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"post": post})
}

func (c *PostController) GetByID(w http.ResponseWriter, r *http.Request) {
	post, err := c.posts.GetByID(r.Context(), r.PathValue("id"), c.auth.optionalUser(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"post": post})
}

func (c *PostController) UserPosts(w http.ResponseWriter, r *http.Request) {
	user, err := c.users.GetByUsername(r.Context(), r.PathValue("username"))
	if err != nil {
		writeError(w, err)
		return
	}
	items, err := c.posts.ListUserPosts(r.Context(), user, c.auth.optionalUser(r), queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "items": items})
}

func (c *PostController) Delete(w http.ResponseWriter, r *http.Request) {
	user, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := c.posts.Delete(r.Context(), user, r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// Edit implements PUT /api/v1/posts/{id} ({content, content_warning, sensitive}).
func (c *PostController) Edit(w http.ResponseWriter, r *http.Request) {
	user, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var body struct {
		Content        string `json:"content"`
		ContentWarning string `json:"content_warning"`
		Sensitive      bool   `json:"sensitive"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}
	post, err := c.posts.Edit(r.Context(), user, r.PathValue("id"), posts.EditPostInput{
		Content: body.Content, ContentWarning: body.ContentWarning, Sensitive: body.Sensitive,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"post": post})
}
