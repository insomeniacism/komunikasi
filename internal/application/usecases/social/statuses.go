package social

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/services"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

const (
	defaultPage = 30
	maxPage     = 60
	maxMentions = 10
)

func pageSize(limit int) int {
	if limit <= 0 || limit > maxPage {
		return defaultPage
	}
	return limit
}

func beforeOrNow(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC().Add(time.Minute)
	}
	return t
}

func (s *Service) viewerURI(viewer *models.User) string {
	if viewer == nil {
		return ""
	}
	return s.ActorURI(viewer.Username)
}

// canView applies visibility rules for viewer (nil = anonymous).
func (s *Service) canView(ctx context.Context, viewer *models.User, st *models.Status) bool {
	if st.Visibility == models.VisibilityPublic || st.Visibility == models.VisibilityUnlisted {
		return true
	}
	if viewer == nil {
		return false
	}
	me := s.ActorURI(viewer.Username)
	if st.Author.URI == me {
		return true
	}
	if st.Visibility == models.VisibilityFollowers && s.isFollowing(ctx, me, st.Author.URI) {
		return true
	}
	ok, _ := s.Meta.IsRecipient(ctx, st.URI, me)
	return ok
}

// hiddenFor returns the actors blocked/muted relative to viewer (nil for anonymous).
func (s *Service) hiddenFor(ctx context.Context, viewer *models.User) map[string]bool {
	if viewer == nil {
		return nil
	}
	hidden, err := s.Moderation.Hidden(ctx, s.ActorURI(viewer.Username))
	if err != nil {
		s.Logger.Warn("hidden_lookup_failed", "error", err)
	}
	return hidden
}

// hydrate turns timeline entries into visible statuses, preserving order.
func (s *Service) hydrate(ctx context.Context, viewer *models.User, entries []repositories.TimelineEntry) ([]*models.Status, error) {
	uris := make([]string, 0, len(entries))
	var boosters []string
	for _, e := range entries {
		uris = append(uris, e.URI)
		if e.BoostedBy != "" {
			boosters = append(boosters, e.BoostedBy)
		}
	}
	byURI, err := s.Statuses.ByURIs(ctx, uris, s.viewerURI(viewer))
	if err != nil {
		return nil, err
	}
	authors, err := s.Statuses.Authors(ctx, boosters)
	if err != nil {
		return nil, err
	}
	hidden := s.hiddenFor(ctx, viewer)
	out := make([]*models.Status, 0, len(entries))
	for _, e := range entries {
		base, ok := byURI[e.URI]
		if !ok || hidden[base.Author.URI] || (e.BoostedBy != "" && hidden[e.BoostedBy]) || !s.canView(ctx, viewer, base) {
			continue
		}
		st := *base
		st.SortAt = e.SortAt
		if e.BoostedBy != "" {
			if !boostable(st.Visibility) {
				continue // only public/unlisted posts can be boosted
			}
			a := authors[e.BoostedBy]
			st.BoostedBy = &a
		}
		out = append(out, &st)
	}
	return out, nil
}

func (s *Service) HomeTimeline(ctx context.Context, viewer *models.User, before time.Time, limit int) ([]*models.Status, error) {
	entries, err := s.Statuses.Home(ctx, s.ActorURI(viewer.Username), beforeOrNow(before), pageSize(limit))
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, viewer, entries)
}

func (s *Service) PublicTimeline(ctx context.Context, viewer *models.User, localOnly bool, before time.Time, limit int) ([]*models.Status, error) {
	entries, err := s.Statuses.Public(ctx, localOnly, beforeOrNow(before), pageSize(limit))
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, viewer, entries)
}

// Status returns one status (fetching a remote one on demand) if visible.
func (s *Service) Status(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	if err := s.ensureNote(ctx, viewer, uri); err != nil {
		return nil, err
	}
	list, err := s.hydrate(ctx, viewer, []repositories.TimelineEntry{{URI: uri}})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, domerrors.ErrNotFound
	}
	return list[0], nil
}

// StatusByID resolves a local post id.
func (s *Service) StatusByID(ctx context.Context, viewer *models.User, id string) (*models.Status, error) {
	p, err := s.Posts.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.Status(ctx, viewer, p.URI)
}

// Thread is a status with its ancestors (oldest first) and replies.
type Thread struct {
	Ancestors   []*models.Status `json:"ancestors"`
	Status      *models.Status   `json:"status"`
	Descendants []*models.Status `json:"descendants"`
}

func (s *Service) Context(ctx context.Context, viewer *models.User, uri string) (*Thread, error) {
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	th := &Thread{Status: st, Ancestors: []*models.Status{}, Descendants: []*models.Status{}}

	parent := st.InReplyTo
	for depth := 0; parent != "" && depth < 15; depth++ {
		p, err := s.Status(ctx, viewer, parent)
		if err != nil {
			break
		}
		th.Ancestors = append([]*models.Status{p}, th.Ancestors...)
		parent = p.InReplyTo
	}

	// Breadth-first replies, three levels deep.
	level := []string{st.URI}
	for depth := 0; depth < 3 && len(level) > 0 && len(th.Descendants) < 60; depth++ {
		var next []repositories.TimelineEntry
		for _, u := range level {
			replies, err := s.Statuses.Replies(ctx, u, 40)
			if err != nil {
				return nil, err
			}
			for _, r := range replies {
				next = append(next, repositories.TimelineEntry{URI: r})
			}
		}
		list, err := s.hydrate(ctx, viewer, next)
		if err != nil {
			return nil, err
		}
		level = level[:0]
		for _, r := range list {
			th.Descendants = append(th.Descendants, r)
			level = append(level, r.URI)
		}
	}
	return th, nil
}

// ---- remote notes ----------------------------------------------------------

type noteDoc struct {
	ID           string          `json:"id"`
	Type         string          `json:"type"`
	AttributedTo json.RawMessage `json:"attributedTo"`
	URL          json.RawMessage `json:"url"`
	Content      string          `json:"content"`
	Summary      string          `json:"summary"`
	Published    string          `json:"published"`
	Updated      string          `json:"updated"`
	InReplyTo    json.RawMessage `json:"inReplyTo"`
	To           json.RawMessage `json:"to"`
	CC           json.RawMessage `json:"cc"`
	Tag          json.RawMessage `json:"tag"`
	Attachment   json.RawMessage `json:"attachment"`
	Sensitive    bool            `json:"sensitive"`
	Name         string          `json:"name"`
	OneOf        json.RawMessage `json:"oneOf"`
	AnyOf        json.RawMessage `json:"anyOf"`
	EndTime      string          `json:"endTime"`
	Closed       string          `json:"closed"`
	VotersCount  int             `json:"votersCount"`
}

const maxRemoteAttachments = 8

// parseAttachments keeps https media references from a remote note.
func parseAttachments(raw json.RawMessage) []models.Attachment {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		if federation.IsObject(raw) {
			items = []json.RawMessage{raw}
		}
	}
	out := make([]models.Attachment, 0, len(items))
	for _, it := range items {
		var a struct {
			Type      string          `json:"type"`
			MediaType string          `json:"mediaType"`
			URL       json.RawMessage `json:"url"`
			Name      string          `json:"name"`
			Width     int             `json:"width"`
			Height    int             `json:"height"`
		}
		if json.Unmarshal(it, &a) != nil {
			continue
		}
		u := federation.FirstURL(a.URL, "")
		if !strings.HasPrefix(u, "https://") || len(u) > 1024 {
			continue
		}
		ct := a.MediaType
		if ct == "" {
			switch a.Type {
			case "Image":
				ct = "image/jpeg"
			case "Video":
				ct = "video/mp4"
			case "Audio":
				ct = "audio/mpeg"
			default:
				ct = "application/octet-stream"
			}
		}
		out = append(out, models.Attachment{URL: u, ContentType: truncate(ct, 100), Description: truncate(a.Name, 1500),
			Width: max(a.Width, 0), Height: max(a.Height, 0)})
		if len(out) >= maxRemoteAttachments {
			break
		}
	}
	return out
}

var noteTypes = map[string]bool{"Note": true, "Article": true, "Question": true, "Page": true}

// stringList decodes a JSON string or array of strings.
func stringList(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	var many []string
	_ = json.Unmarshal(raw, &many)
	return many
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v || (v == asPublic && (x == "as:Public" || x == "Public")) {
			return true
		}
	}
	return false
}

// toRemoteNote validates a note document; it returns nil for unsupported or direct notes.
func (n *noteDoc) toRemoteNote() (*models.RemoteNote, []string) {
	if n.ID == "" || !noteTypes[n.Type] {
		return nil, nil
	}
	author := federation.FirstURL(n.AttributedTo, "")
	if author == "" || hostOf(author) != hostOf(n.ID) {
		return nil, nil
	}
	to, cc := stringList(n.To), stringList(n.CC)
	visibility := ""
	switch {
	case contains(to, asPublic):
		visibility = models.VisibilityPublic
	case contains(cc, asPublic):
		visibility = models.VisibilityUnlisted
	default:
		for _, a := range append(to, cc...) {
			if strings.HasSuffix(a, "/followers") || strings.Contains(a, "/followers") {
				visibility = models.VisibilityFollowers
			}
		}
	}
	if visibility == "" {
		if len(to)+len(cc) == 0 {
			return nil, nil
		}
		visibility = models.VisibilityDirect
	}
	note := &models.RemoteNote{
		URI:            n.ID,
		Actor:          author,
		URL:            federation.FirstURL(n.URL, n.ID),
		Content:        federation.HTMLToText(n.Content),
		ContentWarning: truncate(strings.TrimSpace(n.Summary), 500),
		InReplyTo:      federation.FirstURL(n.InReplyTo, ""),
		Visibility:     visibility,
		Published:      time.Now().UTC(),
		Sensitive:      n.Sensitive,
		Attachments:    parseAttachments(n.Attachment),
	}
	if n.Type == "Question" {
		note.Poll = parseQuestion(n)
	}
	if t, err := time.Parse(time.RFC3339, n.Published); err == nil {
		note.Published = t.UTC()
	}
	// Mentioned actors (for notifications).
	var tags []struct {
		Type string `json:"type"`
		Href string `json:"href"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(n.Tag, &tags)
	var mentions []string
	for _, t := range tags {
		switch t.Type {
		case "Mention":
			if t.Href != "" {
				mentions = append(mentions, t.Href)
			}
		case "Hashtag":
			if tag := NormalizeTag(t.Name); tag != "" && len(note.Tags) < maxTags {
				note.Tags = append(note.Tags, tag)
			}
		}
	}
	return note, append(mentions, append(to, cc...)...)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// ensureNote makes sure uri exists locally, fetching a remote note if needed.
func (s *Service) ensureNote(ctx context.Context, viewer *models.User, uri string) error {
	if s.isLocalURI(uri) {
		_, err := s.Posts.FindByURI(ctx, uri)
		return err
	}
	if _, err := s.Notes.Find(ctx, uri); err == nil {
		return nil
	}
	if !strings.HasPrefix(uri, "https://") {
		return domerrors.ErrNotFound
	}
	var doc noteDoc
	if err := s.Fetcher.GetJSON(ctx, uri, acceptAS, s.signer(viewer), &doc); err != nil {
		return fmt.Errorf("%w: could not fetch note", domerrors.ErrNotFound)
	}
	note, _ := doc.toRemoteNote()
	if note == nil || note.URI != uri && hostOf(note.URI) != hostOf(uri) {
		return fmt.Errorf("%w: unsupported object", domerrors.ErrNotFound)
	}
	if _, err := s.ResolveActor(ctx, note.Actor, s.signer(viewer), false); err != nil {
		return err
	}
	return s.storeNote(ctx, note, nil)
}

// storeNote saves a remote note with its hashtags and local recipients.
func (s *Service) storeNote(ctx context.Context, note *models.RemoteNote, addressed []string) error {
	if err := s.Notes.Upsert(ctx, note); err != nil {
		return err
	}
	if s.Attachments != nil {
		if err := s.Attachments.ReplaceRemote(ctx, note.URI, note.Attachments); err != nil {
			return err
		}
	}
	if note.Poll != nil && s.Polls != nil {
		note.Poll.StatusURI = note.URI
		if err := s.Polls.Save(ctx, note.Poll); err != nil {
			return err
		}
	}
	if note.Visibility == models.VisibilityPublic && len(note.Tags) > 0 {
		if err := s.Meta.SetTags(ctx, note.URI, note.Tags, note.Published); err != nil {
			return err
		}
	}
	if note.Visibility == models.VisibilityFollowers || note.Visibility == models.VisibilityDirect {
		var locals []string
		for _, a := range addressed {
			if _, ok := s.LocalUsername(a); ok {
				locals = append(locals, a)
			}
		}
		return s.Meta.SetRecipients(ctx, note.URI, locals)
	}
	return nil
}

// boostable reports whether statuses with this visibility may be announced.
func boostable(visibility string) bool {
	return visibility == models.VisibilityPublic || visibility == models.VisibilityUnlisted
}

// ---- interactions ----------------------------------------------------------

// statusAuthorInbox returns the remote author's inbox, or "" for local posts.
func (s *Service) statusAuthorInbox(ctx context.Context, viewer *models.User, st *models.Status) string {
	if st.Local {
		return ""
	}
	return s.inboxOf(ctx, st.Author.URI, viewer)
}

func (s *Service) notifyLocalAuthor(ctx context.Context, st *models.Status, actor, typ string) {
	if !st.Local || st.Author.URI == actor {
		return
	}
	if u, err := s.localUser(ctx, st.Author.URI); err == nil {
		s.notify(ctx, u.ID, typ, actor, st.URI)
	}
}

func (s *Service) Like(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	me := s.ActorURI(viewer.Username)
	if !st.Liked {
		activity := s.wrap(viewer.Username, "Like", st.URI, []string{st.Author.URI}, nil)
		if err := s.Interactions.Add(ctx, models.InteractionLike, me, st.URI, activity["id"].(string)); err != nil {
			return nil, err
		}
		s.deliver(ctx, viewer, activity, []string{s.statusAuthorInbox(ctx, viewer, st)})
		s.notifyLocalAuthor(ctx, st, me, models.NotifyLike)
	}
	return s.Status(ctx, viewer, uri)
}

func (s *Service) Unlike(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	return s.undoInteraction(ctx, viewer, uri, models.InteractionLike, "Like")
}

func (s *Service) Boost(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	if !boostable(st.Visibility) {
		return nil, fmt.Errorf("%w: followers-only and direct posts cannot be boosted", domerrors.ErrValidation)
	}
	me := s.ActorURI(viewer.Username)
	if !st.Boosted {
		activity := s.wrap(viewer.Username, "Announce", st.URI,
			[]string{asPublic}, []string{st.Author.URI, s.followersURI(viewer.Username)})
		if err := s.Interactions.Add(ctx, models.InteractionAnnounce, me, st.URI, activity["id"].(string)); err != nil {
			return nil, err
		}
		s.deliver(ctx, viewer, activity, append(s.followerInboxes(ctx, viewer), s.statusAuthorInbox(ctx, viewer, st)))
		s.notifyLocalAuthor(ctx, st, me, models.NotifyAnnounce)
	}
	return s.Status(ctx, viewer, uri)
}

func (s *Service) Unboost(ctx context.Context, viewer *models.User, uri string) (*models.Status, error) {
	return s.undoInteraction(ctx, viewer, uri, models.InteractionAnnounce, "Announce")
}

func (s *Service) undoInteraction(ctx context.Context, viewer *models.User, uri, typ, asType string) (*models.Status, error) {
	me := s.ActorURI(viewer.Username)
	activityID, err := s.Interactions.Find(ctx, typ, me, uri)
	if errors.Is(err, domerrors.ErrNotFound) {
		return s.Status(ctx, viewer, uri)
	} else if err != nil {
		return nil, err
	}
	if err := s.Interactions.Remove(ctx, typ, me, uri); err != nil {
		return nil, err
	}
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	inner := Activity{"id": activityID, "type": asType, "actor": me, "object": uri}
	inboxes := []string{s.statusAuthorInbox(ctx, viewer, st)}
	if typ == models.InteractionAnnounce {
		inboxes = append(inboxes, s.followerInboxes(ctx, viewer)...)
	}
	s.deliver(ctx, viewer, s.wrap(viewer.Username, "Undo", inner, []string{asPublic}, nil), inboxes)
	return st, nil
}

// ---- publishing hooks (called by the posts use case) -----------------------

var mentionRe = regexp.MustCompile(`(?:^|[\s(])@([A-Za-z0-9_][A-Za-z0-9_.\-]*)(?:@([A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*(?::\d{1,5})?))?`)

// ResolveMentions finds @user and @user@domain in content and resolves them.
func (s *Service) ResolveMentions(ctx context.Context, author *models.User, content string) []models.Mention {
	var out []models.Mention
	seen := make(map[string]bool)
	for _, m := range mentionRe.FindAllStringSubmatch(content, -1) {
		if len(out) >= maxMentions {
			break
		}
		user, domain := strings.TrimRight(m[1], ".-"), strings.TrimRight(strings.ToLower(m[2]), ".-")
		if domain != "" && !strings.ContainsAny(domain, ".:") {
			continue // "@user@localhost"-style text is not a fediverse handle
		}
		key := strings.ToLower(user + "@" + domain)
		if seen[key] {
			continue
		}
		seen[key] = true
		if domain == "" || s.isLocalDomain(domain) {
			u, err := s.Users.FindByUsername(ctx, strings.ToLower(user))
			if err != nil {
				continue
			}
			out = append(out, models.Mention{
				Acct: u.Username, URI: s.ActorURI(u.Username),
				URL: "https://" + s.HostDomain + "/@" + u.Username, Local: s.AccountDomain,
			})
			continue
		}
		rctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		a, err := s.ResolveAcct(rctx, user, domain, s.signer(author))
		cancel()
		if err != nil {
			continue
		}
		out = append(out, models.Mention{Acct: a.Acct(), URI: a.ID, URL: a.URL})
	}
	return out
}

// Published federates a new local post and notifies local mentions/replies.
func (s *Service) Published(ctx context.Context, author *models.User, p *models.Post) {
	me := s.ActorURI(author.Username)
	note := s.NoteObject(p)
	activity := s.wrap(author.Username, "Create", note, note["to"].([]string), note["cc"].([]string))

	var inboxes []string
	if p.Visibility != models.VisibilityDirect {
		inboxes = s.followerInboxes(ctx, author)
	}
	if p.Visibility == models.VisibilityPublic {
		inboxes = append(inboxes, s.relayInboxes(ctx)...)
	}
	if p.Visibility == models.VisibilityFollowers || p.Visibility == models.VisibilityDirect {
		recipients := make([]string, 0, len(p.Mentions))
		for _, m := range p.Mentions {
			recipients = append(recipients, m.URI)
		}
		if err := s.Meta.SetRecipients(ctx, p.URI, recipients); err != nil {
			s.Logger.Error("recipients_store_failed", "error", err)
		}
	}
	if p.Poll != nil {
		p.Poll.StatusURI = p.URI
		if err := s.Polls.Save(ctx, p.Poll); err != nil {
			s.Logger.Error("poll_store_failed", "error", err)
		}
	}
	if p.Visibility == models.VisibilityPublic {
		if err := s.Meta.SetTags(ctx, p.URI, ExtractTags(p.Content), p.CreatedAt); err != nil {
			s.Logger.Error("tags_store_failed", "error", err)
		}
	}
	notified := map[string]bool{me: true}
	for _, m := range p.Mentions {
		if u, err := s.localUser(ctx, m.URI); err == nil {
			if !notified[m.URI] {
				s.notify(ctx, u.ID, models.NotifyMention, me, p.URI)
				notified[m.URI] = true
			}
			continue
		}
		inboxes = append(inboxes, s.inboxOf(ctx, m.URI, author))
	}
	if p.InReplyTo != "" && p.Visibility != models.VisibilityDirect {
		if parent, err := s.Status(ctx, author, p.InReplyTo); err == nil {
			if parent.Local {
				if u, err := s.localUser(ctx, parent.Author.URI); err == nil && !notified[parent.Author.URI] {
					s.notify(ctx, u.ID, models.NotifyReply, me, p.URI)
				}
			} else {
				inboxes = append(inboxes, s.inboxOf(ctx, parent.Author.URI, author))
			}
		}
	}
	s.deliver(ctx, author, activity, inboxes)
}

// Edited records the previous version of a local post and federates the edit as Update.
func (s *Service) Edited(ctx context.Context, author *models.User, before, after *models.Post) {
	if err := s.Meta.AddEdit(ctx, after.URI, models.StatusEdit{
		Content: before.Content, ContentWarning: before.ContentWarning, Sensitive: before.Sensitive, CreatedAt: editTime(before),
	}); err != nil {
		s.Logger.Error("edit_history_failed", "error", err)
	}
	if after.Visibility == models.VisibilityPublic {
		_ = s.Meta.SetTags(ctx, after.URI, ExtractTags(after.Content), after.CreatedAt)
	}
	if after.Visibility == models.VisibilityFollowers || after.Visibility == models.VisibilityDirect {
		recipients := make([]string, 0, len(after.Mentions))
		for _, m := range after.Mentions {
			recipients = append(recipients, m.URI)
		}
		_ = s.Meta.SetRecipients(ctx, after.URI, recipients)
	}
	note := s.NoteDocument(ctx, after)
	activity := s.wrap(author.Username, "Update", note, note["to"].([]string), note["cc"].([]string))
	var inboxes []string
	if after.Visibility != models.VisibilityDirect {
		inboxes = s.followerInboxes(ctx, author)
	}
	if after.Visibility == models.VisibilityPublic {
		inboxes = append(inboxes, s.relayInboxes(ctx)...)
	}
	for _, m := range append(before.Mentions, after.Mentions...) {
		inboxes = append(inboxes, s.inboxOf(ctx, m.URI, author))
	}
	s.deliver(ctx, author, activity, inboxes)
}

// editTime is when a version became current (creation or its last edit).
func editTime(p *models.Post) time.Time {
	if p.EditedAt != nil {
		return *p.EditedAt
	}
	return p.CreatedAt
}

// History returns all versions of a status, oldest first, ending with the current one.
func (s *Service) History(ctx context.Context, viewer *models.User, uri string) (*models.Status, []models.StatusEdit, error) {
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, nil, err
	}
	edits, err := s.Meta.Edits(ctx, st.URI)
	if err != nil {
		return nil, nil, err
	}
	at := st.CreatedAt
	if st.EditedAt != nil {
		at = *st.EditedAt
	}
	edits = append(edits, models.StatusEdit{Content: st.Content, ContentWarning: st.ContentWarning, Sensitive: st.Sensitive, CreatedAt: at})
	return st, edits, nil
}

// Deleted federates the removal of a local post.
func (s *Service) Deleted(ctx context.Context, author *models.User, p *models.Post) {
	if err := s.Meta.DeleteStatus(ctx, p.URI); err != nil {
		s.Logger.Error("status_cleanup_failed", "error", err)
	}
	tombstone := Activity{"id": p.URI, "type": "Tombstone"}
	activity := s.wrap(author.Username, "Delete", tombstone, []string{asPublic}, nil)
	var inboxes []string
	if p.Visibility != models.VisibilityDirect {
		inboxes = s.followerInboxes(ctx, author)
	}
	if p.Visibility == models.VisibilityPublic {
		inboxes = append(inboxes, s.relayInboxes(ctx)...)
	}
	for _, m := range p.Mentions {
		inboxes = append(inboxes, s.inboxOf(ctx, m.URI, author))
	}
	s.deliver(ctx, author, activity, inboxes)
}

// signerFor picks a local user to sign fetches on behalf of a remote actor's followers.
func (s *Service) signerFor(ctx context.Context, remoteActor string) *services.Signer {
	locals, err := s.Follows.LocalFollowers(ctx, remoteActor, s.localPrefix())
	if err != nil || len(locals) == 0 {
		return nil
	}
	u, err := s.localUser(ctx, locals[0])
	if err != nil {
		return nil
	}
	return s.signer(u)
}
