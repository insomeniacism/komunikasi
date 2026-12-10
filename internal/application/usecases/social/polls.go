package social

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// questionFields adds Question properties (oneOf/anyOf, endTime) to a note object.
func questionFields(note Activity, p *models.Poll, now time.Time) {
	note["type"] = "Question"
	opts := make([]Activity, 0, len(p.Options))
	for _, o := range p.Options {
		opts = append(opts, Activity{"type": "Note", "name": o.Title,
			"replies": Activity{"type": "Collection", "totalItems": o.Votes}})
	}
	if p.Multiple {
		note["anyOf"] = opts
	} else {
		note["oneOf"] = opts
	}
	note["votersCount"] = p.VotersCount
	if p.ExpiresAt != nil {
		note["endTime"] = p.ExpiresAt.UTC().Format(time.RFC3339)
		if p.Closed(now) {
			note["closed"] = p.ExpiresAt.UTC().Format(time.RFC3339)
		}
	}
}

// parseQuestion reads poll data from a remote Question.
func parseQuestion(n *noteDoc) *models.Poll {
	raw, multiple := n.OneOf, false
	if len(raw) == 0 || string(raw) == "null" {
		raw, multiple = n.AnyOf, true
	}
	var items []struct {
		Name    string `json:"name"`
		Replies struct {
			TotalItems int `json:"totalItems"`
		} `json:"replies"`
	}
	if json.Unmarshal(raw, &items) != nil || len(items) < 1 {
		return nil
	}
	p := &models.Poll{Multiple: multiple, VotersCount: max(n.VotersCount, 0), OwnVotes: []int{}}
	for i, it := range items {
		if i >= 20 {
			break
		}
		p.Options = append(p.Options, models.PollOption{Title: truncate(federation.HTMLToText(it.Name), 200), Votes: max(it.Replies.TotalItems, 0)})
	}
	for _, ts := range []string{n.EndTime, n.Closed} {
		if t, err := time.Parse(time.RFC3339, ts); err == nil {
			t = t.UTC()
			p.ExpiresAt = &t
			break
		}
	}
	if p.VotersCount == 0 && !multiple {
		for _, o := range p.Options {
			p.VotersCount += o.Votes
		}
	}
	return p
}

// Vote records viewer's choices on a poll and federates them for remote polls.
func (s *Service) Vote(ctx context.Context, viewer *models.User, uri string, choices []int) (*models.Status, error) {
	st, err := s.Status(ctx, viewer, uri)
	if err != nil {
		return nil, err
	}
	p := st.Poll
	me := s.ActorURI(viewer.Username)
	switch {
	case p == nil:
		return nil, fmt.Errorf("%w: this note has no poll", domerrors.ErrValidation)
	case p.Closed(s.now()):
		return nil, fmt.Errorf("%w: the poll has ended", domerrors.ErrValidation)
	case st.Author.URI == me:
		return nil, fmt.Errorf("%w: you cannot vote on your own poll", domerrors.ErrValidation)
	case p.Voted:
		return nil, fmt.Errorf("%w: you already voted", domerrors.ErrValidation)
	case len(choices) == 0 || (!p.Multiple && len(choices) > 1):
		return nil, fmt.Errorf("%w: choose one option", domerrors.ErrValidation)
	}
	seen := make(map[int]bool)
	for _, c := range choices {
		if c < 0 || c >= len(p.Options) || seen[c] {
			return nil, fmt.Errorf("%w: invalid choice", domerrors.ErrValidation)
		}
		seen[c] = true
	}
	if err := s.Polls.Vote(ctx, st.URI, me, choices, s.now()); err != nil {
		return nil, err
	}
	if !st.Local {
		_ = s.Polls.AddRemoteVotes(ctx, st.URI, choices)
		inbox := s.statusAuthorInbox(ctx, viewer, st)
		for _, c := range choices {
			vote := Activity{
				"id": s.newActivityID(viewer.Username), "type": "Note", "name": p.Options[c].Title,
				"attributedTo": me, "inReplyTo": st.URI, "to": []string{st.Author.URI},
			}
			s.deliver(ctx, viewer, s.wrap(viewer.Username, "Create", vote, []string{st.Author.URI}, nil), []string{inbox})
		}
	}
	return s.Status(ctx, viewer, uri)
}

// onPollVote records a remote vote (a name-only Note replying to a local poll).
func (s *Service) onPollVote(ctx context.Context, actor string, doc *noteDoc) bool {
	parent := federation.FirstURL(doc.InReplyTo, "")
	if doc.Name == "" || strings.TrimSpace(federation.HTMLToText(doc.Content)) != "" || !s.isLocalURI(parent) {
		return false
	}
	p, err := s.Polls.Find(ctx, parent)
	if err != nil {
		return false
	}
	if p.Closed(s.now()) {
		return true
	}
	for i, o := range p.Options {
		if o.Title == doc.Name {
			if voted, _ := s.Polls.HasVoted(ctx, parent, actor); voted && !p.Multiple {
				return true
			}
			_ = s.Polls.Vote(ctx, parent, actor, []int{i}, s.now())
			return true
		}
	}
	return true
}
