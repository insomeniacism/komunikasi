package httpadapter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/social"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// SocialController exposes timelines, follows, interactions and notifications.
type SocialController struct {
	social *social.Service
	auth   *AuthController
}

func NewSocialController(s *social.Service, auth *AuthController) *SocialController {
	return &SocialController{social: s, auth: auth}
}

func queryTime(r *http.Request, key string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get(key))
	return t
}

// requireUser writes 401 and returns nil when the request is anonymous.
func (c *SocialController) requireUser(w http.ResponseWriter, r *http.Request) *models.User {
	u, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return nil
	}
	return u
}

func (c *SocialController) HomeTimeline(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	items, err := c.social.HomeTimeline(r.Context(), u, queryTime(r, "before"), queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *SocialController) PublicTimeline(w http.ResponseWriter, r *http.Request) {
	local := r.URL.Query().Get("local") != "0"
	items, err := c.social.PublicTimeline(r.Context(), c.auth.optionalUser(r), local, queryTime(r, "before"), queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *SocialController) Account(w http.ResponseWriter, r *http.Request) {
	acc, err := c.social.Account(r.Context(), c.auth.optionalUser(r), r.URL.Query().Get("acct"), queryTime(r, "before"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, acc)
}

func (c *SocialController) Followers(w http.ResponseWriter, r *http.Request) {
	c.followList(w, r, true)
}
func (c *SocialController) Following(w http.ResponseWriter, r *http.Request) {
	c.followList(w, r, false)
}

func (c *SocialController) followList(w http.ResponseWriter, r *http.Request, followers bool) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	items, err := c.social.FollowList(r.Context(), c.auth.optionalUser(r), r.URL.Query().Get("acct"), followers, page)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *SocialController) Follow(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	acct := r.URL.Query().Get("acct")
	var (
		rel *models.Relationship
		err error
	)
	if r.Method == http.MethodDelete {
		rel, err = c.social.Unfollow(r.Context(), u, acct)
	} else {
		rel, err = c.social.Follow(r.Context(), u, acct)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"relationship": rel})
}

// statusURI accepts ?uri= (any status) or ?id= (local post id).
func (c *SocialController) statusURI(w http.ResponseWriter, r *http.Request, viewer *models.User) (string, bool) {
	if uri := strings.TrimSpace(r.URL.Query().Get("uri")); uri != "" {
		return uri, true
	}
	if id := strings.TrimSpace(r.URL.Query().Get("id")); id != "" {
		st, err := c.social.StatusByID(r.Context(), viewer, id)
		if err != nil {
			writeError(w, err)
			return "", false
		}
		return st.URI, true
	}
	writeError(w, domerrors.ErrValidation)
	return "", false
}

func (c *SocialController) Status(w http.ResponseWriter, r *http.Request) {
	viewer := c.auth.optionalUser(r)
	uri, ok := c.statusURI(w, r, viewer)
	if !ok {
		return
	}
	th, err := c.social.Context(r.Context(), viewer, uri)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, th)
}

func (c *SocialController) Like(w http.ResponseWriter, r *http.Request) {
	c.interact(w, r, c.social.Like, c.social.Unlike)
}

func (c *SocialController) Pin(w http.ResponseWriter, r *http.Request) {
	c.interact(w, r, c.social.Pin, c.social.Unpin)
}

func (c *SocialController) Bookmark(w http.ResponseWriter, r *http.Request) {
	c.interact(w, r, c.social.Bookmark, c.social.Unbookmark)
}

// BookmarkTimeline implements GET /api/v1/timelines/bookmarks.
func (c *SocialController) BookmarkTimeline(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	items, err := c.social.Bookmarks(r.Context(), u, queryTime(r, "before"), queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *SocialController) Boost(w http.ResponseWriter, r *http.Request) {
	c.interact(w, r, c.social.Boost, c.social.Unboost)
}

func (c *SocialController) interact(w http.ResponseWriter, r *http.Request,
	do, undo func(ctx context.Context, viewer *models.User, uri string) (*models.Status, error)) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	uri, ok := c.statusURI(w, r, u)
	if !ok {
		return
	}
	fn := do
	if r.Method == http.MethodDelete {
		fn = undo
	}
	st, err := fn(r.Context(), u, uri)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": st})
}

// React adds (POST) or removes (DELETE) an emoji reaction: ?id= or ?uri=, &emoji=.
func (c *SocialController) React(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	uri, ok := c.statusURI(w, r, u)
	if !ok {
		return
	}
	emoji := r.URL.Query().Get("emoji")
	fn := c.social.React
	if r.Method == http.MethodDelete {
		fn = c.social.Unreact
	}
	st, err := fn(r.Context(), u, uri, emoji)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": st})
}

// Vote casts poll votes: body {"choices":[0,2]}.
func (c *SocialController) Vote(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	uri, ok := c.statusURI(w, r, u)
	if !ok {
		return
	}
	var body struct {
		Choices []int `json:"choices"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}
	st, err := c.social.Vote(r.Context(), u, uri, body.Choices)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": st})
}

func (c *SocialController) Notifications(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before_id"), 10, 64)
	items, err := c.social.Notifications(r.Context(), u, before, queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *SocialController) UnreadNotifications(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	n, err := c.social.UnreadNotifications(r.Context(), u)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]int{"unread": n})
}

func (c *SocialController) MarkNotificationsRead(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	if err := c.social.MarkNotificationsRead(r.Context(), u); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *SocialController) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	var body struct {
		DisplayName string `json:"display_name"`
		Bio         string `json:"bio"`
		Locked      *bool  `json:"locked"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}
	updated, err := c.social.UpdateProfile(r.Context(), u, body.DisplayName, body.Bio, body.Locked)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

// ---- moderation, search, tags and direct messages -------------------------

func (c *SocialController) relationship(w http.ResponseWriter, rel *models.Relationship, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"relationship": rel})
}

func (c *SocialController) Block(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	acct := r.URL.Query().Get("acct")
	if r.Method == http.MethodDelete {
		rel, err := c.social.Unblock(r.Context(), u, acct)
		c.relationship(w, rel, err)
		return
	}
	rel, err := c.social.Block(r.Context(), u, acct)
	c.relationship(w, rel, err)
}

func (c *SocialController) Mute(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	rel, err := c.social.Mute(r.Context(), u, r.URL.Query().Get("acct"), r.Method != http.MethodDelete)
	c.relationship(w, rel, err)
}

func (c *SocialController) listAuthors(w http.ResponseWriter, r *http.Request, load func(*models.User) ([]models.Author, error)) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	items, err := load(u)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *SocialController) Blocks(w http.ResponseWriter, r *http.Request) {
	c.listAuthors(w, r, func(u *models.User) ([]models.Author, error) { return c.social.Blocks(r.Context(), u, false) })
}

func (c *SocialController) Mutes(w http.ResponseWriter, r *http.Request) {
	c.listAuthors(w, r, func(u *models.User) ([]models.Author, error) { return c.social.Blocks(r.Context(), u, true) })
}

func (c *SocialController) FollowRequests(w http.ResponseWriter, r *http.Request) {
	c.listAuthors(w, r, func(u *models.User) ([]models.Author, error) { return c.social.FollowRequests(r.Context(), u) })
}

func (c *SocialController) AuthorizeFollow(w http.ResponseWriter, r *http.Request) {
	c.answerFollow(w, r, true)
}
func (c *SocialController) RejectFollow(w http.ResponseWriter, r *http.Request) {
	c.answerFollow(w, r, false)
}

func (c *SocialController) answerFollow(w http.ResponseWriter, r *http.Request, accept bool) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	rel, err := c.social.AnswerFollowRequest(r.Context(), u, r.URL.Query().Get("acct"), accept)
	c.relationship(w, rel, err)
}

func (c *SocialController) Report(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	var body struct {
		Acct     string   `json:"acct"`
		Statuses []string `json:"statuses"`
		Comment  string   `json:"comment"`
		Forward  bool     `json:"forward"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, domerrors.ErrValidation)
		return
	}
	rep, err := c.social.Report(r.Context(), u, body.Acct, body.Statuses, body.Comment, body.Forward)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"report": rep})
}

func (c *SocialController) Search(w http.ResponseWriter, r *http.Request) {
	res, err := c.social.Search(r.Context(), c.auth.optionalUser(r), r.URL.Query().Get("q"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c *SocialController) TagTimeline(w http.ResponseWriter, r *http.Request) {
	items, err := c.social.TagTimeline(r.Context(), c.auth.optionalUser(r), r.URL.Query().Get("tag"), queryTime(r, "before"), queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *SocialController) DirectTimeline(w http.ResponseWriter, r *http.Request) {
	u := c.requireUser(w, r)
	if u == nil {
		return
	}
	items, err := c.social.DirectTimeline(r.Context(), u, queryTime(r, "before"), queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (c *SocialController) TrendingTags(w http.ResponseWriter, r *http.Request) {
	items, err := c.social.TrendingTags(r.Context(), queryLimit(r))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// TagRedirect sends /tags/{tag} (hashtag links in federated HTML) to the tag page.
func (c *SocialController) TagRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/tags/?tag="+url.QueryEscape(r.PathValue("tag")), http.StatusFound)
}

// History lists the versions of an edited status (?uri= or ?id=), oldest first.
func (c *SocialController) History(w http.ResponseWriter, r *http.Request) {
	viewer := c.auth.optionalUser(r)
	uri, ok := c.statusURI(w, r, viewer)
	if !ok {
		return
	}
	_, edits, err := c.social.History(r.Context(), viewer, uri)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": edits})
}
