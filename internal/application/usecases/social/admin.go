package social

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// InstanceUserID marks deliveries signed by the instance actor.
const InstanceUserID = "@instance"

const domainCacheTTL = time.Minute

// ---- staff checks ----------------------------------------------------------

// IsStaff reports whether u may handle reports and suspend accounts.
func IsStaff(u *models.User) bool {
	return u != nil && (u.Role == models.RoleAdmin || u.Role == models.RoleModerator)
}

func requireStaff(u *models.User) error {
	if !IsStaff(u) {
		return fmt.Errorf("%w: moderators only", domerrors.ErrForbidden)
	}
	return nil
}

func requireAdmin(u *models.User) error {
	if u == nil || u.Role != models.RoleAdmin {
		return fmt.Errorf("%w: admins only", domerrors.ErrForbidden)
	}
	return nil
}

// ---- instance actor --------------------------------------------------------

// InstanceActorURI is the server's own Application actor (signs relay and report traffic).
func (s *Service) InstanceActorURI() string { return "https://" + s.HostDomain + "/actor" }

func (s *Service) instanceUser() *models.User {
	return &models.User{ID: InstanceUserID, PublicKeyPEM: s.InstancePublicKey, PrivateKeyPEM: s.InstancePrivateKey}
}

func (s *Service) instanceActivityID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return s.InstanceActorURI() + "#activities/" + hex.EncodeToString(b)
}

// InstanceActorObject is served at /actor.
func (s *Service) InstanceActorObject() Activity {
	id := s.InstanceActorURI()
	return Activity{
		"@context":                  []string{asContext, "https://w3id.org/security/v1"},
		"id":                        id,
		"type":                      "Application",
		"preferredUsername":         s.HostDomain,
		"name":                      s.HostDomain,
		"url":                       "https://" + s.HostDomain + "/",
		"manuallyApprovesFollowers": true,
		"inbox":                     id + "/inbox",
		"outbox":                    id + "/outbox",
		"endpoints":                 Activity{"sharedInbox": "https://" + s.HostDomain + "/inbox"},
		"publicKey": Activity{
			"id":           id + "#main-key",
			"owner":        id,
			"publicKeyPem": s.InstancePublicKey,
		},
	}
}

// ---- domain blocks ---------------------------------------------------------

// NormalizeDomain lowercases a host name and strips scheme/path; "" if invalid.
func NormalizeDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	if strings.Contains(d, "://") {
		if u, err := url.Parse(d); err == nil {
			d = u.Host
		}
	}
	d = strings.TrimPrefix(d, "*.")
	d = strings.TrimSuffix(strings.SplitN(d, "/", 2)[0], ".")
	if d == "" || len(d) > 253 || strings.ContainsAny(d, " @?#\\") || !strings.Contains(d, ".") && !strings.Contains(d, ":") && d != "localhost" {
		return ""
	}
	return d
}

// DomainBlocked reports whether host (or a parent domain of it) is blocked.
func (s *Service) DomainBlocked(ctx context.Context, host string) bool {
	if s.Admin == nil || host == "" {
		return false
	}
	host = strings.ToLower(host)
	s.blockMu.Lock()
	if s.blocked == nil || s.now().Sub(s.blockedAt) > domainCacheTTL {
		if list, err := s.Admin.DomainBlocks(ctx); err == nil {
			s.blocked = make(map[string]bool, len(list))
			for _, b := range list {
				s.blocked[b.Domain] = true
			}
			s.blockedAt = s.now()
		}
	}
	blocked := s.blocked
	s.blockMu.Unlock()
	for d := host; d != ""; {
		if blocked[d] {
			return true
		}
		i := strings.IndexByte(d, '.')
		if i < 0 {
			break
		}
		d = d[i+1:]
	}
	return false
}

// URIBlocked reports whether the host of uri is blocked.
func (s *Service) URIBlocked(ctx context.Context, uri string) bool {
	return s.DomainBlocked(ctx, hostOf(uri))
}

func (s *Service) resetDomainCache() {
	s.blockMu.Lock()
	s.blocked = nil
	s.blockMu.Unlock()
}

func (s *Service) DomainBlocks(ctx context.Context, viewer *models.User) ([]models.DomainBlock, error) {
	if err := requireAdmin(viewer); err != nil {
		return nil, err
	}
	return s.Admin.DomainBlocks(ctx)
}

// BlockDomain stops federation with domain and removes what is stored from it.
func (s *Service) BlockDomain(ctx context.Context, viewer *models.User, domain, reason string) (*models.DomainBlock, error) {
	if err := requireAdmin(viewer); err != nil {
		return nil, err
	}
	domain = NormalizeDomain(domain)
	if domain == "" || s.isLocalDomain(domain) {
		return nil, fmt.Errorf("%w: invalid domain", domerrors.ErrValidation)
	}
	reason = truncate(strings.TrimSpace(reason), 500)
	b := models.DomainBlock{Domain: domain, Reason: reason, CreatedAt: s.now()}
	if err := s.Admin.AddDomainBlock(ctx, b); err != nil {
		return nil, err
	}
	s.resetDomainCache()
	if err := s.Admin.PurgeDomain(ctx, domain); err != nil {
		s.Logger.Error("domain_purge_failed", "domain", domain, "error", err)
	}
	s.Logger.Info("domain_blocked", "domain", domain, "by", viewer.Username)
	return &b, nil
}

func (s *Service) UnblockDomain(ctx context.Context, viewer *models.User, domain string) error {
	if err := requireAdmin(viewer); err != nil {
		return err
	}
	if err := s.Admin.RemoveDomainBlock(ctx, NormalizeDomain(domain)); err != nil {
		return err
	}
	s.resetDomainCache()
	return nil
}

// ---- relays ----------------------------------------------------------------

func (s *Service) Relays(ctx context.Context, viewer *models.User) ([]models.Relay, error) {
	if err := requireAdmin(viewer); err != nil {
		return nil, err
	}
	return s.Admin.Relays(ctx)
}

// AddRelay subscribes the instance actor to a relay (e.g. https://relay.example/actor).
func (s *Service) AddRelay(ctx context.Context, viewer *models.User, actorURL string) (*models.Relay, error) {
	if err := requireAdmin(viewer); err != nil {
		return nil, err
	}
	actorURL = strings.TrimSpace(actorURL)
	if !strings.HasPrefix(actorURL, "https://") || s.isLocalURI(actorURL) {
		return nil, fmt.Errorf("%w: relay must be an https:// actor URL", domerrors.ErrValidation)
	}
	a, err := s.ResolveActor(ctx, actorURL, s.signer(s.instanceUser()), true)
	if err != nil {
		return nil, err
	}
	inbox := a.DeliveryInbox()
	follow := Activity{
		"@context": asContext,
		"id":       s.instanceActivityID(),
		"type":     "Follow",
		"actor":    s.InstanceActorURI(),
		"object":   asPublic,
		"to":       []string{a.ID},
	}
	rl := models.Relay{Actor: a.ID, Inbox: inbox, State: "pending", FollowID: follow["id"].(string), CreatedAt: s.now()}
	if err := s.Admin.SaveRelay(ctx, rl); err != nil {
		return nil, err
	}
	s.deliver(ctx, s.instanceUser(), follow, []string{inbox})
	return &rl, nil
}

func (s *Service) RemoveRelay(ctx context.Context, viewer *models.User, actor string) error {
	if err := requireAdmin(viewer); err != nil {
		return err
	}
	rl, err := s.Admin.FindRelay(ctx, actor)
	if err != nil {
		return err
	}
	inner := Activity{"id": rl.FollowID, "type": "Follow", "actor": s.InstanceActorURI(), "object": asPublic}
	undo := Activity{"@context": asContext, "id": s.instanceActivityID(), "type": "Undo",
		"actor": s.InstanceActorURI(), "object": inner, "to": []string{rl.Actor}}
	s.deliver(ctx, s.instanceUser(), undo, []string{rl.Inbox})
	return s.Admin.RemoveRelay(ctx, actor)
}

// relayInboxes returns inboxes of accepted relays (public posts are sent there).
func (s *Service) relayInboxes(ctx context.Context) []string {
	if s.Admin == nil {
		return nil
	}
	list, err := s.Admin.Relays(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range list {
		if r.State == "accepted" {
			out = append(out, r.Inbox)
		}
	}
	return out
}

// onRelayResponse handles Accept/Reject from a relay; reports whether actor is a relay.
func (s *Service) onRelayResponse(ctx context.Context, actor, typ string) bool {
	if s.Admin == nil {
		return false
	}
	if _, err := s.Admin.FindRelay(ctx, actor); err != nil {
		return false
	}
	state := "accepted"
	if typ == "Reject" {
		state = "rejected"
	}
	_ = s.Admin.SetRelayState(ctx, actor, state)
	s.Logger.Info("relay_state", "relay", actor, "state", state)
	return true
}

// onRelayAnnounce stores a public note announced by a subscribed relay.
func (s *Service) onRelayAnnounce(ctx context.Context, actor string, act incoming) bool {
	if s.Admin == nil {
		return false
	}
	rl, err := s.Admin.FindRelay(ctx, actor)
	if err != nil {
		return false
	}
	if rl.State != "accepted" {
		return true
	}
	object := objectRef(act.Object)
	if object == "" || s.isLocalURI(object) || s.URIBlocked(ctx, object) {
		return true
	}
	if _, err := s.Notes.Find(ctx, object); err == nil {
		return true
	}
	signer := s.signer(s.instanceUser())
	var doc noteDoc
	if err := s.Fetcher.GetJSON(ctx, object, acceptAS, signer, &doc); err != nil {
		return true
	}
	note, _ := doc.toRemoteNote()
	if note == nil || note.Visibility != models.VisibilityPublic || hostOf(note.Actor) != hostOf(note.URI) || s.URIBlocked(ctx, note.Actor) {
		return true
	}
	if _, err := s.ResolveActor(ctx, note.Actor, signer, false); err != nil {
		return true
	}
	if err := s.storeNote(ctx, note, nil); err != nil {
		s.Logger.Warn("relay_store_failed", "error", err)
	}
	return true
}

// ---- reports ---------------------------------------------------------------

// AdminReports lists reports (open ones by default) with their parties and statuses.
func (s *Service) AdminReports(ctx context.Context, viewer *models.User, resolved bool) ([]*models.AdminReport, error) {
	if err := requireStaff(viewer); err != nil {
		return nil, err
	}
	list, err := s.Moderation.ListReports(ctx, !resolved, 100)
	if err != nil {
		return nil, err
	}
	var actors, uris []string
	for _, r := range list {
		actors = append(actors, r.Reporter, r.Target)
		uris = append(uris, r.Statuses...)
	}
	authors, err := s.authorsOf(ctx, actors)
	if err != nil {
		return nil, err
	}
	byURI := make(map[string]*models.Author, len(authors))
	for i := range authors {
		byURI[authors[i].URI] = &authors[i]
	}
	statuses, err := s.Statuses.ByURIs(ctx, uris, s.ActorURI(viewer.Username))
	if err != nil {
		return nil, err
	}
	out := make([]*models.AdminReport, 0, len(list))
	for _, r := range list {
		if resolved && r.ResolvedAt == nil {
			continue
		}
		item := &models.AdminReport{Report: r, ReporterAuthor: byURI[r.Reporter], TargetAuthor: byURI[r.Target], StatusItems: []*models.Status{}}
		for _, u := range r.Statuses {
			if st := statuses[u]; st != nil {
				item.StatusItems = append(item.StatusItems, st)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) ResolveReport(ctx context.Context, viewer *models.User, id int64) error {
	if err := requireStaff(viewer); err != nil {
		return err
	}
	return s.Moderation.ResolveReport(ctx, id, s.now())
}

// forwardReport sends a Flag to the remote server of a reported account, from the instance actor.
func (s *Service) forwardReport(ctx context.Context, target *models.RemoteActor, statuses []string, comment string) {
	objects := append([]string{target.ID}, statuses...)
	flag := Activity{
		"@context": asContext,
		"id":       s.instanceActivityID(),
		"type":     "Flag",
		"actor":    s.InstanceActorURI(),
		"object":   objects,
		"content":  comment,
		"to":       []string{target.ID},
	}
	s.deliver(ctx, s.instanceUser(), flag, []string{target.DeliveryInbox()})
}

// onFlag stores a report forwarded by another server.
func (s *Service) onFlag(ctx context.Context, actor string, raw json.RawMessage, content string) error {
	var objects []string
	if err := json.Unmarshal(raw, &objects); err != nil {
		if one := objectRef(raw); one != "" {
			objects = []string{one}
		}
	}
	var target string
	var statuses []string
	for _, o := range objects {
		if _, ok := s.LocalUsername(o); ok && target == "" {
			target = o
		} else if s.isLocalURI(o) && len(statuses) < 20 {
			statuses = append(statuses, o)
		}
	}
	if target == "" && len(statuses) > 0 {
		if p, err := s.Posts.FindByURI(ctx, statuses[0]); err == nil {
			if u, err := s.Users.FindByID(ctx, p.UserID); err == nil {
				target = s.ActorURI(u.Username)
			}
		}
	}
	if target == "" {
		return nil
	}
	comment := truncate(federation.HTMLToText(content), maxReportComment)
	return s.Moderation.CreateReport(ctx, &models.Report{Reporter: actor, Target: target, Statuses: statuses, Comment: comment, CreatedAt: s.now()})
}

// ---- users -----------------------------------------------------------------

func (s *Service) AdminUsers(ctx context.Context, viewer *models.User, query string) ([]models.AdminUser, error) {
	if err := requireStaff(viewer); err != nil {
		return nil, err
	}
	return s.Admin.ListUsers(ctx, strings.TrimSpace(query), 100)
}

// Suspend blocks login for a local user and ends their sessions (on=false reinstates).
func (s *Service) Suspend(ctx context.Context, viewer *models.User, username string, on bool) error {
	if err := requireStaff(viewer); err != nil {
		return err
	}
	u, err := s.Users.FindByUsername(ctx, strings.ToLower(username))
	if err != nil {
		return err
	}
	if u.ID == viewer.ID {
		return fmt.Errorf("%w: you cannot suspend yourself", domerrors.ErrValidation)
	}
	if u.Role == models.RoleAdmin && viewer.Role != models.RoleAdmin {
		return fmt.Errorf("%w: only admins can suspend admins", domerrors.ErrForbidden)
	}
	var at *time.Time
	if on {
		t := s.now()
		at = &t
	}
	s.Logger.Info("user_suspension", "user", u.Username, "suspended", on, "by", viewer.Username)
	return s.Admin.SetSuspended(ctx, u.ID, at)
}

// SetRole changes a local user's role (admins only).
func (s *Service) SetRole(ctx context.Context, viewer *models.User, username, role string) error {
	if err := requireAdmin(viewer); err != nil {
		return err
	}
	switch role {
	case models.RoleUser, models.RoleModerator, models.RoleAdmin:
	default:
		return fmt.Errorf("%w: role must be user, moderator or admin", domerrors.ErrValidation)
	}
	u, err := s.Users.FindByUsername(ctx, strings.ToLower(username))
	if err != nil {
		return err
	}
	if u.ID == viewer.ID && role != models.RoleAdmin {
		return fmt.Errorf("%w: you cannot demote yourself", domerrors.ErrValidation)
	}
	return s.Admin.SetRole(ctx, u.ID, role)
}

// AdminDeleteStatus removes a remote status from this server (local ones go through posts).
func (s *Service) AdminDeleteRemote(ctx context.Context, viewer *models.User, uri string) error {
	if err := requireStaff(viewer); err != nil {
		return err
	}
	if s.isLocalURI(uri) {
		return fmt.Errorf("%w: use the local delete for local notes", domerrors.ErrValidation)
	}
	n, err := s.Notes.Find(ctx, uri)
	if err != nil {
		return err
	}
	if err := s.Meta.DeleteStatus(ctx, uri); err != nil {
		return err
	}
	return s.Notes.Delete(ctx, uri, n.Actor)
}
