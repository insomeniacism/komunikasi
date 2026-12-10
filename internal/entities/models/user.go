package models

import "time"

type User struct {
	ID            string     `json:"id"`
	Username      string     `json:"username"`
	DisplayName   string     `json:"display_name"`
	PasswordHash  string     `json:"-"`
	Bio           string     `json:"bio"`
	PublicKeyPEM  string     `json:"-"`
	PrivateKeyPEM string     `json:"-"`
	AvatarURL     string     `json:"avatar"`
	Locked        bool       `json:"locked"`
	Role          string     `json:"role"`
	SuspendedAt   *time.Time `json:"-"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}
