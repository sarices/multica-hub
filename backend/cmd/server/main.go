package main

import (
	"context"
	"errors"
	"log"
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
	"github.com/sarices/multica-hub/backend/internal/fetcher"
	"github.com/sarices/multica-hub/backend/internal/httpapi"
	"github.com/sarices/multica-hub/backend/internal/httpx"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/poller"
	hubversion "github.com/sarices/multica-hub/backend/internal/version"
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

	slogLogger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	stdLogger := log.New(os.Stdout, "", log.LstdFlags|log.LUTC)

	cipher, err := hubcrypto.LoadOrCreateKey(cfg.EncryptionKey, cfg.EncryptionKeyFile, cfg.DataDir)
	if err != nil {
		slogLogger.Error("failed to initialize encryption key", "error", err)
		return 1
	}

	db, err := database.Open(cfg.DBPath)
	if err != nil {
		slogLogger.Error("failed to open database", "error", err)
		return 1
	}
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		slogLogger.Error("failed to migrate database", "error", err)
		return 1
	}

	registry := instance.NewStore(db)
	instanceService := instance.NewService(registry, cipher)

	anomalyStore, err := poller.NewSQLiteStore(db)
	if err != nil {
		slogLogger.Error("failed to initialize anomaly store", "error", err)
		return 1
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gate := fetcher.NewGate()
	gate.CheckStartup(ctx, instanceService, stdLogger)
	dataFetcher := fetcher.New(instanceService, gate)
	pollService := poller.NewService(poller.Config{
		Interval: cfg.PollInterval,
		Logger:   stdLogger,
	}, dataFetcher, dataFetcher, anomalyStore)
	go pollService.Run(ctx)

	apiServer, err := httpapi.New(httpapi.Options{
		Version:   version,
		StaticDir: cfg.StaticDir,
	})
	if err != nil {
		slogLogger.Error("failed to initialize HTTP server", "error", err)
		return 1
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	instanceHandler := instance.NewHandler(instanceService, stdLogger)
	instanceHandler.SetOnChange(func() {
		refreshCtx, refreshCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer refreshCancel()
		if err := pollService.Refresh(refreshCtx); err != nil {
			stdLogger.Printf("refresh after instance change: %v", err)
		}
	})
	instanceHandler.SetCreateValidator(createVersionValidator)
	instanceHandler.SetUpdateValidator(func(ctx context.Context, id string, in instance.UpdateInput) (string, error) {
		return updateVersionValidator(ctx, instanceService, id, in)
	})
	instanceHandler.Register(mux)
	api.NewHandler(pollService, instanceService).Register(mux)
	mux.Handle("/", apiServer.Handler())

	handler := httpx.Chain(
		mux,
		httpx.Recover(stdLogger),
		httpx.Logging(stdLogger),
		httpx.CORS(cfg.CORSOrigins),
	)

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		slogLogger.Info("server listening",
			"addr", cfg.Addr,
			"data_dir", cfg.DataDir,
			"static_dir", cfg.StaticDir,
			"poll_interval", cfg.PollInterval.String(),
			"version", version,
		)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serverErr:
		if err != nil {
			slogLogger.Error("server stopped unexpectedly", "error", err)
			return 1
		}
		return 0
	case <-signalCtx.Done():
		slogLogger.Info("shutdown signal received")
	}

	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		slogLogger.Error("graceful shutdown failed", "error", err)
		return 1
	}
	slogLogger.Info("server stopped")
	return 0
}

func createVersionValidator(ctx context.Context, input instance.CreateInput) (string, error) {
	result, err := hubversion.CheckDB(ctx, hubversion.DBConfig{
		Host: input.DBHost, Port: input.DBPort, Database: input.DBName,
		User: input.DBUser, Password: input.DBPassword, SSLMode: input.DBSSLMode,
	})
	if err != nil {
		return "", versionGateError(err)
	}
	return result.Version, nil
}

func updateVersionValidator(ctx context.Context, service *instance.Service, id string, in instance.UpdateInput) (string, error) {
	if in.DBHost == nil && in.DBPort == nil && in.DBName == nil && in.DBUser == nil &&
		in.DBPassword == nil && in.DBSSLMode == nil {
		return "", nil
	}
	view, err := service.Get(ctx, id)
	if err != nil {
		return "", err
	}
	creds, err := service.Credentials(ctx, id)
	if err != nil {
		return "", err
	}
	dbCfg := hubversion.DBConfig{
		Host: view.DBHost, Port: view.DBPort, Database: view.DBName,
		User: view.DBUser, Password: creds.DBPassword, SSLMode: view.DBSSLMode,
	}
	if in.DBHost != nil {
		dbCfg.Host = *in.DBHost
	}
	if in.DBPort != nil && *in.DBPort != 0 {
		dbCfg.Port = *in.DBPort
	}
	if in.DBName != nil {
		dbCfg.Database = *in.DBName
	}
	if in.DBUser != nil {
		dbCfg.User = *in.DBUser
	}
	if in.DBPassword != nil && *in.DBPassword != "" {
		dbCfg.Password = *in.DBPassword
	}
	if in.DBSSLMode != nil {
		dbCfg.SSLMode = *in.DBSSLMode
	}
	result, err := hubversion.CheckDB(ctx, dbCfg)
	if err != nil {
		return "", versionGateError(err)
	}
	return result.Version, nil
}

func versionGateError(err error) error {
	var unsupported *hubversion.UnsupportedError
	if errors.As(err, &unsupported) {
		return &instance.VersionError{Code: "unsupported_version", Message: err.Error()}
	}
	var schemaErr *hubversion.SchemaTableError
	if errors.As(err, &schemaErr) {
		return &instance.VersionError{Code: "invalid_instance_database", Message: err.Error()}
	}
	return &instance.VersionError{
		Code:    "version_check_failed",
		Message: "无法读取实例数据库以检测 Multica 版本：" + err.Error(),
	}
}
