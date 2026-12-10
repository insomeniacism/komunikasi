package models

import "time"

// OAuthApp is a registered client application (Mastodon API /api/v1/apps).
type OAuthApp struct {
	ClientID     string
	ClientSecret string // only set right after registration
	SecretHash   string
	Name         string
	Website      string
	RedirectURIs []string
	Scopes       string
	CreatedAt    time.Time
}

// OAuthCode is a short-lived authorization code.
type OAuthCode struct {
	CodeHash        string
	ClientID        string
	UserID          string
	RedirectURI     string
	Scopes          string
	CodeChallenge   string
	ChallengeMethod string
	ExpiresAt       time.Time
}

// OAuthToken is an issued access token (stored hashed).
type OAuthToken struct {
	TokenHash string
	ClientID  string
	UserID    string // empty for client_credentials tokens
	Scopes    string
	CreatedAt time.Time
}

// ClientID maps a stable numeric id (string) to a status/account URI.
type ClientID struct {
	ID      string
	Key     string
	URI     string
	Booster string // set for reblog wrappers
}
