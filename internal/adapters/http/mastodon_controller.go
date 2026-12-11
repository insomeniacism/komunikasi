package httpadapter

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/media"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/social"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// MastodonController implements the subset of the Mastodon client API used by common
// apps (Tusky, Ivory, Elk, Phanpy, Mona, …), plus Pleroma emoji reactions.
type MastodonController struct {
	social   *social.Service
	posts    *posts.PostUseCases
	media    *media.UseCases
	uploads  *MediaController
	users    *users.AuthUseCases
	auth     *AuthController
	ids      repositories.ClientIDRepository
	host     string
	acctHost string
	version  string
}

func NewMastodonController(s *social.Service, p *posts.PostUseCases, m *media.UseCases, uploads *MediaController,
	u *users.AuthUseCases, auth *AuthController, ids repositories.ClientIDRepository, host, acctHost, version string) *MastodonController {
	return &MastodonController{social: s, posts: p, media: m, uploads: uploads, users: u, auth: auth, ids: ids,
		host: host, acctHost: acctHost, version: version}
}

// nativeClient marks requests from the bundled web app, which uses the original
// (non-Mastodon) JSON shapes on the few paths both APIs share.
const nativeClientHeader = "X-Komunikasi-Client"

// Either routes shared paths: the web app gets native, everything else Mastodon.
func Either(native, masto http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(nativeClientHeader) != "" {
			native(w, r)
			return
		}
		masto(w, r)
	}
}

func (c *MastodonController) view() *mastoView { return &mastoView{host: c.host, ids: c.ids} }

func (c *MastodonController) viewer(r *http.Request) *models.User {
	u, err := c.auth.currentUser(r)
	if err != nil {
		return nil
	}
	return u
}

func (c *MastodonController) require(w http.ResponseWriter, r *http.Request) *models.User {
	u, err := c.auth.currentUser(r)
	if err != nil {
		if errors.Is(err, domerrors.ErrUnauthorized) {
			writeJSON(w, http.StatusUnauthorized, obj{"error": "The access token is invalid"})
			return nil
		}
		writeError(w, err)
		return nil
	}
	return u
}

func (c *MastodonController) params(w http.ResponseWriter, r *http.Request) *params {
	p, err := readParams(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, obj{"error": err.Error()})
		return nil
	}
	return p
}

// resolve maps a client id to the URI it stands for (statuses, accounts, reblogs).
func (c *MastodonController) resolve(ctx context.Context, id string) (string, error) {
	cid, err := c.ids.Resolve(ctx, id)
	if err != nil {
		return "", fmt.Errorf("%w: record not found", domerrors.ErrNotFound)
	}
	return cid.URI, nil
}

// ---- pagination ---------------------------------------------------------------

type page struct {
	before time.Time
	since  uint64
	limit  int
}

func idTime(id string) (time.Time, bool) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 {
		return time.Time{}, false
	}
	return time.UnixMilli(int64(n >> 16)).UTC(), true
}

func readPage(p *params) page {
	pg := page{limit: p.Int("limit", 20)}
	if pg.limit <= 0 || pg.limit > 40 {
		pg.limit = 20
	}
	if t, ok := idTime(p.Get("max_id")); ok {
		pg.before = t
	}
	for _, k := range []string{"since_id", "min_id"} {
		if n, err := strconv.ParseUint(p.Get(k), 10, 64); err == nil && n > pg.since {
			pg.since = n
		}
	}
	return pg
}

// newer keeps only items with an id above since (since_id / min_id).
func newer(items []obj, since uint64) []obj {
	if since == 0 {
		return items
	}
	out := items[:0]
	for _, it := range items {
		if n, err := strconv.ParseUint(fmt.Sprint(it["id"]), 10, 64); err == nil && n > since {
			out = append(out, it)
		}
	}
	return out
}

// link sets the Link header for timeline-style pagination.
func link(w http.ResponseWriter, r *http.Request, host string, items []obj) {
	if len(items) == 0 {
		return
	}
	mk := func(k, v string) string {
		q := r.URL.Query()
		for _, d := range []string{"max_id", "min_id", "since_id"} {
			q.Del(d)
		}
		q.Set(k, v)
		return "https://" + host + r.URL.Path + "?" + q.Encode()
	}
	last := fmt.Sprint(items[len(items)-1]["id"])
	first := fmt.Sprint(items[0]["id"])
	w.Header().Set("Link", `<`+mk("max_id", last)+`>; rel="next", <`+mk("min_id", first)+`>; rel="prev"`)
}

func (c *MastodonController) writeStatuses(w http.ResponseWriter, r *http.Request, list []*models.Status, pg page, onlyMedia bool) {
	v := c.view()
	if err := v.prepare(r.Context(), list, nil); err != nil {
		writeError(w, err)
		return
	}
	if onlyMedia {
		kept := list[:0]
		for _, s := range list {
			if len(s.Attachments) > 0 {
				kept = append(kept, s)
			}
		}
		list = kept
	}
	items := newer(v.statuses(list), pg.since)
	link(w, r, c.host, items)
	writeJSON(w, http.StatusOK, items)
}

func (c *MastodonController) writeStatus(w http.ResponseWriter, r *http.Request, st *models.Status, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	v := c.view()
	if err := v.prepare(r.Context(), []*models.Status{st}, nil); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v.status(st))
}

func (c *MastodonController) writeAccounts(w http.ResponseWriter, r *http.Request, list []models.Author, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	v := c.view()
	if err := v.prepare(r.Context(), nil, list); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v.accounts(list))
}

// ---- instance -----------------------------------------------------------------

func (c *MastodonController) instanceStats(ctx context.Context) obj {
	n, _ := c.users.CountUsers(ctx)
	return obj{"user_count": n, "status_count": 0, "domain_count": 0}
}

func (c *MastodonController) configuration() obj {
	return obj{
		"accounts": obj{"max_featured_tags": 0, "max_pinned_statuses": 5},
		"statuses": obj{"max_characters": 500, "max_media_attachments": 4, "characters_reserved_per_url": 23},
		"media_attachments": obj{
			"supported_mime_types":   []string{"image/jpeg", "image/png", "image/gif", "image/webp"},
			"image_size_limit":       c.uploads.maxBytes,
			"image_matrix_limit":     50_000_000,
			"video_size_limit":       0,
			"video_frame_rate_limit": 0,
			"video_matrix_limit":     0,
			"description_limit":      1500,
		},
		"polls": obj{"max_options": posts.MaxPollOptions, "max_characters_per_option": 50,
			"min_expiration": 300, "max_expiration": 604800},
		"reactions": obj{"max_reactions": 1},
		"urls":      obj{"streaming": nil},
	}
}

// InstanceV1 returns the Mastodon v1 instance entity merged with the web app's fields.
func (c *MastodonController) InstanceV1(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, http.StatusOK, obj{
		// web app fields
		"domain": c.host, "account_domain": c.acctHost, "registrations": c.users.RegistrationOpen(), "max_note_chars": 500,
		// Mastodon fields
		"uri": c.acctHost, "title": c.acctHost, "short_description": "", "description": "A komunikasi server",
		"email": "", "version": "4.2.0 (compatible; komunikasi " + c.version + ")", "source_url": "https://github.com/insomeniacism/komunikasi",
		"urls": obj{"streaming_api": nil}, "stats": c.instanceStats(r.Context()), "thumbnail": nil,
		"languages": []string{"en", "id"}, "approval_required": false, "invites_enabled": false,
		"configuration": c.configuration(), "contact_account": nil, "rules": []any{},
		"max_toot_chars": 500, "poll_limits": obj{"max_options": posts.MaxPollOptions, "max_option_chars": 50, "min_expiration": 300, "max_expiration": 604800},
		"pleroma": obj{"metadata": obj{"features": []string{"mastodon_api", "polls", "pleroma_emoji_reactions", "exposable_reactions"},
			"post_formats": []string{"text/plain"}, "fields_limits": obj{"max_fields": 0}}},
	})
}

func (c *MastodonController) InstanceV2(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	cfg := c.configuration()
	cfg["urls"] = obj{"streaming": nil}
	cfg["translation"] = obj{"enabled": false}
	writeJSON(w, http.StatusOK, obj{
		"domain": c.acctHost, "title": c.acctHost, "version": "4.2.0 (compatible; komunikasi " + c.version + ")",
		"source_url": "https://github.com/insomeniacism/komunikasi", "description": "A komunikasi server",
		"usage":     obj{"users": obj{"active_month": c.instanceStats(r.Context())["user_count"]}},
		"thumbnail": obj{"url": "https://" + c.host + "/headers/original/missing.png"},
		"languages": []string{"en", "id"}, "configuration": cfg,
		"registrations": obj{"enabled": c.users.RegistrationOpen(), "approval_required": false, "message": nil},
		"contact":       obj{"email": "", "account": nil}, "rules": []any{},
	})
}

// ---- accounts -----------------------------------------------------------------

func (c *MastodonController) credentialAccount(ctx context.Context, u *models.User) (obj, error) {
	acc, err := c.social.Account(ctx, u, u.Username, time.Time{})
	if err != nil {
		return nil, err
	}
	v := c.view()
	if err := v.prepare(ctx, nil, []models.Author{acc.Author}); err != nil {
		return nil, err
	}
	o := v.fullAccount(acc)
	reqs, _ := c.social.FollowRequests(ctx, u)
	o["source"] = obj{"privacy": "public", "sensitive": false, "language": "", "note": u.Bio, "fields": []any{},
		"follow_requests_count": len(reqs)}
	if u.Role == models.RoleAdmin || u.Role == models.RoleModerator {
		o["role"] = obj{"id": u.Role, "name": u.Role, "permissions": "0", "color": "", "highlighted": true}
	}
	return o, nil
}

func (c *MastodonController) VerifyCredentials(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	o, err := c.credentialAccount(r.Context(), u)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (c *MastodonController) UpdateCredentials(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	var avatar []byte
	var p *params
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, c.uploads.maxBytes+64<<10)
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, fmt.Errorf("%w: invalid form", domerrors.ErrValidation))
			return
		}
		defer r.MultipartForm.RemoveAll()
		p = &params{values: map[string][]string{}}
		p.withForm(r)
		if f, _, err := r.FormFile("avatar"); err == nil {
			defer f.Close()
			buf := make([]byte, 0, 1<<20)
			for {
				chunk := make([]byte, 32<<10)
				n, err := f.Read(chunk)
				buf = append(buf, chunk[:n]...)
				if int64(len(buf)) > c.uploads.maxBytes {
					writeError(w, fmt.Errorf("%w: avatar is too large", domerrors.ErrValidation))
					return
				}
				if err != nil {
					break
				}
			}
			avatar = buf
		}
	} else if p = c.params(w, r); p == nil {
		return
	}
	name, bio := u.DisplayName, u.Bio
	if p.Has("display_name") {
		name = p.Get("display_name")
	}
	if p.Has("note") {
		bio = p.Get("note")
	}
	var locked *bool
	if p.Has("locked") {
		l := p.Bool("locked")
		locked = &l
	}
	updated, err := c.social.UpdateProfile(r.Context(), u, name, bio, locked)
	if err != nil {
		writeError(w, err)
		return
	}
	if len(avatar) > 0 {
		if updated, err = c.media.SetAvatar(r.Context(), updated, avatar); err != nil {
			writeError(w, err)
			return
		}
		c.social.PublishProfile(r.Context(), updated)
	}
	o, err := c.credentialAccount(r.Context(), updated)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (c *MastodonController) writeFullAccount(w http.ResponseWriter, r *http.Request, viewer *models.User, acct string) {
	acc, err := c.social.Account(r.Context(), viewer, acct, time.Time{})
	if err != nil {
		writeError(w, err)
		return
	}
	v := c.view()
	if err := v.prepare(r.Context(), nil, []models.Author{acc.Author}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v.fullAccount(acc))
}

func (c *MastodonController) Account(w http.ResponseWriter, r *http.Request) {
	uri, err := c.resolve(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	c.writeFullAccount(w, r, c.viewer(r), uri)
}

func (c *MastodonController) LookupAccount(w http.ResponseWriter, r *http.Request) {
	acct := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("acct")), "@")
	if strings.HasSuffix(acct, "@"+c.acctHost) || strings.HasSuffix(acct, "@"+c.host) {
		acct = acct[:strings.LastIndex(acct, "@")]
	}
	c.writeFullAccount(w, r, c.viewer(r), acct)
}

func (c *MastodonController) AccountStatuses(w http.ResponseWriter, r *http.Request) {
	p := c.params(w, r)
	if p == nil {
		return
	}
	uri, err := c.resolve(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	if p.Bool("pinned") {
		list, err := c.social.PinnedStatuses(r.Context(), c.viewer(r), uri)
		if err != nil {
			writeError(w, err)
			return
		}
		c.writeStatuses(w, r, list, page{limit: 40}, false)
		return
	}
	pg := readPage(p)
	acc, err := c.social.Account(r.Context(), c.viewer(r), uri, pg.before)
	if err != nil {
		writeError(w, err)
		return
	}
	list := acc.Statuses
	if p.Bool("exclude_replies") || p.Bool("exclude_reblogs") {
		kept := list[:0]
		for _, s := range list {
			if (p.Bool("exclude_replies") && s.InReplyTo != "") || (p.Bool("exclude_reblogs") && s.BoostedBy != nil) {
				continue
			}
			kept = append(kept, s)
		}
		list = kept
	}
	c.writeStatuses(w, r, list, pg, p.Bool("only_media"))
}

func (c *MastodonController) followList(w http.ResponseWriter, r *http.Request, followers bool) {
	uri, err := c.resolve(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	pageNo, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if pageNo < 1 {
		pageNo = 1
	}
	list, err := c.social.FollowList(r.Context(), c.viewer(r), uri, followers, pageNo)
	if err == nil && len(list) > 0 {
		q := r.URL.Query()
		q.Set("page", strconv.Itoa(pageNo+1))
		w.Header().Set("Link", `<https://`+c.host+r.URL.Path+"?"+q.Encode()+`>; rel="next"`)
	}
	c.writeAccounts(w, r, list, err)
}

func (c *MastodonController) Followers(w http.ResponseWriter, r *http.Request) {
	c.followList(w, r, true)
}
func (c *MastodonController) Following(w http.ResponseWriter, r *http.Request) {
	c.followList(w, r, false)
}

func (c *MastodonController) Relationships(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	p := c.params(w, r)
	if p == nil {
		return
	}
	out := make([]obj, 0)
	v := c.view()
	for i, id := range p.All("id") {
		if i >= 40 {
			break
		}
		uri, err := c.resolve(r.Context(), id)
		if err != nil {
			continue
		}
		rel, err := c.social.Relationship(r.Context(), u, uri)
		if err != nil {
			continue
		}
		out = append(out, v.relationship(id, rel))
	}
	writeJSON(w, http.StatusOK, out)
}

// accountAction runs follow/unfollow/block/unblock/mute/unmute on /accounts/{id}/{action}.
func (c *MastodonController) AccountAction(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	id := r.PathValue("id")
	uri, err := c.resolve(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	var rel *models.Relationship
	ctx := r.Context()
	switch r.PathValue("action") {
	case "follow":
		rel, err = c.social.Follow(ctx, u, uri)
		if errors.Is(err, domerrors.ErrConflict) {
			rel, err = c.social.Relationship(ctx, u, uri)
		}
	case "unfollow":
		rel, err = c.social.Unfollow(ctx, u, uri)
	case "block":
		rel, err = c.social.Block(ctx, u, uri)
	case "unblock":
		rel, err = c.social.Unblock(ctx, u, uri)
	case "mute":
		rel, err = c.social.Mute(ctx, u, uri, true)
	case "unmute":
		rel, err = c.social.Mute(ctx, u, uri, false)
	case "remove_from_followers", "note", "pin", "unpin":
		rel, err = c.social.Relationship(ctx, u, uri)
	default:
		writeError(w, domerrors.ErrNotFound)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c.view().relationship(id, rel))
}

func (c *MastodonController) SearchAccounts(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	res, err := c.social.Search(r.Context(), c.viewer(r), q)
	if err != nil {
		writeError(w, err)
		return
	}
	c.writeAccounts(w, r, res.Accounts, nil)
}

// ---- timelines ----------------------------------------------------------------

func (c *MastodonController) HomeTimeline(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	p := c.params(w, r)
	if p == nil {
		return
	}
	pg := readPage(p)
	list, err := c.social.HomeTimeline(r.Context(), u, pg.before, pg.limit)
	if err != nil {
		writeError(w, err)
		return
	}
	c.writeStatuses(w, r, list, pg, p.Bool("only_media"))
}

func (c *MastodonController) PublicTimeline(w http.ResponseWriter, r *http.Request) {
	p := c.params(w, r)
	if p == nil {
		return
	}
	pg := readPage(p)
	list, err := c.social.PublicTimeline(r.Context(), c.viewer(r), p.Bool("local"), pg.before, pg.limit)
	if err != nil {
		writeError(w, err)
		return
	}
	if p.Bool("remote") {
		kept := list[:0]
		for _, s := range list {
			if !s.Local {
				kept = append(kept, s)
			}
		}
		list = kept
	}
	c.writeStatuses(w, r, list, pg, p.Bool("only_media"))
}

func (c *MastodonController) TagTimeline(w http.ResponseWriter, r *http.Request) {
	p := c.params(w, r)
	if p == nil {
		return
	}
	pg := readPage(p)
	list, err := c.social.TagTimeline(r.Context(), c.viewer(r), r.PathValue("tag"), pg.before, pg.limit)
	if err != nil {
		writeError(w, err)
		return
	}
	c.writeStatuses(w, r, list, pg, p.Bool("only_media"))
}

// ---- statuses -----------------------------------------------------------------

func (c *MastodonController) statusURI(w http.ResponseWriter, r *http.Request) (string, bool) {
	uri, err := c.resolve(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return "", false
	}
	return uri, true
}

func (c *MastodonController) GetStatus(w http.ResponseWriter, r *http.Request) {
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	st, err := c.social.Status(r.Context(), c.viewer(r), uri)
	c.writeStatus(w, r, st, err)
}

func (c *MastodonController) StatusContext(w http.ResponseWriter, r *http.Request) {
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	th, err := c.social.Context(r.Context(), c.viewer(r), uri)
	if err != nil {
		writeError(w, err)
		return
	}
	v := c.view()
	all := append(append([]*models.Status{}, th.Ancestors...), th.Descendants...)
	if err := v.prepare(r.Context(), all, nil); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, obj{"ancestors": v.statuses(th.Ancestors), "descendants": v.statuses(th.Descendants)})
}

var fromMastoVisibility = map[string]string{
	"public": models.VisibilityPublic, "unlisted": models.VisibilityUnlisted,
	"private": models.VisibilityFollowers, "direct": models.VisibilityDirect,
}

func (c *MastodonController) CreateStatus(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	p := c.params(w, r)
	if p == nil {
		return
	}
	in := posts.CreatePostInput{
		Author:         u,
		Content:        p.Get("status"),
		ContentWarning: p.Get("spoiler_text"),
		Sensitive:      p.Bool("sensitive"),
		MediaIDs:       p.All("media_ids"),
	}
	if v := p.Get("visibility"); v != "" {
		in.Visibility = fromMastoVisibility[v]
		if in.Visibility == "" {
			writeError(w, fmt.Errorf("%w: unknown visibility", domerrors.ErrValidation))
			return
		}
	}
	if rid := p.Get("in_reply_to_id"); rid != "" {
		uri, err := c.resolve(r.Context(), rid)
		if err != nil {
			writeError(w, err)
			return
		}
		in.ReplyToURI = uri
	}
	if opts := p.All("poll[options]"); len(opts) > 0 {
		in.Poll = &posts.PollInput{Options: opts, ExpiresIn: p.Int("poll[expires_in]", 86400), Multiple: p.Bool("poll[multiple]")}
	}
	post, err := c.posts.Create(r.Context(), in)
	if err != nil {
		writeError(w, err)
		return
	}
	st, err := c.social.Status(r.Context(), u, post.URI)
	c.writeStatus(w, r, st, err)
}

func (c *MastodonController) DeleteStatus(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	st, err := c.social.Status(r.Context(), u, uri)
	if err != nil {
		writeError(w, err)
		return
	}
	if !st.Local || st.ID == "" {
		writeError(w, domerrors.ErrForbidden)
		return
	}
	v := c.view()
	if err := v.prepare(r.Context(), []*models.Status{st}, nil); err != nil {
		writeError(w, err)
		return
	}
	body := v.status(st)
	body["text"] = st.Content
	if err := c.posts.Delete(r.Context(), u, st.ID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// EditStatus implements PUT /api/v1/statuses/{id} (text, spoiler_text, sensitive).
func (c *MastodonController) EditStatus(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	p := c.params(w, r)
	if p == nil {
		return
	}
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	st, err := c.social.Status(r.Context(), u, uri)
	if err != nil {
		writeError(w, err)
		return
	}
	if !st.Local || st.ID == "" {
		writeError(w, domerrors.ErrForbidden)
		return
	}
	in := posts.EditPostInput{Content: st.Content, ContentWarning: st.ContentWarning, Sensitive: st.Sensitive}
	if p.Has("status") {
		in.Content = p.Get("status")
	}
	if p.Has("spoiler_text") {
		in.ContentWarning = p.Get("spoiler_text")
	}
	if p.Has("sensitive") {
		in.Sensitive = p.Bool("sensitive")
	}
	if _, err := c.posts.Edit(r.Context(), u, st.ID, in); err != nil {
		writeError(w, err)
		return
	}
	st, err = c.social.Status(r.Context(), u, uri)
	c.writeStatus(w, r, st, err)
}

func (c *MastodonController) StatusHistory(w http.ResponseWriter, r *http.Request) {
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	st, edits, err := c.social.History(r.Context(), c.viewer(r), uri)
	if err != nil {
		writeError(w, err)
		return
	}
	v := c.view()
	if err := v.prepare(r.Context(), []*models.Status{st}, nil); err != nil {
		writeError(w, err)
		return
	}
	out := make([]obj, 0, len(edits))
	for i, e := range edits {
		media := []obj{}
		if i == len(edits)-1 {
			for _, a := range st.Attachments {
				media = append(media, v.attachment(a))
			}
		}
		out = append(out, obj{"content": social.NoteContentHTML(e.Content, nil), "spoiler_text": e.ContentWarning,
			"sensitive": e.Sensitive, "created_at": ts(e.CreatedAt), "account": v.account(st.Author),
			"media_attachments": media, "emojis": []any{}, "poll": nil})
	}
	writeJSON(w, http.StatusOK, out)
}

func (c *MastodonController) StatusSource(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	st, err := c.social.Status(r.Context(), u, uri)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, obj{"id": r.PathValue("id"), "text": st.Content, "spoiler_text": st.ContentWarning})
}

func (c *MastodonController) Bookmarks(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	p := c.params(w, r)
	if p == nil {
		return
	}
	pg := readPage(p)
	list, err := c.social.Bookmarks(r.Context(), u, pg.before, pg.limit)
	if err != nil {
		writeError(w, err)
		return
	}
	c.writeStatuses(w, r, list, pg, false)
}

// StatusAction handles favourite/unfavourite/reblog/unreblog and bookmark stubs.
func (c *MastodonController) StatusAction(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var st *models.Status
	var err error
	switch r.PathValue("action") {
	case "favourite":
		st, err = c.social.Like(ctx, u, uri)
	case "unfavourite":
		st, err = c.social.Unlike(ctx, u, uri)
	case "reblog":
		st, err = c.social.Boost(ctx, u, uri)
	case "unreblog":
		st, err = c.social.Unboost(ctx, u, uri)
	case "bookmark":
		st, err = c.social.Bookmark(ctx, u, uri)
	case "unbookmark":
		st, err = c.social.Unbookmark(ctx, u, uri)
	case "pin":
		st, err = c.social.Pin(ctx, u, uri)
	case "unpin":
		st, err = c.social.Unpin(ctx, u, uri)
	case "mute", "unmute":
		st, err = c.social.Status(ctx, u, uri)
	default:
		writeError(w, domerrors.ErrNotFound)
		return
	}
	c.writeStatus(w, r, st, err)
}

// React implements Pleroma's PUT/DELETE /api/v1/pleroma/statuses/{id}/reactions/{emoji}.
func (c *MastodonController) React(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	emoji := r.PathValue("emoji")
	var st *models.Status
	var err error
	if r.Method == http.MethodDelete {
		st, err = c.social.Unreact(r.Context(), u, uri, emoji)
	} else {
		st, err = c.social.React(r.Context(), u, uri, emoji)
	}
	c.writeStatus(w, r, st, err)
}

func (c *MastodonController) Reactions(w http.ResponseWriter, r *http.Request) {
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	st, err := c.social.Status(r.Context(), c.viewer(r), uri)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c.view().reactions(st.Reactions))
}

// ---- polls --------------------------------------------------------------------

func (c *MastodonController) Poll(w http.ResponseWriter, r *http.Request) {
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	st, err := c.social.Status(r.Context(), c.viewer(r), uri)
	if err != nil {
		writeError(w, err)
		return
	}
	if st.Poll == nil {
		writeError(w, domerrors.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, c.view().poll(r.PathValue("id"), st.Poll))
}

func (c *MastodonController) Vote(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	p := c.params(w, r)
	if p == nil {
		return
	}
	uri, ok := c.statusURI(w, r)
	if !ok {
		return
	}
	var choices []int
	for _, s := range p.All("choices") {
		n, err := strconv.Atoi(s)
		if err != nil {
			writeError(w, domerrors.ErrValidation)
			return
		}
		choices = append(choices, n)
	}
	st, err := c.social.Vote(r.Context(), u, uri, choices)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c.view().poll(r.PathValue("id"), st.Poll))
}

// ---- notifications ------------------------------------------------------------

func (c *MastodonController) Notifications(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	p := c.params(w, r)
	if p == nil {
		return
	}
	limit := p.Int("limit", 20)
	if limit <= 0 || limit > 40 {
		limit = 20
	}
	maxID, _ := strconv.ParseInt(p.Get("max_id"), 10, 64)
	since, _ := strconv.ParseInt(p.Get("since_id"), 10, 64)
	if m, _ := strconv.ParseInt(p.Get("min_id"), 10, 64); m > since {
		since = m
	}
	types := map[string]bool{}
	for _, t := range p.All("types") {
		types[t] = true
	}
	excluded := map[string]bool{}
	for _, t := range p.All("exclude_types") {
		excluded[t] = true
	}
	list, err := c.social.Notifications(r.Context(), u, maxID, limit)
	if err != nil {
		writeError(w, err)
		return
	}
	var statuses []*models.Status
	var authors []models.Author
	for _, n := range list {
		authors = append(authors, n.Actor)
		if n.Status != nil {
			statuses = append(statuses, n.Status)
		}
	}
	v := c.view()
	if err := v.prepare(r.Context(), statuses, authors); err != nil {
		writeError(w, err)
		return
	}
	out := make([]obj, 0, len(list))
	for _, n := range list {
		typ := mastoNotificationType[n.Type]
		if typ == "" || n.ID <= since || (len(types) > 0 && !types[typ]) || excluded[typ] {
			continue
		}
		o := obj{"id": strconv.FormatInt(n.ID, 10), "type": typ, "created_at": ts(n.CreatedAt), "account": v.account(n.Actor), "status": nil}
		if n.Status != nil {
			o["status"] = v.status(n.Status)
		}
		if n.Emoji != "" {
			o["emoji"] = n.Emoji
		}
		o["pleroma"] = obj{"is_seen": n.Read}
		out = append(out, o)
	}
	if len(out) > 0 {
		q := r.URL.Query()
		q.Del("min_id")
		q.Del("since_id")
		q.Set("max_id", fmt.Sprint(out[len(out)-1]["id"]))
		next := "https://" + c.host + r.URL.Path + "?" + q.Encode()
		q.Del("max_id")
		q.Set("min_id", fmt.Sprint(out[0]["id"]))
		w.Header().Set("Link", `<`+next+`>; rel="next", <https://`+c.host+r.URL.Path+"?"+q.Encode()+`>; rel="prev"`)
	}
	writeJSON(w, http.StatusOK, out)
}

func (c *MastodonController) ClearNotifications(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	if err := c.social.MarkNotificationsRead(r.Context(), u); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, obj{})
}

// ---- media --------------------------------------------------------------------

func (c *MastodonController) UploadMedia(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	data, err := c.uploads.readUpload(w, r)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := c.media.Upload(r.Context(), u, data, r.FormValue("description"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c.view().attachment(*a))
}

func (c *MastodonController) GetMedia(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	a, err := c.media.Get(r.Context(), u, r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c.view().attachment(*a))
}

func (c *MastodonController) UpdateMedia(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	var p *params
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, domerrors.ErrValidation)
			return
		}
		p = &params{values: map[string][]string{}}
		p.withForm(r)
	} else if p = c.params(w, r); p == nil {
		return
	}
	id := r.PathValue("id")
	if p.Has("description") {
		if err := c.media.Describe(r.Context(), u, id, p.Get("description")); err != nil {
			writeError(w, err)
			return
		}
	}
	c.GetMedia(w, r)
}

// ---- search, lists of accounts, follow requests, reports ------------------------

func (c *MastodonController) Search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	typ := r.URL.Query().Get("type")
	res, err := c.social.Search(r.Context(), c.viewer(r), q)
	if err != nil {
		writeError(w, err)
		return
	}
	v := c.view()
	if err := v.prepare(r.Context(), res.Statuses, res.Accounts); err != nil {
		writeError(w, err)
		return
	}
	out := obj{"accounts": []obj{}, "statuses": []obj{}, "hashtags": []obj{}}
	if typ == "" || typ == "accounts" {
		out["accounts"] = v.accounts(res.Accounts)
	}
	if typ == "" || typ == "statuses" {
		out["statuses"] = v.statuses(res.Statuses)
	}
	if typ == "" || typ == "hashtags" {
		tags := make([]obj, 0, len(res.Hashtags))
		for _, t := range res.Hashtags {
			tags = append(tags, obj{"name": t.Tag, "url": "https://" + c.host + "/tags/" + url.PathEscape(t.Tag), "history": []any{}})
		}
		out["hashtags"] = tags
	}
	writeJSON(w, http.StatusOK, out)
}

func (c *MastodonController) TrendingTags(w http.ResponseWriter, r *http.Request) {
	list, err := c.social.TrendingTags(r.Context(), 10)
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]obj, 0, len(list))
	day := strconv.FormatInt(time.Now().UTC().Truncate(24*time.Hour).Unix(), 10)
	for _, t := range list {
		n := strconv.Itoa(t.Count)
		out = append(out, obj{"name": t.Tag, "url": "https://" + c.host + "/tags/" + url.PathEscape(t.Tag),
			"history": []obj{{"day": day, "uses": n, "accounts": n}}})
	}
	writeJSON(w, http.StatusOK, out)
}

func (c *MastodonController) Blocks(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	list, err := c.social.Blocks(r.Context(), u, false)
	c.writeAccounts(w, r, list, err)
}

func (c *MastodonController) Mutes(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	list, err := c.social.Blocks(r.Context(), u, true)
	c.writeAccounts(w, r, list, err)
}

func (c *MastodonController) FollowRequests(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	list, err := c.social.FollowRequests(r.Context(), u)
	c.writeAccounts(w, r, list, err)
}

func (c *MastodonController) AnswerFollowRequest(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	id := r.PathValue("id")
	uri, err := c.resolve(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	rel, err := c.social.AnswerFollowRequest(r.Context(), u, uri, r.PathValue("action") == "authorize")
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c.view().relationship(id, rel))
}

func (c *MastodonController) Report(w http.ResponseWriter, r *http.Request) {
	u := c.require(w, r)
	if u == nil {
		return
	}
	p := c.params(w, r)
	if p == nil {
		return
	}
	target, err := c.resolve(r.Context(), p.Get("account_id"))
	if err != nil {
		writeError(w, err)
		return
	}
	var uris []string
	for _, id := range p.All("status_ids") {
		if uri, err := c.resolve(r.Context(), id); err == nil {
			uris = append(uris, uri)
		}
	}
	rep, err := c.social.Report(r.Context(), u, target, uris, p.Get("comment"), p.Bool("forward"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, obj{"id": strconv.FormatInt(rep.ID, 10), "action_taken": false, "category": "other",
		"comment": rep.Comment, "forwarded": p.Bool("forward"), "created_at": ts(rep.CreatedAt),
		"status_ids": p.All("status_ids"), "rule_ids": []any{}, "target_account": obj{"id": p.Get("account_id")}})
}

// ---- small endpoints ----------------------------------------------------------

func (c *MastodonController) Preferences(w http.ResponseWriter, r *http.Request) {
	if c.require(w, r) == nil {
		return
	}
	writeJSON(w, http.StatusOK, obj{
		"posting:default:visibility": "public", "posting:default:sensitive": false, "posting:default:language": nil,
		"reading:expand:media": "default", "reading:expand:spoilers": false,
	})
}

// Empty answers endpoints of features this server does not have (lists, filters, …).
func EmptyList(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, []any{}) }

func EmptyObject(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, obj{}) }

// Routes lists the Mastodon API patterns. Patterns the web app also uses are
// combined with its handlers by the router (see Either).
func (c *MastodonController) Routes(o *OAuthController) map[string]http.HandlerFunc {
	r := map[string]http.HandlerFunc{
		"GET /api/v1/instance":                                   c.InstanceV1,
		"GET /api/v2/instance":                                   c.InstanceV2,
		"GET /api/v1/accounts/verify_credentials":                c.VerifyCredentials,
		"PATCH /api/v1/accounts/update_credentials":              c.UpdateCredentials,
		"GET /api/v1/accounts/relationships":                     c.Relationships,
		"GET /api/v1/accounts/search":                            c.SearchAccounts,
		"GET /api/v1/accounts/lookup":                            c.LookupAccount,
		"GET /api/v1/accounts/{id}":                              c.Account,
		"GET /api/v1/accounts/{id}/statuses":                     c.AccountStatuses,
		"GET /api/v1/accounts/{id}/followers":                    c.Followers,
		"GET /api/v1/accounts/{id}/following":                    c.Following,
		"POST /api/v1/accounts/{id}/{action}":                    c.AccountAction,
		"GET /api/v1/timelines/home":                             c.HomeTimeline,
		"GET /api/v1/timelines/public":                           c.PublicTimeline,
		"GET /api/v1/timelines/tag/{tag}":                        c.TagTimeline,
		"POST /api/v1/statuses":                                  c.CreateStatus,
		"GET /api/v1/statuses/{id}":                              c.GetStatus,
		"DELETE /api/v1/statuses/{id}":                           c.DeleteStatus,
		"PUT /api/v1/statuses/{id}":                              c.EditStatus,
		"GET /api/v1/statuses/{id}/history":                      c.StatusHistory,
		"GET /api/v1/statuses/{id}/source":                       c.StatusSource,
		"GET /api/v1/statuses/{id}/context":                      c.StatusContext,
		"POST /api/v1/statuses/{id}/{action}":                    c.StatusAction,
		"GET /api/v1/statuses/{id}/favourited_by":                EmptyList,
		"GET /api/v1/statuses/{id}/reblogged_by":                 EmptyList,
		"GET /api/v1/pleroma/statuses/{id}/reactions":            c.Reactions,
		"PUT /api/v1/pleroma/statuses/{id}/reactions/{emoji}":    c.React,
		"DELETE /api/v1/pleroma/statuses/{id}/reactions/{emoji}": c.React,
		"GET /api/v1/polls/{id}":                                 c.Poll,
		"POST /api/v1/polls/{id}/votes":                          c.Vote,
		"GET /api/v1/notifications":                              c.Notifications,
		"POST /api/v1/notifications/clear":                       c.ClearNotifications,
		"POST /api/v1/notifications/{id}/dismiss":                EmptyObject,
		"POST /api/v1/media":                                     c.UploadMedia,
		"POST /api/v2/media":                                     c.UploadMedia,
		"GET /api/v1/media/{id}":                                 c.GetMedia,
		"PUT /api/v1/media/{id}":                                 c.UpdateMedia,
		"GET /api/v2/search":                                     c.Search,
		"GET /api/v1/trends":                                     c.TrendingTags,
		"GET /api/v1/trends/tags":                                c.TrendingTags,
		"GET /api/v1/blocks":                                     c.Blocks,
		"GET /api/v1/mutes":                                      c.Mutes,
		"GET /api/v1/follow_requests":                            c.FollowRequests,
		"POST /api/v1/follow_requests/{id}/{action}":             c.AnswerFollowRequest,
		"POST /api/v1/reports":                                   c.Report,
		"GET /api/v1/preferences":                                c.Preferences,
		"GET /api/v1/markers":                                    EmptyObject,
		"POST /api/v1/markers":                                   EmptyObject,
		"GET /api/v1/instance/peers":                             EmptyList,
		"GET /api/v1/instance/activity":                          EmptyList,
		"GET /api/v1/instance/rules":                             EmptyList,
		"GET /api/v1/custom_emojis":                              EmptyList,
		"GET /api/v1/filters":                                    EmptyList,
		"GET /api/v2/filters":                                    EmptyList,
		"GET /api/v1/lists":                                      EmptyList,
		"GET /api/v1/announcements":                              EmptyList,
		"GET /api/v1/followed_tags":                              EmptyList,
		"GET /api/v1/featured_tags":                              EmptyList,
		"GET /api/v1/conversations":                              EmptyList,
		"GET /api/v1/bookmarks":                                  c.Bookmarks,
		"GET /api/v1/favourites":                                 EmptyList,
		"GET /api/v1/endorsements":                               EmptyList,
		"GET /api/v1/suggestions":                                EmptyList,
		"GET /api/v2/suggestions":                                EmptyList,
		"GET /api/v1/scheduled_statuses":                         EmptyList,
		"GET /api/v1/domain_blocks":                              EmptyList,
		"GET /api/v1/trends/statuses":                            EmptyList,
		"GET /api/v1/trends/links":                               EmptyList,
		"GET /avatars/original/missing.png":                      Placeholder(false),
		"GET /headers/original/missing.png":                      Placeholder(true),
	}
	if o != nil {
		r["POST /api/v1/apps"] = o.RegisterApp
		r["GET /api/v1/apps/verify_credentials"] = o.VerifyApp
		r["GET /oauth/authorize"] = o.Authorize
		r["POST /oauth/authorize"] = o.Authorize
		r["POST /oauth/token"] = o.Token
		r["POST /oauth/revoke"] = o.Revoke
		r["GET /.well-known/oauth-authorization-server"] = o.Metadata
	}
	return r
}
