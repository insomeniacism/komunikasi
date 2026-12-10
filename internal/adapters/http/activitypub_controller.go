package httpadapter

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/insomeniacism/komunikasi/internal/adapters/presenter"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
)

const activityJSON = "application/activity+json; charset=utf-8"

type ActivityPubController struct {
	users         *users.AuthUseCases
	posts         *posts.PostUseCases
	logger        *slog.Logger
	hostDomain    string
	accountDomain string
	version       string
}

func NewActivityPubController(
	users *users.AuthUseCases,
	posts *posts.PostUseCases,
	logger *slog.Logger,
	hostDomain string,
	accountDomain string,
	version string,
) *ActivityPubController {
	return &ActivityPubController{
		users:         users,
		posts:         posts,
		logger:        logger,
		hostDomain:    hostDomain,
		accountDomain: accountDomain,
		version:       version,
	}
}

// wantsActivityJSON reports whether the client asked for an ActivityStreams document.
func wantsActivityJSON(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "activity+json") || strings.Contains(accept, "ld+json")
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
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSONWithContentType(w, http.StatusOK, "application/jrd+json; charset=utf-8", doc)
}

func (c *ActivityPubController) NodeInfoLinks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, presenter.BuildNodeInfoLinks(c.hostDomain))
}

func (c *ActivityPubController) NodeInfo(w http.ResponseWriter, r *http.Request) {
	userCount, err := c.users.CountUsers(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	postCount, err := c.posts.Count(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	doc := presenter.BuildNodeInfo(c.version, c.users.RegistrationOpen(), userCount, postCount)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSONWithContentType(w, http.StatusOK,
		`application/json; profile="http://nodeinfo.diaspora.software/ns/schema/2.1#"; charset=utf-8`, doc)
}

// Actor serves the ActivityPub Person; browsers are redirected to the HTML profile.
func (c *ActivityPubController) Actor(w http.ResponseWriter, r *http.Request) {
	user, err := c.users.GetByUsername(r.Context(), r.PathValue("username"))
	if err != nil {
		writeError(w, err)
		return
	}
	if !wantsActivityJSON(r) {
		http.Redirect(w, r, "/@"+url.PathEscape(user.Username), http.StatusFound)
		return
	}
	writeJSONWithContentType(w, http.StatusOK, activityJSON, presenter.BuildActor(user, c.hostDomain))
}

func (c *ActivityPubController) Outbox(w http.ResponseWriter, r *http.Request) {
	user, err := c.users.GetByUsername(r.Context(), r.PathValue("username"))
	if err != nil {
		writeError(w, err)
		return
	}

	// Federation requests are anonymous until HTTP signatures are verified.
	items, err := c.posts.ListUserPosts(r.Context(), user, nil, 30)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSONWithContentType(w, http.StatusOK, activityJSON, presenter.BuildOutbox(user.Username, c.hostDomain, items))
}

func (c *ActivityPubController) Followers(w http.ResponseWriter, r *http.Request) {
	c.emptyCollection(w, r, "followers")
}

func (c *ActivityPubController) Following(w http.ResponseWriter, r *http.Request) {
	c.emptyCollection(w, r, "following")
}

func (c *ActivityPubController) emptyCollection(w http.ResponseWriter, r *http.Request, name string) {
	user, err := c.users.GetByUsername(r.Context(), r.PathValue("username"))
	if err != nil {
		writeError(w, err)
		return
	}
	id := "https://" + c.hostDomain + "/users/" + user.Username + "/" + name
	writeJSONWithContentType(w, http.StatusOK, activityJSON, presenter.BuildEmptyCollection(id))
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

// Note serves /users/{username}/posts/{postId}; browsers get the HTML note page.
func (c *ActivityPubController) Note(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	postID := r.PathValue("postId")

	post, err := c.posts.GetByID(r.Context(), postID, nil)
	if err != nil {
		writeError(w, err)
		return
	}
	if !strings.EqualFold(post.AuthorUsername, username) {
		writeError(w, domerrors.ErrNotFound)
		return
	}
	if !wantsActivityJSON(r) {
		http.Redirect(w, r, "/@"+url.PathEscape(post.AuthorUsername)+"/"+url.PathEscape(post.ID), http.StatusFound)
		return
	}
	writeJSONWithContentType(w, http.StatusOK, activityJSON, presenter.BuildNote(post, c.hostDomain, true))
}

// NoteByID serves /notes/{id} as an ActivityPub Note (used for inReplyTo).
// It reports whether it handled the request; browsers fall through to the HTML page.
func (c *ActivityPubController) NoteByID(w http.ResponseWriter, r *http.Request, id string) bool {
	if !wantsActivityJSON(r) {
		return false
	}
	post, err := c.posts.GetByID(r.Context(), id, nil)
	if err != nil {
		writeError(w, err)
		return true
	}
	writeJSONWithContentType(w, http.StatusOK, activityJSON, presenter.BuildNote(post, c.hostDomain, true))
	return true
}
