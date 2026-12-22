package httptransport

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func TestRequestIDMiddleware(t *testing.T) {
	var contextID uuid.UUID

	handler := requestIDMiddleware(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			contextID = logging.RequestID(r.Context())

			w.WriteHeader(http.StatusNoContent)
		}),
	)

	t.Run("generates request ID", func(t *testing.T) {
		request := httptest.NewRequest(
			http.MethodGet,
			"/healthz",
			nil,
		)

		response := httptest.NewRecorder()

		handler.ServeHTTP(response, request)

		requestID, err := uuid.Parse(
			response.Header().Get("X-Request-ID"),
		)
		if err != nil {
			t.Fatal(err)
		}

		if requestID == uuid.Nil {
			t.Fatal("request ID is empty")
		}

		if requestID != contextID {
			t.Fatal("response and context request IDs differ")
		}
	})

	t.Run("ignores client supplied request ID", func(t *testing.T) {
		spoofedID := uuid.New()

		request := httptest.NewRequest(
			http.MethodGet,
			"/healthz",
			nil,
		)

		request.Header.Set(
			"X-Request-ID",
			spoofedID.String(),
		)

		response := httptest.NewRecorder()

		handler.ServeHTTP(response, request)

		requestID, err := uuid.Parse(
			response.Header().Get("X-Request-ID"),
		)
		if err != nil {
			t.Fatal(err)
		}

		if requestID == uuid.Nil {
			t.Fatal("request ID is empty")
		}

		if requestID == spoofedID {
			t.Fatal("client supplied request ID was accepted")
		}

		if requestID != contextID {
			t.Fatal("response and context request IDs differ")
		}
	})

	t.Run("generates unique request IDs", func(t *testing.T) {
		seen := make(map[uuid.UUID]struct{})

		for range 10 {
			request := httptest.NewRequest(
				http.MethodGet,
				"/healthz",
				nil,
			)

			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			requestID, err := uuid.Parse(
				response.Header().Get("X-Request-ID"),
			)
			if err != nil {
				t.Fatal(err)
			}

			if _, exists := seen[requestID]; exists {
				t.Fatal("duplicate request ID")
			}

			seen[requestID] = struct{}{}
		}
	})
}
