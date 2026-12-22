package rpc

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/platform/session"
)

type sessionTokenKey struct{}

func (r *Router) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(
		w http.ResponseWriter,
		req *http.Request,
	) {
		cookie, err := req.Cookie(r.sessions.Cookie.Name)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		_, err = r.validateSession(req.Context(), cookie.Value)

		if errors.Is(err, auth.ErrInvalidCredentials) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		if err != nil {
			slog.Error(
				"websocket authentication failed",
				"error",
				err,
			)

			http.Error(
				w,
				"internal server error",
				http.StatusInternalServerError,
			)

			return
		}

		ctx := context.WithValue(
			req.Context(),
			sessionTokenKey{},
			cookie.Value,
		)

		next.ServeHTTP(w, req.WithContext(ctx))
	})
}

func (r *Router) validateSession(
	ctx context.Context,
	token string,
) (string, error) {
	if token == "" || len(token) > 128 {
		return "", auth.ErrInvalidCredentials
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	sessionCtx, err := r.sessions.Load(ctx, token)
	if err != nil {
		return "", err
	}

	userID := r.sessions.GetString(
		sessionCtx,
		session.UserIDKey,
	)

	if userID == "" {
		return "", auth.ErrInvalidCredentials
	}

	account, err := r.authService.CurrentUser(ctx, userID)
	if err != nil {
		return "", err
	}

	return account.ID.String(), nil
}

func sessionToken(ctx context.Context) string {
	token, _ := ctx.Value(sessionTokenKey{}).(string)

	return token
}
