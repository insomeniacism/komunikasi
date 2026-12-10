// Package federation resolves accounts and notes on other fediverse servers.
package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/services"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

const (
	accept         = `application/activity+json, application/ld+json; profile="https://www.w3.org/ns/activitystreams"`
	acceptJRD      = "application/jrd+json, application/json"
	cacheTTL       = 10 * time.Minute
	maxRemotePosts = 20
)

var (
	acctRe   = regexp.MustCompile(`^@?([A-Za-z0-9_.\-]{1,64})@([A-Za-z0-9.\-]{1,253}(?::[0-9]{1,5})?)$`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	breakRe  = regexp.MustCompile(`(?i)<br\s*/?>`)
	paraRe   = regexp.MustCompile(`(?i)</p>\s*<p[^>]*>`)
	blanksRe = regexp.MustCompile(`\n{3,}`)
	// Custom emoji shortcodes (:blobcat:) render as noise without their images.
	emojiRe  = regexp.MustCompile(`:[A-Za-z0-9_+\-]{1,64}:`)
	spacesRe = regexp.MustCompile(`\s{2,}`)
)

// Result of a lookup: either a local username or a remote account with posts.
type Result struct {
	LocalUsername string                `json:"local_username,omitempty"`
	Account       *models.RemoteAccount `json:"account,omitempty"`
	Posts         []*models.RemotePost  `json:"posts,omitempty"`
}

type LookupUseCases struct {
	fetcher      services.RemoteFetcher
	cache        services.CacheService
	localDomains []string
}

func NewLookupUseCases(fetcher services.RemoteFetcher, cache services.CacheService, localDomains ...string) *LookupUseCases {
	return &LookupUseCases{fetcher: fetcher, cache: cache, localDomains: localDomains}
}

// ParseAcct normalises "@user@domain" / "user@domain" into (user, domain).
func ParseAcct(q string) (string, string, bool) {
	m := acctRe.FindStringSubmatch(strings.TrimSpace(q))
	if m == nil {
		return "", "", false
	}
	return m[1], strings.ToLower(m[2]), true
}

func (uc *LookupUseCases) isLocal(domain string) bool {
	for _, d := range uc.localDomains {
		if strings.EqualFold(d, domain) {
			return true
		}
	}
	return false
}

// Lookup resolves acct ("user@domain") via WebFinger and fetches the actor and recent public notes.
func (uc *LookupUseCases) Lookup(ctx context.Context, acct string, signer *services.Signer) (*Result, error) {
	user, domain, ok := ParseAcct(acct)
	if !ok {
		return nil, fmt.Errorf("%w: use the form @user@domain", domerrors.ErrValidation)
	}
	if uc.isLocal(domain) {
		return &Result{LocalUsername: strings.ToLower(user)}, nil
	}

	key := "remote:acct:" + strings.ToLower(user) + "@" + domain
	if uc.cache != nil {
		if raw, err := uc.cache.Get(ctx, key); err == nil && raw != "" {
			var cached Result
			if json.Unmarshal([]byte(raw), &cached) == nil {
				return &cached, nil
			}
		}
	}

	actorURL, err := uc.webfinger(ctx, user, domain, signer)
	if err != nil {
		return nil, err
	}

	var actor actorDoc
	if err := uc.fetcher.GetJSON(ctx, actorURL, accept, signer, &actor); err != nil {
		if errors.Is(err, services.ErrRemoteRejected) {
			return nil, fmt.Errorf("%w: %s only answers signed requests it can verify (this node must be reachable at its public APP_DOMAIN)", domerrors.ErrForbidden, domain)
		}
		return nil, fmt.Errorf("%w: could not fetch account from %s", domerrors.ErrNotFound, domain)
	}
	if actor.ID == "" || actor.PreferredUsername == "" {
		return nil, fmt.Errorf("%w: %s did not return a valid account", domerrors.ErrNotFound, domain)
	}

	account := &models.RemoteAccount{
		ID:          actor.ID,
		Username:    actor.PreferredUsername,
		Domain:      domain,
		Acct:        actor.PreferredUsername + "@" + domain,
		DisplayName: cleanName(actor.Name),
		Bio:         HTMLToText(actor.Summary),
		URL:         firstURL(actor.URL, actor.ID),
		Type:        actor.Type,
	}
	if t, err := time.Parse(time.RFC3339, actor.Published); err == nil {
		account.CreatedAt = t
	}

	// A broken or private outbox should not hide the profile itself.
	posts := uc.fetchPosts(ctx, actor.Outbox, signer)

	res := &Result{Account: account, Posts: posts}
	if uc.cache != nil {
		if b, err := json.Marshal(res); err == nil {
			_ = uc.cache.Set(ctx, key, string(b), cacheTTL)
		}
	}
	return res, nil
}

func (uc *LookupUseCases) webfinger(ctx context.Context, user, domain string, signer *services.Signer) (string, error) {
	q := url.Values{"resource": {"acct:" + user + "@" + domain}}
	var doc struct {
		Links []struct {
			Rel  string `json:"rel"`
			Type string `json:"type"`
			Href string `json:"href"`
		} `json:"links"`
	}
	if err := uc.fetcher.GetJSON(ctx, "https://"+domain+"/.well-known/webfinger?"+q.Encode(), acceptJRD, signer, &doc); err != nil {
		return "", fmt.Errorf("%w: account @%s@%s not found", domerrors.ErrNotFound, user, domain)
	}
	for _, l := range doc.Links {
		if l.Rel == "self" && (strings.Contains(l.Type, "activity+json") || strings.Contains(l.Type, "ld+json")) && l.Href != "" {
			return l.Href, nil
		}
	}
	return "", fmt.Errorf("%w: @%s@%s has no ActivityPub actor", domerrors.ErrNotFound, user, domain)
}

func (uc *LookupUseCases) fetchPosts(ctx context.Context, outboxURL string, signer *services.Signer) []*models.RemotePost {
	if outboxURL == "" {
		return nil
	}
	var outbox collectionDoc
	if err := uc.fetcher.GetJSON(ctx, outboxURL, accept, signer, &outbox); err != nil {
		return nil
	}

	items := outbox.items()
	if len(items) == 0 && len(outbox.First) > 0 {
		// "first" is either an embedded page or a link to it.
		var page collectionDoc
		if pageURL := firstURL(outbox.First, ""); pageURL != "" && !isObject(outbox.First) {
			if err := uc.fetcher.GetJSON(ctx, pageURL, accept, signer, &page); err != nil {
				return nil
			}
		} else if err := json.Unmarshal(outbox.First, &page); err != nil {
			return nil
		}
		items = page.items()
	}

	posts := make([]*models.RemotePost, 0, maxRemotePosts)
	for _, raw := range items {
		if len(posts) == maxRemotePosts {
			break
		}
		var act struct {
			Type   string          `json:"type"`
			Object json.RawMessage `json:"object"`
		}
		if json.Unmarshal(raw, &act) != nil || act.Type != "Create" || !isObject(act.Object) {
			continue // boosts and by-reference objects are skipped
		}
		var note noteDoc
		if json.Unmarshal(act.Object, &note) != nil || note.ID == "" {
			continue
		}
		if note.Type != "Note" && note.Type != "Article" && note.Type != "Question" && note.Type != "Page" {
			continue
		}
		p := &models.RemotePost{
			ID:             note.ID,
			URL:            firstURL(note.URL, note.ID),
			Content:        HTMLToText(note.Content),
			ContentWarning: strings.TrimSpace(note.Summary),
			IsReply:        len(note.InReplyTo) > 0 && string(note.InReplyTo) != "null",
		}
		if t, err := time.Parse(time.RFC3339, note.Published); err == nil {
			p.CreatedAt = t
		}
		posts = append(posts, p)
	}
	return posts
}

type actorDoc struct {
	ID                string          `json:"id"`
	Type              string          `json:"type"`
	PreferredUsername string          `json:"preferredUsername"`
	Name              string          `json:"name"`
	Summary           string          `json:"summary"`
	URL               json.RawMessage `json:"url"`
	Outbox            string          `json:"outbox"`
	Published         string          `json:"published"`
}

type collectionDoc struct {
	OrderedItems []json.RawMessage `json:"orderedItems"`
	Items        []json.RawMessage `json:"items"`
	First        json.RawMessage   `json:"first"`
}

func (c collectionDoc) items() []json.RawMessage {
	if len(c.OrderedItems) > 0 {
		return c.OrderedItems
	}
	return c.Items
}

type noteDoc struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	URL       json.RawMessage `json:"url"`
	Content   string          `json:"content"`
	Summary   string          `json:"summary"`
	Published string          `json:"published"`
	InReplyTo json.RawMessage `json:"inReplyTo"`
}

func isObject(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return strings.HasPrefix(s, "{")
}

// firstURL extracts an http(s) URL from a string, Link object or array of either.
func firstURL(raw json.RawMessage, fallback string) string {
	var s string
	if json.Unmarshal(raw, &s) == nil && isHTTP(s) {
		return s
	}
	var obj struct {
		Href string `json:"href"`
		ID   string `json:"id"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if isHTTP(obj.Href) {
			return obj.Href
		}
		if isHTTP(obj.ID) {
			return obj.ID
		}
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		for _, item := range arr {
			if u := firstURL(item, ""); u != "" {
				return u
			}
		}
	}
	if isHTTP(fallback) {
		return fallback
	}
	return ""
}

func isHTTP(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

func cleanName(s string) string {
	return strings.TrimSpace(spacesRe.ReplaceAllString(emojiRe.ReplaceAllString(s, " "), " "))
}

// HTMLToText turns remote HTML (untrusted) into plain text for safe display.
func HTMLToText(s string) string {
	s = breakRe.ReplaceAllString(s, "\n")
	s = paraRe.ReplaceAllString(s, "\n\n")
	s = tagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = blanksRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
