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
	Lookup      *LookupController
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

	if deps.Lookup != nil {
		mux.HandleFunc("GET /api/v1/lookup", deps.Lookup.Lookup)
	}

	mux.HandleFunc("GET /api/v1/timeline", deps.Posts.Timeline)
	mux.HandleFunc("POST /api/v1/posts", deps.Posts.Create)
	mux.HandleFunc("GET /api/v1/posts/{id}", deps.Posts.GetByID)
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
	mux.HandleFunc("GET /users/{username}/posts/{postId}", deps.ActivityPub.Note)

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
