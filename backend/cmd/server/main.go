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

	"github.com/sarices/multica-hub/backend/internal/accounts"
	"github.com/sarices/multica-hub/backend/internal/alert"
	"github.com/sarices/multica-hub/backend/internal/api"
	"github.com/sarices/multica-hub/backend/internal/auth"
	"github.com/sarices/multica-hub/backend/internal/config"
	hubcrypto "github.com/sarices/multica-hub/backend/internal/crypto"
	"github.com/sarices/multica-hub/backend/internal/database"
	"github.com/sarices/multica-hub/backend/internal/httpapi"
	"github.com/sarices/multica-hub/backend/internal/httpx"
	"github.com/sarices/multica-hub/backend/internal/hub"
	"github.com/sarices/multica-hub/backend/internal/id"
	"github.com/sarices/multica-hub/backend/internal/instance"
	"github.com/sarices/multica-hub/backend/internal/management"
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
	if cfg.DemoMode {
		logger.Warn(
			"DEMO MODE IS ENABLED: login is bypassed and the Hub must not be exposed publicly",
			"demo_mode", true,
		)
	} else if cfg.DemoModeRequested {
		logger.Warn(
			"HUB_DEMO_MODE ignored because HUB_ALLOW_DEMO_MODE is not true; running in login mode",
			"demo_mode", false,
		)
	}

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

	authToken, tokenGenerated, err := auth.LoadOrCreateToken(cfg.AuthToken, cfg.DataDir)
	if err != nil {
		logger.Error("failed to initialize auth token", "error", err)
		return 1
	}
	if tokenGenerated {
		logger.Info("generated auth token", "token", authToken, "path", auth.TokenFilePath(cfg.DataDir))
	}
	authHandler := auth.NewHandler(authToken, auth.NewSessionStore(auth.SessionTTL), cfg.DemoMode)
	authHandler.SetLogger(stdLogger)
	lockoutStore, err := auth.NewSQLiteLockoutStore(db)
	if err != nil {
		logger.Error("failed to initialize login lockout store", "error", err)
		return 1
	}
	authHandler.ConfigureLockout(auth.LockoutOptions{
		Store:          lockoutStore,
		MaxFailures:    cfg.AuthLockout.MaxFailures,
		LockDuration:   cfg.AuthLockout.Duration,
		FailureWindow:  cfg.AuthLockout.FailureWindow,
		TrustedProxies: cfg.AuthLockout.TrustedProxies,
		Allowlist:      cfg.AuthLockout.Allowlist,
	})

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
	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	preflightRecords := fetcher.Preflight(signalCtx)
	accepted, rejected := 0, 0
	for _, record := range preflightRecords {
		if record.Err == "" {
			accepted++
		} else {
			rejected++
		}
	}
	logger.Info(
		"version preflight completed",
		"checked", len(preflightRecords),
		"accepted", accepted,
		"rejected", rejected,
	)
	anomalyStore, err := poller.NewSQLiteStore(db)
	if err != nil {
		logger.Error("failed to initialize anomaly store", "error", err)
		return 1
	}
	alertStore, err := alert.NewSQLiteStore(db)
	if err != nil {
		logger.Error("failed to initialize alert store", "error", err)
		return 1
	}
	sideChatNotifier := alert.NewSideChatNotifier(cfg.Alerts.SideChat, service, alertStore, cfg.RequestTimeout, cfg.Alerts.PublicURL)
	emailNotifier := alert.NewEmailNotifier(cfg.Alerts.Email, cfg.RequestTimeout, cfg.Alerts.PublicURL)
	alertService := alert.NewService(alertStore, alert.Options{
		Logger:            stdLogger,
		MaxAttempts:       cfg.Alerts.MaxAttempts,
		Channels:          []alert.Channel{sideChatNotifier, emailNotifier},
		DisabledInstances: cfg.Alerts.DisabledInstances,
	})
	alertChannels := alertService.ChannelsStatus()
	pollService := poller.NewService(poller.Config{
		Interval:           cfg.PollInterval,
		FetchTimeout:       cfg.RequestTimeout,
		StaleTaskThreshold: cfg.StaleTaskThreshold,
		Logger:             stdLogger,
		OnCycle:            alertService.Evaluate,
	}, targets, fetcher, anomalyStore)
	logger.Info(
		"alert channels configured",
		"side_chat", alertChannels.SideChat.Configured,
		"email", alertChannels.Email.Configured,
		"email_provider", alertChannels.Email.Provider,
		"email_recipients", alertChannels.Email.RecipientCount,
		"stale_task_threshold", cfg.StaleTaskThreshold.String(),
		"disabled_alert_instances", alertService.EnvDisabledInstances(),
	)

	auditStore, err := management.NewSQLiteStore(db)
	if err != nil {
		logger.Error("failed to initialize audit store", "error", err)
		return 1
	}
	recoverCtx, cancelRecover := context.WithTimeout(context.Background(), 5*time.Second)
	recovered, err := auditStore.MarkPendingUnknown(recoverCtx, time.Now().UTC())
	cancelRecover()
	if err != nil {
		logger.Error("failed to recover pending audit entries", "error", err)
		return 1
	}
	if recovered > 0 {
		logger.Warn("marked stale pending audit entries as unknown", "count", recovered)
	}
	authHandler.SetLoginAudit(auth.LoginAuditFunc(func(ctx context.Context, event auth.LoginAuditEvent) error {
		requestID, err := id.NewUUID()
		if err != nil {
			return err
		}
		return auditStore.Insert(ctx, management.AuditEntry{
			RequestID:     requestID,
			Action:        event.Action,
			Outcome:       management.OutcomeFailed,
			Operator:      management.OperatorAnonymous,
			ClientIP:      event.ClientIP,
			UserAgent:     event.UserAgent,
			HubStatusCode: event.HubStatus,
			ErrorCode:     event.ErrorCode,
			ErrorSummary:  event.ErrorSummary,
			StartedAt:     event.At,
			FinishedAt:    event.At,
		})
	}))
	retentionService, err := management.NewRetentionService(auditStore, management.RetentionOptions{
		Retention: cfg.AuditRetention,
		Interval:  cfg.AuditCleanupInterval,
		Logger:    stdLogger,
	})
	if err != nil {
		logger.Error("failed to initialize audit retention service", "error", err)
		return 1
	}
	cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), 30*time.Second)
	cleanupResult, cleanupErr := retentionService.Cleanup(cleanupCtx, time.Now().UTC())
	cancelCleanup()
	if cleanupErr != nil {
		logger.Warn(
			"audit retention cleanup failed at startup",
			"error", cleanupErr,
			"retention", cfg.AuditRetention.String(),
		)
	} else {
		logger.Info(
			"audit retention cleanup completed",
			"deleted", cleanupResult.Deleted,
			"cutoff", cleanupResult.Cutoff.UTC().Format(time.RFC3339),
			"retention", cfg.AuditRetention.String(),
			"duration_ms", cleanupResult.DurationMs,
		)
	}

	instanceHandler := instance.NewHandler(service, stdLogger)
	queryHandler := api.NewHandler(service, pollService, fetcher, api.Options{
		Logger:          stdLogger,
		RefreshInterval: cfg.PollInterval,
	})
	managementHandler := management.NewHandler(service, auditStore, management.Options{
		Logger:         stdLogger,
		RequestTimeout: cfg.RequestTimeout,
		DemoMode:       cfg.DemoMode,
		Refresh:        pollService.TriggerRefresh,
		Retention:      retentionService,
	})
	accountsHandler := accounts.NewHandler(service, accounts.Options{
		Logger:         stdLogger,
		RequestTimeout: cfg.RequestTimeout,
		DemoMode:       cfg.DemoMode,
		Audit:          auditStore,
		Refresh:        pollService.TriggerRefresh,
		Gate: func(instanceID string) accounts.GateInfo {
			record, ok := fetcher.Gate(instanceID)
			if !ok {
				return accounts.GateInfo{}
			}
			return accounts.GateInfo{
				Known:       true,
				Supported:   record.Supported,
				Unsupported: record.Unsupported,
				Err:         record.Err,
			}
		},
	})
	alertHandler := alert.NewHandler(alertService, alert.HandlerOptions{
		Logger:    stdLogger,
		DemoMode:  cfg.DemoMode,
		Instances: service,
		Refresh:   pollService.TriggerRefresh,
	})
	serverAPI, err := httpapi.New(httpapi.Options{
		Version:   version,
		StaticDir: cfg.StaticDir,
		Register: func(mux *http.ServeMux) {
			authHandler.Register(mux)
			instanceHandler.RegisterMutations(mux)
			queryHandler.Register(mux)
			managementHandler.Register(mux)
			accountsHandler.Register(mux)
			alertHandler.Register(mux)
		},
	})
	if err != nil {
		logger.Error("failed to initialize server", "error", err)
		return 1
	}

	handler := httpx.Chain(
		serverAPI.Handler(),
		httpx.SecurityHeaders(),
		httpx.Recover(stdLogger),
		httpx.CORS(cfg.CORSOrigins),
		httpx.Logging(stdLogger),
		authHandler.Middleware,
	)
	// A management write may run until its upstream request timeout expires;
	// keep WriteTimeout above it so a timed-out operation can still return a
	// 504 response after its audit row is finalized.
	writeTimeout := 30 * time.Second
	if candidate := cfg.RequestTimeout + 10*time.Second; candidate > writeTimeout {
		writeTimeout = candidate
	}
	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       60 * time.Second,
	}

	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		pollService.Run(signalCtx)
	}()
	alertDone := make(chan struct{})
	go func() {
		defer close(alertDone)
		alertService.Run(signalCtx)
	}()
	retentionDone := make(chan struct{})
	go func() {
		defer close(retentionDone)
		retentionService.Run(signalCtx)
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
			"demo_mode", cfg.DemoMode,
			"auth_lockout_max_failures", cfg.AuthLockout.MaxFailures,
			"auth_lockout_duration", cfg.AuthLockout.Duration.String(),
			"audit_retention", cfg.AuditRetention.String(),
			"audit_cleanup_interval", cfg.AuditCleanupInterval.String(),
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
	select {
	case <-alertDone:
	case <-time.After(2 * time.Second):
	}
	select {
	case <-retentionDone:
	case <-time.After(2 * time.Second):
	}
	if exitCode == 0 {
		logger.Info("server stopped")
	}
	return exitCode
}
