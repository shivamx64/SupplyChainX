package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/auth"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/config"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/repository"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/scan"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/storage"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/telemetry"
)

// App owns the process-wide dependencies shared by the API and worker.
type App struct {
	Config       config.Config
	Version      string
	Logger       *slog.Logger
	Metrics      *telemetry.Metrics
	Store        *database.Store
	Redis        *redis.Client
	Storage      storage.Store
	Auth         *auth.Service
	Repositories *repository.Service
	Scans        *scan.Service
}

func New(ctx context.Context, cfg config.Config, version string, logger *slog.Logger) (*App, error) {
	pool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	store := database.NewStore(pool)

	redisOpts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("parse Redis URL: %w", err)
	}
	redisOpts.DialTimeout = 5 * time.Second
	redisOpts.ReadTimeout = 3 * time.Second
	redisOpts.WriteTimeout = 3 * time.Second
	redisClient := redis.NewClient(redisOpts)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := redisClient.Ping(pingCtx).Err(); err != nil {
		_ = redisClient.Close()
		pool.Close()
		return nil, fmt.Errorf("ping Redis: %w", err)
	}

	artifactStore, err := storage.NewLocal(cfg.ArtifactLocalDir)
	if err != nil {
		_ = redisClient.Close()
		pool.Close()
		return nil, err
	}

	metrics := telemetry.NewMetrics()
	authService := auth.NewService(store, redisClient, cfg, logger)

	return &App{
		Config:       cfg,
		Version:      version,
		Logger:       logger,
		Metrics:      metrics,
		Store:        store,
		Redis:        redisClient,
		Storage:      artifactStore,
		Auth:         authService,
		Repositories: repository.NewService(store),
		Scans:        scan.NewService(store, authService),
	}, nil
}

func (a *App) Close() {
	if a.Redis != nil {
		_ = a.Redis.Close()
	}
	if a.Store != nil && a.Store.Pool != nil {
		a.Store.Pool.Close()
	}
}
