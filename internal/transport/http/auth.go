package httptransport

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/alexedwards/scs/v2"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/session"
	"github.com/go-chi/chi/v5"
	"golang.org/x/time/rate"
)

type AuthHandler struct {
	service  *auth.Service
	sessions *scs.SessionManager
	limiter  *rate.Limiter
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
) http.Handler {
	handler := &AuthHandler{
		service:  service,
		sessions: sessions,
		limiter:  rate.NewLimiter(2, 4),
	}

	router := chi.NewRouter()

	csrf := http.NewCrossOriginProtection()

	router.Use(csrf.Handler)
	router.Use(sessions.LoadAndSave)

	router.Post("/login", handler.login)
	router.Post("/logout", handler.logout)
	router.Get("/me", handler.me)

	return router
}

func (h *AuthHandler) login(
	w http.ResponseWriter,
	r *http.Request,
) {
	if !h.limiter.Allow() {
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

	r.Body = http.MaxBytesReader(w, r.Body, 8*1024)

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
		r.Context(),
		input.Email,
		input.Password,
	)

	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeStatus(
			w,
			http.StatusUnauthorized,
			"invalid-credentials",
		)
		return
	}

	if err != nil {
		slog.Error("authentication failed", "error", err)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	if err := h.sessions.RenewToken(r.Context()); err != nil {
		slog.Error("session renewal failed", "error", err)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	h.sessions.Put(
		r.Context(),
		session.UserIDKey,
		account.ID.String(),
	)

	writeUser(w, account)
}

func (h *AuthHandler) logout(
	w http.ResponseWriter,
	r *http.Request,
) {
	if err := h.sessions.Destroy(r.Context()); err != nil {
		slog.Error("session destruction failed", "error", err)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) me(
	w http.ResponseWriter,
	r *http.Request,
) {
	userID := h.sessions.GetString(
		r.Context(),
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
		r.Context(),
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
		slog.Error("user lookup failed", "error", err)

		writeStatus(
			w,
			http.StatusInternalServerError,
			"internal-error",
		)
		return
	}

	writeUser(w, account)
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
