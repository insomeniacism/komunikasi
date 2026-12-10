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

	// REST API v1
	mux.HandleFunc("POST /api/v1/auth/register", deps.Auth.Register)
	mux.HandleFunc("POST /api/v1/auth/login", deps.Auth.Login)
	mux.HandleFunc("POST /api/v1/auth/logout", deps.Auth.Logout)
	mux.HandleFunc("GET /api/v1/auth/me", deps.Auth.Me)
	if deps.Instance != nil {
		mux.HandleFunc("GET /api/v1/instance", deps.Instance.Info)
	}

	if mc := deps.Media; mc != nil {
		mux.HandleFunc("POST /api/v1/media", mc.Upload)
		mux.HandleFunc("PUT /api/v1/media/{id}", mc.Describe)
		mux.HandleFunc("POST /api/v1/auth/me/avatar", mc.Avatar)
		mux.HandleFunc("GET /media/{file}", mc.Serve)
	}
	if sc := deps.Social; sc != nil {
		mux.HandleFunc("PATCH /api/v1/auth/me", sc.UpdateProfile)
		mux.HandleFunc("GET /api/v1/timelines/home", sc.HomeTimeline)
		mux.HandleFunc("GET /api/v1/timelines/public", sc.PublicTimeline)
		mux.HandleFunc("GET /api/v1/accounts/lookup", sc.Account)
		mux.HandleFunc("GET /api/v1/accounts/followers", sc.Followers)
		mux.HandleFunc("GET /api/v1/accounts/following", sc.Following)
		mux.HandleFunc("POST /api/v1/follows", sc.Follow)
		mux.HandleFunc("DELETE /api/v1/follows", sc.Follow)
		mux.HandleFunc("GET /api/v1/statuses", sc.Status)
		mux.HandleFunc("POST /api/v1/statuses/like", sc.Like)
		mux.HandleFunc("DELETE /api/v1/statuses/like", sc.Like)
		if ac := deps.Admin; ac != nil {
			mux.HandleFunc("GET /api/v1/admin/reports", ac.Reports)
			mux.HandleFunc("POST /api/v1/admin/reports/{id}/resolve", ac.ResolveReport)
			mux.HandleFunc("GET /api/v1/admin/users", ac.Users)
			mux.HandleFunc("POST /api/v1/admin/users/{username}/suspend", ac.Suspend)
			mux.HandleFunc("DELETE /api/v1/admin/users/{username}/suspend", ac.Suspend)
			mux.HandleFunc("PUT /api/v1/admin/users/{username}/role", ac.SetRole)
			mux.HandleFunc("DELETE /api/v1/admin/statuses", ac.DeleteStatus)
			mux.HandleFunc("GET /api/v1/admin/domain_blocks", ac.DomainBlocks)
			mux.HandleFunc("POST /api/v1/admin/domain_blocks", ac.BlockDomain)
			mux.HandleFunc("DELETE /api/v1/admin/domain_blocks", ac.UnblockDomain)
			mux.HandleFunc("GET /api/v1/admin/relays", ac.Relays)
			mux.HandleFunc("POST /api/v1/admin/relays", ac.AddRelay)
			mux.HandleFunc("DELETE /api/v1/admin/relays", ac.RemoveRelay)
		}
		mux.HandleFunc("POST /api/v1/statuses/react", sc.React)
		mux.HandleFunc("DELETE /api/v1/statuses/react", sc.React)
		mux.HandleFunc("POST /api/v1/statuses/vote", sc.Vote)
		mux.HandleFunc("POST /api/v1/statuses/boost", sc.Boost)
		mux.HandleFunc("DELETE /api/v1/statuses/boost", sc.Boost)
		mux.HandleFunc("GET /api/v1/notifications", sc.Notifications)
		mux.HandleFunc("GET /api/v1/notifications/unread", sc.UnreadNotifications)
		mux.HandleFunc("POST /api/v1/notifications/read", sc.MarkNotificationsRead)
		mux.HandleFunc("GET /api/v1/timelines/tag", sc.TagTimeline)
		mux.HandleFunc("GET /api/v1/timelines/direct", sc.DirectTimeline)
		mux.HandleFunc("GET /api/v1/tags/trending", sc.TrendingTags)
		mux.HandleFunc("GET /api/v1/search", sc.Search)
		mux.HandleFunc("GET /api/v1/blocks", sc.Blocks)
		mux.HandleFunc("POST /api/v1/blocks", sc.Block)
		mux.HandleFunc("DELETE /api/v1/blocks", sc.Block)
		mux.HandleFunc("GET /api/v1/mutes", sc.Mutes)
		mux.HandleFunc("POST /api/v1/mutes", sc.Mute)
		mux.HandleFunc("DELETE /api/v1/mutes", sc.Mute)
		mux.HandleFunc("GET /api/v1/follow_requests", sc.FollowRequests)
		mux.HandleFunc("POST /api/v1/follow_requests/authorize", sc.AuthorizeFollow)
		mux.HandleFunc("POST /api/v1/follow_requests/reject", sc.RejectFollow)
		mux.HandleFunc("POST /api/v1/reports", sc.Report)
		mux.HandleFunc("GET /tags/{tag}", sc.TagRedirect)
	}

	mux.HandleFunc("GET /api/v1/timeline", deps.Posts.Timeline)
	mux.HandleFunc("POST /api/v1/posts", deps.Posts.Create)
	mux.HandleFunc("GET /api/v1/posts/{id}", deps.Posts.GetByID)
	mux.HandleFunc("DELETE /api/v1/posts/{id}", deps.Posts.Delete)
	mux.HandleFunc("GET /api/v1/users/{username}/posts", deps.Posts.UserPosts)

	// ActivityPub, WebFinger & NodeInfo
	mux.HandleFunc("GET /.well-known/webfinger", deps.ActivityPub.WebFinger)
	mux.HandleFunc("GET /.well-known/nodeinfo", deps.ActivityPub.NodeInfoLinks)
	mux.HandleFunc("GET /nodeinfo/2.1", deps.ActivityPub.NodeInfo)
	mux.HandleFunc("GET /users/{username}", deps.ActivityPub.Actor)
	mux.HandleFunc("GET /users/{username}/outbox", deps.ActivityPub.Outbox)
	mux.HandleFunc("GET /users/{username}/followers", deps.ActivityPub.Followers)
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
	return newObservabilityMiddleware(logger, reg)(securityHeaders(mux))
}
