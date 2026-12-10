package presenter

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type WebFingerLink struct {
	Rel  string `json:"rel"`
	Type string `json:"type,omitempty"`
	Href string `json:"href"`
}

type WebFingerResponse struct {
	Subject string          `json:"subject"`
	Aliases []string        `json:"aliases"`
	Links   []WebFingerLink `json:"links"`
}

type ActorPublicKey struct {
	ID           string `json:"id"`
	Owner        string `json:"owner"`
	PublicKeyPem string `json:"publicKeyPem"`
}

type ActorDocument struct {
	Context                   []string       `json:"@context"`
	ID                        string         `json:"id"`
	Type                      string         `json:"type"`
	PreferredUsername         string         `json:"preferredUsername"`
	Name                      string         `json:"name"`
	Summary                   string         `json:"summary"`
	URL                       string         `json:"url"`
	Published                 string         `json:"published"`
	ManuallyApprovesFollowers bool           `json:"manuallyApprovesFollowers"`
	Inbox                     string         `json:"inbox"`
	Outbox                    string         `json:"outbox"`
	Followers                 string         `json:"followers"`
	Following                 string         `json:"following"`
	PublicKey                 ActorPublicKey `json:"publicKey"`
}

type NoteDocument struct {
	Context      string   `json:"@context,omitempty"`
	ID           string   `json:"id"`
	Type         string   `json:"type"`
	URL          string   `json:"url,omitempty"`
	AttributedTo string   `json:"attributedTo"`
	InReplyTo    string   `json:"inReplyTo,omitempty"`
	Content      string   `json:"content"`
	Published    string   `json:"published"`
	To           []string `json:"to"`
	CC           []string `json:"cc,omitempty"`
}

type CreateActivity struct {
	ID        string       `json:"id"`
	Type      string       `json:"type"`
	Actor     string       `json:"actor"`
	Published string       `json:"published"`
	To        []string     `json:"to"`
	CC        []string     `json:"cc,omitempty"`
	Object    NoteDocument `json:"object"`
}

type OutboxCollection struct {
	Context      string           `json:"@context"`
	ID           string           `json:"id"`
	Type         string           `json:"type"`
	TotalItems   int              `json:"totalItems"`
	OrderedItems []CreateActivity `json:"orderedItems"`
}

// EmptyCollection is used for followers/following until follow handling lands.
type EmptyCollection struct {
	Context      string `json:"@context"`
	ID           string `json:"id"`
	Type         string `json:"type"`
	TotalItems   int    `json:"totalItems"`
	OrderedItems []any  `json:"orderedItems"`
}

const asPublic = "https://www.w3.org/ns/activitystreams#Public"

func actorURL(hostDomain, username string) string {
	return fmt.Sprintf("https://%s/users/%s", hostDomain, username)
}

func profileURL(hostDomain, username string) string {
	return fmt.Sprintf("https://%s/@%s", hostDomain, username)
}

func BuildWebFinger(username, hostDomain, accountDomain string) WebFingerResponse {
	actor := actorURL(hostDomain, username)
	return WebFingerResponse{
		Subject: fmt.Sprintf("acct:%s@%s", username, accountDomain),
		Aliases: []string{actor, profileURL(hostDomain, username)},
		Links: []WebFingerLink{
			{
				Rel:  "http://webfinger.net/rel/profile-page",
				Type: "text/html",
				Href: profileURL(hostDomain, username),
			},
			{
				Rel:  "self",
				Type: "application/activity+json",
				Href: actor,
			},
		},
	}
}

func BuildActor(user *models.User, hostDomain string) ActorDocument {
	actorID := actorURL(hostDomain, user.Username)
	return ActorDocument{
		Context: []string{
			"https://www.w3.org/ns/activitystreams",
			"https://w3id.org/security/v1",
		},
		ID:                actorID,
		Type:              "Person",
		PreferredUsername: user.Username,
		Name:              user.DisplayName,
		Summary:           fmt.Sprintf("<p>%s</p>", html.EscapeString(user.Bio)),
		URL:               profileURL(hostDomain, user.Username),
		Published:         user.CreatedAt.UTC().Format(time.RFC3339),
		Inbox:             actorID + "/inbox",
		Outbox:            actorID + "/outbox",
		Followers:         actorID + "/followers",
		Following:         actorID + "/following",
		PublicKey: ActorPublicKey{
			ID:           actorID + "#main-key",
			Owner:        actorID,
			PublicKeyPem: user.PublicKeyPEM,
		},
	}
}

func BuildNote(post *models.Post, hostDomain string, withContext bool) NoteDocument {
	actorID := actorURL(hostDomain, post.AuthorUsername)
	to := []string{asPublic}
	cc := []string{actorID + "/followers"}
	if post.Visibility == models.VisibilityUnlisted {
		to = []string{actorID + "/followers"}
		cc = []string{asPublic}
	} else if post.Visibility == models.VisibilityFollowers {
		to = []string{actorID + "/followers"}
		cc = nil
	}

	doc := NoteDocument{
		ID:           post.URI,
		Type:         "Note",
		URL:          post.URL,
		AttributedTo: actorID,
		Content:      fmt.Sprintf("<p>%s</p>", strings.ReplaceAll(html.EscapeString(post.Content), "\n", "<br>")),
		Published:    post.CreatedAt.UTC().Format(time.RFC3339),
		To:           to,
		CC:           cc,
	}
	if post.ReplyToID != "" {
		doc.InReplyTo = fmt.Sprintf("https://%s/notes/%s", hostDomain, post.ReplyToID)
	}
	if withContext {
		doc.Context = "https://www.w3.org/ns/activitystreams"
	}
	return doc
}

func BuildOutbox(username, hostDomain string, items []*models.Post) OutboxCollection {
	actor := actorURL(hostDomain, username)
	activities := make([]CreateActivity, 0, len(items))
	for _, p := range items {
		note := BuildNote(p, hostDomain, false)
		activities = append(activities, CreateActivity{
			ID:        note.ID + "/activity",
			Type:      "Create",
			Actor:     actor,
			Published: note.Published,
			To:        note.To,
			CC:        note.CC,
			Object:    note,
		})
	}
	return OutboxCollection{
		Context:      "https://www.w3.org/ns/activitystreams",
		ID:           actor + "/outbox",
		Type:         "OrderedCollection",
		TotalItems:   len(activities),
		OrderedItems: activities,
	}
}

func BuildEmptyCollection(id string) EmptyCollection {
	return EmptyCollection{
		Context:      "https://www.w3.org/ns/activitystreams",
		ID:           id,
		Type:         "OrderedCollection",
		OrderedItems: []any{},
	}
}

// NodeInfo 2.1 (https://nodeinfo.diaspora.software/)
type NodeInfoLinks struct {
	Links []WebFingerLink `json:"links"`
}

type NodeInfo struct {
	Version           string         `json:"version"`
	Software          map[string]any `json:"software"`
	Protocols         []string       `json:"protocols"`
	Services          map[string]any `json:"services"`
	OpenRegistrations bool           `json:"openRegistrations"`
	Usage             map[string]any `json:"usage"`
	Metadata          map[string]any `json:"metadata"`
}

func BuildNodeInfoLinks(hostDomain string) NodeInfoLinks {
	return NodeInfoLinks{Links: []WebFingerLink{{
		Rel:  "http://nodeinfo.diaspora.software/ns/schema/2.1",
		Href: fmt.Sprintf("https://%s/nodeinfo/2.1", hostDomain),
	}}}
}

func BuildNodeInfo(version string, openRegistrations bool, users, posts int) NodeInfo {
	return NodeInfo{
		Version: "2.1",
		Software: map[string]any{
			"name":       "komunikasi",
			"version":    version,
			"repository": "https://github.com/insomeniacism/komunikasi",
		},
		Protocols:         []string{"activitypub"},
		Services:          map[string]any{"inbound": []string{}, "outbound": []string{}},
		OpenRegistrations: openRegistrations,
		Usage: map[string]any{
			"users":      map[string]int{"total": users},
			"localPosts": posts,
		},
		Metadata: map[string]any{},
	}
}
