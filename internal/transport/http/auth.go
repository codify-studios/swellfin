package httptransport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/session"
)

type auditRecorder interface {
	Record(context.Context, audit.Event) error
}

type AuthHandler struct {
	service    *auth.Service
	sessions   *scs.SessionManager
	audit      auditRecorder
	limiter    *rate.Limiter
	logLimiter *rate.Limiter
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

func NewAuthHandler(
	service *auth.Service,
	sessions *scs.SessionManager,
	auditService auditRecorder,
) http.Handler {
	handler := &AuthHandler{
		service:  service,
		sessions: sessions,
		audit:    auditService,
		limiter:  rate.NewLimiter(2, 4),
		logLimiter: rate.NewLimiter(
			rate.Every(time.Minute),
			1,
		),
	}

	sessions.ErrorFunc = func(
		w http.ResponseWriter,
		r *http.Request,
		_ error,
	) {
		slog.ErrorContext(
			r.Context(),
			"session middleware failed",
		)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
	}

	router := chi.NewRouter()

	csrf := http.NewCrossOriginProtection()

	router.Use(csrf.Handler)

	// Login explicitly commits the session before auditing
	// and returning the session cookie.
	router.Post("/login", handler.login)

	router.With(sessions.LoadAndSave).
		Post("/logout", handler.logout)

	router.With(sessions.LoadAndSave).
		Get("/me", handler.me)

	return router
}

func (h *AuthHandler) login(
	w http.ResponseWriter,
	r *http.Request,
) {
	ctx := r.Context()

	w.Header().Add("Vary", "Cookie")

	if !h.limiter.Allow() {
		if h.logLimiter.Allow() {
			slog.WarnContext(
				ctx,
				"login rate limit exceeded",
			)
		}

		w.Header().Set("Retry-After", "1")

		writeStatus(
			w,
			http.StatusTooManyRequests,
			"rate-limited",
		)
		return
	}

	contentType, _, err := mime.ParseMediaType(
		r.Header.Get("Content-Type"),
	)
	if err != nil || contentType != "application/json" {
		writeStatus(
			w,
			http.StatusUnsupportedMediaType,
			"unsupported-media-type",
		)
		return
	}

	r.Body = http.MaxBytesReader(
		w,
		r.Body,
		8*1024,
	)

	var input loginRequest

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&input); err != nil {
		writeStatus(
			w,
			http.StatusBadRequest,
			"invalid-request",
		)
		return
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeStatus(
			w,
			http.StatusBadRequest,
			"invalid-request",
		)
		return
	}

	account, err := h.service.Authenticate(
		ctx,
		input.Email,
		input.Password,
	)

	if errors.Is(err, auth.ErrInvalidCredentials) {
		slog.WarnContext(
			ctx,
			"login denied",
			"reason", "invalid_credentials",
		)

		writeStatus(
			w,
			http.StatusUnauthorized,
			"invalid-credentials",
		)
		return
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"authentication failed",
		)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	var existingToken string

	if cookie, err := r.Cookie(h.sessions.Cookie.Name); err == nil {
		existingToken = cookie.Value
	}

	sessionCtx, err := h.sessions.Load(
		ctx,
		existingToken,
	)
	if err != nil {
		slog.ErrorContext(
			ctx,
			"session loading failed",
		)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	if err := h.sessions.RenewToken(sessionCtx); err != nil {
		slog.ErrorContext(
			ctx,
			"session renewal failed",
		)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	h.sessions.Put(
		sessionCtx,
		session.UserIDKey,
		account.ID.String(),
	)

	token, expiry, err := h.sessions.Commit(sessionCtx)
	if err != nil {
		h.discardSession(sessionCtx)

		slog.ErrorContext(
			ctx,
			"session commit failed",
			"user_id", account.ID.String(),
		)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	if err := h.recordAuthEvent(
		ctx,
		account.ID,
		audit.ActionAuthLogin,
	); err != nil {
		h.discardSession(sessionCtx)

		slog.ErrorContext(
			ctx,
			"login audit failed",
			"user_id", account.ID.String(),
		)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	h.sessions.WriteSessionCookie(
		sessionCtx,
		w,
		token,
		expiry,
	)

	slog.InfoContext(
		ctx,
		"user logged in",
		"user_id", account.ID.String(),
	)

	writeUser(w, account)
}

func (h *AuthHandler) logout(
	w http.ResponseWriter,
	r *http.Request,
) {
	ctx := r.Context()

	userID, _ := uuid.Parse(
		h.sessions.GetString(
			ctx,
			session.UserIDKey,
		),
	)

	if err := h.sessions.Destroy(ctx); err != nil {
		slog.ErrorContext(
			ctx,
			"session destruction failed",
		)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	if userID != uuid.Nil {
		if err := h.recordAuthEvent(
			ctx,
			userID,
			audit.ActionAuthLogout,
		); err != nil {
			slog.ErrorContext(
				ctx,
				"logout audit failed",
				"user_id", userID.String(),
			)
		}

		slog.InfoContext(
			ctx,
			"user logged out",
			"user_id", userID.String(),
		)
	}

	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) me(
	w http.ResponseWriter,
	r *http.Request,
) {
	ctx := r.Context()

	userID := h.sessions.GetString(
		ctx,
		session.UserIDKey,
	)

	if userID == "" {
		writeStatus(
			w,
			http.StatusUnauthorized,
			"unauthenticated",
		)
		return
	}

	account, err := h.service.CurrentUser(
		ctx,
		userID,
	)

	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeStatus(
			w,
			http.StatusUnauthorized,
			"unauthenticated",
		)
		return
	}

	if err != nil {
		slog.ErrorContext(
			ctx,
			"user lookup failed",
		)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	writeUser(w, account)
}

func (h *AuthHandler) recordAuthEvent(
	ctx context.Context,
	userID uuid.UUID,
	action audit.Action,
) error {
	auditCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		3*time.Second,
	)
	defer cancel()

	return h.audit.Record(
		auditCtx,
		audit.Event{
			ActorType:    auditevent.ActorTypeUser,
			ActorID:      userID,
			Action:       action,
			ResourceType: audit.ResourceUser,
			ResourceID:   userID,
			Outcome:      auditevent.OutcomeSuccess,
		},
	)
}

func (h *AuthHandler) discardSession(ctx context.Context) {
	cleanupCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		3*time.Second,
	)
	defer cancel()

	if err := h.sessions.Destroy(cleanupCtx); err != nil {
		slog.ErrorContext(
			cleanupCtx,
			"session cleanup failed",
		)
	}
}

func writeUser(w http.ResponseWriter, account *ent.User) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	_ = json.NewEncoder(w).Encode(userResponse{
		ID:          account.ID.String(),
		Email:       account.Email,
		DisplayName: account.DisplayName,
	})
}
