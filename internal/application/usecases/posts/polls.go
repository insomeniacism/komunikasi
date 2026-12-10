package posts

import (
	"fmt"
	"strings"
	"time"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// PollInput describes a poll attached to a new post.
type PollInput struct {
	Options   []string `json:"options"`
	ExpiresIn int      `json:"expires_in"` // seconds
	Multiple  bool     `json:"multiple"`
}

const (
	MaxPollOptions = 4
	maxPollTitle   = 50
	MinPollSeconds = 5 * 60
	MaxPollSeconds = 7 * 24 * 3600
)

// BuildPoll validates poll input for a new local post.
func BuildPoll(options []string, expiresIn int, multiple bool, now time.Time) (*models.Poll, error) {
	if len(options) < 2 || len(options) > MaxPollOptions {
		return nil, fmt.Errorf("%w: a poll needs 2-%d options", domerrors.ErrValidation, MaxPollOptions)
	}
	if expiresIn < MinPollSeconds || expiresIn > MaxPollSeconds {
		return nil, fmt.Errorf("%w: poll duration must be between 5 minutes and 7 days", domerrors.ErrValidation)
	}
	p := &models.Poll{Multiple: multiple, OwnVotes: []int{}}
	seen := make(map[string]bool)
	for _, o := range options {
		o = strings.TrimSpace(o)
		if o == "" || len([]rune(o)) > maxPollTitle || seen[strings.ToLower(o)] {
			return nil, fmt.Errorf("%w: poll options must be unique and 1-%d characters", domerrors.ErrValidation, maxPollTitle)
		}
		seen[strings.ToLower(o)] = true
		p.Options = append(p.Options, models.PollOption{Title: o})
	}
	end := now.Add(time.Duration(expiresIn) * time.Second).Truncate(time.Second)
	p.ExpiresAt = &end
	return p, nil
}
