package httptransport

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func NewRouter(
	ready func(context.Context) error,
	websocket http.Handler,
	authHandler http.Handler,
) http.Handler {
	router := chi.NewRouter()

	// Global middleware
	router.Use(middleware.RequestID)
	router.Use(middleware.Recoverer)

	// Health
	router.Get("/healthz", func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		writeStatus(w, http.StatusOK, "ok")
	})

	// Readiness
	router.Get("/readyz", func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		ctx, cancel := context.WithTimeout(
			r.Context(),
			2*time.Second,
		)
		defer cancel()

		if err := ready(ctx); err != nil {
			writeStatus(
				w,
				http.StatusServiceUnavailable,
				"not-ready",
			)
			return
		}

		writeStatus(w, http.StatusOK, "ready")
	})

	// Authentication
	router.Mount("/api/auth", authHandler)

	// Centrifuge
	router.Method(http.MethodGet, "/ws", websocket)

	return router
}

func writeStatus(
	w http.ResponseWriter,
	code int,
	status string,
) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status": status,
	})
}
