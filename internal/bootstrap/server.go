package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/modules/environments"
	"github.com/codify-studios/swellfin/internal/modules/projects"
	"github.com/codify-studios/swellfin/internal/modules/secrets"
	"github.com/codify-studios/swellfin/internal/modules/targets"
	"github.com/codify-studios/swellfin/internal/modules/workspaces"
	"github.com/codify-studios/swellfin/internal/platform/cache"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/realtime"
	"github.com/codify-studios/swellfin/internal/platform/session"
	httptransport "github.com/codify-studios/swellfin/internal/transport/http"
	"github.com/codify-studios/swellfin/internal/transport/rpc"
)

func RunServer(ctx context.Context, cfg config.Config) error {
	// PostgreSQL
	dbCtx, dbCancel := context.WithTimeout(ctx, 10*time.Second)
	store, err := database.Open(dbCtx, cfg.DatabaseURL)
	dbCancel()

	if err != nil {
		return fmt.Errorf("postgres connection failed: %w", err)
	}
	defer store.Close()

	slog.Info("postgres connected")

	// Valkey
	cacheCtx, cacheCancel := context.WithTimeout(ctx, 10*time.Second)
	cacheStore, err := cache.Open(cacheCtx, cfg.ValkeyURL)
	cacheCancel()

	if err != nil {
		return fmt.Errorf("valkey connection failed: %w", err)
	}
	defer cacheStore.Close()

	slog.Info("valkey connected")

	// Session Manager
	sessionManager := session.New(
		cacheStore.Client,
		cfg.SessionCookieSecure,
	)

	slog.Info(
		"session manager initialized",
		"secure_cookie",
		cfg.SessionCookieSecure,
	)

	// Audit
	auditService := audit.NewService(store.Client)

	slog.Info("audit service initialized")

	// Authentication
	authService, err := auth.NewService(store.Client)
	if err != nil {
		return fmt.Errorf("auth initialization failed: %w", err)
	}

	authHandler := httptransport.NewAuthHandler(
		authService,
		sessionManager,
		auditService,
	)

	slog.Info("authentication initialized")

	// Workspaces
	workspaceService := workspaces.NewService(store.Client)

	slog.Info("workspace service initialized")

	// Projects
	projectService := projects.NewService(
		store.Client,
		workspaceService,
	)

	slog.Info("project service initialized")

	// Environments
	environmentService := environments.NewService(
		store.Client,
		workspaceService,
	)

	slog.Info("environment service initialized")

	// Deployment targets
	targetService := targets.NewService(
		store.Client,
		workspaceService,
	)

	slog.Info("deployment target service initialized")

	// Secret encryption infrastructure
	encryptionCtx, encryptionCancel := context.WithTimeout(
		ctx,
		20*time.Second,
	)

	secretEncryption, closeEncryption, err := newSecretEncryption(
		encryptionCtx,
		cfg.Secrets,
	)

	encryptionCancel()

	if err != nil {
		return fmt.Errorf(
			"secret encryption initialization failed: %w",
			err,
		)
	}

	defer closeEncryption()

	secretService := secrets.NewService(
		store.Client,
		secretEncryption,
	)

	slog.Info("secret service initialized")

	// RPC Router
	rpcRouter := rpc.NewRouter(
		authService,
		sessionManager,
		workspaceService,
		projectService,
		environmentService,
		targetService,
		rpc.WithSecretService(secretService),
	)

	// Centrifuge
	realtimeService, err := realtime.Start(
		cfg.ValkeyURL,
		rpcRouter.Register,
	)
	if err != nil {
		return fmt.Errorf("centrifuge startup failed: %w", err)
	}

	defer func() {
		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if err := realtimeService.Close(shutdownCtx); err != nil {
			slog.Error(
				"centrifuge shutdown failed",
				"error", err,
			)
		}
	}()

	slog.Info("centrifuge started")

	// Authenticated WebSocket Handler
	websocketHandler := rpcRouter.Authenticate(
		realtimeService.Handler(),
	)

	slog.Info("websocket authentication initialized")

	// Readiness
	ready := func(ctx context.Context) error {
		if err := store.Ping(ctx); err != nil {
			return err
		}

		return cacheStore.Ping(ctx)
	}

	// HTTP Server
	server := &http.Server{
		Addr: cfg.HTTPAddress,
		Handler: httptransport.NewRouter(
			ready,
			websocketHandler,
			authHandler,
		),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)

	go func() {
		slog.Info(
			"starting swellfin server",
			"address", server.Addr,
		)

		errCh <- server.ListenAndServe()
	}()

	// Graceful Shutdown
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}

	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
	}

	slog.Info("swellfin server stopped")

	return nil
}
