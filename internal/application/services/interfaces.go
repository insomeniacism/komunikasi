package services

import (
	"context"
	"errors"
	"time"
)

// ErrRemoteRejected is returned by RemoteFetcher when a server answers 401/403,
// typically because it requires a verifiable HTTP signature ("authorized fetch").
var ErrRemoteRejected = errors.New("remote server rejected the request")

type PasswordHasher interface {
	Hash(plain string) (string, error)
	Compare(hash, plain string) error
}

type KeyGenerator interface {
	GenerateRSAKeyPair() (pubPEM, privPEM string, err error)
}

type CacheService interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, val string, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Ping(ctx context.Context) error
}

// Signer identifies the local actor that signs outgoing federation requests.
type Signer struct {
	KeyID         string
	PrivateKeyPEM string
}

// RemoteFetcher performs (signed) GET requests against other fediverse servers.
type RemoteFetcher interface {
	// GetJSON fetches rawURL with the given Accept header and decodes the body into out.
	GetJSON(ctx context.Context, rawURL, accept string, signer *Signer, out any) error
}

// ActivityDeliverer POSTs signed activities to remote inboxes.
type ActivityDeliverer interface {
	// PostActivity returns the HTTP status (0 on transport error).
	PostActivity(ctx context.Context, inbox string, body []byte, signer *Signer) (int, error)
}

// ProcessedImage is a validated, metadata-free image ready to store.
type ProcessedImage struct {
	Data        []byte
	ContentType string
	Ext         string
	Width       int
	Height      int
}

// ImageProcessor validates uploads and strips metadata.
type ImageProcessor interface {
	Process(data []byte, maxSide int, square bool) (*ProcessedImage, error)
}

// MediaStore persists uploaded files by name.
type MediaStore interface {
	Save(ctx context.Context, name string, data []byte) error
	Delete(ctx context.Context, name string) error
}
