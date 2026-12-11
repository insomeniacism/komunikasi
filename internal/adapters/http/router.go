package httpadapter

import (
	"log/slog"
	"net/http"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type RouterDeps struct {
	Health      *HealthController
	Auth        *AuthController
	Posts       *PostController
	ActivityPub *ActivityPubController
	Instance    *InstanceController
	Social      *SocialController
	Media       *MediaController
	Admin       *AdminController
	Mastodon    *MastodonController
	OAuth       *OAuthController
	Logger      *slog.Logger
	WebDistDir  string
}

func NewRouter(deps RouterDeps) http.Handler {
	mux := http.NewServeMux()
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	// Operational endpoints
	mux.HandleFunc("GET /healthz", deps.Health.Healthz)
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))

	// Mastodon client API: patterns shared with the web app are served by Either.
	mastoRoutes := map[string]http.HandlerFunc{}
	if deps.Mastodon != nil {
		mastoRoutes = deps.Mastodon.Routes(deps.OAuth)
	}
	handle := func(pattern string, h http.HandlerFunc) {
		if mh, ok := mastoRoutes[pattern]; ok {
			h = Either(h, mh)
			delete(mastoRoutes, pattern)
		}
		mux.HandleFunc(pattern, h)
	}

	// REST API v1
	handle("POST /api/v1/auth/register", deps.Auth.Register)
	handle("POST /api/v1/auth/login", deps.Auth.Login)
	handle("POST /api/v1/auth/logout", deps.Auth.Logout)
	handle("GET /api/v1/auth/me", deps.Auth.Me)
	if deps.Instance != nil {
		handle("GET /api/v1/instance", deps.Instance.Info)
	}

	if mc := deps.Media; mc != nil {
		handle("POST /api/v1/media", mc.Upload)
		handle("PUT /api/v1/media/{id}", mc.Describe)
		handle("POST /api/v1/auth/me/avatar", mc.Avatar)
		handle("GET /media/{file}", mc.Serve)
	}
	if sc := deps.Social; sc != nil {
		handle("PATCH /api/v1/auth/me", sc.UpdateProfile)
		handle("GET /api/v1/timelines/home", sc.HomeTimeline)
		handle("GET /api/v1/timelines/public", sc.PublicTimeline)
		handle("GET /api/v1/accounts/lookup", sc.Account)
		handle("GET /api/v1/accounts/followers", sc.Followers)
		handle("GET /api/v1/accounts/following", sc.Following)
		handle("POST /api/v1/follows", sc.Follow)
		handle("DELETE /api/v1/follows", sc.Follow)
		handle("GET /api/v1/statuses", sc.Status)
		handle("POST /api/v1/statuses/like", sc.Like)
		handle("DELETE /api/v1/statuses/like", sc.Like)
		if ac := deps.Admin; ac != nil {
			handle("GET /api/v1/admin/reports", ac.Reports)
			handle("POST /api/v1/admin/reports/{id}/resolve", ac.ResolveReport)
			handle("GET /api/v1/admin/users", ac.Users)
			handle("POST /api/v1/admin/users/{username}/suspend", ac.Suspend)
			handle("DELETE /api/v1/admin/users/{username}/suspend", ac.Suspend)
			handle("PUT /api/v1/admin/users/{username}/role", ac.SetRole)
			handle("DELETE /api/v1/admin/statuses", ac.DeleteStatus)
			handle("GET /api/v1/admin/domain_blocks", ac.DomainBlocks)
			handle("POST /api/v1/admin/domain_blocks", ac.BlockDomain)
			handle("DELETE /api/v1/admin/domain_blocks", ac.UnblockDomain)
			handle("GET /api/v1/admin/relays", ac.Relays)
			handle("POST /api/v1/admin/relays", ac.AddRelay)
			handle("DELETE /api/v1/admin/relays", ac.RemoveRelay)
		}
		handle("POST /api/v1/statuses/react", sc.React)
		handle("DELETE /api/v1/statuses/react", sc.React)
		handle("POST /api/v1/statuses/vote", sc.Vote)
		handle("GET /api/v1/statuses/history", sc.History)
		handle("POST /api/v1/statuses/pin", sc.Pin)
		handle("DELETE /api/v1/statuses/pin", sc.Pin)
		handle("POST /api/v1/statuses/bookmark", sc.Bookmark)
		handle("DELETE /api/v1/statuses/bookmark", sc.Bookmark)
		handle("GET /api/v1/timelines/bookmarks", sc.BookmarkTimeline)
		handle("POST /api/v1/statuses/boost", sc.Boost)
		handle("DELETE /api/v1/statuses/boost", sc.Boost)
		handle("GET /api/v1/notifications", sc.Notifications)
		handle("GET /api/v1/notifications/unread", sc.UnreadNotifications)
		handle("POST /api/v1/notifications/read", sc.MarkNotificationsRead)
		handle("GET /api/v1/timelines/tag", sc.TagTimeline)
		handle("GET /api/v1/timelines/direct", sc.DirectTimeline)
		handle("GET /api/v1/tags/trending", sc.TrendingTags)
		handle("GET /api/v1/search", sc.Search)
		handle("GET /api/v1/blocks", sc.Blocks)
		handle("POST /api/v1/blocks", sc.Block)
		handle("DELETE /api/v1/blocks", sc.Block)
		handle("GET /api/v1/mutes", sc.Mutes)
		handle("POST /api/v1/mutes", sc.Mute)
		handle("DELETE /api/v1/mutes", sc.Mute)
		handle("GET /api/v1/follow_requests", sc.FollowRequests)
		handle("POST /api/v1/follow_requests/authorize", sc.AuthorizeFollow)
		handle("POST /api/v1/follow_requests/reject", sc.RejectFollow)
		handle("POST /api/v1/reports", sc.Report)
		handle("GET /tags/{tag}", sc.TagRedirect)
	}

	handle("GET /api/v1/timeline", deps.Posts.Timeline)
	handle("POST /api/v1/posts", deps.Posts.Create)
	handle("GET /api/v1/posts/{id}", deps.Posts.GetByID)
	handle("DELETE /api/v1/posts/{id}", deps.Posts.Delete)
	handle("PUT /api/v1/posts/{id}", deps.Posts.Edit)
	handle("GET /api/v1/users/{username}/posts", deps.Posts.UserPosts)

	for pattern, h := range mastoRoutes {
		mux.HandleFunc(pattern, h)
	}

	// ActivityPub, WebFinger & NodeInfo
	mux.HandleFunc("GET /.well-known/webfinger", deps.ActivityPub.WebFinger)
	mux.HandleFunc("GET /.well-known/nodeinfo", deps.ActivityPub.NodeInfoLinks)
	mux.HandleFunc("GET /nodeinfo/2.1", deps.ActivityPub.NodeInfo)
	mux.HandleFunc("GET /users/{username}", deps.ActivityPub.Actor)
	mux.HandleFunc("GET /users/{username}/outbox", deps.ActivityPub.Outbox)
	mux.HandleFunc("GET /users/{username}/followers", deps.ActivityPub.Followers)
	mux.HandleFunc("GET /users/{username}/collections/featured", deps.ActivityPub.Featured)
	mux.HandleFunc("GET /users/{username}/following", deps.ActivityPub.Following)
	mux.HandleFunc("POST /users/{username}/inbox", deps.ActivityPub.Inbox)
	mux.HandleFunc("POST /inbox", deps.ActivityPub.Inbox)
	mux.HandleFunc("GET /actor", deps.ActivityPub.InstanceActor)
	mux.HandleFunc("POST /actor/inbox", deps.ActivityPub.Inbox)
	mux.HandleFunc("GET /actor/outbox", deps.ActivityPub.InstanceOutbox)
	mux.HandleFunc("GET /users/{username}/posts/{postId}", deps.ActivityPub.Note)
	mux.HandleFunc("GET /users/{username}/posts/{postId}/activity", deps.ActivityPub.NoteActivity)

	// Built Astro bundle (optional) + client-side routes.
	site := newStaticSite(deps.WebDistDir)
	mux.HandleFunc("GET /notes/{id}", func(w http.ResponseWriter, r *http.Request) {
		if deps.ActivityPub.NoteByID(w, r, r.PathValue("id")) {
			return
		}
		if site == nil {
			writeError(w, domerrors.ErrNotFound)
			return
		}
		site.ServeHTTP(w, r)
	})
	if site != nil {
		mux.Handle("GET /", site)
	}

	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return newObservabilityMiddleware(logger, reg)(securityHeaders(cors(mux)))
}
