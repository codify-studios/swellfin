package httptransport

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/platform/logging"
)

func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		requestID := uuid.New()

		ctx := logging.WithRequestID(
			r.Context(),
			requestID,
		)

		w.Header().Set(
			"X-Request-ID",
			requestID.String(),
		)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
