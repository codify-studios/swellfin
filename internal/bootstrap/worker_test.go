package bootstrap

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWorkerHealthHandler(t *testing.T) {
	tests := []struct {
		name      string
		method    string
		path      string
		ready     bool
		pingError error
		wantCode  int
		wantBody  string
		wantPings int
	}{
		{
			name:     "liveness during startup",
			method:   http.MethodGet,
			path:     "/healthz",
			wantCode: http.StatusOK,
			wantBody: "ok\n",
		},
		{
			name:     "readiness during startup",
			method:   http.MethodGet,
			path:     "/readyz",
			wantCode: http.StatusServiceUnavailable,
			wantBody: "not ready\n",
		},
		{
			name:      "healthy worker",
			method:    http.MethodGet,
			path:      "/readyz",
			ready:     true,
			wantCode:  http.StatusOK,
			wantBody:  "ready\n",
			wantPings: 1,
		},
		{
			name:      "database unavailable",
			method:    http.MethodGet,
			path:      "/readyz",
			ready:     true,
			pingError: errors.New("internal database error"),
			wantCode:  http.StatusServiceUnavailable,
			wantBody:  "not ready\n",
			wantPings: 1,
		},
		{
			name:      "liveness independent of database",
			method:    http.MethodGet,
			path:      "/healthz",
			ready:     true,
			pingError: errors.New("database unavailable"),
			wantCode:  http.StatusOK,
			wantBody:  "ok\n",
		},
		{
			name:     "unsupported method",
			method:   http.MethodPost,
			path:     "/readyz",
			wantCode: http.StatusMethodNotAllowed,
		},
		{
			name:     "unknown endpoint",
			method:   http.MethodGet,
			path:     "/internal",
			wantCode: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ready atomic.Bool

			ready.Store(tt.ready)

			pings := 0

			handler := workerHealthHandler(
				&ready,
				func(ctx context.Context) error {
					pings++

					if _, ok := ctx.Deadline(); !ok {
						t.Error("database ping has no deadline")
					}

					return tt.pingError
				},
			)

			request := httptest.NewRequest(
				tt.method,
				tt.path,
				nil,
			)

			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != tt.wantCode {
				t.Fatalf(
					"expected HTTP %d, got %d",
					tt.wantCode,
					response.Code,
				)
			}

			if tt.wantBody != "" &&
				response.Body.String() != tt.wantBody {
				t.Fatalf(
					"unexpected response body: %q",
					response.Body.String(),
				)
			}

			if pings != tt.wantPings {
				t.Fatalf(
					"expected %d database pings, got %d",
					tt.wantPings,
					pings,
				)
			}

			if strings.Contains(
				response.Body.String(),
				"internal database error",
			) {
				t.Fatal("internal error leaked through health endpoint")
			}
		})
	}
}

func TestWorkerReadinessDuringShutdown(t *testing.T) {
	var ready atomic.Bool

	ready.Store(true)

	handler := workerHealthHandler(
		&ready,
		func(_ context.Context) error {
			// Shutdown starts while the database ping is running.
			ready.Store(false)

			return nil
		},
	)

	response := httptest.NewRecorder()

	handler.ServeHTTP(
		response,
		httptest.NewRequest(
			http.MethodGet,
			"/readyz",
			nil,
		),
	)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf(
			"expected HTTP 503, got %d",
			response.Code,
		)
	}
}
