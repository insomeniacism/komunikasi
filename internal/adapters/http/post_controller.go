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

func (c *PostController) Timeline(w http.ResponseWriter, r *http.Request) {
	limit := 30
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}

	items, err := c.posts.ListPublicTimeline(r.Context(), limit)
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
		Content    string `json:"content"`
		Visibility string `json:"visibility"`
		ReplyToID  string `json:"reply_to_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}

	post, err := c.posts.Create(r.Context(), posts.CreatePostInput{
		Author:     user,
		Content:    body.Content,
		Visibility: body.Visibility,
		ReplyToID:  body.ReplyToID,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"post": post})
}

func (c *PostController) GetByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	post, err := c.posts.GetByID(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"post": post})
}

func (c *PostController) UserPosts(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	user, err := c.users.GetByUsername(r.Context(), username)
	if err != nil {
		writeError(w, err)
		return
	}
	items, err := c.posts.ListUserPosts(r.Context(), user.ID, 30)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "items": items})
}
