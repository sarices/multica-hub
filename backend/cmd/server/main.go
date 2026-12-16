package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sarices/multica-hub/backend/internal/api"
	"github.com/sarices/multica-hub/backend/internal/config"
	hubcrypto "github.com/sarices/multica-hub/backend/internal/crypto"
	"github.com/sarices/multica-hub/backend/internal/database"
	"github.com/sarices/multica-hub/backend/internal/httpapi"
	"github.com/sarices/multica-hub/backend/internal/httpx"
	"github.com/sarices/multica-hub/backend/internal/hub"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/poller"
)

var version = "dev"

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		return 1
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	stdLogger := slog.NewLogLogger(logger.Handler(), slog.LevelInfo)

	cipher, err := hubcrypto.LoadOrCreateKey(cfg.EncryptionKey, cfg.EncryptionKeyFile, cfg.DataDir)
	if err != nil {
		logger.Error("failed to initialize encryption key", "error", err)
		return 1
	}

	db, err := database.Open(cfg.DBPath)
	if err != nil {
		logger.Error("failed to open hub database", "error", err)
		return 1
	}
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		logger.Error("failed to migrate hub database", "error", err)
		return 1
	}

	service := instance.NewService(instance.NewStore(db), cipher)
	targets := poller.TargetSourceFunc(func(ctx context.Context) ([]poller.Target, error) {
		views, err := service.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]poller.Target, 0, len(views))
		for _, view := range views {
			out = append(out, poller.Target{ID: view.ID, Name: view.Name})
		}
		return out, nil
	})
	fetcher := hub.NewFetchAdapter(service, hub.Options{
		Logger:              stdLogger,
		RequestTimeout:      cfg.RequestTimeout,
		VersionCheckTimeout: cfg.RequestTimeout,
	})
	preflightCtx, cancelPreflight := context.WithTimeout(context.Background(), 30*time.Second)
	fetcher.Preflight(preflightCtx)
	cancelPreflight()
	anomalyStore, err := poller.NewSQLiteStore(db)
	if err != nil {
		logger.Error("failed to initialize anomaly store", "error", err)
		return 1
	}
	pollService := poller.NewService(poller.Config{
		Interval:     cfg.PollInterval,
		FetchTimeout: cfg.RequestTimeout,
		Logger:       stdLogger,
	}, targets, fetcher, anomalyStore)

	instanceHandler := instance.NewHandler(service, stdLogger)
	instanceHandler.SetOnChange(func() {
		refreshCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := pollService.Refresh(refreshCtx); err != nil {
			stdLogger.Printf("refresh after instance change: %v", err)
		}
	})
	queryHandler := api.NewHandler(service, pollService, fetcher, api.Options{
		Logger:          stdLogger,
		RefreshInterval: cfg.PollInterval,
	})
	serverAPI, err := httpapi.New(httpapi.Options{
		Version:   version,
		StaticDir: cfg.StaticDir,
		Register: func(mux *http.ServeMux) {
			instanceHandler.RegisterMutations(mux)
			queryHandler.Register(mux)
			mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
				httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
			})
			mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
				go func() {
					refreshCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					if err := pollService.Refresh(refreshCtx); err != nil {
						stdLogger.Printf("manual refresh: %v", err)
					}
				}()
				httpx.WriteJSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
			})
		},
	})
	if err != nil {
		logger.Error("failed to initialize server", "error", err)
		return 1
	}

	handler := httpx.Chain(
		serverAPI.Handler(),
		httpx.Recover(stdLogger),
		httpx.CORS(cfg.CORSOrigins),
		httpx.Logging(stdLogger),
	)
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		pollService.Run(signalCtx)
	}()

	serverErr := make(chan error, 1)
	go func() {
		logger.Info(
			"server listening",
			"addr", cfg.Addr,
			"static_dir", cfg.StaticDir,
			"version", version,
			"data_dir", cfg.DataDir,
			"poll_interval", cfg.PollInterval.String(),
		)
		serverErr <- server.ListenAndServe()
	}()

	exitCode := 0
	select {
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server stopped unexpectedly", "error", err)
			exitCode = 1
		}
	case <-signalCtx.Done():
		logger.Info("shutdown signal received")
	}

	stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		exitCode = 1
	}
	select {
	case <-pollDone:
	case <-time.After(2 * time.Second):
	}
	if exitCode == 0 {
		logger.Info("server stopped")
	}
	return exitCode
}
