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
	mediauc "github.com/insomeniacism/komunikasi/internal/application/usecases/media"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/oauth"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/social"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/cache"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/config"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/db"
	fedclient "github.com/insomeniacism/komunikasi/internal/infrastructure/federation"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/media"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/repositories"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/security"
)

// version is overridden at build time: -ldflags "-X main.version=..."
var version = "dev"

type healthAdapter struct {
	sqlDB *sql.DB
	cache *cache.RedisCache
}

func (h *healthAdapter) PingDB(ctx context.Context) error    { return h.sqlDB.PingContext(ctx) }
func (h *healthAdapter) PingCache(ctx context.Context) error { return h.cache.Ping(ctx) }

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)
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
	adminRepo := repositories.NewMariaAdminRepository(sqlDB)

	// CLI: komunikasi-server admin role <username> <user|moderator|admin>
	if len(os.Args) > 1 && os.Args[1] == "admin" {
		os.Exit(adminCommand(rootCtx, os.Args[2:], userRepo, adminRepo))
	}
	postRepo := repositories.NewMariaPostRepository(sqlDB)
	sessionRepo := repositories.NewMariaSessionRepository(sqlDB)

	hasher := security.NewBcryptHasher()
	keyGen := security.NewRSAKeyGenerator()

	authUC := users.NewAuthUseCases(userRepo, sessionRepo, hasher, keyGen, cfg.AllowRegistration)
	postUC := posts.NewPostUseCases(postRepo, redisCache, cfg.AppDomain)

	if cfg.FederationDevInsecure {
		if cfg.AppEnv == "production" {
			logger.Error("FEDERATION_DEV_INSECURE must not be enabled in production")
			os.Exit(1)
		}
		logger.Warn("federation_dev_insecure_enabled")
	}
	mediaStore, err := media.NewLocalStore(cfg.MediaDir)
	if err != nil {
		logger.Error("media_dir_unavailable", "dir", cfg.MediaDir, "error", err)
		os.Exit(1)
	}
	attachmentRepo := repositories.NewMariaAttachmentRepository(sqlDB)
	mediaUC := mediauc.NewUseCases(attachmentRepo, userRepo, mediaStore, media.NewProcessor(), cfg.AppDomain, logger)
	postUC.SetMedia(mediaUC)

	instancePub, instancePriv, err := instanceKeys(rootCtx, adminRepo, keyGen)
	if err != nil {
		logger.Error("instance_keys_failed", "error", err)
		os.Exit(1)
	}

	fedClient := fedclient.NewClient("komunikasi/"+version+" (+https://"+cfg.AppDomain+"/)", cfg.FederationDevInsecure)
	socialSvc := social.NewService(social.Deps{
		Users:         userRepo,
		Posts:         postRepo,
		Actors:        repositories.NewMariaRemoteActorRepository(sqlDB),
		Follows:       repositories.NewMariaFollowRepository(sqlDB),
		Notes:         repositories.NewMariaRemoteNoteRepository(sqlDB),
		Interactions:  repositories.NewMariaInteractionRepository(sqlDB),
		Notifications: repositories.NewMariaNotificationRepository(sqlDB),
		Deliveries:    repositories.NewMariaDeliveryRepository(sqlDB),
		Statuses:      repositories.NewMariaStatusRepository(sqlDB, "https://"+cfg.AppDomain+"/users/"),
		Moderation:    repositories.NewMariaModerationRepository(sqlDB),
		Meta:          repositories.NewMariaMetaRepository(sqlDB),
		Attachments:   attachmentRepo,
		Reactions:     repositories.NewMariaReactionRepository(sqlDB),
		Polls:         repositories.NewMariaPollRepository(sqlDB),
		Collections:   repositories.NewMariaCollectionRepository(sqlDB),
		Admin:         adminRepo,
		Fetcher:       fedClient,
		Deliverer:     fedClient,
		Cache:         redisCache,
		Logger:        logger,
		HostDomain:    cfg.AppDomain,
		AccountDomain: cfg.AppAccountDomain,

		InstancePublicKey:  instancePub,
		InstancePrivateKey: instancePriv,
	})
	postUC.SetUsers(userRepo)
	postUC.SetPublisher(socialSvc)
	go socialSvc.RunDeliveries(rootCtx)

	isProd := cfg.AppEnv == "production"
	authCtrl := httpadapter.NewAuthController(authUC, isProd)
	oauthUC := oauth.New(repositories.NewMariaOAuthRepository(sqlDB), userRepo)
	authCtrl.SetOAuth(oauthUC)
	mediaCtrl := httpadapter.NewMediaController(mediaUC, socialSvc, authCtrl, cfg.MediaDir, cfg.MediaMaxBytes)
	oauthCtrl := httpadapter.NewOAuthController(oauthUC, authCtrl, cfg.AppDomain)
	mastoCtrl := httpadapter.NewMastodonController(socialSvc, postUC, mediaUC, mediaCtrl, authUC, authCtrl,
		repositories.NewMariaClientIDRepository(sqlDB), cfg.AppDomain, cfg.AppAccountDomain, version)
	router := httpadapter.NewRouter(httpadapter.RouterDeps{
		Health:      httpadapter.NewHealthController(&healthAdapter{sqlDB: sqlDB, cache: redisCache}),
		Auth:        authCtrl,
		Posts:       httpadapter.NewPostController(postUC, authUC, authCtrl),
		ActivityPub: httpadapter.NewActivityPubController(authUC, postUC, socialSvc, logger, cfg.AppDomain, cfg.AppAccountDomain, version),
		Instance:    httpadapter.NewInstanceController(authUC, cfg.AppDomain, cfg.AppAccountDomain, version),
		Social:      httpadapter.NewSocialController(socialSvc, authCtrl),
		Media:       mediaCtrl,
		Mastodon:    mastoCtrl,
		OAuth:       oauthCtrl,
		Admin:       httpadapter.NewAdminController(socialSvc, postUC, authCtrl),
		Logger:      logger,
		WebDistDir:  cfg.WebDistDir,
	})

	go purgeSessions(rootCtx, authUC, mediaUC, logger)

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
		logger.Info("server_starting", "addr", addr, "domain", cfg.AppDomain, "env", cfg.AppEnv, "version", version, "web_dist", cfg.WebDistDir)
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

// purgeSessions removes expired sessions hourly so the table stays small.
func purgeSessions(ctx context.Context, auth *users.AuthUseCases, mediaUC *mediauc.UseCases, logger *slog.Logger) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if n, err := auth.PurgeExpiredSessions(ctx); err != nil && ctx.Err() == nil {
			logger.Warn("session_purge_failed", "error", err)
		} else if n > 0 {
			logger.Info("sessions_purged", "count", n)
		}
		if n, err := mediaUC.PurgeOrphans(ctx, 24*time.Hour); err != nil && ctx.Err() == nil {
			logger.Warn("media_purge_failed", "error", err)
		} else if n > 0 {
			logger.Info("orphan_media_purged", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
