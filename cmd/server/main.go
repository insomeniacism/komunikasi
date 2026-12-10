package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	httpadapter "github.com/insomeniacism/komunikasi/internal/adapters/http"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/cache"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/config"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/db"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/repositories"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/security"
)

type healthAdapter struct {
	sqlDB *sql.DB
	cache *cache.RedisCache
}

func (h *healthAdapter) PingDB(ctx context.Context) error    { return h.sqlDB.PingContext(ctx) }
func (h *healthAdapter) PingCache(ctx context.Context) error { return h.cache.Ping(ctx) }

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.Load()

	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sqlDB, err := db.OpenMariaDB(rootCtx, cfg.MariaDBDSN)
	if err != nil {
		logger.Error("mariadb_connect_failed", "error", err)
		os.Exit(1)
	}
	defer sqlDB.Close()

	if err := db.Migrate(rootCtx, sqlDB); err != nil {
		logger.Error("mariadb_migrate_failed", "error", err)
		os.Exit(1)
	}

	redisCache := cache.NewRedisCache(cfg.RedisAddr, cfg.RedisPassword)
	defer redisCache.Close()

	userRepo := repositories.NewMariaUserRepository(sqlDB)
	postRepo := repositories.NewMariaPostRepository(sqlDB)
	sessionRepo := repositories.NewMariaSessionRepository(sqlDB)

	hasher := security.NewBcryptHasher()
	keyGen := security.NewRSAKeyGenerator()

	authUC := users.NewAuthUseCases(userRepo, sessionRepo, hasher, keyGen, cfg.AllowRegistration)
	postUC := posts.NewPostUseCases(postRepo, redisCache, cfg.AppDomain)

	isProd := cfg.AppEnv == "production"
	authCtrl := httpadapter.NewAuthController(authUC, isProd)
	router := httpadapter.NewRouter(httpadapter.RouterDeps{
		Health:      httpadapter.NewHealthController(&healthAdapter{sqlDB: sqlDB, cache: redisCache}),
		Auth:        authCtrl,
		Posts:       httpadapter.NewPostController(postUC, authUC, authCtrl),
		ActivityPub: httpadapter.NewActivityPubController(authUC, postUC, logger, cfg.AppDomain, cfg.AppAccountDomain),
		Logger:      logger,
		WebDistDir:  cfg.WebDistDir,
	})

	addr := cfg.AppHost + ":" + cfg.AppPort
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("server_starting", "addr", addr, "domain", cfg.AppDomain, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server_failed", "error", err)
			stop()
		}
	}()

	<-rootCtx.Done()
	logger.Info("server_shutting_down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
