package social

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

const maxListed = 200

func (s *Service) authorsOf(ctx context.Context, uris []string) ([]models.Author, error) {
	authors, err := s.Statuses.Authors(ctx, uris)
	if err != nil {
		return nil, err
	}
	out := make([]models.Author, 0, len(uris))
	for _, u := range uris {
		if a, ok := authors[u]; ok {
			out = append(out, a)
		}
	}
	return out, nil
}

func (s *Service) otherTarget(ctx context.Context, viewer *models.User, acct string) (*target, string, error) {
	t, err := s.resolveTarget(ctx, viewer, acct)
	if err != nil {
		return nil, "", err
	}
	me := s.ActorURI(viewer.Username)
	if t.URI == me {
		return nil, "", fmt.Errorf("%w: not possible on your own account", domerrors.ErrValidation)
	}
	return t, me, nil
}

// Block hides acct from viewer (and viewer from acct), removing follows both ways.
func (s *Service) Block(ctx context.Context, viewer *models.User, acct string) (*models.Relationship, error) {
	t, me, err := s.otherTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	var activity Activity
	activityID := ""
	if t.Remote != nil {
		activity = s.wrap(viewer.Username, "Block", t.URI, []string{t.URI}, nil)
		activityID = activity["id"].(string)
	}
	if err := s.Moderation.Block(ctx, me, t.URI, activityID, s.now()); err != nil {
		return nil, err
	}
	if f, err := s.Follows.Find(ctx, me, t.URI); err == nil {
		_ = s.Follows.Delete(ctx, me, t.URI)
		s.undoFollow(ctx, viewer, t, f)
	}
	_ = s.Follows.Delete(ctx, t.URI, me)
	if t.Remote != nil {
		s.deliver(ctx, viewer, activity, []string{t.Remote.InboxURL})
	}
	return s.Relationship(ctx, viewer, t.URI)
}

func (s *Service) Unblock(ctx context.Context, viewer *models.User, acct string) (*models.Relationship, error) {
	t, me, err := s.otherTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	activityID, err := s.Moderation.Unblock(ctx, me, t.URI)
	if err != nil {
		return nil, err
	}
	if t.Remote != nil {
		block := Activity{"id": activityID, "type": "Block", "actor": me, "object": t.URI}
		if activityID == "" {
			delete(block, "id")
		}
		s.deliver(ctx, viewer, s.wrap(viewer.Username, "Undo", block, []string{t.URI}, nil), []string{t.Remote.InboxURL})
	}
	return s.Relationship(ctx, viewer, t.URI)
}

// Mute hides acct's statuses and notifications from viewer (not federated).
func (s *Service) Mute(ctx context.Context, viewer *models.User, acct string, on bool) (*models.Relationship, error) {
	t, me, err := s.otherTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	if on {
		err = s.Moderation.Mute(ctx, me, t.URI, s.now())
	} else {
		err = s.Moderation.Unmute(ctx, me, t.URI)
	}
	if err != nil {
		return nil, err
	}
	return s.Relationship(ctx, viewer, t.URI)
}

// Blocks lists accounts viewer blocked (or muted when mutes is true).
func (s *Service) Blocks(ctx context.Context, viewer *models.User, mutes bool) ([]models.Author, error) {
	me := s.ActorURI(viewer.Username)
	var uris []string
	var err error
	if mutes {
		uris, err = s.Moderation.ListMutes(ctx, me, maxListed)
	} else {
		uris, err = s.Moderation.ListBlocks(ctx, me, maxListed)
	}
	if err != nil {
		return nil, err
	}
	return s.authorsOf(ctx, uris)
}

// ---- follow requests (locked accounts) -------------------------------------

func (s *Service) FollowRequests(ctx context.Context, viewer *models.User) ([]models.Author, error) {
	uris, err := s.Follows.ListRequests(ctx, s.ActorURI(viewer.Username), maxListed)
	if err != nil {
		return nil, err
	}
	return s.authorsOf(ctx, uris)
}

// AnswerFollowRequest accepts or rejects a pending follow of viewer by acct.
func (s *Service) AnswerFollowRequest(ctx context.Context, viewer *models.User, acct string, accept bool) (*models.Relationship, error) {
	t, me, err := s.otherTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	f, err := s.Follows.Find(ctx, t.URI, me)
	if err != nil || f.Status != models.FollowPending {
		return nil, fmt.Errorf("%w: no pending follow request", domerrors.ErrNotFound)
	}
	typ := "Reject"
	if accept {
		typ = "Accept"
		err = s.Follows.SetStatus(ctx, t.URI, me, models.FollowAccepted)
	} else {
		err = s.Follows.Delete(ctx, t.URI, me)
	}
	if err != nil {
		return nil, err
	}
	if t.Remote != nil {
		follow := Activity{"id": f.ActivityID, "type": "Follow", "actor": t.URI, "object": me}
		if f.ActivityID == "" {
			delete(follow, "id")
		}
		s.deliver(ctx, viewer, s.wrap(viewer.Username, typ, follow, []string{t.URI}, nil), []string{t.Remote.InboxURL})
	}
	if accept {
		_ = s.Deps.Notifications.DeleteFor(ctx, t.URI, "")
		s.notify(ctx, viewer.ID, models.NotifyFollow, t.URI, "")
	}
	return s.Relationship(ctx, viewer, t.URI)
}

// ---- reports ---------------------------------------------------------------

const maxReportComment = 1000

// Report files a complaint about acct for the moderators of this server.
func (s *Service) Report(ctx context.Context, viewer *models.User, acct string, statuses []string, comment string, forward bool) (*models.Report, error) {
	t, me, err := s.otherTarget(ctx, viewer, acct)
	if err != nil {
		return nil, err
	}
	comment = strings.TrimSpace(comment)
	if utf8.RuneCountInString(comment) > maxReportComment {
		return nil, fmt.Errorf("%w: comment must be at most %d characters", domerrors.ErrValidation, maxReportComment)
	}
	clean := make([]string, 0, len(statuses))
	for _, uri := range statuses {
		if strings.HasPrefix(uri, "https://") && len(clean) < 20 {
			clean = append(clean, uri)
		}
	}
	rep := &models.Report{Reporter: me, Target: t.URI, Statuses: clean, Comment: comment, CreatedAt: s.now()}
	if err := s.Moderation.CreateReport(ctx, rep); err != nil {
		return nil, err
	}
	if forward && t.Remote != nil && s.InstancePrivateKey != "" {
		var remoteStatuses []string
		for _, u := range clean {
			if hostOf(u) == hostOf(t.URI) {
				remoteStatuses = append(remoteStatuses, u)
			}
		}
		s.forwardReport(ctx, t.Remote, remoteStatuses, comment)
	}
	return rep, nil
}
