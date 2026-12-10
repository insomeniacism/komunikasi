package models

import "time"

// Post visibility levels.
const (
	VisibilityPublic    = "public"
	VisibilityUnlisted  = "unlisted"
	VisibilityFollowers = "followers"
)

type Post struct {
	ID             string    `json:"id"`
	UserID         string    `json:"user_id"`
	AuthorUsername string    `json:"author_username"`
	AuthorName     string    `json:"author_name"`
	Content        string    `json:"content"`
	URI            string    `json:"uri"`
	URL            string    `json:"url"`
	Visibility     string    `json:"visibility"`
	ReplyToID      string    `json:"reply_to_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// IsListed reports whether the post may be shown to anonymous viewers
// (public timeline excluded for unlisted, but profiles/permalinks allowed).
func (p *Post) IsListed() bool {
	return p.Visibility == VisibilityPublic || p.Visibility == VisibilityUnlisted
}
