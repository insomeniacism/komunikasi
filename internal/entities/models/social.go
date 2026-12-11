package models

import "time"

// Follow states.
const (
	FollowPending  = "pending"
	FollowAccepted = "accepted"
)

// Interaction types (stored by ActivityPub activity name).
const (
	InteractionLike     = "like"
	InteractionAnnounce = "announce"
)

// Notification types.
const (
	NotifyFollow   = "follow"
	NotifyLike     = "like"
	NotifyAnnounce = "announce"
	NotifyMention  = "mention"
	NotifyReply    = "reply"
	NotifyRequest  = "follow_request"
	NotifyReaction = "reaction"
)

// ReactionCount is an emoji reaction on a status, aggregated.
type ReactionCount struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
	Me    bool   `json:"me"`
}

type PollOption struct {
	Title string `json:"title"`
	Votes int    `json:"votes"`
}

// Poll attached to a status (local or remote).
type Poll struct {
	Options     []PollOption `json:"options"`
	Multiple    bool         `json:"multiple"`
	ExpiresAt   *time.Time   `json:"expires_at,omitempty"`
	Expired     bool         `json:"expired"`
	VotersCount int          `json:"voters_count"`
	Voted       bool         `json:"voted"`
	OwnVotes    []int        `json:"own_votes"`

	StatusURI string `json:"-"`
}

// Closed reports whether voting has ended at time now.
func (p *Poll) Closed(now time.Time) bool {
	return p.ExpiresAt != nil && !now.Before(*p.ExpiresAt)
}

// RemoteActor is a cached copy of an actor on another server.
type RemoteActor struct {
	ID             string // actor URI
	Username       string
	Domain         string
	DisplayName    string
	Bio            string
	URL            string
	InboxURL       string
	SharedInboxURL string
	OutboxURL      string
	FollowersURL   string
	PublicKeyPEM   string
	KeyID          string
	AvatarURL      string
	Locked         bool
	UpdatedAt      time.Time
}

func (a *RemoteActor) Acct() string { return a.Username + "@" + a.Domain }

// DeliveryInbox prefers the shared inbox so one request reaches many users.
func (a *RemoteActor) DeliveryInbox() string {
	if a.SharedInboxURL != "" {
		return a.SharedInboxURL
	}
	return a.InboxURL
}

type Follow struct {
	Follower   string
	Followee   string
	Status     string
	ActivityID string
	CreatedAt  time.Time
}

// RemoteNote is a note received from (or fetched on) another server.
type RemoteNote struct {
	URI            string
	Actor          string
	URL            string
	Content        string
	ContentWarning string
	InReplyTo      string
	Visibility     string
	Published      time.Time
	EditedAt       *time.Time
	Sensitive      bool
	Poll           *Poll
	Tags           []string     // hashtags (stored separately)
	Attachments    []Attachment // stored separately
}

// Author is the display form of a local or remote account.
type Author struct {
	URI         string `json:"uri"`
	Username    string `json:"username"`
	Acct        string `json:"acct"` // "user" for local, "user@domain" for remote
	DisplayName string `json:"display_name"`
	Local       bool   `json:"local"`
	URL         string `json:"url,omitempty"` // original profile page (remote)
	Avatar      string `json:"avatar,omitempty"`
}

// Status is the unified read model for local posts and remote notes.
type Status struct {
	ID             string          `json:"id,omitempty"` // local post id
	URI            string          `json:"uri"`
	URL            string          `json:"url"`
	Local          bool            `json:"local"`
	Author         Author          `json:"author"`
	Content        string          `json:"content"`
	ContentWarning string          `json:"content_warning,omitempty"`
	Visibility     string          `json:"visibility"`
	InReplyTo      string          `json:"in_reply_to,omitempty"`
	Sensitive      bool            `json:"sensitive"`
	Attachments    []Attachment    `json:"attachments"`
	Reactions      []ReactionCount `json:"reactions"`
	Poll           *Poll           `json:"poll,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	EditedAt       *time.Time      `json:"edited_at,omitempty"`
	Likes          int             `json:"likes"`
	Boosts         int             `json:"boosts"`
	Replies        int             `json:"replies"`
	Liked          bool            `json:"liked"`
	Boosted        bool            `json:"boosted"`
	Pinned         bool            `json:"pinned"`
	Bookmarked     bool            `json:"bookmarked"`
	BoostedBy      *Author         `json:"boosted_by,omitempty"`
	SortAt         time.Time       `json:"sort_at"`
}

type Notification struct {
	ID        int64     `json:"id"`
	Type      string    `json:"type"`
	Actor     Author    `json:"actor"`
	Status    *Status   `json:"status,omitempty"`
	Emoji     string    `json:"emoji,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Read      bool      `json:"read"`
}

// RawNotification is what repositories store; it is hydrated for display.
type RawNotification struct {
	ID        int64
	UserID    string
	Type      string
	Actor     string
	Object    string
	Extra     string // e.g. the emoji of a reaction
	CreatedAt time.Time
	Read      bool
}

// Delivery is a queued outgoing activity for one inbox.
type Delivery struct {
	ID       int64
	Inbox    string
	UserID   string
	Payload  []byte
	Attempts int
}

// Relationship between the viewer and another account.
type Relationship struct {
	Following    bool   `json:"following"`
	Requested    bool   `json:"requested"`
	FollowedBy   bool   `json:"followed_by"`
	Followers    int    `json:"followers_count"`
	FollowingCnt int    `json:"following_count"`
	URI          string `json:"uri"`
	Blocking     bool   `json:"blocking"`
	BlockedBy    bool   `json:"blocked_by"`
	Muting       bool   `json:"muting"`
}

// Report is a user complaint about an account (and optionally some statuses).
type Report struct {
	ID         int64      `json:"id"`
	Reporter   string     `json:"reporter"`
	Target     string     `json:"target"`
	Statuses   []string   `json:"statuses"`
	Comment    string     `json:"comment"`
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// DomainBlock suspends federation with a domain (and its subdomains).
type DomainBlock struct {
	Domain    string    `json:"domain"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// Relay is a subscription of the instance actor to an ActivityPub relay.
type Relay struct {
	Actor     string    `json:"actor"`
	Inbox     string    `json:"inbox"`
	State     string    `json:"state"` // pending, accepted, rejected
	FollowID  string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

// AdminUser is a local account as shown to staff.
type AdminUser struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	Suspended   bool       `json:"suspended"`
	SuspendedAt *time.Time `json:"suspended_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// AdminReport is a report with its parties resolved for display.
type AdminReport struct {
	*Report
	ReporterAuthor *Author   `json:"reporter_author,omitempty"`
	TargetAuthor   *Author   `json:"target_author,omitempty"`
	StatusItems    []*Status `json:"status_items"`
}

// TagCount is a hashtag with its usage count.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}
