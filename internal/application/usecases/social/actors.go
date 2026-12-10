package social

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/insomeniacism/komunikasi/internal/application/services"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

var errNotLocal = fmt.Errorf("%w: not a local actor", domerrors.ErrNotFound)

type actorDoc struct {
	ID                string          `json:"id"`
	Type              string          `json:"type"`
	PreferredUsername string          `json:"preferredUsername"`
	Name              string          `json:"name"`
	Summary           string          `json:"summary"`
	URL               json.RawMessage `json:"url"`
	Inbox             string          `json:"inbox"`
	Outbox            string          `json:"outbox"`
	Followers         string          `json:"followers"`
	Published         string          `json:"published"`
	Locked            bool            `json:"manuallyApprovesFollowers"`
	Icon              json.RawMessage `json:"icon"`
	Endpoints         struct {
		SharedInbox string `json:"sharedInbox"`
	} `json:"endpoints"`
	PublicKey struct {
		ID           string `json:"id"`
		Owner        string `json:"owner"`
		PublicKeyPem string `json:"publicKeyPem"`
	} `json:"publicKey"`
}

func hostOf(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

func (d *actorDoc) toModel() (*models.RemoteActor, error) {
	if d.ID == "" || d.Inbox == "" || hostOf(d.ID) == "" {
		return nil, fmt.Errorf("%w: invalid actor document", domerrors.ErrNotFound)
	}
	username := d.PreferredUsername
	if username == "" {
		username = d.ID[strings.LastIndex(d.ID, "/")+1:]
	}
	return &models.RemoteActor{
		ID:             d.ID,
		Username:       username,
		Domain:         hostOf(d.ID),
		DisplayName:    federation.CleanName(d.Name),
		Bio:            federation.HTMLToText(d.Summary),
		URL:            federation.FirstURL(d.URL, d.ID),
		InboxURL:       d.Inbox,
		SharedInboxURL: d.Endpoints.SharedInbox,
		OutboxURL:      d.Outbox,
		FollowersURL:   d.Followers,
		PublicKeyPEM:   d.PublicKey.PublicKeyPem,
		KeyID:          d.PublicKey.ID,
		Locked:         d.Locked,
		AvatarURL:      imageURL(d.Icon),
	}, nil
}

// ResolveActor returns a cached remote actor, fetching it when missing,
// stale, or when refresh is set (e.g. after a signature failure).
func (s *Service) ResolveActor(ctx context.Context, uri string, signer *services.Signer, refresh bool) (*models.RemoteActor, error) {
	if s.isLocalURI(uri) {
		return nil, fmt.Errorf("%w: local actor", domerrors.ErrValidation)
	}
	if s.URIBlocked(ctx, uri) {
		return nil, fmt.Errorf("%w: %s is blocked by this server", domerrors.ErrForbidden, hostOf(uri))
	}
	if !refresh {
		if a, err := s.Actors.FindByID(ctx, uri); err == nil && s.now().Sub(a.UpdatedAt) < actorCacheTTL {
			return a, nil
		}
	}
	var doc actorDoc
	if err := s.Fetcher.GetJSON(ctx, uri, acceptAS, signer, &doc); err != nil {
		if a, dbErr := s.Actors.FindByID(ctx, uri); dbErr == nil {
			return a, nil // serve stale copy if the remote is down
		}
		if errors.Is(err, services.ErrRemoteRejected) {
			return nil, fmt.Errorf("%w: %s only answers signed requests it can verify (this node must be reachable at its public APP_DOMAIN)", domerrors.ErrForbidden, hostOf(uri))
		}
		return nil, fmt.Errorf("%w: could not fetch %s", domerrors.ErrNotFound, uri)
	}
	a, err := doc.toModel()
	if err != nil {
		return nil, err
	}
	if hostOf(a.ID) != hostOf(uri) {
		return nil, fmt.Errorf("%w: actor id host mismatch", domerrors.ErrValidation)
	}
	a.UpdatedAt = s.now()
	if err := s.Actors.Upsert(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// ResolveAcct resolves user@domain through WebFinger.
func (s *Service) ResolveAcct(ctx context.Context, user, domain string, signer *services.Signer) (*models.RemoteActor, error) {
	if s.DomainBlocked(ctx, domain) {
		return nil, fmt.Errorf("%w: %s is blocked by this server", domerrors.ErrForbidden, domain)
	}
	if a, err := s.Actors.FindByAcct(ctx, user, domain); err == nil && s.now().Sub(a.UpdatedAt) < actorCacheTTL {
		return a, nil
	}
	q := url.Values{"resource": {"acct:" + user + "@" + domain}}
	var wf struct {
		Links []struct {
			Rel  string `json:"rel"`
			Type string `json:"type"`
			Href string `json:"href"`
		} `json:"links"`
	}
	if err := s.Fetcher.GetJSON(ctx, "https://"+domain+"/.well-known/webfinger?"+q.Encode(),
		"application/jrd+json, application/json", signer, &wf); err != nil {
		return nil, fmt.Errorf("%w: account @%s@%s not found", domerrors.ErrNotFound, user, domain)
	}
	for _, l := range wf.Links {
		if l.Rel == "self" && (strings.Contains(l.Type, "activity+json") || strings.Contains(l.Type, "ld+json")) && l.Href != "" {
			return s.ResolveActor(ctx, l.Href, signer, false)
		}
	}
	return nil, fmt.Errorf("%w: @%s@%s has no ActivityPub actor", domerrors.ErrNotFound, user, domain)
}

// ResolveKey returns the owner and PEM for an HTTP Signature keyId.
func (s *Service) ResolveKey(ctx context.Context, keyID string, signer *services.Signer, refresh bool) (owner, pem string, err error) {
	if !refresh {
		if a, err := s.Actors.FindByKeyID(ctx, keyID); err == nil && a.PublicKeyPEM != "" {
			return a.ID, a.PublicKeyPEM, nil
		}
	}
	actorURI := keyID
	if i := strings.Index(actorURI, "#"); i >= 0 {
		actorURI = actorURI[:i]
	}
	a, err := s.ResolveActor(ctx, actorURI, signer, true)
	if err != nil {
		// Some servers use a separate key document with an "owner" field.
		var key struct {
			Owner        string `json:"owner"`
			PublicKeyPem string `json:"publicKeyPem"`
		}
		if ferr := s.Fetcher.GetJSON(ctx, actorURI, acceptAS, signer, &key); ferr != nil || key.Owner == "" {
			return "", "", err
		}
		if a, err = s.ResolveActor(ctx, key.Owner, signer, true); err != nil {
			return "", "", err
		}
	}
	if a.KeyID != keyID && hostOf(keyID) != hostOf(a.ID) {
		return "", "", fmt.Errorf("%w: key does not belong to actor", domerrors.ErrUnauthorized)
	}
	return a.ID, a.PublicKeyPEM, nil
}

// authorFromRemote converts a cached actor into display form.
func authorFromRemote(a *models.RemoteActor) models.Author {
	display := a.DisplayName
	if display == "" {
		display = a.Username
	}
	return models.Author{URI: a.ID, Username: a.Username, Acct: a.Acct(), DisplayName: display, URL: a.URL, Avatar: a.AvatarURL}
}

// imageURL extracts the https URL of an ActivityStreams Image (or array of them).
func imageURL(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var img struct {
		URL json.RawMessage `json:"url"`
	}
	if federation.IsObject(raw) && json.Unmarshal(raw, &img) == nil {
		if u := federation.FirstURL(img.URL, ""); strings.HasPrefix(u, "https://") {
			return u
		}
		return ""
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
		return imageURL(arr[0])
	}
	if u := federation.FirstURL(raw, ""); strings.HasPrefix(u, "https://") {
		return u
	}
	return ""
}
