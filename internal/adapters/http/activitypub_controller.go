package httpadapter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/adapters/presenter"
	"github.com/insomeniacism/komunikasi/internal/application/services"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/social"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/federation"
)

const activityJSON = "application/activity+json; charset=utf-8"

type ActivityPubController struct {
	users         *users.AuthUseCases
	posts         *posts.PostUseCases
	social        *social.Service
	logger        *slog.Logger
	hostDomain    string
	accountDomain string
	version       string
}

func NewActivityPubController(
	users *users.AuthUseCases,
	posts *posts.PostUseCases,
	social *social.Service,
	logger *slog.Logger,
	hostDomain string,
	accountDomain string,
	version string,
) *ActivityPubController {
	return &ActivityPubController{
		users: users, posts: posts, social: social, logger: logger,
		hostDomain: hostDomain, accountDomain: accountDomain, version: version,
	}
}

// wantsActivityJSON reports whether the client asked for an ActivityStreams document.
func wantsActivityJSON(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "activity+json") || strings.Contains(accept, "ld+json")
}

func writeActivity(w http.ResponseWriter, doc any) {
	writeJSONWithContentType(w, http.StatusOK, activityJSON, doc)
}

func (c *ActivityPubController) WebFinger(w http.ResponseWriter, r *http.Request) {
	resource := strings.TrimSpace(r.URL.Query().Get("resource"))
	var username string
	switch {
	case strings.HasPrefix(resource, "acct:"):
		parts := strings.SplitN(strings.TrimPrefix(resource, "acct:"), "@", 2)
		if len(parts) != 2 || parts[0] == "" ||
			(!strings.EqualFold(parts[1], c.accountDomain) && !strings.EqualFold(parts[1], c.hostDomain)) {
			writeError(w, domerrors.ErrNotFound)
			return
		}
		username = parts[0]
	case strings.HasPrefix(resource, "https://"):
		name, ok := c.social.LocalUsername(resource)
		if !ok {
			writeError(w, domerrors.ErrNotFound)
			return
		}
		username = name
	default:
		writeError(w, domerrors.ErrValidation)
		return
	}

	user, err := c.users.GetByUsername(r.Context(), username)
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
	if user.SuspendedAt != nil {
		writeJSON(w, http.StatusGone, map[string]string{"error": "account suspended"})
		return
	}
	if !wantsActivityJSON(r) {
		http.Redirect(w, r, "/@"+url.PathEscape(user.Username), http.StatusFound)
		return
	}
	writeActivity(w, c.social.ActorObject(user))
}

// InstanceActor serves the server's Application actor (/actor).
func (c *ActivityPubController) InstanceActor(w http.ResponseWriter, r *http.Request) {
	writeActivity(w, c.social.InstanceActorObject())
}

func (c *ActivityPubController) InstanceOutbox(w http.ResponseWriter, r *http.Request) {
	writeActivity(w, map[string]any{
		"@context": "https://www.w3.org/ns/activitystreams", "id": "https://" + c.hostDomain + "/actor/outbox",
		"type": "OrderedCollection", "totalItems": 0, "orderedItems": []any{},
	})
}

func (c *ActivityPubController) Outbox(w http.ResponseWriter, r *http.Request) {
	user, err := c.users.GetByUsername(r.Context(), r.PathValue("username"))
	if err != nil {
		writeError(w, err)
		return
	}
	items, err := c.social.OutboxItems(r.Context(), user, 30)
	if err != nil {
		writeError(w, err)
		return
	}
	writeActivity(w, map[string]any{
		"@context":     "https://www.w3.org/ns/activitystreams",
		"id":           c.social.ActorURI(user.Username) + "/outbox",
		"type":         "OrderedCollection",
		"totalItems":   len(items),
		"orderedItems": items,
	})
}

func (c *ActivityPubController) Followers(w http.ResponseWriter, r *http.Request) {
	c.collection(w, r, true)
}

func (c *ActivityPubController) Following(w http.ResponseWriter, r *http.Request) {
	c.collection(w, r, false)
}

func (c *ActivityPubController) collection(w http.ResponseWriter, r *http.Request, followers bool) {
	user, err := c.users.GetByUsername(r.Context(), r.PathValue("username"))
	if err != nil {
		writeError(w, err)
		return
	}
	total, items, err := c.social.CollectionItems(r.Context(), user, followers)
	if err != nil {
		writeError(w, err)
		return
	}
	name := "following"
	if followers {
		name = "followers"
	}
	writeActivity(w, map[string]any{
		"@context":     "https://www.w3.org/ns/activitystreams",
		"id":           c.social.ActorURI(user.Username) + "/" + name,
		"type":         "OrderedCollection",
		"totalItems":   total,
		"orderedItems": items,
	})
}

// Inbox handles POST /users/{username}/inbox and the shared POST /inbox.
func (c *ActivityPubController) Inbox(w http.ResponseWriter, r *http.Request) {
	var target *services.Signer
	if username := r.PathValue("username"); username != "" {
		user, err := c.users.GetByUsername(r.Context(), username)
		if err != nil {
			writeError(w, err)
			return
		}
		// Fetch the sender's key as the recipient (needed by authorized-fetch servers).
		target = &services.Signer{KeyID: c.social.ActorURI(user.Username) + "#main-key", PrivateKeyPEM: user.PrivateKeyPEM}
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}
	var peek struct {
		Type   string          `json:"type"`
		Actor  json.RawMessage `json:"actor"`
		Object json.RawMessage `json:"object"`
	}
	if err := json.Unmarshal(body, &peek); err != nil || peek.Type == "" {
		writeError(w, domerrors.ErrValidation)
		return
	}

	sig, err := federation.ParseSignature(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "signature required"})
		return
	}
	if c.social.URIBlocked(r.Context(), sig.KeyID) {
		w.WriteHeader(http.StatusAccepted) // blocked domain: drop without fetching its key
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	owner, err := c.verify(ctx, r, body, sig, target)
	if err != nil {
		// Deletes of accounts we cannot fetch any more are common noise; accept and drop them.
		if peek.Type == "Delete" && string(peek.Actor) == string(peek.Object) {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		c.logger.Info("inbox_signature_rejected", "type", peek.Type, "key_id", sig.KeyID, "error", err)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid signature"})
		return
	}

	if err := c.social.HandleInbox(ctx, owner, body); err != nil {
		c.logger.Info("inbox_activity_rejected", "type", peek.Type, "actor", owner, "error", err)
		if errors.Is(err, domerrors.ErrUnauthorized) || errors.Is(err, domerrors.ErrValidation) {
			writeError(w, err)
			return
		}
		// Internal failures are logged; the sender would only retry the same thing.
	}
	w.WriteHeader(http.StatusAccepted)
}

// verify checks the request signature, refetching the key once on failure (key rotation).
func (c *ActivityPubController) verify(ctx context.Context, r *http.Request, body []byte, sig *federation.SignatureParams, signer *services.Signer) (string, error) {
	owner, pem, err := c.social.ResolveKey(ctx, sig.KeyID, signer, false)
	if err == nil {
		if err = federation.VerifyRequest(r, body, sig, pem); err == nil {
			return owner, nil
		}
	}
	owner, pem, err = c.social.ResolveKey(ctx, sig.KeyID, signer, true)
	if err != nil {
		return "", err
	}
	return owner, federation.VerifyRequest(r, body, sig, pem)
}

// Note serves /users/{username}/posts/{postId}; browsers get the HTML note page.
func (c *ActivityPubController) Note(w http.ResponseWriter, r *http.Request) {
	post, err := c.posts.GetByID(r.Context(), r.PathValue("postId"), nil)
	if err != nil {
		writeError(w, err)
		return
	}
	if !strings.EqualFold(post.AuthorUsername, r.PathValue("username")) {
		writeError(w, domerrors.ErrNotFound)
		return
	}
	if !wantsActivityJSON(r) {
		http.Redirect(w, r, "/@"+url.PathEscape(post.AuthorUsername)+"/"+url.PathEscape(post.ID), http.StatusFound)
		return
	}
	writeActivity(w, c.social.NoteDocument(r.Context(), post))
}

// NoteActivity serves the Create activity id (post URI + "/activity").
func (c *ActivityPubController) NoteActivity(w http.ResponseWriter, r *http.Request) {
	post, err := c.posts.GetByID(r.Context(), r.PathValue("postId"), nil)
	if err != nil || !strings.EqualFold(post.AuthorUsername, r.PathValue("username")) {
		writeError(w, domerrors.ErrNotFound)
		return
	}
	user, err := c.users.GetByUsername(r.Context(), post.AuthorUsername)
	if err != nil {
		writeError(w, err)
		return
	}
	items, err := c.social.OutboxItems(r.Context(), user, 60)
	if err != nil {
		writeError(w, err)
		return
	}
	for _, it := range items {
		if it["id"] == post.URI+"/activity" {
			it["@context"] = "https://www.w3.org/ns/activitystreams"
			writeActivity(w, it)
			return
		}
	}
	writeError(w, domerrors.ErrNotFound)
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
	writeActivity(w, c.social.NoteDocument(r.Context(), post))
	return true
}

// Featured serves the collection of a user's pinned notes.
func (c *ActivityPubController) Featured(w http.ResponseWriter, r *http.Request) {
	user, err := c.users.GetByUsername(r.Context(), r.PathValue("username"))
	if err != nil {
		writeError(w, err)
		return
	}
	doc, err := c.social.FeaturedCollection(r.Context(), user)
	if err != nil {
		writeError(w, err)
		return
	}
	writeActivity(w, doc)
}
