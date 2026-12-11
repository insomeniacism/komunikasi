package models

import "time"

// Post visibility levels.
const (
	VisibilityPublic    = "public"
	VisibilityUnlisted  = "unlisted"
	VisibilityFollowers = "followers"
	VisibilityDirect    = "direct"
)

// Roles.
const (
	RoleUser      = "user"
	RoleModerator = "moderator"
	RoleAdmin     = "admin"
)

// Mention is an addressed account resolved when a post is written.
type Mention struct {
	Acct string `json:"acct"` // user@domain
	URI  string `json:"uri"`  // actor id
	URL  string `json:"url"`  // profile page
	// Local is the account domain for local users (Acct is then just the username).
	Local string `json:"local,omitempty"`
}

// Handles lists the textual forms that refer to this mention, longest first.
func (m Mention) Handles() []string {
	if m.Local != "" {
		return []string{"@" + m.Acct + "@" + m.Local, "@" + m.Acct}
	}
	return []string{"@" + m.Acct}
}

type Post struct {
	ID             string       `json:"id"`
	UserID         string       `json:"user_id"`
	AuthorUsername string       `json:"author_username"`
	AuthorName     string       `json:"author_name"`
	Content        string       `json:"content"`
	URI            string       `json:"uri"`
	URL            string       `json:"url"`
	Visibility     string       `json:"visibility"`
	ReplyToID      string       `json:"reply_to_id,omitempty"`
	ContentWarning string       `json:"content_warning,omitempty"`
	InReplyTo      string       `json:"in_reply_to,omitempty"` // parent URI (local or remote)
	Mentions       []Mention    `json:"mentions,omitempty"`
	Sensitive      bool         `json:"sensitive"`
	Attachments    []Attachment `json:"attachments,omitempty"`
	Poll           *Poll        `json:"poll,omitempty"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
	EditedAt       *time.Time   `json:"edited_at,omitempty"`
}

// StatusEdit is an earlier version of an edited status.
type StatusEdit struct {
	Content        string    `json:"content"`
	ContentWarning string    `json:"content_warning"`
	Sensitive      bool      `json:"sensitive"`
	CreatedAt      time.Time `json:"created_at"`
}

// Attachment is a media file of a status (local upload or remote reference).
type Attachment struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Description string `json:"description"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`

	UserID    string    `json:"-"` // uploader (local only)
	StatusURI string    `json:"-"`
	FileName  string    `json:"-"` // stored file (local only)
	Size      int       `json:"-"`
	CreatedAt time.Time `json:"-"`
}

// IsListed reports whether the post may be shown to anonymous viewers
// (public timeline excluded for unlisted, but profiles/permalinks allowed).
func (p *Post) IsListed() bool {
	return p.Visibility == VisibilityPublic || p.Visibility == VisibilityUnlisted
}
