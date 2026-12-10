package models

import "time"

// RemoteAccount is an actor on another fediverse server, resolved on demand.
type RemoteAccount struct {
	ID          string    `json:"id"`
	Username    string    `json:"username"`
	Domain      string    `json:"domain"`
	Acct        string    `json:"acct"`
	DisplayName string    `json:"display_name"`
	Bio         string    `json:"bio"`
	URL         string    `json:"url"`
	Type        string    `json:"type"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
}

// RemotePost is a public note from a remote outbox, rendered as plain text.
type RemotePost struct {
	ID             string    `json:"id"`
	URL            string    `json:"url"`
	Content        string    `json:"content"`
	ContentWarning string    `json:"content_warning,omitempty"`
	IsReply        bool      `json:"is_reply,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}
