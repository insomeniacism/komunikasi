package httpadapter

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type RouterDeps struct {
	Health      *HealthController
	Auth        *AuthController
	Posts       *PostController
	ActivityPub *ActivityPubController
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

	mux.HandleFunc("GET /api/v1/timeline", deps.Posts.Timeline)
	mux.HandleFunc("POST /api/v1/posts", deps.Posts.Create)
	mux.HandleFunc("GET /api/v1/posts/{id}", deps.Posts.GetByID)
	mux.HandleFunc("GET /api/v1/users/{username}/posts", deps.Posts.UserPosts)

	// ActivityPub & WebFinger
	mux.HandleFunc("GET /.well-known/webfinger", deps.ActivityPub.WebFinger)
	mux.HandleFunc("GET /users/{username}", deps.ActivityPub.Actor)
	mux.HandleFunc("GET /users/{username}/outbox", deps.ActivityPub.Outbox)
	mux.HandleFunc("POST /users/{username}/inbox", deps.ActivityPub.Inbox)
	mux.HandleFunc("GET /users/{username}/posts/{postId}", deps.ActivityPub.Note)

	// Serve built Astro static bundle when present
	if deps.WebDistDir != "" {
		if info, err := os.Stat(deps.WebDistDir); err == nil && info.IsDir() {
			mux.Handle("GET /", http.FileServer(http.Dir(deps.WebDistDir)))
		}
	}

	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return newObservabilityMiddleware(logger, reg)(mux)
}
