package models

import "time"

type User struct {
	ID            string    `json:"id"`
	Username      string    `json:"username"`
	DisplayName   string    `json:"display_name"`
	PasswordHash  string    `json:"-"`
	Bio           string    `json:"bio"`
	PublicKeyPEM  string    `json:"public_key_pem,omitempty"`
	PrivateKeyPEM string    `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}
