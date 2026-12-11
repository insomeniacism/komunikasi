package repositories

import (
	"context"
	"database/sql"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	apprepo "github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// MariaStatusRepository hydrates local posts and remote notes into models.Status
// and assembles timelines by merging small, indexed queries in Go.
type MariaStatusRepository struct {
	db          *sql.DB
	localPrefix string // https://domain/users/
}

func NewMariaStatusRepository(db *sql.DB, localPrefix string) *MariaStatusRepository {
	return &MariaStatusRepository{db: db, localPrefix: localPrefix}
}

const maxFollowees = 5000

func (r *MariaStatusRepository) localUsername(uri string) (string, bool) {
	if !strings.HasPrefix(uri, r.localPrefix) {
		return "", false
	}
	name := strings.TrimPrefix(uri, r.localPrefix)
	if name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return name, true
}

func (r *MariaStatusRepository) entries(ctx context.Context, q string, args ...any) ([]apprepo.TimelineEntry, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]apprepo.TimelineEntry, 0)
	for rows.Next() {
		var e apprepo.TimelineEntry
		if err := rows.Scan(&e.URI, &e.SortAt, &e.BoostedBy); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func merge(limit int, lists ...[]apprepo.TimelineEntry) []apprepo.TimelineEntry {
	all := make([]apprepo.TimelineEntry, 0)
	seen := make(map[string]bool)
	for _, l := range lists {
		for _, e := range l {
			key := e.URI + "|" + e.BoostedBy
			if !seen[key] {
				seen[key] = true
				all = append(all, e)
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].SortAt.After(all[j].SortAt) })
	if len(all) > limit {
		all = all[:limit]
	}
	return all
}

func (r *MariaStatusRepository) localPosts(ctx context.Context, usernames, visibilities []string, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	if len(usernames) == 0 {
		return nil, nil
	}
	uph, uargs := placeholders(usernames)
	vph, vargs := placeholders(visibilities)
	args := append(append(uargs, vargs...), before, limit)
	return r.entries(ctx, `SELECT p.uri, p.created_at, '' FROM posts p JOIN users u ON u.id = p.user_id
		WHERE u.username IN (`+uph+`) AND p.visibility IN (`+vph+`) AND p.created_at < ?
		ORDER BY p.created_at DESC LIMIT ?`, args...)
}

func (r *MariaStatusRepository) remoteNotes(ctx context.Context, actors, visibilities []string, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	if len(actors) == 0 {
		return nil, nil
	}
	aph, aargs := placeholders(actors)
	vph, vargs := placeholders(visibilities)
	args := append(append(aargs, vargs...), before, limit)
	return r.entries(ctx, `SELECT uri, published, '' FROM remote_notes
		WHERE actor IN (`+aph+`) AND visibility IN (`+vph+`) AND published < ?
		ORDER BY published DESC LIMIT ?`, args...)
}

func (r *MariaStatusRepository) announces(ctx context.Context, actors []string, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	if len(actors) == 0 {
		return nil, nil
	}
	ph, args := placeholders(actors)
	args = append(args, before, limit)
	return r.entries(ctx, `SELECT object, created_at, actor FROM interactions
		WHERE type = 'announce' AND actor IN (`+ph+`) AND created_at < ?
		ORDER BY created_at DESC LIMIT ?`, args...)
}

var allVisibilities = []string{models.VisibilityPublic, models.VisibilityUnlisted, models.VisibilityFollowers}

func (r *MariaStatusRepository) Home(ctx context.Context, viewer string, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	followees, err := (&MariaFollowRepository{db: r.db}).ListFollowing(ctx, viewer, maxFollowees, 0)
	if err != nil {
		return nil, err
	}
	var localUsers, remoteActors []string
	if name, ok := r.localUsername(viewer); ok {
		localUsers = append(localUsers, name)
	}
	for _, f := range followees {
		if name, ok := r.localUsername(f); ok {
			localUsers = append(localUsers, name)
		} else {
			remoteActors = append(remoteActors, f)
		}
	}

	local, err := r.localPosts(ctx, localUsers, allVisibilities, before, limit)
	if err != nil {
		return nil, err
	}
	remote, err := r.remoteNotes(ctx, remoteActors, allVisibilities, before, limit)
	if err != nil {
		return nil, err
	}
	boosts, err := r.announces(ctx, append([]string{viewer}, followees...), before, limit)
	if err != nil {
		return nil, err
	}
	direct, err := r.Direct(ctx, viewer, before, limit)
	if err != nil {
		return nil, err
	}
	return merge(limit, local, remote, boosts, direct), nil
}

func (r *MariaStatusRepository) Public(ctx context.Context, localOnly bool, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	local, err := r.entries(ctx, `SELECT uri, created_at, '' FROM posts
		WHERE visibility = 'public' AND created_at < ? ORDER BY created_at DESC LIMIT ?`, before, limit)
	if err != nil || localOnly {
		return local, err
	}
	remote, err := r.entries(ctx, `SELECT uri, published, '' FROM remote_notes
		WHERE visibility = 'public' AND in_reply_to = '' AND published < ? ORDER BY published DESC LIMIT ?`, before, limit)
	if err != nil {
		return nil, err
	}
	return merge(limit, local, remote), nil
}

func (r *MariaStatusRepository) ByAuthor(ctx context.Context, actor string, visibilities []string, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	var own []apprepo.TimelineEntry
	var err error
	if name, ok := r.localUsername(actor); ok {
		own, err = r.localPosts(ctx, []string{name}, visibilities, before, limit)
	} else {
		own, err = r.remoteNotes(ctx, []string{actor}, visibilities, before, limit)
	}
	if err != nil {
		return nil, err
	}
	boosts, err := r.announces(ctx, []string{actor}, before, limit)
	if err != nil {
		return nil, err
	}
	return merge(limit, own, boosts), nil
}

func (r *MariaStatusRepository) Replies(ctx context.Context, uri string, limit int) ([]string, error) {
	entries, err := r.entries(ctx, `SELECT uri, created_at, '' FROM posts WHERE in_reply_to = ?
		UNION ALL SELECT uri, published, '' FROM remote_notes WHERE in_reply_to = ?
		ORDER BY 2 ASC LIMIT ?`, uri, uri, limit)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.URI
	}
	return out, nil
}

// fallbackAuthor derives a display identity for an actor we have not cached.
func fallbackAuthor(actor string) models.Author {
	u, err := url.Parse(actor)
	if err != nil {
		return models.Author{URI: actor, Username: actor, Acct: actor, DisplayName: actor}
	}
	name := path.Base(u.Path)
	return models.Author{URI: actor, Username: name, Acct: name + "@" + u.Host, DisplayName: name, URL: actor}
}

func (r *MariaStatusRepository) ByURIs(ctx context.Context, uris []string, viewer string) (map[string]*models.Status, error) {
	out := make(map[string]*models.Status, len(uris))
	if len(uris) == 0 {
		return out, nil
	}
	ph, args := placeholders(uris)

	rows, err := r.db.QueryContext(ctx, `SELECT p.id, p.uri, p.url, p.content, p.content_warning, p.visibility,
		p.in_reply_to, p.is_sensitive, p.created_at, p.edited_at, u.username, u.display_name, u.avatar_url
		FROM posts p JOIN users u ON u.id = p.user_id WHERE p.uri IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		s := &models.Status{Local: true}
		var username, display, avatar string
		var edited sql.NullTime
		if err := rows.Scan(&s.ID, &s.URI, &s.URL, &s.Content, &s.ContentWarning, &s.Visibility,
			&s.InReplyTo, &s.Sensitive, &s.CreatedAt, &edited, &username, &display, &avatar); err != nil {
			rows.Close()
			return nil, err
		}
		s.Author = models.Author{URI: r.localPrefix + username, Username: username, Acct: username, DisplayName: display, Local: true, Avatar: avatar}
		if edited.Valid {
			t := edited.Time
			s.EditedAt = &t
		}
		out[s.URI] = s
	}
	rows.Close()

	rows, err = r.db.QueryContext(ctx, `SELECT n.uri, n.url, n.content, n.content_warning, n.visibility, n.in_reply_to,
		n.is_sensitive, n.published, n.edited_at, n.actor, COALESCE(a.preferred_username, ''), COALESCE(a.domain, ''), COALESCE(a.display_name, ''),
		COALESCE(a.url, ''), COALESCE(a.avatar_url, '')
		FROM remote_notes n LEFT JOIN remote_actors a ON a.id = n.actor WHERE n.uri IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		s := &models.Status{}
		var actor, username, domain, display, profile, avatar string
		var edited sql.NullTime
		if err := rows.Scan(&s.URI, &s.URL, &s.Content, &s.ContentWarning, &s.Visibility, &s.InReplyTo,
			&s.Sensitive, &s.CreatedAt, &edited, &actor, &username, &domain, &display, &profile, &avatar); err != nil {
			rows.Close()
			return nil, err
		}
		if username == "" {
			s.Author = fallbackAuthor(actor)
		} else {
			s.Author = models.Author{URI: actor, Username: username, Acct: username + "@" + domain, DisplayName: display, URL: profile, Avatar: avatar}
		}
		if s.Author.DisplayName == "" {
			s.Author.DisplayName = s.Author.Username
		}
		if s.URL == "" {
			s.URL = s.URI
		}
		if edited.Valid {
			t := edited.Time
			s.EditedAt = &t
		}
		out[s.URI] = s
	}
	rows.Close()

	if len(out) == 0 {
		return out, nil
	}
	found := make([]string, 0, len(out))
	for k := range out {
		found = append(found, k)
	}
	fph, fargs := placeholders(found)

	attachments, err := (&MariaAttachmentRepository{db: r.db}).ForStatuses(ctx, found)
	if err != nil {
		return nil, err
	}
	for uri, s := range out {
		s.Attachments = attachments[uri]
		if s.Attachments == nil {
			s.Attachments = []models.Attachment{}
		}
	}

	if err := r.hydrateReactions(ctx, out, found, viewer); err != nil {
		return nil, err
	}
	if err := r.hydratePolls(ctx, out, found, viewer); err != nil {
		return nil, err
	}

	// Pins (by the status author) and the viewer's bookmarks.
	rows, err = r.db.QueryContext(ctx, `SELECT uri, actor FROM pins WHERE uri IN (`+fph+`)`, fargs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uri, actor string
		if err := rows.Scan(&uri, &actor); err != nil {
			rows.Close()
			return nil, err
		}
		if s := out[uri]; s != nil && s.Author.URI == actor {
			s.Pinned = true
		}
	}
	rows.Close()
	if viewer != "" {
		rows, err = r.db.QueryContext(ctx, `SELECT uri FROM bookmarks WHERE actor = ? AND uri IN (`+fph+`)`,
			append([]any{viewer}, fargs...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var uri string
			if err := rows.Scan(&uri); err != nil {
				rows.Close()
				return nil, err
			}
			if s := out[uri]; s != nil {
				s.Bookmarked = true
			}
		}
		rows.Close()
	}

	// Like / boost counts.
	rows, err = r.db.QueryContext(ctx, `SELECT object, type, COUNT(*) FROM interactions
		WHERE object IN (`+fph+`) GROUP BY object, type`, fargs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var obj, typ string
		var n int
		if err := rows.Scan(&obj, &typ, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if s := out[obj]; s != nil {
			if typ == models.InteractionLike {
				s.Likes = n
			} else {
				s.Boosts = n
			}
		}
	}
	rows.Close()

	// Reply counts.
	rows, err = r.db.QueryContext(ctx, `SELECT in_reply_to, COUNT(*) FROM (
			SELECT in_reply_to FROM posts WHERE in_reply_to IN (`+fph+`)
			UNION ALL SELECT in_reply_to FROM remote_notes WHERE in_reply_to IN (`+fph+`)
		) t GROUP BY in_reply_to`, append(fargs, fargs...)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var obj string
		var n int
		if err := rows.Scan(&obj, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if s := out[obj]; s != nil {
			s.Replies = n
		}
	}
	rows.Close()

	if viewer != "" {
		rows, err = r.db.QueryContext(ctx, `SELECT object, type FROM interactions WHERE actor = ? AND object IN (`+fph+`)`,
			append([]any{viewer}, fargs...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var obj, typ string
			if err := rows.Scan(&obj, &typ); err != nil {
				rows.Close()
				return nil, err
			}
			if s := out[obj]; s != nil {
				if typ == models.InteractionLike {
					s.Liked = true
				} else {
					s.Boosted = true
				}
			}
		}
		rows.Close()
	}
	return out, nil
}

// Authors hydrates display info for actor URIs (local and remote).
func (r *MariaStatusRepository) Authors(ctx context.Context, uris []string) (map[string]models.Author, error) {
	out := make(map[string]models.Author, len(uris))
	var localNames, remote []string
	for _, u := range uris {
		if name, ok := r.localUsername(u); ok {
			localNames = append(localNames, name)
		} else if u != "" {
			remote = append(remote, u)
		}
	}
	if len(localNames) > 0 {
		ph, args := placeholders(localNames)
		rows, err := r.db.QueryContext(ctx, `SELECT username, display_name, avatar_url FROM users WHERE username IN (`+ph+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var name, display, avatar string
			if err := rows.Scan(&name, &display, &avatar); err != nil {
				rows.Close()
				return nil, err
			}
			out[r.localPrefix+name] = models.Author{URI: r.localPrefix + name, Username: name, Acct: name, DisplayName: display, Local: true, Avatar: avatar}
		}
		rows.Close()
	}
	actors, err := (&MariaRemoteActorRepository{db: r.db}).FindByIDs(ctx, remote)
	if err != nil {
		return nil, err
	}
	for _, u := range remote {
		a, ok := actors[u]
		if !ok {
			out[u] = fallbackAuthor(u)
			continue
		}
		display := a.DisplayName
		if display == "" {
			display = a.Username
		}
		out[u] = models.Author{URI: a.ID, Username: a.Username, Acct: a.Acct(), DisplayName: display, URL: a.URL, Avatar: a.AvatarURL}
	}
	return out, nil
}

func (r *MariaStatusRepository) Tag(ctx context.Context, tag string, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	return r.entries(ctx, `SELECT uri, created_at, '' FROM status_tags WHERE tag = ? AND created_at < ?
		ORDER BY created_at DESC LIMIT ?`, tag, before, limit)
}

func (r *MariaStatusRepository) Direct(ctx context.Context, viewer string, before time.Time, limit int) ([]apprepo.TimelineEntry, error) {
	name, _ := r.localUsername(viewer)
	local, err := r.entries(ctx, `SELECT p.uri, p.created_at, '' FROM posts p JOIN users u ON u.id = p.user_id
		WHERE p.visibility = 'direct' AND p.created_at < ?
			AND (u.username = ? OR p.uri IN (SELECT uri FROM status_recipients WHERE actor = ?))
		ORDER BY p.created_at DESC LIMIT ?`, before, name, viewer, limit)
	if err != nil {
		return nil, err
	}
	remote, err := r.entries(ctx, `SELECT n.uri, n.published, '' FROM remote_notes n
		JOIN status_recipients s ON s.uri = n.uri
		WHERE s.actor = ? AND n.visibility = 'direct' AND n.published < ?
		ORDER BY n.published DESC LIMIT ?`, viewer, before, limit)
	if err != nil {
		return nil, err
	}
	return merge(limit, local, remote), nil
}

func (r *MariaStatusRepository) SearchStatuses(ctx context.Context, q string, limit int) ([]apprepo.TimelineEntry, error) {
	pattern := "%" + likeEscape(q) + "%"
	local, err := r.entries(ctx, `SELECT uri, created_at, '' FROM posts WHERE visibility = 'public' AND content LIKE ?
		ORDER BY created_at DESC LIMIT ?`, pattern, limit)
	if err != nil {
		return nil, err
	}
	remote, err := r.entries(ctx, `SELECT uri, published, '' FROM remote_notes WHERE visibility = 'public' AND content LIKE ?
		ORDER BY published DESC LIMIT ?`, pattern, limit)
	if err != nil {
		return nil, err
	}
	return merge(limit, local, remote), nil
}

func (r *MariaStatusRepository) SearchAccounts(ctx context.Context, q string, limit int) ([]models.Author, error) {
	pattern := "%" + likeEscape(q) + "%"
	out := make([]models.Author, 0)
	rows, err := r.db.QueryContext(ctx, `SELECT username, display_name, avatar_url FROM users
		WHERE suspended_at IS NULL AND (username LIKE ? OR display_name LIKE ?) ORDER BY username LIMIT ?`, pattern, pattern, limit)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var name, display, avatar string
		if err := rows.Scan(&name, &display, &avatar); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, models.Author{URI: r.localPrefix + name, Username: name, Acct: name, DisplayName: display, Local: true, Avatar: avatar})
	}
	rows.Close()
	rows, err = r.db.QueryContext(ctx, `SELECT `+actorCols+` FROM remote_actors
		WHERE preferred_username LIKE ? OR display_name LIKE ? ORDER BY updated_at DESC LIMIT ?`, pattern, pattern, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanActor(rows)
		if err != nil {
			return nil, err
		}
		display := a.DisplayName
		if display == "" {
			display = a.Username
		}
		out = append(out, models.Author{URI: a.ID, Username: a.Username, Acct: a.Acct(), DisplayName: display, URL: a.URL, Avatar: a.AvatarURL})
	}
	return out, rows.Err()
}

func (r *MariaStatusRepository) hydrateReactions(ctx context.Context, out map[string]*models.Status, uris []string, viewer string) error {
	for _, s := range out {
		s.Reactions = []models.ReactionCount{}
	}
	ph, args := placeholders(uris)
	rows, err := r.db.QueryContext(ctx, `SELECT object, emoji, COUNT(*), SUM(actor = ?) FROM reactions
		WHERE object IN (`+ph+`) GROUP BY object, emoji ORDER BY MIN(created_at)`, append([]any{viewer}, args...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var obj string
		var rc models.ReactionCount
		var mine int
		if err := rows.Scan(&obj, &rc.Emoji, &rc.Count, &mine); err != nil {
			return err
		}
		rc.Me = mine > 0
		if s := out[obj]; s != nil {
			s.Reactions = append(s.Reactions, rc)
		}
	}
	return rows.Err()
}

func (r *MariaStatusRepository) hydratePolls(ctx context.Context, out map[string]*models.Status, uris []string, viewer string) error {
	repo := &MariaPollRepository{db: r.db}
	polls, err := repo.ForStatuses(ctx, uris)
	if err != nil || len(polls) == 0 {
		return err
	}
	var local []string
	pollURIs := make([]string, 0, len(polls))
	for uri := range polls {
		pollURIs = append(pollURIs, uri)
		if out[uri] != nil && out[uri].Local {
			local = append(local, uri)
		}
	}
	counts, voters, err := repo.Tally(ctx, local)
	if err != nil {
		return err
	}
	own, err := repo.OwnVotes(ctx, pollURIs, viewer)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for uri, p := range polls {
		s := out[uri]
		if s == nil {
			continue
		}
		if s.Local {
			for i := range p.Options {
				p.Options[i].Votes = counts[uri][i]
			}
			p.VotersCount = voters[uri]
		}
		if v := own[uri]; v != nil {
			p.OwnVotes, p.Voted = v, true
		}
		p.Expired = p.Closed(now)
		s.Poll = p
	}
	return nil
}
