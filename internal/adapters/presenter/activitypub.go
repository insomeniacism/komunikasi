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
	Context           []string       `json:"@context"`
	ID                string         `json:"id"`
	Type              string         `json:"type"`
	PreferredUsername string         `json:"preferredUsername"`
	Name              string         `json:"name"`
	Summary           string         `json:"summary"`
	Inbox             string         `json:"inbox"`
	Outbox            string         `json:"outbox"`
	Followers         string         `json:"followers"`
	Following         string         `json:"following"`
	PublicKey         ActorPublicKey `json:"publicKey"`
}

type NoteDocument struct {
	Context      string   `json:"@context,omitempty"`
	ID           string   `json:"id"`
	Type         string   `json:"type"`
	AttributedTo string   `json:"attributedTo"`
	Content      string   `json:"content"`
	Published    string   `json:"published"`
	To           []string `json:"to"`
	CC           []string `json:"cc,omitempty"`
}

type OutboxCollection struct {
	Context      string         `json:"@context"`
	ID           string         `json:"id"`
	Type         string         `json:"type"`
	TotalItems   int            `json:"totalItems"`
	OrderedItems []NoteDocument `json:"orderedItems"`
}

func BuildWebFinger(username, hostDomain, accountDomain string) WebFingerResponse {
	actorURL := fmt.Sprintf("https://%s/users/%s", hostDomain, username)
	return WebFingerResponse{
		Subject: fmt.Sprintf("acct:%s@%s", username, accountDomain),
		Aliases: []string{actorURL},
		Links: []WebFingerLink{
			{
				Rel:  "http://webfinger.net/rel/profile-page",
				Type: "text/html",
				Href: actorURL,
			},
			{
				Rel:  "self",
				Type: "application/activity+json",
				Href: actorURL,
			},
		},
	}
}

func BuildActor(user *models.User, hostDomain string) ActorDocument {
	actorID := fmt.Sprintf("https://%s/users/%s", hostDomain, user.Username)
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
	actorID := fmt.Sprintf("https://%s/users/%s", hostDomain, post.AuthorUsername)
	to := []string{"https://www.w3.org/ns/activitystreams#Public"}
	cc := []string{actorID + "/followers"}
	if post.Visibility == "unlisted" {
		to = []string{actorID + "/followers"}
		cc = []string{"https://www.w3.org/ns/activitystreams#Public"}
	} else if post.Visibility == "followers" {
		to = []string{actorID + "/followers"}
		cc = nil
	}

	doc := NoteDocument{
		ID:           post.URI,
		Type:         "Note",
		AttributedTo: actorID,
		Content:      fmt.Sprintf("<p>%s</p>", strings.ReplaceAll(html.EscapeString(post.Content), "\n", "<br>")),
		Published:    post.CreatedAt.UTC().Format(time.RFC3339),
		To:           to,
		CC:           cc,
	}
	if withContext {
		doc.Context = "https://www.w3.org/ns/activitystreams"
	}
	return doc
}

func BuildOutbox(username, hostDomain string, items []*models.Post) OutboxCollection {
	outboxID := fmt.Sprintf("https://%s/users/%s/outbox", hostDomain, username)
	notes := make([]NoteDocument, 0, len(items))
	for _, p := range items {
		notes = append(notes, BuildNote(p, hostDomain, false))
	}
	return OutboxCollection{
		Context:      "https://www.w3.org/ns/activitystreams",
		ID:           outboxID,
		Type:         "OrderedCollection",
		TotalItems:   len(notes),
		OrderedItems: notes,
	}
}
