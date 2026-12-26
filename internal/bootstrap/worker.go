package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/codify-studios/swellfin/internal/config"
	"github.com/codify-studios/swellfin/internal/modules/operations"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/jobs"
)

const (
	workerStartupTimeout        = 15 * time.Second
	workerSoftStopTimeout       = 20 * time.Second
	workerHardStopTimeout       = 10 * time.Second
	workerHealthShutdownTimeout = 5 * time.Second
	workerReconciliationTimeout = 10 * time.Second
)

func RunWorker(
	ctx context.Context,
	cfg config.WorkerConfig,
) (runErr error) {
	startupCtx, cancelStartup := context.WithTimeout(
		ctx,
		workerStartupTimeout,
	)
	defer cancelStartup()

	store, err := database.Open(
		startupCtx,
		cfg.DatabaseURL,
	)
	if err != nil {
		return fmt.Errorf(
			"worker database initialization: %w",
			err,
		)
	}

	closeStore := true

	defer func() {
		if closeStore {
			runErr = errors.Join(
				runErr,
				store.Close(),
			)
		}
	}()

	producer, err := jobs.NewProducer(
		startupCtx,
		store.SQLDB(),
	)
	if err != nil {
		return err
	}

	service, err := operations.NewService(
		store,
		producer,
	)
	if err != nil {
		return err
	}

	worker, err := operations.NewWorker(service)
	if err != nil {
		return err
	}

	client, err := jobs.NewWorkerClient(
		startupCtx,
		store.SQLDB(),
		worker,
		cfg.Concurrency,
	)
	if err != nil {
		return err
	}

	var listenerConfig net.ListenConfig

	listener, err := listenerConfig.Listen(
		startupCtx,
		"tcp",
		cfg.HealthAddress,
	)
	if err != nil {
		return fmt.Errorf(
			"worker health listener: %w",
			err,
		)
	}
	defer listener.Close()

	// Keep running jobs independent from the shutdown signal
	// until the graceful shutdown period has elapsed.
	runtimeCtx, cancelRuntime := context.WithCancel(
		context.WithoutCancel(ctx),
	)
	defer cancelRuntime()

	stopStartupWatch := context.AfterFunc(
		startupCtx,
		cancelRuntime,
	)

	err = client.Start(runtimeCtx)

	stopStartupWatch()

	if err != nil {
		return fmt.Errorf(
			"start River worker: %w",
			err,
		)
	}

	var ready atomic.Bool

	healthServer := &http.Server{
		Handler: workerHealthHandler(
			&ready,
			store.Ping,
		),

		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}

	reconciliationCtx, stopReconciliation := context.WithCancel(
		runtimeCtx,
	)

	reconciliationDone := make(chan struct{})

	go func() {
		defer close(reconciliationDone)

		runWorkerReconciliation(
			reconciliationCtx,
			service,
		)
	}()

	defer func() {
		ready.Store(false)
		stopReconciliation()

		slog.Info("stopping worker")

		if err := stopWorkerClient(
			client,
			cancelRuntime,
		); err != nil {
			// Do not close the database while a worker may
			// still be executing. The process will exit.
			closeStore = false

			runErr = errors.Join(runErr, err)
		}

		<-reconciliationDone

		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			workerHealthShutdownTimeout,
		)
		defer cancel()

		if err := healthServer.Shutdown(
			shutdownCtx,
		); err != nil {
			runErr = errors.Join(
				runErr,
				err,
				healthServer.Close(),
			)
		}

		slog.Info("worker shutdown completed")
	}()

	if err := startupCtx.Err(); err != nil {
		return err
	}

	cancelStartup()

	healthErrors := make(chan error, 1)

	go func() {
		healthErrors <- healthServer.Serve(listener)
	}()

	ready.Store(true)

	slog.Info(
		"worker started",
		"concurrency", cfg.Concurrency,
		"health_address", listener.Addr().String(),
	)

	select {
	case <-ctx.Done():
		return nil

	case <-client.Stopped():
		return errors.New("river worker stopped unexpectedly")

	case err := <-healthErrors:
		return fmt.Errorf(
			"worker health server stopped: %w",
			err,
		)
	}
}

func stopWorkerClient(
	client *river.Client[*sql.Tx],
	cancelRuntime context.CancelFunc,
) error {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		workerSoftStopTimeout,
	)

	err := client.Stop(ctx)

	cancel()

	if err == nil {
		return nil
	}

	slog.Warn(
		"worker graceful shutdown timed out",
	)

	cancelRuntime()

	hardCtx, cancelHard := context.WithTimeout(
		context.Background(),
		workerHardStopTimeout,
	)
	defer cancelHard()

	select {
	case <-client.Stopped():
		return nil

	case <-hardCtx.Done():
		return errors.New("worker hard shutdown timed out")
	}
}

func workerHealthHandler(
	ready *atomic.Bool,
	ping func(context.Context) error,
) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc(
		"GET /healthz",
		func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)

			_, _ = fmt.Fprintln(w, "ok")
		},
	)

	mux.HandleFunc(
		"GET /readyz",
		func(w http.ResponseWriter, r *http.Request) {
			if !ready.Load() {
				http.Error(
					w,
					"not ready",
					http.StatusServiceUnavailable,
				)
				return
			}

			ctx, cancel := context.WithTimeout(
				r.Context(),
				time.Second,
			)
			defer cancel()

			if ping(ctx) != nil || !ready.Load() {
				http.Error(
					w,
					"not ready",
					http.StatusServiceUnavailable,
				)
				return
			}

			w.WriteHeader(http.StatusOK)

			_, _ = fmt.Fprintln(w, "ready")
		},
	)

	return mux
}

func runWorkerReconciliation(
	ctx context.Context,
	service *operations.Service,
) {
	ticker := time.NewTicker(
		operations.DefaultReconciliationInterval,
	)
	defer ticker.Stop()

	cursor := uuid.Nil

	for {
		if ctx.Err() != nil {
			return
		}

		batchCtx, cancel := context.WithTimeout(
			ctx,
			workerReconciliationTimeout,
		)

		result, err := service.ReconcileBatch(
			batchCtx,
			cursor,
			time.Now().UTC().Add(
				-operations.DefaultReconciliationGrace,
			),
			operations.DefaultReconciliationBatch,
		)

		cancel()

		if err != nil {
			if ctx.Err() != nil {
				return
			}

			slog.Warn(
				"operation reconciliation failed",
				"error", err,
			)

			if result.Scanned > 0 {
				cursor = result.NextCursor
			}
		} else {
			if result.HasMore {
				cursor = result.NextCursor
			} else {
				cursor = uuid.Nil
			}

			if result.Changed > 0 {
				slog.Info(
					"operation reconciliation completed",
					"scanned", result.Scanned,
					"changed", result.Changed,
				)
			}
		}

		select {
		case <-ctx.Done():
			return

		case <-ticker.C:
		}
	}
}
