package httpadapter

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/insomeniacism/komunikasi/internal/adapters/presenter"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
)

type ActivityPubController struct {
	users         *users.AuthUseCases
	posts         *posts.PostUseCases
	logger        *slog.Logger
	hostDomain    string
	accountDomain string
}

func NewActivityPubController(
	users *users.AuthUseCases,
	posts *posts.PostUseCases,
	logger *slog.Logger,
	hostDomain string,
	accountDomain string,
) *ActivityPubController {
	return &ActivityPubController{
		users:         users,
		posts:         posts,
		logger:        logger,
		hostDomain:    hostDomain,
		accountDomain: accountDomain,
	}
}

func (c *ActivityPubController) WebFinger(w http.ResponseWriter, r *http.Request) {
	resource := strings.TrimSpace(r.URL.Query().Get("resource"))
	if !strings.HasPrefix(resource, "acct:") {
		writeError(w, domerrors.ErrValidation)
		return
	}

	acct := strings.TrimPrefix(resource, "acct:")
	parts := strings.SplitN(acct, "@", 2)
	if len(parts) != 2 || parts[0] == "" || !strings.EqualFold(parts[1], c.accountDomain) {
		writeError(w, domerrors.ErrNotFound)
		return
	}

	user, err := c.users.GetByUsername(r.Context(), parts[0])
	if err != nil {
		writeError(w, err)
		return
	}

	doc := presenter.BuildWebFinger(user.Username, c.hostDomain, c.accountDomain)
	writeJSONWithContentType(w, http.StatusOK, "application/jrd+json; charset=utf-8", doc)
}

func (c *ActivityPubController) Actor(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	user, err := c.users.GetByUsername(r.Context(), username)
	if err != nil {
		writeError(w, err)
		return
	}

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "activity+json") || strings.Contains(accept, "ld+json") {
		doc := presenter.BuildActor(user, c.hostDomain)
		writeJSONWithContentType(w, http.StatusOK, "application/activity+json; charset=utf-8", doc)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (c *ActivityPubController) Outbox(w http.ResponseWriter, r *http.Request) {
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

	doc := presenter.BuildOutbox(user.Username, c.hostDomain, items)
	writeJSONWithContentType(w, http.StatusOK, "application/activity+json; charset=utf-8", doc)
}

func (c *ActivityPubController) Inbox(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	if _, err := c.users.GetByUsername(r.Context(), username); err != nil {
		writeError(w, err)
		return
	}

	var activity struct {
		Type  string `json:"type"`
		Actor string `json:"actor"`
		ID    string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&activity); err != nil || activity.Type == "" {
		writeError(w, domerrors.ErrValidation)
		return
	}

	c.logger.Info("activitypub_inbox_received",
		"target_user", username,
		"activity_type", activity.Type,
		"actor", activity.Actor,
		"activity_id", activity.ID,
	)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

func (c *ActivityPubController) Note(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	postID := r.PathValue("postId")

	post, err := c.posts.GetByID(r.Context(), postID)
	if err != nil {
		writeError(w, err)
		return
	}
	if !strings.EqualFold(post.AuthorUsername, username) {
		writeError(w, domerrors.ErrNotFound)
		return
	}

	doc := presenter.BuildNote(post, c.hostDomain, true)
	writeJSONWithContentType(w, http.StatusOK, "application/activity+json; charset=utf-8", doc)
}
