package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"

	"github.com/codify-studios/swellfin/internal/modules/audit"
	"github.com/codify-studios/swellfin/internal/modules/auth"
	"github.com/codify-studios/swellfin/internal/platform/database"
	"github.com/codify-studios/swellfin/internal/platform/database/ent"
	"github.com/codify-studios/swellfin/internal/platform/database/ent/auditevent"
	"github.com/codify-studios/swellfin/internal/platform/security"
)

const authTestPassword = "integration-test-password"

type testSessionStore struct {
	sessions  map[string][]byte
	commitErr error
	deleteErr error
}

func (s *testSessionStore) Delete(token string) error {
	if s.deleteErr != nil {
		return s.deleteErr
	}

	delete(s.sessions, token)

	return nil
}

func (s *testSessionStore) Find(
	token string,
) ([]byte, bool, error) {
	data, found := s.sessions[token]

	return bytes.Clone(data), found, nil
}

func (s *testSessionStore) Commit(
	token string,
	data []byte,
	_ time.Time,
) error {
	// Persist before returning the error to simulate
	// an uncertain session commit result.
	s.sessions[token] = bytes.Clone(data)

	return s.commitErr
}

type auditRecorderFunc func(
	context.Context,
	audit.Event,
) error

func (f auditRecorderFunc) Record(
	ctx context.Context,
	event audit.Event,
) error {
	return f(ctx, event)
}

type authFixture struct {
	ctx          context.Context
	client       *ent.Client
	account      *ent.User
	service      *auth.Service
	auditService *audit.Service
	sessions     *scs.SessionManager
	sessionStore *testSessionStore
	handler      http.Handler
}

func newAuthFixture(
	t *testing.T,
	client *ent.Client,
) *authFixture {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	t.Cleanup(cancel)

	tx, err := client.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := tx.Rollback(); err != nil {
			t.Errorf("rollback failed: %v", err)
		}
	})

	txClient := tx.Client()

	hash, err := security.HashPassword(authTestPassword)
	if err != nil {
		t.Fatal(err)
	}

	account, err := txClient.User.Create().
		SetEmail(uuid.NewString() + "@example.test").
		SetDisplayName("Integration Test").
		SetPasswordHash(hash).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	service, err := auth.NewService(txClient)
	if err != nil {
		t.Fatal(err)
	}

	sessionStore := &testSessionStore{
		sessions: make(map[string][]byte),
	}

	sessions := scs.New()
	sessions.Store = sessionStore
	sessions.Cookie.Name = "swellfin_test_session"
	sessions.Cookie.Secure = false

	fixture := &authFixture{
		ctx:          ctx,
		client:       txClient,
		account:      account,
		service:      service,
		auditService: audit.NewService(txClient),
		sessions:     sessions,
		sessionStore: sessionStore,
	}

	fixture.setAuditRecorder(fixture.auditService)

	return fixture
}

func (f *authFixture) setAuditRecorder(
	recorder auditRecorder,
) {
	f.handler = NewRouter(
		func(context.Context) error {
			return nil
		},
		http.NotFoundHandler(),
		NewAuthHandler(
			f.service,
			f.sessions,
			recorder,
		),
	)
}

func (f *authFixture) request(
	method string,
	path string,
	body []byte,
	cookie *http.Cookie,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(
		method,
		"http://example.test/api/auth"+path,
		bytes.NewReader(body),
	).WithContext(f.ctx)

	if body != nil {
		request.Header.Set(
			"Content-Type",
			"application/json",
		)
	}

	if cookie != nil {
		request.AddCookie(cookie)
	}

	response := httptest.NewRecorder()

	f.handler.ServeHTTP(response, request)

	return response
}

func (f *authFixture) login(
	t *testing.T,
	email string,
	password string,
) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(loginRequest{
		Email:    email,
		Password: password,
	})
	if err != nil {
		t.Fatal(err)
	}

	return f.request(
		http.MethodPost,
		"/login",
		body,
		nil,
	)
}

func requireAuthStatus(
	t *testing.T,
	response *httptest.ResponseRecorder,
	expected int,
) {
	t.Helper()

	if response.Code != expected {
		t.Fatalf(
			"expected HTTP %d, got %d",
			expected,
			response.Code,
		)
	}
}

func requireSessionCookie(
	t *testing.T,
	response *httptest.ResponseRecorder,
	name string,
) *http.Cookie {
	t.Helper()

	result := response.Result()
	defer result.Body.Close()

	for _, cookie := range result.Cookies() {
		if cookie.Name == name && cookie.Value != "" {
			return cookie
		}
	}

	t.Fatal("session cookie is missing")

	return nil
}

func requireNoSessionCookie(
	t *testing.T,
	response *httptest.ResponseRecorder,
	name string,
) {
	t.Helper()

	result := response.Result()
	defer result.Body.Close()

	for _, cookie := range result.Cookies() {
		if cookie.Name == name && cookie.Value != "" {
			t.Fatal("unexpected session cookie")
		}
	}
}

func authRequestID(
	t *testing.T,
	response *httptest.ResponseRecorder,
) uuid.UUID {
	t.Helper()

	requestID, err := uuid.Parse(
		response.Header().Get("X-Request-ID"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if requestID == uuid.Nil {
		t.Fatal("request ID is empty")
	}

	return requestID
}

func (f *authFixture) requireAuditEvent(
	t *testing.T,
	action audit.Action,
	response *httptest.ResponseRecorder,
) {
	t.Helper()

	requestID := authRequestID(t, response)

	record, err := f.client.AuditEvent.Query().
		Where(
			auditevent.RequestIDEQ(requestID),
		).
		Only(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if record.ActorType != auditevent.ActorTypeUser ||
		record.ActorID == nil ||
		*record.ActorID != f.account.ID ||
		record.Action != string(action) ||
		record.ResourceType != string(audit.ResourceUser) ||
		record.ResourceID == nil ||
		*record.ResourceID != f.account.ID ||
		record.WorkspaceID != nil ||
		record.Outcome != auditevent.OutcomeSuccess ||
		record.RequestID == nil ||
		*record.RequestID != requestID ||
		record.CreatedAt.IsZero() {
		t.Fatal("unexpected authentication audit event")
	}
}

func (f *authFixture) requireNoAuditEvent(
	t *testing.T,
	response *httptest.ResponseRecorder,
) {
	t.Helper()

	requestID := authRequestID(t, response)

	exists, err := f.client.AuditEvent.Query().
		Where(
			auditevent.RequestIDEQ(requestID),
		).
		Exist(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if exists {
		t.Fatal("unexpected audit event")
	}
}

func (f *authFixture) requireAuditCount(
	t *testing.T,
	expected int,
) {
	t.Helper()

	count, err := f.client.AuditEvent.Query().
		Where(
			auditevent.ActorIDEQ(f.account.ID),
		).
		Count(f.ctx)
	if err != nil {
		t.Fatal(err)
	}

	if count != expected {
		t.Fatalf(
			"expected %d audit events, got %d",
			expected,
			count,
		)
	}
}

func TestAuthenticationAudit(t *testing.T) {
	databaseURL := os.Getenv("SWELLFIN_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SWELLFIN_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	t.Run("audits login and logout", func(t *testing.T) {
		f := newAuthFixture(t, store.Client)

		f.setAuditRecorder(
			auditRecorderFunc(func(
				ctx context.Context,
				event audit.Event,
			) error {
				switch event.Action {
				case audit.ActionAuthLogin:
					if len(f.sessionStore.sessions) != 1 {
						t.Error("session was not committed before audit")
					}

				case audit.ActionAuthLogout:
					if len(f.sessionStore.sessions) != 0 {
						t.Error("session was not destroyed before audit")
					}
				}

				return f.auditService.Record(ctx, event)
			}),
		)

		login := f.login(
			t,
			f.account.Email,
			authTestPassword,
		)

		requireAuthStatus(t, login, http.StatusOK)

		cookie := requireSessionCookie(
			t,
			login,
			f.sessions.Cookie.Name,
		)

		f.requireAuditEvent(
			t,
			audit.ActionAuthLogin,
			login,
		)

		f.requireAuditCount(t, 1)

		me := f.request(
			http.MethodGet,
			"/me",
			nil,
			cookie,
		)

		requireAuthStatus(t, me, http.StatusOK)

		var identity userResponse

		if err := json.Unmarshal(
			me.Body.Bytes(),
			&identity,
		); err != nil {
			t.Fatal(err)
		}

		if identity.ID != f.account.ID.String() {
			t.Fatal("unexpected authenticated user")
		}

		f.requireNoAuditEvent(t, me)

		logout := f.request(
			http.MethodPost,
			"/logout",
			nil,
			cookie,
		)

		requireAuthStatus(t, logout, http.StatusNoContent)

		f.requireAuditEvent(
			t,
			audit.ActionAuthLogout,
			logout,
		)

		me = f.request(
			http.MethodGet,
			"/me",
			nil,
			cookie,
		)

		requireAuthStatus(t, me, http.StatusUnauthorized)

		repeatedLogout := f.request(
			http.MethodPost,
			"/logout",
			nil,
			cookie,
		)

		requireAuthStatus(
			t,
			repeatedLogout,
			http.StatusNoContent,
		)

		f.requireNoAuditEvent(t, repeatedLogout)
		f.requireAuditCount(t, 2)
	})

	t.Run("rejects invalid credentials without audit", func(t *testing.T) {
		f := newAuthFixture(t, store.Client)

		response := f.login(
			t,
			f.account.Email,
			"incorrect-password",
		)

		requireAuthStatus(
			t,
			response,
			http.StatusUnauthorized,
		)

		requireNoSessionCookie(
			t,
			response,
			f.sessions.Cookie.Name,
		)

		f.requireNoAuditEvent(t, response)
		f.requireAuditCount(t, 0)

		if len(f.sessionStore.sessions) != 0 {
			t.Fatal("session was created for invalid credentials")
		}
	})

	t.Run("rejects unknown user without audit", func(t *testing.T) {
		f := newAuthFixture(t, store.Client)

		response := f.login(
			t,
			uuid.NewString()+"@example.test",
			authTestPassword,
		)

		requireAuthStatus(
			t,
			response,
			http.StatusUnauthorized,
		)

		requireNoSessionCookie(
			t,
			response,
			f.sessions.Cookie.Name,
		)

		f.requireNoAuditEvent(t, response)
		f.requireAuditCount(t, 0)
	})

	t.Run("rejects login when audit fails", func(t *testing.T) {
		f := newAuthFixture(t, store.Client)

		calls := 0

		f.setAuditRecorder(
			auditRecorderFunc(func(
				_ context.Context,
				event audit.Event,
			) error {
				calls++

				if event.Action != audit.ActionAuthLogin {
					t.Error("unexpected audit action")
				}

				if len(f.sessionStore.sessions) != 1 {
					t.Error("session was not committed before audit")
				}

				return errors.New("audit unavailable")
			}),
		)

		response := f.login(
			t,
			f.account.Email,
			authTestPassword,
		)

		requireAuthStatus(
			t,
			response,
			http.StatusInternalServerError,
		)

		requireNoSessionCookie(
			t,
			response,
			f.sessions.Cookie.Name,
		)

		if calls != 1 {
			t.Fatalf("expected one audit attempt, got %d", calls)
		}

		if len(f.sessionStore.sessions) != 0 {
			t.Fatal("session was not discarded after audit failure")
		}

		f.requireNoAuditEvent(t, response)
		f.requireAuditCount(t, 0)
	})

	t.Run("does not audit failed session commit", func(t *testing.T) {
		f := newAuthFixture(t, store.Client)

		f.sessionStore.commitErr = errors.New(
			"session commit unavailable",
		)

		calls := 0

		f.setAuditRecorder(
			auditRecorderFunc(func(
				ctx context.Context,
				event audit.Event,
			) error {
				calls++

				return f.auditService.Record(ctx, event)
			}),
		)

		response := f.login(
			t,
			f.account.Email,
			authTestPassword,
		)

		requireAuthStatus(
			t,
			response,
			http.StatusInternalServerError,
		)

		requireNoSessionCookie(
			t,
			response,
			f.sessions.Cookie.Name,
		)

		if calls != 0 {
			t.Fatal("failed session commit was audited")
		}

		if len(f.sessionStore.sessions) != 0 {
			t.Fatal("session cleanup failed")
		}

		f.requireNoAuditEvent(t, response)
		f.requireAuditCount(t, 0)
	})

	t.Run("allows logout when audit fails", func(t *testing.T) {
		f := newAuthFixture(t, store.Client)

		logoutAttempts := 0

		f.setAuditRecorder(
			auditRecorderFunc(func(
				ctx context.Context,
				event audit.Event,
			) error {
				if event.Action == audit.ActionAuthLogout {
					logoutAttempts++

					return errors.New("audit unavailable")
				}

				return f.auditService.Record(ctx, event)
			}),
		)

		login := f.login(
			t,
			f.account.Email,
			authTestPassword,
		)

		requireAuthStatus(t, login, http.StatusOK)

		cookie := requireSessionCookie(
			t,
			login,
			f.sessions.Cookie.Name,
		)

		logout := f.request(
			http.MethodPost,
			"/logout",
			nil,
			cookie,
		)

		requireAuthStatus(t, logout, http.StatusNoContent)

		if logoutAttempts != 1 {
			t.Fatal("expected one logout audit attempt")
		}

		if len(f.sessionStore.sessions) != 0 {
			t.Fatal("session remained active after logout")
		}

		me := f.request(
			http.MethodGet,
			"/me",
			nil,
			cookie,
		)

		requireAuthStatus(t, me, http.StatusUnauthorized)

		f.requireNoAuditEvent(t, logout)
		f.requireAuditCount(t, 1)
	})

	t.Run("does not audit failed session destruction", func(t *testing.T) {
		f := newAuthFixture(t, store.Client)

		login := f.login(
			t,
			f.account.Email,
			authTestPassword,
		)

		requireAuthStatus(t, login, http.StatusOK)

		cookie := requireSessionCookie(
			t,
			login,
			f.sessions.Cookie.Name,
		)

		f.sessionStore.deleteErr = errors.New(
			"session destruction unavailable",
		)

		logout := f.request(
			http.MethodPost,
			"/logout",
			nil,
			cookie,
		)

		requireAuthStatus(
			t,
			logout,
			http.StatusInternalServerError,
		)

		f.requireNoAuditEvent(t, logout)
		f.requireAuditCount(t, 1)
	})
}
