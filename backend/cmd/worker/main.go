package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/app"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/config"
	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/telemetry"
)

var version = "dev"

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration error", "error", err)
		os.Exit(1)
	}
	logger := telemetry.NewLogger(cfg.LogLevel, cfg.Env)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	application, err := app.New(ctx, cfg, version, logger)
	if err != nil {
		logger.Error("startup failed", "error", err)
		os.Exit(1)
	}
	defer application.Close()

	workerID := cfg.WorkerID
	if workerID == "" {
		hostname, _ := os.Hostname()
		if hostname == "" {
			hostname = "worker"
		}
		workerID = hostname + "-" + uuid.NewString()[:8]
	}
	startedAt := time.Now().UTC()

	heartbeat := func(ctx context.Context) {
		hbCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := application.Store.UpsertWorkerHeartbeat(hbCtx, workerID, version, startedAt, cfg.WorkerCapacity, 0); err != nil {
			logger.Warn("worker heartbeat failed", "error", err)
		}
	}
	heartbeat(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": version})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		readyCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		checks := map[string]string{"database": "ok", "redis": "ok", "storage": "ok"}
		ready := true
		if err := application.Store.Ping(readyCtx); err != nil {
			ready = false
			checks["database"] = "failed"
		}
		if err := application.Redis.Ping(readyCtx).Err(); err != nil {
			ready = false
			checks["redis"] = "failed"
		}
		if err := application.Storage.Health(readyCtx); err != nil {
			ready = false
			checks["storage"] = "failed"
		}
		status := http.StatusOK
		body := map[string]any{"status": "ready", "checks": checks}
		if !ready {
			status = http.StatusServiceUnavailable
			body["status"] = "unready"
		}
		writeJSON(w, status, body)
	})

	server := &http.Server{
		Addr:              cfg.WorkerHTTPAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("worker health server listening", "addr", cfg.WorkerHTTPAddr, "worker_id", workerID, "version", version)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		ticker := time.NewTicker(cfg.WorkerHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				heartbeat(ctx)
			}
		}
	}()

	// The queue-claim loop is deliberately disabled until Phase 2 registers
	// real stage handlers. Claiming a stage without a handler would corrupt the
	// scan lifecycle by marking work as done when nothing ran.
	if cfg.WorkerQueueEnabled {
		logger.Warn("worker queue loop is disabled: no stage handlers are registered in Phase 1")
	} else {
		logger.Info("worker queue loop disabled by configuration")
	}

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received", "worker_id", workerID)
	case err := <-serverErr:
		if err != nil {
			logger.Error("worker health server failed", "error", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("worker shutdown failed", "error", err)
		_ = server.Close()
	}
	<-heartbeatDone
	logger.Info("worker stopped", "worker_id", workerID)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
