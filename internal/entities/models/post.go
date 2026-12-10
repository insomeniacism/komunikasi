package models

import "time"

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
