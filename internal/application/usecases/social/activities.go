package social

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// Activity is a generic ActivityStreams object for outgoing JSON.
type Activity map[string]any

var urlRe = regexp.MustCompile(`https?://[^\s<>"]+`)

// NoteContentHTML renders plain-text post content as safe HTML with links and mentions.
func NoteContentHTML(content string, mentions []models.Mention) string {
	escaped := html.EscapeString(content)
	escaped = urlRe.ReplaceAllStringFunc(escaped, func(u string) string {
		raw := html.UnescapeString(u)
		return `<a href="` + html.EscapeString(raw) + `" rel="nofollow noopener noreferrer" target="_blank">` + u + `</a>`
	})
	for _, m := range mentions {
		user, _, _ := strings.Cut(m.Acct, "@")
		href := m.URL
		if href == "" {
			href = m.URI
		}
		link := `<span class="h-card"><a href="` + html.EscapeString(href) + `" class="u-url mention">@<span>` +
			html.EscapeString(user) + `</span></a></span>`
		for _, h := range m.Handles() {
			escaped = replaceMention(escaped, h, link)
		}
	}
	paras := strings.Split(strings.ReplaceAll(escaped, "\r\n", "\n"), "\n\n")
	for i, p := range paras {
		paras[i] = "<p>" + strings.ReplaceAll(p, "\n", "<br>") + "</p>"
	}
	return strings.Join(paras, "")
}

// replaceMention replaces whole occurrences of handle (case-insensitive);
// "@ra" does not match inside "@ra@other.example".
func replaceMention(s, handle, link string) string {
	re := regexp.MustCompile(`(?i)(^|[\s(>])` + regexp.QuoteMeta(handle) + `($|[^\w@-])`)
	return re.ReplaceAllString(s, "${1}"+strings.ReplaceAll(link, "$", "$$")+"${2}")
}

// audience returns to/cc for a local post.
func (s *Service) audience(username, visibility string, mentions []models.Mention) (to, cc []string) {
	followers := s.followersURI(username)
	var mentioned []string
	for _, m := range mentions {
		mentioned = append(mentioned, m.URI)
	}
	switch visibility {
	case models.VisibilityUnlisted:
		return []string{followers}, append([]string{asPublic}, mentioned...)
	case models.VisibilityFollowers:
		return append([]string{followers}, mentioned...), nil
	case models.VisibilityDirect:
		return mentioned, nil
	default:
		return []string{asPublic}, append([]string{followers}, mentioned...)
	}
}

// ActorObject builds the ActivityPub Person for a local user.
func (s *Service) ActorObject(u *models.User) Activity {
	id := s.ActorURI(u.Username)
	actor := Activity{
		"@context":                  []string{asContext, "https://w3id.org/security/v1"},
		"id":                        id,
		"type":                      "Person",
		"preferredUsername":         u.Username,
		"name":                      u.DisplayName,
		"summary":                   NoteContentHTML(u.Bio, nil),
		"url":                       "https://" + s.HostDomain + "/@" + u.Username,
		"published":                 u.CreatedAt.UTC().Format(time.RFC3339),
		"manuallyApprovesFollowers": u.Locked,
		"discoverable":              true,
		"inbox":                     id + "/inbox",
		"outbox":                    id + "/outbox",
		"followers":                 id + "/followers",
		"following":                 id + "/following",
		"featured":                  id + "/collections/featured",
		"endpoints":                 Activity{"sharedInbox": "https://" + s.HostDomain + "/inbox"},
		"icon":                      avatarIcon(u.AvatarURL),
		"publicKey": Activity{
			"id":           id + "#main-key",
			"owner":        id,
			"publicKeyPem": u.PublicKeyPEM,
		},
	}
	if u.AvatarURL == "" {
		delete(actor, "icon")
	}
	return actor
}

// NoteObject builds the ActivityPub Note for a local post.
func (s *Service) NoteObject(p *models.Post) Activity {
	to, cc := s.audience(p.AuthorUsername, p.Visibility, p.Mentions)
	note := Activity{
		"id":           p.URI,
		"type":         "Note",
		"url":          p.URL,
		"attributedTo": s.ActorURI(p.AuthorUsername),
		"content":      s.linkTags(NoteContentHTML(p.Content, p.Mentions)),
		"published":    p.CreatedAt.UTC().Format(time.RFC3339),
		"to":           to,
		"cc":           nonNil(cc),
		"sensitive":    p.Sensitive || p.ContentWarning != "",
		"source":       Activity{"content": p.Content, "mediaType": "text/plain"},
	}
	if p.ContentWarning != "" {
		note["summary"] = p.ContentWarning
	}
	if p.EditedAt != nil {
		note["updated"] = p.EditedAt.UTC().Format(time.RFC3339)
	}
	if p.InReplyTo != "" {
		note["inReplyTo"] = p.InReplyTo
	}
	if p.Poll != nil {
		questionFields(note, p.Poll, s.now())
	}
	if len(p.Attachments) > 0 {
		atts := make([]Activity, 0, len(p.Attachments))
		for _, a := range p.Attachments {
			doc := Activity{"type": "Document", "mediaType": a.ContentType, "url": a.URL, "name": a.Description}
			if a.Width > 0 && a.Height > 0 {
				doc["width"], doc["height"] = a.Width, a.Height
			}
			atts = append(atts, doc)
		}
		note["attachment"] = atts
	}
	tags := make([]Activity, 0, len(p.Mentions))
	for _, m := range p.Mentions {
		tags = append(tags, Activity{"type": "Mention", "href": m.URI, "name": "@" + m.Acct})
	}
	for _, t := range ExtractTags(p.Content) {
		tags = append(tags, Activity{"type": "Hashtag", "href": s.tagURL(t), "name": "#" + t})
	}
	if len(tags) > 0 {
		note["tag"] = tags
	}
	return note
}

func avatarIcon(url string) any {
	if url == "" {
		return nil
	}
	mediaType := "image/jpeg"
	switch {
	case strings.HasSuffix(url, ".png"):
		mediaType = "image/png"
	case strings.HasSuffix(url, ".gif"):
		mediaType = "image/gif"
	case strings.HasSuffix(url, ".webp"):
		mediaType = "image/webp"
	}
	return Activity{"type": "Image", "mediaType": mediaType, "url": url}
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (s *Service) wrap(username, typ string, object any, to, cc []string) Activity {
	a := Activity{
		"@context":  asContext,
		"id":        s.newActivityID(username),
		"type":      typ,
		"actor":     s.ActorURI(username),
		"object":    object,
		"published": s.now().Format(time.RFC3339),
	}
	if to != nil {
		a["to"] = to
	}
	if cc != nil {
		a["cc"] = cc
	}
	return a
}

// ---- delivery --------------------------------------------------------------

// deliver queues activity for each distinct inbox, signed as user.
func (s *Service) deliver(ctx context.Context, user *models.User, activity Activity, inboxes []string) {
	uniq := make([]string, 0, len(inboxes))
	seen := make(map[string]bool)
	for _, in := range inboxes {
		if in != "" && !seen[in] && !s.isLocalURI(in) && !s.URIBlocked(ctx, in) {
			seen[in] = true
			uniq = append(uniq, in)
		}
	}
	if len(uniq) == 0 {
		return
	}
	body, err := json.Marshal(activity)
	if err != nil {
		s.Logger.Error("activity_marshal_failed", "error", err)
		return
	}
	if err := s.Deliveries.Enqueue(ctx, user.ID, uniq, body, s.now()); err != nil {
		s.Logger.Error("delivery_enqueue_failed", "error", err)
	}
}

// followerInboxes returns delivery inboxes of the user's remote followers.
func (s *Service) followerInboxes(ctx context.Context, user *models.User) []string {
	inboxes, err := s.Follows.RemoteFollowerInboxes(ctx, s.ActorURI(user.Username))
	if err != nil {
		s.Logger.Warn("follower_inboxes_failed", "error", err)
	}
	return inboxes
}

// inboxOf returns the delivery inbox for a remote actor URI (resolving if needed).
func (s *Service) inboxOf(ctx context.Context, actor string, user *models.User) string {
	if s.isLocalURI(actor) {
		return ""
	}
	a, err := s.ResolveActor(ctx, actor, s.signer(user), false)
	if err != nil {
		return ""
	}
	return a.DeliveryInbox()
}

// backoff schedule for failed deliveries (attempt n waits backoff[n-1]).
var backoff = []time.Duration{
	time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

// RunDeliveries processes the outgoing queue until ctx is cancelled.
func (s *Service) RunDeliveries(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		s.processDeliveries(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) processDeliveries(ctx context.Context) {
	due, err := s.Deliveries.Due(ctx, s.now(), 20)
	if err != nil {
		if ctx.Err() == nil {
			s.Logger.Warn("delivery_poll_failed", "error", err)
		}
		return
	}
	users := make(map[string]*models.User)
	sem := make(chan struct{}, 4)
	done := make(chan struct{}, len(due))
	for _, d := range due {
		u, ok := users[d.UserID]
		if !ok && d.UserID == InstanceUserID {
			u, ok = s.instanceUser(), true
			users[d.UserID] = u
		}
		if !ok {
			if u, err = s.Users.FindByID(ctx, d.UserID); err != nil {
				_ = s.Deliveries.Delete(ctx, d.ID) // signer is gone
				done <- struct{}{}
				continue
			}
			users[d.UserID] = u
		}
		sem <- struct{}{}
		go func(d *models.Delivery, u *models.User) {
			defer func() { <-sem; done <- struct{}{} }()
			s.attempt(ctx, d, u)
		}(d, u)
	}
	for range due {
		<-done
	}
}

func (s *Service) attempt(ctx context.Context, d *models.Delivery, u *models.User) {
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	status, err := s.Deliverer.PostActivity(reqCtx, d.Inbox, d.Payload, s.signer(u))
	if err == nil {
		_ = s.Deliveries.Delete(ctx, d.ID)
		return
	}
	// 4xx (other than timeouts/rate limits) will not succeed on retry.
	permanent := status >= 400 && status < 500 && status != 408 && status != 429
	if permanent || d.Attempts >= len(backoff) {
		s.Logger.Warn("delivery_dropped", "inbox", d.Inbox, "status", status, "attempts", d.Attempts+1, "error", err)
		_ = s.Deliveries.Delete(ctx, d.ID)
		return
	}
	next := s.now().Add(backoff[d.Attempts])
	_ = s.Deliveries.Reschedule(ctx, d.ID, d.Attempts+1, next, fmt.Sprint(err))
}
